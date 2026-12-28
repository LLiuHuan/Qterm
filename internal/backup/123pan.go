package backup

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	pan123DefaultBase        = "https://open-api.123pan.com"
	pan123HTTPTimeout        = 2 * time.Minute
	pan123ResponseLimit      = 8 << 20
	pan123MaxListPages       = 1000
	pan123DefaultUploadLimit = 1 << 30
	pan123ListPageSize       = 100
)

var (
	pan123DownloadPollAttempts = 60
	pan123DownloadPollInterval = time.Second
	pan123UploadAttempts       = 3
	pan123UploadRetryDelay     = 2 * time.Second
)

var errPan123DownloadNotReady = errors.New("pan123 download not ready")

type Pan123StoreOptions struct {
	BaseURL     string
	Root        string
	AccessToken func(ctx context.Context, force bool) (string, error)
	Client      *http.Client
}

type Pan123Store struct {
	baseURL      string
	rootSegments []string
	accessToken  func(ctx context.Context, force bool) (string, error)
	client       *http.Client
}

func NewPan123Store(opts Pan123StoreOptions) (*Pan123Store, error) {
	if opts.AccessToken == nil {
		return nil, ErrInvalidInput
	}
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = pan123DefaultBase
	}
	if !isHTTPURL(base) {
		return nil, ErrInvalidInput
	}
	root := normalizeS3Prefix(opts.Root)
	if !validateS3Prefix(root) {
		return nil, ErrInvalidInput
	}
	segments := make([]string, 0, 4)
	if root != "" {
		segments = append(segments, strings.Split(root, "/")...)
	}
	segments = append(segments, "qterm-backup", "v1")
	client := opts.Client
	if client == nil {
		client = defaultCloudStoreClient()
	}
	return &Pan123Store{baseURL: base, rootSegments: segments, accessToken: opts.AccessToken, client: client}, nil
}

type pan123Envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

type pan123Item struct {
	FileID   int64  `json:"fileID"`
	FileName string `json:"filename"`
	Type     int    `json:"type"`
	Size     int64  `json:"size"`
	Trashed  int    `json:"trashed"`
	UpdateAt string `json:"updateAt"`
	CreateAt string `json:"createAt"`
}

type pan123ListData struct {
	LastFileID int64        `json:"lastFileId"`
	FileList   []pan123Item `json:"fileList"`
}

type pan123MkdirData struct {
	DirID int64 `json:"dirID"`
}

type pan123SingleUploadData struct {
	Completed bool  `json:"completed"`
	FileID    int64 `json:"fileID"`
}

type pan123DownloadData struct {
	DownloadURL string `json:"downloadUrl"`
}

func classifyPan123Code(code int) error {
	detail := "123pan API code " + strconv.Itoa(code)
	switch code {
	case 401:
		return withTargetDetail(ErrTargetAuth, detail)
	case 20103:
		return errPan123DownloadNotReady
	case 429, 5113:
		return withTargetDetail(ErrTargetTransport, detail)
	case 5066:
		return withTargetDetail(ErrObjectNotFound, detail)
	default:
		return withTargetDetail(ErrTargetRejected, detail)
	}
}

func pan123HTTPStatusError(method string, status int) error {
	detail := targetHTTPStatusDetail(method, status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return withTargetDetail(ErrTargetAuth, detail)
	case status == http.StatusNotFound || status == http.StatusGone:
		return withTargetDetail(ErrObjectNotFound, detail)
	case status == http.StatusRequestEntityTooLarge || status == http.StatusInsufficientStorage:
		return withTargetDetail(ErrTargetCapacity, detail)
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
		return withTargetDetail(ErrTargetTransport, detail)
	default:
		return withTargetDetail(ErrTargetRejected, detail)
	}
}

type pan123BodyFactory func() (io.Reader, int64, error)

func (s *Pan123Store) call(ctx context.Context, method, base, path string, query url.Values, body []byte, contentType string, out any) error {
	var factory pan123BodyFactory
	if body != nil {
		factory = func() (io.Reader, int64, error) {
			return bytes.NewReader(body), int64(len(body)), nil
		}
	}
	return s.callStream(ctx, method, base, path, query, factory, contentType, out)
}

