package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	googleDriveDefaultFilesBaseURL  = "https://www.googleapis.com/drive/v3/files"
	googleDriveDefaultUploadBaseURL = "https://www.googleapis.com/upload/drive/v3/files"
	googleDriveDefaultTokenURL      = "https://oauth2.googleapis.com/token"
	googleDriveFolderMIME           = "application/vnd.google-apps.folder"
	googleDriveHTTPTimeout          = 2 * time.Minute
	googleDriveUploadAttempts       = 4
)

const (
	driveDefaultUploadThreshold int64 = 4 << 20
	driveDefaultChunkSize       int64 = 8 << 20
)

type GoogleDriveStoreOptions struct {
	FilesBaseURL    string
	UploadBaseURL   string
	Root            string
	AccessToken     func(ctx context.Context, force bool) (string, error)
	Client          *http.Client
	UploadThreshold int64
	ChunkSize       int64
}

type GoogleDriveStore struct {
	filesBaseURL    string
	uploadBaseURL   string
	rootSegments    []string
	accessToken     func(ctx context.Context, force bool) (string, error)
	client          *http.Client
	uploadThreshold int64
	chunkSize       int64
}

func NewGoogleDriveStore(opts GoogleDriveStoreOptions) (*GoogleDriveStore, error) {
	if opts.AccessToken == nil {
		return nil, ErrInvalidInput
	}
	filesBase := strings.TrimRight(strings.TrimSpace(opts.FilesBaseURL), "/")
	if filesBase == "" {
		filesBase = googleDriveDefaultFilesBaseURL
	}
	uploadBase := strings.TrimRight(strings.TrimSpace(opts.UploadBaseURL), "/")
	if uploadBase == "" {
		uploadBase = googleDriveDefaultUploadBaseURL
	}
	if !isHTTPURL(filesBase) || !isHTTPURL(uploadBase) {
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
	threshold := opts.UploadThreshold
	if threshold <= 0 {
		threshold = driveDefaultUploadThreshold
	}
	chunk := opts.ChunkSize
	if chunk <= 0 {
		chunk = driveDefaultChunkSize
	}
	client := opts.Client
	if client == nil {
		client = defaultCloudStoreClient()
	}
	return &GoogleDriveStore{
		filesBaseURL:    filesBase,
		uploadBaseURL:   uploadBase,
		rootSegments:    segments,
		accessToken:     opts.AccessToken,
		client:          client,
		uploadThreshold: threshold,
		chunkSize:       chunk,
	}, nil
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func defaultCloudStoreClient() *http.Client {
	return &http.Client{
		Timeout: googleDriveHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return errors.New("too many redirects")
			}
			if req.Method != http.MethodGet && req.Method != http.MethodHead {
				return http.ErrUseLastResponse
			}

			if len(via) > 0 && !strings.EqualFold(via[0].URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

func googleDriveQueryLiteral(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `'`, `\'`)
	return value
}

func (s *GoogleDriveStore) baseSegments(extra []string) []string {
	out := make([]string, 0, len(s.rootSegments)+len(extra))
	out = append(out, s.rootSegments...)
	out = append(out, extra...)
	return out
}

func (s *GoogleDriveStore) fetchAPI(ctx context.Context, method, rawURL string, body []byte, contentType string, force bool) (*http.Response, error) {
	token, err := s.accessToken(ctx, force)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, ErrTargetRejected
	}
	if body != nil && contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, newTargetTransportError(ctx.Err())
		}
		return nil, newTargetTransportError(err)
	}
	return resp, nil
}

func (s *GoogleDriveStore) fetchAPIWithRetry(ctx context.Context, method, rawURL string, body []byte, contentType string) (*http.Response, error) {
	resp, err := s.fetchAPI(ctx, method, rawURL, body, contentType, false)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
	return s.fetchAPI(ctx, method, rawURL, body, contentType, true)
}

func googleStatusError(status int) error {
	detail := targetHTTPStatusDetail("", status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return withTargetDetail(ErrTargetAuth, detail)
	case status == http.StatusNotFound:
		return ErrObjectNotFound
	case status == http.StatusRequestEntityTooLarge || status == 507:
		return withTargetDetail(ErrTargetCapacity, detail)
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
		return withTargetDetail(ErrTargetTransport, detail)
	default:
		return withTargetDetail(ErrTargetRejected, detail)
	}
}