func (s *Pan123Store) callStream(ctx context.Context, method, base, path string, query url.Values, bodyFactory pan123BodyFactory, contentType string, out any) error {
	if base == "" {
		base = s.baseURL
	}
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := s.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		var reader io.Reader
		var contentLength int64 = -1
		if bodyFactory != nil {
			var factoryErr error
			reader, contentLength, factoryErr = bodyFactory()
			if factoryErr != nil {
				return factoryErr
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, target, reader)
		if err != nil {
			return ErrTargetRejected
		}
		if contentLength >= 0 {
			req.ContentLength = contentLength
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Platform", "open_platform")
		req.Header.Set("Authorization", "Bearer "+token)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return newTargetTransportError(err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, pan123ResponseLimit+1))
		drainAndClose(resp.Body, pan123ResponseLimit)
		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return newTargetTransportError(readErr)
		}
		if len(raw) > pan123ResponseLimit {
			return ErrTargetRejected
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return pan123HTTPStatusError(method, resp.StatusCode)
		}
		var env pan123Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return fmt.Errorf("%w: pan123 response", ErrTargetRejected)
		}
		if env.Code == 401 && attempt == 0 {
			continue
		}
		if env.Code != 0 {
			return classifyPan123Code(env.Code)
		}
		if out == nil || len(env.Data) == 0 || string(env.Data) == "null" {
			return nil
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("%w: pan123 response", ErrTargetRejected)
		}
		return nil
	}
	return ErrTargetAuth
}

func (s *Pan123Store) listDir(ctx context.Context, parent int64) ([]pan123Item, error) {
	out := make([]pan123Item, 0)
	last := int64(-1)
	seen := make(map[int64]struct{})
	for page := 0; page < pan123MaxListPages; page++ {
		q := url.Values{}
		q.Set("parentFileId", strconv.FormatInt(parent, 10))
		q.Set("limit", strconv.Itoa(pan123ListPageSize))
		if last > 0 {
			q.Set("lastFileId", strconv.FormatInt(last, 10))
		}
		var data pan123ListData
		if err := s.call(ctx, http.MethodGet, "", "/api/v2/file/list", q, nil, "", &data); err != nil {
			return nil, err
		}
		out = append(out, data.FileList...)
		if len(data.FileList) == 0 || data.LastFileID <= 0 {
			return out, nil
		}
		if _, dup := seen[data.LastFileID]; dup {
			return nil, fmt.Errorf("%w: pan123 list cursor loop", ErrTargetRejected)
		}
		seen[data.LastFileID] = struct{}{}
		last = data.LastFileID
	}
	return nil, fmt.Errorf("%w: pan123 too many list pages", ErrTargetRejected)
}

func (s *Pan123Store) mkdir(ctx context.Context, parent int64, name string) (int64, error) {
	body, err := json.Marshal(struct {
		Name     string `json:"name"`
		ParentID int64  `json:"parentID"`
	}{name, parent})
	if err != nil {
		return 0, ErrInvalidInput
	}
	var data pan123MkdirData
	if err := s.call(ctx, http.MethodPost, "", "/upload/v1/file/mkdir", nil, body, "application/json", &data); err != nil {
		return 0, err
	}
	if data.DirID <= 0 {
		return 0, fmt.Errorf("%w: pan123 mkdir response", ErrTargetRejected)
	}
	return data.DirID, nil
}

func (s *Pan123Store) resolveFolder(ctx context.Context, segments []string, create bool) (int64, bool, error) {
	parent := int64(0)
	for _, seg := range segments {
		items, err := s.listDir(ctx, parent)
		if err != nil {
			return 0, false, err
		}
		var matches []int64
		for _, item := range items {
			if item.Trashed != 0 || item.Type != 1 || item.FileName != seg || item.FileID <= 0 {
				continue
			}
			matches = append(matches, item.FileID)
		}
		if len(matches) > 1 {
			return 0, false, fmt.Errorf("%w: pan123 duplicate folder", ErrTargetRejected)
		}
		if len(matches) == 1 {
			parent = matches[0]
			continue
		}
		if !create {
			return 0, false, nil
		}
		id, mkErr := s.mkdir(ctx, parent, seg)
		if mkErr != nil {
			if !errors.Is(mkErr, ErrTargetRejected) {
				return 0, false, mkErr
			}

			items, listErr := s.listDir(ctx, parent)
			if listErr != nil {
				return 0, false, listErr
			}
			matches = matches[:0]
			for _, item := range items {
				if item.Trashed == 0 && item.Type == 1 && item.FileName == seg && item.FileID > 0 {
					matches = append(matches, item.FileID)
				}
			}
			if len(matches) != 1 {
				return 0, false, mkErr
			}
			id = matches[0]
		}
		parent = id
	}
	return parent, true, nil
}