func drainAndClose(body io.ReadCloser, limit int64) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, limit))
	_ = body.Close()
}

func (s *GoogleDriveStore) readJSONResponse(resp *http.Response, out any) error {
	defer drainAndClose(resp.Body, 1<<20)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return googleStatusError(resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return newTargetTransportError(err)
	}
	defer clear(data)
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: google drive response", ErrTargetRejected)
	}
	return nil
}

type googleDriveFile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	Size         string `json:"size"`
	ModifiedTime string `json:"modifiedTime"`
}

type googleDriveFileList struct {
	NextPageToken    string            `json:"nextPageToken"`
	IncompleteSearch *bool             `json:"incompleteSearch"`
	Files            []googleDriveFile `json:"files"`
}

func (s *GoogleDriveStore) findGoogleChild(ctx context.Context, parentID, name string, folderOnly bool) (string, bool, error) {
	q := fmt.Sprintf("name = '%s' and '%s' in parents and trashed = false",
		googleDriveQueryLiteral(name), googleDriveQueryLiteral(parentID))
	if folderOnly {
		q += fmt.Sprintf(" and mimeType = '%s'", googleDriveFolderMIME)
	}
	params := url.Values{}
	params.Set("q", q)
	params.Set("pageSize", "10")
	params.Set("fields", "files(id,name,mimeType)")
	resp, err := s.fetchAPIWithRetry(ctx, http.MethodGet, s.filesBaseURL+"?"+params.Encode(), nil, "")
	if err != nil {
		return "", false, err
	}
	var page googleDriveFileList
	if err := s.readJSONResponse(resp, &page); err != nil {
		return "", false, err
	}
	matches := 0
	matchID := ""
	for _, f := range page.Files {
		if f.ID == "" {
			continue
		}
		isFolder := f.MimeType == googleDriveFolderMIME
		if folderOnly != isFolder {
			continue
		}
		matches++
		matchID = f.ID
	}
	if matches > 1 {
		return "", false, fmt.Errorf("%w: google drive duplicate entries", ErrTargetRejected)
	}
	if matches == 1 {
		return matchID, true, nil
	}
	return "", false, nil
}

func (s *GoogleDriveStore) createGoogleFolder(ctx context.Context, parentID, name string) (string, error) {
	payload := struct {
		Name     string   `json:"name"`
		MimeType string   `json:"mimeType"`
		Parents  []string `json:"parents"`
	}{Name: name, MimeType: googleDriveFolderMIME, Parents: []string{parentID}}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", ErrTargetRejected
	}
	resp, err := s.fetchAPIWithRetry(ctx, http.MethodPost, s.filesBaseURL+"?fields=id", body, "application/json; charset=UTF-8")
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusConflict {
		drainAndClose(resp.Body, 64<<10)

		if id, found, findErr := s.findGoogleChild(ctx, parentID, name, true); findErr == nil && found {
			return id, nil
		}
		return "", ErrTargetRejected
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := s.readJSONResponse(resp, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("%w: google drive folder id", ErrTargetRejected)
	}
	return out.ID, nil
}

func (s *GoogleDriveStore) ensureGoogleFolderPath(ctx context.Context, segments []string) (string, error) {
	parent := "root"
	for _, seg := range segments {
		if err := validateObjectKey(seg); err != nil {
			return "", ErrInvalidInput
		}
		id, found, err := s.findGoogleChild(ctx, parent, seg, true)
		if err != nil {
			return "", err
		}
		if !found {
			id, err = s.createGoogleFolder(ctx, parent, seg)
			if err != nil {
				return "", err
			}
		}
		parent = id
	}
	return parent, nil
}

func (s *GoogleDriveStore) lookupGoogleFolderPath(ctx context.Context, segments []string) (string, bool, error) {
	parent := "root"
	for _, seg := range segments {
		id, found, err := s.findGoogleChild(ctx, parent, seg, true)
		if err != nil {
			return "", false, err
		}
		if !found {
			return "", false, nil
		}
		parent = id
	}
	return parent, true, nil
}