func (s *Pan123Store) directorySegments(key string) (parent, name string, segments []string) {
	parts := strings.Split(key, "/")
	name = parts[len(parts)-1]
	segments = append(append([]string{}, s.rootSegments...), parts[:len(parts)-1]...)
	return "", name, segments
}

func (s *Pan123Store) listAllAtSegments(ctx context.Context, segments []string) (int64, []pan123Item, error) {
	parent, found, err := s.resolveFolder(ctx, segments, false)
	if err != nil || !found {
		return 0, nil, err
	}
	items, err := s.listDir(ctx, parent)
	return parent, items, err
}

func pan123ModTime(item pan123Item) time.Time {
	for _, raw := range []string{item.UpdateAt, item.CreateAt} {
		if raw == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, raw); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}

func (s *Pan123Store) resolveFile(ctx context.Context, key string) (int64, error) {
	_, name, segments := s.directorySegments(key)
	_, items, err := s.listAllAtSegments(ctx, segments)
	if err != nil {
		return 0, err
	}
	var found int64
	for _, item := range items {
		if item.Trashed != 0 || item.Type != 0 || item.FileName != name {
			continue
		}
		if item.FileID <= 0 || found != 0 {
			return 0, fmt.Errorf("%w: pan123 file identity ambiguous", ErrTargetRejected)
		}
		found = item.FileID
	}
	if found == 0 {
		return 0, ErrObjectNotFound
	}
	return found, nil
}

func (s *Pan123Store) Test(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	randBytes := make([]byte, 8)
	if _, err := rand.Read(randBytes); err != nil {
		return fmt.Errorf("%w: pan123 probe", ErrTargetRejected)
	}
	key := "qterm-probe-" + hex.EncodeToString(randBytes)
	probe := []byte("qterm-123pan-probe")
	if err := s.Put(ctx, key, probe); err != nil {
		return err
	}
	defer func() {
		_ = s.Delete(context.WithoutCancel(ctx), key)
	}()
	got, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, probe) {
		return fmt.Errorf("%w: pan123 probe mismatch", ErrTargetRejected)
	}
	return nil
}

func (s *Pan123Store) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	id, err := s.resolveFile(ctx, key)
	if err != nil {
		return nil, err
	}
	var data pan123DownloadData
	for attempt := 0; attempt < pan123DownloadPollAttempts; attempt++ {
		err := s.call(ctx, http.MethodGet, "", "/api/v1/file/download_info",
			url.Values{"fileId": {strconv.FormatInt(id, 10)}}, nil, "", &data)
		if err == nil {
			break
		}
		if !errors.Is(err, errPan123DownloadNotReady) {
			return nil, err
		}
		if attempt+1 >= pan123DownloadPollAttempts {
			return nil, withTargetDetail(ErrTargetTransport, "123pan API code 20103")
		}
		if err := pan123Wait(ctx, pan123DownloadPollInterval); err != nil {
			return nil, err
		}
	}
	if !isHTTPURL(data.DownloadURL) {
		return nil, fmt.Errorf("%w: pan123 download url", ErrTargetRejected)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, data.DownloadURL, nil)
	if err != nil {
		return nil, ErrTargetRejected
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, newTargetTransportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, pan123HTTPStatusError(http.MethodGet, resp.StatusCode)
	}
	if resp.ContentLength > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: pan123 object too large", ErrTargetCapacity)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, storeMaxObjectBytes+1))
	if err != nil {
		return nil, newTargetTransportError(err)
	}
	if len(out) > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: pan123 object too large", ErrTargetCapacity)
	}
	return out, nil
}

func (s *Pan123Store) Put(ctx context.Context, key string, data []byte) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return fmt.Errorf("%w: pan123 object too large", ErrTargetCapacity)
	}
	if int64(len(data)) > pan123DefaultUploadLimit {
		return fmt.Errorf("%w: pan123 single upload limit", ErrTargetCapacity)
	}
	_, name, segments := s.directorySegments(key)
	parent, _, err := s.resolveFolder(ctx, segments, true)
	if err != nil {
		return err
	}
	var domains []string
	if err := s.call(ctx, http.MethodGet, "", "/upload/v2/file/domain", nil, nil, "", &domains); err != nil {
		return err
	}
	if len(domains) == 0 || !isHTTPURL(domains[0]) {
		return fmt.Errorf("%w: pan123 upload domain", ErrTargetRejected)
	}
	sum := md5.Sum(data)
	etag := hex.EncodeToString(sum[:])
	header, footer, contentType, err := pan123SingleUploadBody(parent, name, etag, len(data))
	if err != nil {
		return err
	}
	contentLength := int64(len(header)) + int64(len(data)) + int64(len(footer))
	var uploaded pan123SingleUploadData
	var uploadErr error
	for attempt := 0; attempt < pan123UploadAttempts; attempt++ {
		uploaded = pan123SingleUploadData{}

		uploadErr = s.callStream(ctx, http.MethodPost, domains[0], "/upload/v2/file/single/create", nil,
			func() (io.Reader, int64, error) {
				return io.MultiReader(bytes.NewReader(header), bytes.NewReader(data), bytes.NewReader(footer)), contentLength, nil
			}, contentType, &uploaded)
		if uploadErr == nil || !errors.Is(uploadErr, ErrTargetTransport) || attempt+1 >= pan123UploadAttempts {
			break
		}
		if err := pan123Wait(ctx, pan123UploadRetryDelay*time.Duration(attempt+1)); err != nil {
			return err
		}
	}
	if uploadErr != nil {
		return uploadErr
	}
	if !uploaded.Completed || uploaded.FileID <= 0 {
		return fmt.Errorf("%w: pan123 upload incomplete", ErrTargetRejected)
	}
	return nil
}

func pan123SingleUploadBody(parent int64, name, etag string, size int) (header, footer []byte, contentType string, err error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	fields := [][2]string{
		{"parentFileID", strconv.FormatInt(parent, 10)},
		{"filename", name},
		{"etag", etag},
		{"size", strconv.Itoa(size)},

		{"duplicate", "2"},
	}
	for _, field := range fields {
		if err := writer.WriteField(field[0], field[1]); err != nil {
			return nil, nil, "", fmt.Errorf("%w: pan123 upload form", ErrTargetRejected)
		}
	}
	if _, err := writer.CreateFormFile("file", name); err != nil {
		return nil, nil, "", fmt.Errorf("%w: pan123 upload form", ErrTargetRejected)
	}
	header = append([]byte(nil), buf.Bytes()...)
	if err := writer.Close(); err != nil {
		return nil, nil, "", fmt.Errorf("%w: pan123 upload form", ErrTargetRejected)
	}
	all := buf.Bytes()
	if len(all) < len(header) {
		return nil, nil, "", fmt.Errorf("%w: pan123 upload form", ErrTargetRejected)
	}
	footer = append([]byte(nil), all[len(header):]...)
	return header, footer, writer.FormDataContentType(), nil
}

func pan123Wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Pan123Store) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	id, err := s.resolveFile(ctx, key)
	if errors.Is(err, ErrObjectNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		FileIDs []int64 `json:"fileIDs"`
	}{FileIDs: []int64{id}})
	if err != nil {
		return ErrInvalidInput
	}
	if err := s.call(ctx, http.MethodPost, "", "/api/v1/file/trash", nil, body, "application/json", nil); err != nil {
		if errors.Is(err, ErrObjectNotFound) {
			return nil
		}
		return err
	}
	return nil
}

func (s *Pan123Store) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSuffix(prefix, "/")
	segments := append([]string{}, s.rootSegments...)
	if trimmed != "" {
		segments = append(segments, strings.Split(trimmed, "/")...)
	}
	_, items, err := s.listAllAtSegments(ctx, segments)
	if err != nil {
		return nil, err
	}
	out := make([]ObjectInfo, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.Trashed != 0 || item.Type != 0 || item.FileName == "" || item.FileID <= 0 {
			continue
		}
		key := prefix + item.FileName
		if validateObjectKey(key) != nil {
			continue
		}
		if _, dup := seen[key]; dup {
			return nil, fmt.Errorf("%w: pan123 duplicate file", ErrTargetRejected)
		}
		seen[key] = struct{}{}
		out = append(out, ObjectInfo{Key: key, Size: item.Size, ModTime: pan123ModTime(item)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

var _ Store = (*Pan123Store)(nil)