func (s *GoogleDriveStore) lookupGoogleFile(ctx context.Context, key string) (parentID, fileID, name string, found bool, err error) {
	if err := validateObjectKey(key); err != nil {
		return "", "", "", false, err
	}
	parts := strings.Split(key, "/")
	dirs := s.baseSegments(parts[:len(parts)-1])
	parentID, ok, err := s.lookupGoogleFolderPath(ctx, dirs)
	if err != nil || !ok {
		return "", "", "", false, err
	}
	name = parts[len(parts)-1]
	fileID, ok, err = s.findGoogleChild(ctx, parentID, name, false)
	if err != nil {
		return "", "", "", false, err
	}
	return parentID, fileID, name, ok, nil
}

func googleProbeKey() (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "qterm-probe-" + hex.EncodeToString(raw), nil
}

func (s *GoogleDriveStore) Test(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.ensureGoogleFolderPath(ctx, s.rootSegments); err != nil {
		return err
	}
	probeKey, err := googleProbeKey()
	if err != nil {
		return fmt.Errorf("generate google drive probe key: %w", err)
	}
	content := []byte("qterm google drive probe v1")
	if err := s.Put(ctx, probeKey, content); err != nil {
		return err
	}
	got, err := s.Get(ctx, probeKey)
	if err != nil {
		_ = s.Delete(ctx, probeKey)
		return err
	}
	if !bytes.Equal(got, content) {
		_ = s.Delete(ctx, probeKey)
		return fmt.Errorf("%w: google drive probe mismatch", ErrTargetRejected)
	}
	_ = s.Delete(ctx, probeKey)
	return nil
}

func (s *GoogleDriveStore) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, fileID, _, found, err := s.lookupGoogleFile(ctx, key)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrObjectNotFound
	}
	mediaURL := s.filesBaseURL + "/" + url.PathEscape(fileID) + "?alt=media"
	resp, err := s.fetchAPIWithRetry(ctx, http.MethodGet, mediaURL, nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrObjectNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, googleStatusError(resp.StatusCode)
	}
	if resp.ContentLength > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: google drive object too large", ErrTargetRejected)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, storeMaxObjectBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, newTargetTransportError(ctx.Err())
		}
		return nil, newTargetTransportError(err)
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: google drive object too large", ErrTargetRejected)
	}
	return data, nil
}

func (s *GoogleDriveStore) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, fileID, _, found, err := s.lookupGoogleFile(ctx, key)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	resp, err := s.fetchAPIWithRetry(ctx, http.MethodDelete, s.filesBaseURL+"/"+url.PathEscape(fileID), nil, "")
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body, 64<<10)
	if resp.StatusCode == http.StatusNotFound || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	return googleStatusError(resp.StatusCode)
}

func (s *GoogleDriveStore) Put(ctx context.Context, key string, data []byte) error {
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
		return fmt.Errorf("%w: google drive object too large", ErrTargetCapacity)
	}
	parts := strings.Split(key, "/")
	parentID, err := s.ensureGoogleFolderPath(ctx, s.baseSegments(parts[:len(parts)-1]))
	if err != nil {
		return err
	}
	name := parts[len(parts)-1]
	existingID, found, err := s.findGoogleChild(ctx, parentID, name, false)
	if err != nil {
		return err
	}
	fileID := ""
	if found {
		fileID = existingID
	}
	if int64(len(data)) > s.uploadThreshold {
		return s.uploadGoogleResumable(ctx, parentID, fileID, name, data)
	}
	if fileID != "" {
		return s.uploadGoogleMedia(ctx, fileID, data)
	}
	return s.uploadGoogleMultipart(ctx, parentID, name, data)
}

func (s *GoogleDriveStore) uploadGoogleMedia(ctx context.Context, fileID string, data []byte) error {
	u := s.uploadBaseURL + "/" + url.PathEscape(fileID) + "?uploadType=media&fields=id"
	resp, err := s.fetchAPIWithRetry(ctx, http.MethodPatch, u, data, "application/octet-stream")
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body, 1<<20)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return googleStatusError(resp.StatusCode)
}

func (s *GoogleDriveStore) uploadGoogleMultipart(ctx context.Context, parentID, name string, data []byte) error {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("generate google drive boundary: %w", err)
	}
	boundary := "qterm-" + hex.EncodeToString(raw)
	meta, err := json.Marshal(struct {
		Name    string   `json:"name"`
		Parents []string `json:"parents"`
	}{Name: name, Parents: []string{parentID}})
	if err != nil {
		return ErrTargetRejected
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "--%s\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n", boundary)
	buf.Write(meta)
	fmt.Fprintf(&buf, "\r\n--%s\r\nContent-Type: application/octet-stream\r\n\r\n", boundary)
	buf.Write(data)
	fmt.Fprintf(&buf, "\r\n--%s--\r\n", boundary)
	u := s.uploadBaseURL + "?uploadType=multipart&fields=id"
	resp, err := s.fetchAPIWithRetry(ctx, http.MethodPost, u, buf.Bytes(), "multipart/related; boundary="+boundary)
	if err != nil {
		return err
	}
	defer drainAndClose(resp.Body, 1<<20)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return googleStatusError(resp.StatusCode)
}

func googleUploadLocation(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: google drive upload location", ErrTargetRejected)
	}
	return u, nil
}

func (s *GoogleDriveStore) uploadGoogleResumable(ctx context.Context, parentID, fileID, name string, data []byte) error {

	type resumableMetadata struct {
		Name    string   `json:"name"`
		Parents []string `json:"parents,omitempty"`
	}
	metadata := resumableMetadata{Name: name}
	if fileID == "" {
		metadata.Parents = []string{parentID}
	}
	meta, err := json.Marshal(metadata)
	if err != nil {
		return ErrTargetRejected
	}
	method := http.MethodPost
	initURL := s.uploadBaseURL + "?uploadType=resumable&fields=id"
	if fileID != "" {
		method = http.MethodPatch
		initURL = s.uploadBaseURL + "/" + url.PathEscape(fileID) + "?uploadType=resumable&fields=id"
	}
	token, err := s.accessToken(ctx, false)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, initURL, bytes.NewReader(meta))
	if err != nil {
		return ErrTargetRejected
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Upload-Content-Type", "application/octet-stream")
	req.Header.Set("X-Upload-Content-Length", strconv.Itoa(len(data)))
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return newTargetTransportError(ctx.Err())
		}
		return newTargetTransportError(err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		drainAndClose(resp.Body, 64<<10)
		token, err = s.accessToken(ctx, true)
		if err != nil {
			return err
		}
		req, err = http.NewRequestWithContext(ctx, method, initURL, bytes.NewReader(meta))
		if err != nil {
			return ErrTargetRejected
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		req.Header.Set("X-Upload-Content-Type", "application/octet-stream")
		req.Header.Set("X-Upload-Content-Length", strconv.Itoa(len(data)))
		resp, err = s.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return newTargetTransportError(ctx.Err())
			}
			return newTargetTransportError(err)
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errStatus := googleStatusError(resp.StatusCode)
		drainAndClose(resp.Body, 64<<10)
		return errStatus
	}
	location := resp.Header.Get("Location")
	drainAndClose(resp.Body, 64<<10)
	loc, err := googleUploadLocation(location)
	if err != nil {
		return err
	}
	total := len(data)
	offset := 0
	chunk := int(s.chunkSize)
	if chunk <= 0 {
		chunk = int(driveDefaultChunkSize)
	}
	transient := 0
	stalled := 0
	for offset < total {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := offset + chunk
		if end > total {
			end = total
		}
		chunkReq, err := http.NewRequestWithContext(ctx, http.MethodPut, loc.String(), bytes.NewReader(data[offset:end]))
		if err != nil {
			return ErrTargetRejected
		}
		chunkReq.Header.Set("Content-Type", "application/octet-stream")
		chunkReq.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, total))
		chunkResp, err := s.client.Do(chunkReq)
		if err != nil {
			if ctx.Err() != nil {
				return newTargetTransportError(ctx.Err())
			}
			transient++
			if transient >= googleDriveUploadAttempts {
				return newTargetTransportError(err)
			}
			continue
		}
		status := chunkResp.StatusCode
		rangeHeader := chunkResp.Header.Get("Range")
		drainAndClose(chunkResp.Body, 1<<20)
		switch {
		case status == http.StatusOK || status == http.StatusCreated:
			if end < total {
				return fmt.Errorf("%w: google drive upload ended early", ErrTargetRejected)
			}
			return nil
		case status == http.StatusPermanentRedirect || status == 308:
			confirmed := offset
			if rangeHeader != "" {
				if n, ok := parseGoogleUploadRange(rangeHeader); ok {
					confirmed = n
				}
			}
			if confirmed > end {
				return fmt.Errorf("%w: google drive upload range", ErrTargetRejected)
			}
			if confirmed <= offset {
				stalled++
				if stalled >= googleDriveUploadAttempts {
					return withTargetDetail(ErrTargetTransport, "upload stalled")
				}
			} else {
				stalled = 0
			}
			offset = confirmed
			continue
		case status == http.StatusUnauthorized:
			return googleStatusError(status)
		case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
			transient++
			if transient >= googleDriveUploadAttempts {
				return googleStatusError(status)
			}
			continue
		default:
			return googleStatusError(status)
		}
	}
	return nil
}

func parseGoogleUploadRange(header string) (int, bool) {
	header = strings.TrimSpace(header)
	header = strings.TrimPrefix(header, "bytes=")
	header = strings.TrimSpace(header)
	if header == "" || header == "*" || !strings.Contains(header, "-") {
		return 0, false
	}
	parts := strings.SplitN(header, "-", 2)
	last, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || last < 0 {
		return 0, false
	}
	return last + 1, true
}

func (s *GoogleDriveStore) googleListChildren(ctx context.Context, parentID string) ([]googleDriveFile, error) {
	out := make([]googleDriveFile, 0, 16)
	pageToken := ""
	seenTokens := make(map[string]struct{})
	for pages := 0; pages < 10000; pages++ {
		params := url.Values{}
		params.Set("q", fmt.Sprintf("'%s' in parents and trashed = false", googleDriveQueryLiteral(parentID)))
		params.Set("pageSize", "1000")
		params.Set("fields", "nextPageToken,incompleteSearch,files(id,name,mimeType,size,modifiedTime)")
		if pageToken != "" {
			params.Set("pageToken", pageToken)
		}
		resp, err := s.fetchAPIWithRetry(ctx, http.MethodGet, s.filesBaseURL+"?"+params.Encode(), nil, "")
		if err != nil {
			return nil, err
		}
		var page googleDriveFileList
		if err := s.readJSONResponse(resp, &page); err != nil {
			return nil, err
		}
		if page.IncompleteSearch != nil && *page.IncompleteSearch {
			return nil, fmt.Errorf("%w: google drive incomplete search", ErrTargetRejected)
		}
		out = append(out, page.Files...)
		if page.NextPageToken == "" {
			return out, nil
		}
		if page.NextPageToken == pageToken {
			return nil, fmt.Errorf("%w: google drive page token loop", ErrTargetRejected)
		}
		if _, dup := seenTokens[page.NextPageToken]; dup {
			return nil, fmt.Errorf("%w: google drive page token loop", ErrTargetRejected)
		}
		seenTokens[page.NextPageToken] = struct{}{}
		pageToken = page.NextPageToken
	}
	return nil, fmt.Errorf("%w: google drive too many pages", ErrTargetRejected)
}

func (s *GoogleDriveStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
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
	dirParts := []string{}
	if trimmed != "" {
		dirParts = strings.Split(trimmed, "/")
	}
	parentID, found, err := s.lookupGoogleFolderPath(ctx, s.baseSegments(dirParts))
	if err != nil {
		return nil, err
	}
	if !found {
		return []ObjectInfo{}, nil
	}
	children, err := s.googleListChildren(ctx, parentID)
	if err != nil {
		return nil, err
	}
	objects := make([]ObjectInfo, 0, len(children))
	seen := make(map[string]struct{}, len(children))
	for _, f := range children {
		if f.MimeType == googleDriveFolderMIME || f.Name == "" || f.ID == "" {
			continue
		}
		key := prefix + f.Name
		if err := validateObjectKey(key); err != nil {
			continue
		}
		if _, dup := seen[key]; dup {
			return nil, fmt.Errorf("%w: google drive duplicate entries", ErrTargetRejected)
		}
		seen[key] = struct{}{}
		var size int64
		if f.Size != "" {
			if parsed, parseErr := strconv.ParseInt(f.Size, 10, 64); parseErr == nil {
				size = parsed
			}
		}
		var modTime time.Time
		if f.ModifiedTime != "" {
			if parsed, parseErr := time.Parse(time.RFC3339, f.ModifiedTime); parseErr == nil {
				modTime = parsed
			}
		}
		objects = append(objects, ObjectInfo{Key: key, Size: size, ModTime: modTime})
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	return objects, nil
}

var _ Store = (*GoogleDriveStore)(nil)
