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
	"strings"
	"sync"
	"time"
)

const (
	aliyunDriveDefaultBase = "https://openapi.alipan.com"
	aliyunDriveHTTPTimeout = 2 * time.Minute
)

type AliyunDriveStoreOptions struct {
	BaseURL         string
	Root            string
	DriveType       string
	AccessToken     func(ctx context.Context, force bool) (string, error)
	Client          *http.Client
	UploadThreshold int64
	ChunkSize       int64
}

type AliyunDriveStore struct {
	baseURL         string
	rootSegments    []string
	driveType       string
	accessToken     func(ctx context.Context, force bool) (string, error)
	client          *http.Client
	uploadThreshold int64
	chunkSize       int64

	driveMu sync.Mutex
	driveID string
}

type aliyunDriveItem struct {
	FileID     string `json:"file_id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modified_at"`
	UpdatedAt  string `json:"updated_at"`
	CreatedAt  string `json:"created_at"`
}

type aliyunDrivePart struct {
	PartNumber int    `json:"part_number"`
	UploadURL  string `json:"upload_url"`
}

type aliyunDriveCreateResponse struct {
	FileID       string            `json:"file_id"`
	UploadID     string            `json:"upload_id"`
	PartInfoList []aliyunDrivePart `json:"part_info_list"`
}

type aliyunDriveUploadResponse struct {
	FileID       string            `json:"file_id"`
	UploadID     string            `json:"upload_id"`
	PartInfoList []aliyunDrivePart `json:"part_info_list"`
}

func NewAliyunDriveStore(opts AliyunDriveStoreOptions) (*AliyunDriveStore, error) {
	if opts.AccessToken == nil {
		return nil, ErrInvalidInput
	}
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = aliyunDriveDefaultBase
	}
	if !isHTTPURL(base) {
		return nil, ErrInvalidInput
	}
	root := normalizeS3Prefix(opts.Root)
	if !validateS3Prefix(root) {
		return nil, ErrInvalidInput
	}
	driveType := normalizeAliyunDriveType(opts.DriveType)
	if !validAliyunDriveType(driveType) {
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
		client = &http.Client{
			Timeout: aliyunDriveHTTPTimeout,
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
	return &AliyunDriveStore{
		baseURL:         base,
		rootSegments:    segments,
		driveType:       driveType,
		accessToken:     opts.AccessToken,
		client:          client,
		uploadThreshold: threshold,
		chunkSize:       chunk,
	}, nil
}

func (s *AliyunDriveStore) baseSegments(extra []string) []string {
	out := make([]string, 0, len(s.rootSegments)+len(extra))
	out = append(out, s.rootSegments...)
	out = append(out, extra...)
	return out
}

func aliyunPhysicalPath(segments []string) string {
	return "/" + strings.Join(segments, "/")
}

func (s *AliyunDriveStore) callAliyun(ctx context.Context, method, path string, payload any, force bool) (int, []byte, error) {
	if ctx == nil {
		return 0, nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	token, err := s.accessToken(ctx, force)
	if err != nil {
		return 0, nil, err
	}
	var body []byte
	if payload != nil {
		if method == http.MethodGet || method == http.MethodDelete {

			return 0, nil, ErrInvalidInput
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return 0, nil, ErrTargetRejected
		}
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, reader)
	if err != nil {
		return 0, nil, ErrTargetRejected
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, newTargetTransportError(ctx.Err())
		}
		return 0, nil, newTargetTransportError(err)
	}
	defer resp.Body.Close()
	limit := int64(16 << 20)
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, newTargetTransportError(ctx.Err())
		}
		return 0, nil, newTargetTransportError(err)
	}
	if int64(len(data)) > limit {
		return 0, nil, fmt.Errorf("%w: aliyun drive response too large", ErrTargetRejected)
	}
	if resp.StatusCode == http.StatusUnauthorized && !force {
		return s.callAliyun(ctx, method, path, payload, true)
	}
	return resp.StatusCode, data, nil
}

func aliyunErrorCode(data []byte) string {
	var e struct {
		Code string `json:"code"`
	}
	if len(data) == 0 || json.Unmarshal(data, &e) != nil {
		return ""
	}
	return e.Code
}

func aliyunErrorIs(code, want string) bool {
	return strings.EqualFold(strings.TrimSpace(code), want)
}

func aliyunStatusError(status int, data []byte) error {
	code := aliyunErrorCode(data)
	detail := targetHTTPStatusDetail("", status)
	if safeCode := sanitizeTargetErrorCode(code); safeCode != "" {
		detail += " (" + safeCode + ")"
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return withTargetDetail(ErrTargetAuth, detail)
	case status == http.StatusNotFound || aliyunErrorIs(code, "NotFound.File"):
		return ErrObjectNotFound
	case status == http.StatusRequestEntityTooLarge || status == 507:
		return withTargetDetail(ErrTargetCapacity, detail)
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
		return withTargetDetail(ErrTargetTransport, detail)
	case status == http.StatusConflict || aliyunErrorIs(code, "AlreadyExist.File"):
		return withTargetDetail(ErrTargetRejected, detail)
	case status >= 200 && status < 300:
		return nil
	default:
		return withTargetDetail(ErrTargetRejected, detail)
	}
}

func (s *AliyunDriveStore) getDriveID(ctx context.Context) (string, error) {
	s.driveMu.Lock()
	if s.driveID != "" {
		id := s.driveID
		s.driveMu.Unlock()
		return id, nil
	}
	s.driveMu.Unlock()
	status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/user/getDriveInfo", struct{}{}, false)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", aliyunStatusError(status, data)
	}
	var info struct {
		DefaultDriveID  string `json:"default_drive_id"`
		ResourceDriveID string `json:"resource_drive_id"`
		BackupDriveID   string `json:"backup_drive_id"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return "", fmt.Errorf("%w: aliyun drive info", ErrTargetRejected)
	}
	var id string
	switch s.driveType {
	case "resource":
		id = info.ResourceDriveID
		if id == "" {
			id = info.DefaultDriveID
		}
	case "backup":
		id = info.BackupDriveID
		if id == "" {
			id = info.DefaultDriveID
		}
	default:
		id = info.DefaultDriveID
	}
	if id == "" {
		return "", fmt.Errorf("%w: aliyun drive id", ErrTargetRejected)
	}
	s.driveMu.Lock()
	s.driveID = id
	s.driveMu.Unlock()
	return id, nil
}

func (s *AliyunDriveStore) aliyunGetByPath(ctx context.Context, filePath string) (aliyunDriveItem, bool, error) {
	driveID, err := s.getDriveID(ctx)
	if err != nil {
		return aliyunDriveItem{}, false, err
	}
	payload := struct {
		DriveID  string `json:"drive_id"`
		FilePath string `json:"file_path"`
	}{DriveID: driveID, FilePath: filePath}
	status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/get_by_path", payload, false)
	if err != nil {
		return aliyunDriveItem{}, false, err
	}
	code := aliyunErrorCode(data)
	if status == http.StatusBadRequest && aliyunErrorIs(code, "NotFound.File") {
		return aliyunDriveItem{}, false, nil
	}
	if status == http.StatusNotFound {
		return aliyunDriveItem{}, false, nil
	}
	if status < 200 || status >= 300 {
		return aliyunDriveItem{}, false, aliyunStatusError(status, data)
	}
	var item aliyunDriveItem
	if err := json.Unmarshal(data, &item); err != nil {
		return aliyunDriveItem{}, false, fmt.Errorf("%w: aliyun drive item", ErrTargetRejected)
	}
	if item.FileID == "" {
		if aliyunErrorIs(code, "NotFound.File") {
			return aliyunDriveItem{}, false, nil
		}
		return aliyunDriveItem{}, false, fmt.Errorf("%w: aliyun drive item id", ErrTargetRejected)
	}
	return item, true, nil
}

func (s *AliyunDriveStore) aliyunCreateFolder(ctx context.Context, driveID, parentID, name string) (aliyunDriveItem, error) {
	payload := map[string]any{
		"drive_id":        driveID,
		"parent_file_id":  parentID,
		"name":            name,
		"type":            "folder",
		"check_name_mode": "refuse",
	}
	status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/create", payload, false)
	if err != nil {
		return aliyunDriveItem{}, err
	}
	if status < 200 || status >= 300 {
		return aliyunDriveItem{}, aliyunStatusError(status, data)
	}
	var out aliyunDriveCreateResponse
	if err := json.Unmarshal(data, &out); err != nil || out.FileID == "" {
		return aliyunDriveItem{}, fmt.Errorf("%w: aliyun drive folder", ErrTargetRejected)
	}
	return aliyunDriveItem{FileID: out.FileID, Name: name, Type: "folder"}, nil
}

func (s *AliyunDriveStore) aliyunEnsureFolder(ctx context.Context, segments []string) (string, error) {
	driveID, err := s.getDriveID(ctx)
	if err != nil {
		return "", err
	}
	parent := "root"
	for i := range segments {
		if err := validateObjectKey(segments[i]); err != nil {
			return "", ErrInvalidInput
		}
		path := aliyunPhysicalPath(segments[:i+1])
		item, found, err := s.aliyunGetByPath(ctx, path)
		if err != nil {
			return "", err
		}
		if found {
			if item.Type != "folder" {
				return "", fmt.Errorf("%w: aliyun drive path is not a folder", ErrTargetRejected)
			}
			parent = item.FileID
			continue
		}
		created, err := s.aliyunCreateFolder(ctx, driveID, parent, segments[i])
		if err != nil {
			if errors.Is(err, ErrTargetRejected) {

				if item, found, getErr := s.aliyunGetByPath(ctx, path); getErr == nil && found && item.Type == "folder" {
					parent = item.FileID
					continue
				}
			}
			return "", err
		}
		parent = created.FileID
	}
	return parent, nil
}

func aliyunUploadPartCount(size int64, chunk int64) int {
	if size <= 0 {
		return 1
	}
	if chunk <= 0 {
		chunk = driveDefaultChunkSize
	}
	return int((size + chunk - 1) / chunk)
}

func aliyunPartList(count int) []aliyunDrivePart {
	parts := make([]aliyunDrivePart, 0, count)
	for i := 1; i <= count; i++ {
		parts = append(parts, aliyunDrivePart{PartNumber: i})
	}
	return parts
}

func (s *AliyunDriveStore) aliyunUploadURLs(ctx context.Context, driveID, fileID, uploadID string, parts []aliyunDrivePart) ([]string, error) {
	payload := struct {
		DriveID      string            `json:"drive_id"`
		FileID       string            `json:"file_id"`
		UploadID     string            `json:"upload_id"`
		PartInfoList []aliyunDrivePart `json:"part_info_list"`
	}{DriveID: driveID, FileID: fileID, UploadID: uploadID, PartInfoList: parts}
	status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/getUploadUrl", payload, false)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, aliyunStatusError(status, data)
	}
	var out aliyunDriveUploadResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%w: aliyun drive upload url", ErrTargetRejected)
	}
	return s.collectAliyunUploadURLs(out.PartInfoList, parts), nil
}

func (s *AliyunDriveStore) collectAliyunUploadURLs(got []aliyunDrivePart, wanted []aliyunDrivePart) []string {
	byNum := make(map[int]string, len(got))
	for _, p := range got {
		if p.PartNumber > 0 && strings.TrimSpace(p.UploadURL) != "" {
			byNum[p.PartNumber] = strings.TrimSpace(p.UploadURL)
		}
	}
	out := make([]string, len(wanted))
	for i, want := range wanted {
		out[i] = byNum[want.PartNumber]
	}
	return out
}

func (s *AliyunDriveStore) aliyunPutRaw(ctx context.Context, rawURL string, data []byte) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: aliyun drive upload url", ErrTargetRejected)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), bytes.NewReader(data))
	if err != nil {
		return ErrTargetRejected
	}
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return newTargetTransportError(ctx.Err())
		}
		return newTargetTransportError(err)
	}
	defer drainAndClose(resp.Body, 1<<20)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return aliyunStatusError(resp.StatusCode, nil)
}

func (s *AliyunDriveStore) Put(ctx context.Context, key string, data []byte) error {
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
		return fmt.Errorf("%w: aliyun drive object too large", ErrTargetCapacity)
	}
	driveID, err := s.getDriveID(ctx)
	if err != nil {
		return err
	}
	parts := strings.Split(key, "/")
	parentID, err := s.aliyunEnsureFolder(ctx, s.baseSegments(parts[:len(parts)-1]))
	if err != nil {
		return err
	}
	name := parts[len(parts)-1]
	path := aliyunPhysicalPath(s.baseSegments(parts))
	if item, found, err := s.aliyunGetByPath(ctx, path); err != nil {
		return err
	} else if found {
		if item.Type != "file" {
			return fmt.Errorf("%w: aliyun drive target is not a file", ErrTargetRejected)
		}
		if item.FileID == "" {
			return fmt.Errorf("%w: aliyun drive file id", ErrTargetRejected)
		}
		if err := s.aliyunDeleteFile(ctx, driveID, item.FileID); err != nil {
			return err
		}
	}
	partCount := 1
	useParts := int64(len(data)) > s.uploadThreshold
	if useParts {
		partCount = aliyunUploadPartCount(int64(len(data)), s.chunkSize)
		if partCount > 10000 {
			return fmt.Errorf("%w: aliyun drive too many parts", ErrTargetCapacity)
		}
	}
	createPayload := map[string]any{
		"drive_id":        driveID,
		"parent_file_id":  parentID,
		"name":            name,
		"type":            "file",
		"size":            len(data),
		"check_name_mode": "refuse",
	}
	var wantedParts []aliyunDrivePart
	if useParts {
		wantedParts = aliyunPartList(partCount)
		createPayload["part_info_list"] = wantedParts
	}
	status, respData, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/create", createPayload, false)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return aliyunStatusError(status, respData)
	}
	var created aliyunDriveCreateResponse
	if err := json.Unmarshal(respData, &created); err != nil || created.FileID == "" || created.UploadID == "" {
		return fmt.Errorf("%w: aliyun drive create response", ErrTargetRejected)
	}
	if !useParts {
		wantedParts = aliyunPartList(1)
	}
	urls := s.collectAliyunUploadURLs(created.PartInfoList, wantedParts)
	missing := false
	for _, u := range urls {
		if u == "" {
			missing = true
			break
		}
	}
	if missing {
		urls, err = s.aliyunUploadURLs(ctx, driveID, created.FileID, created.UploadID, wantedParts)
		if err != nil {
			return err
		}
		for _, u := range urls {
			if u == "" {
				return fmt.Errorf("%w: aliyun drive upload url missing", ErrTargetRejected)
			}
		}
	}
	if len(urls) != len(wantedParts) {
		return fmt.Errorf("%w: aliyun drive upload url count", ErrTargetRejected)
	}
	chunk := int(s.chunkSize)
	if chunk <= 0 {
		chunk = int(driveDefaultChunkSize)
	}
	for i := range wantedParts {
		start := 0
		end := len(data)
		if useParts {
			start = i * chunk
			end = start + chunk
			if end > len(data) {
				end = len(data)
			}
		}
		if err := s.aliyunPutRaw(ctx, urls[i], data[start:end]); err != nil {
			return err
		}
	}
	completePayload := struct {
		DriveID  string `json:"drive_id"`
		FileID   string `json:"file_id"`
		UploadID string `json:"upload_id"`
	}{DriveID: driveID, FileID: created.FileID, UploadID: created.UploadID}
	status, completeData, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/complete", completePayload, false)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return aliyunStatusError(status, completeData)
	}
	return nil
}

func (s *AliyunDriveStore) aliyunDeleteFile(ctx context.Context, driveID, fileID string) error {
	payload := struct {
		DriveID string `json:"drive_id"`
		FileID  string `json:"file_id"`
	}{DriveID: driveID, FileID: fileID}
	status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/delete", payload, false)
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 {
		return nil
	}
	if status == http.StatusNotFound || aliyunErrorIs(aliyunErrorCode(data), "NotFound.File") {
		return nil
	}
	return aliyunStatusError(status, data)
}

func (s *AliyunDriveStore) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	driveID, err := s.getDriveID(ctx)
	if err != nil {
		return err
	}
	parts := strings.Split(key, "/")
	path := aliyunPhysicalPath(s.baseSegments(parts))
	item, found, err := s.aliyunGetByPath(ctx, path)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if item.Type != "file" {
		return fmt.Errorf("%w: aliyun drive delete non-file", ErrTargetRejected)
	}
	return s.aliyunDeleteFile(ctx, driveID, item.FileID)
}

func (s *AliyunDriveStore) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	driveID, err := s.getDriveID(ctx)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(key, "/")
	path := aliyunPhysicalPath(s.baseSegments(parts))
	item, found, err := s.aliyunGetByPath(ctx, path)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrObjectNotFound
	}
	if item.Type != "file" {
		return nil, fmt.Errorf("%w: aliyun drive target is not a file", ErrTargetRejected)
	}
	if item.Size > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: aliyun drive object too large", ErrTargetRejected)
	}
	payload := struct {
		DriveID string `json:"drive_id"`
		FileID  string `json:"file_id"`
	}{DriveID: driveID, FileID: item.FileID}
	status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/getDownloadUrl", payload, false)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, aliyunStatusError(status, data)
	}
	var dl struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &dl); err != nil || strings.TrimSpace(dl.URL) == "" {
		return nil, fmt.Errorf("%w: aliyun drive download url", ErrTargetRejected)
	}
	u, err := url.Parse(strings.TrimSpace(dl.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: aliyun drive download url", ErrTargetRejected)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrTargetRejected
	}

	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, newTargetTransportError(ctx.Err())
		}
		return nil, newTargetTransportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrObjectNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, aliyunStatusError(resp.StatusCode, nil)
	}
	if resp.ContentLength > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: aliyun drive object too large", ErrTargetRejected)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, storeMaxObjectBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, newTargetTransportError(ctx.Err())
		}
		return nil, newTargetTransportError(err)
	}
	if int64(len(out)) > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: aliyun drive object too large", ErrTargetRejected)
	}
	return out, nil
}

func (s *AliyunDriveStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	driveID, err := s.getDriveID(ctx)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSuffix(prefix, "/")
	dirParts := []string{}
	if trimmed != "" {
		dirParts = strings.Split(trimmed, "/")
	}
	dirPath := aliyunPhysicalPath(s.baseSegments(dirParts))
	dir, found, err := s.aliyunGetByPath(ctx, dirPath)
	if err != nil {
		return nil, err
	}
	if !found {
		return []ObjectInfo{}, nil
	}
	if dir.Type != "folder" {
		return []ObjectInfo{}, nil
	}
	objects := make([]ObjectInfo, 0, 16)
	seen := make(map[string]struct{})
	marker := ""
	seenMarkers := make(map[string]struct{})
	for pages := 0; pages < 10000; pages++ {
		payload := struct {
			DriveID      string `json:"drive_id"`
			ParentFileID string `json:"parent_file_id"`
			Limit        int    `json:"limit"`
			Marker       string `json:"marker,omitempty"`
		}{DriveID: driveID, ParentFileID: dir.FileID, Limit: 100, Marker: marker}
		status, data, err := s.callAliyun(ctx, http.MethodPost, "/adrive/v1.0/openFile/list", payload, false)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, aliyunStatusError(status, data)
		}
		var page struct {
			Items      []aliyunDriveItem `json:"items"`
			NextMarker string            `json:"next_marker"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("%w: aliyun drive list", ErrTargetRejected)
		}
		for _, it := range page.Items {
			if it.Type != "file" || it.Name == "" || it.FileID == "" {
				continue
			}
			key := prefix + it.Name
			if err := validateObjectKey(key); err != nil {
				continue
			}
			if _, dup := seen[key]; dup {
				return nil, fmt.Errorf("%w: aliyun drive duplicate entries", ErrTargetRejected)
			}
			seen[key] = struct{}{}
			modTime := time.Time{}
			for _, raw := range []string{it.ModifiedAt, it.UpdatedAt, it.CreatedAt} {
				if raw == "" {
					continue
				}
				if t, parseErr := time.Parse(time.RFC3339, raw); parseErr == nil {
					modTime = t
					break
				}
			}
			objects = append(objects, ObjectInfo{Key: key, Size: it.Size, ModTime: modTime})
		}
		if page.NextMarker == "" {
			sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
			return objects, nil
		}
		if page.NextMarker == marker {
			return nil, fmt.Errorf("%w: aliyun drive marker loop", ErrTargetRejected)
		}
		if _, dup := seenMarkers[page.NextMarker]; dup {
			return nil, fmt.Errorf("%w: aliyun drive marker loop", ErrTargetRejected)
		}
		seenMarkers[page.NextMarker] = struct{}{}
		marker = page.NextMarker
	}
	return nil, fmt.Errorf("%w: aliyun drive too many pages", ErrTargetRejected)
}

func (s *AliyunDriveStore) Test(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.aliyunEnsureFolder(ctx, s.rootSegments); err != nil {
		return err
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("generate aliyun drive probe key: %w", err)
	}
	probeKey := "qterm-probe-" + hex.EncodeToString(raw)
	content := []byte("qterm aliyun drive probe v1")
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
		return fmt.Errorf("%w: aliyun drive probe mismatch", ErrTargetRejected)
	}
	_ = s.Delete(ctx, probeKey)
	return nil
}

var _ Store = (*AliyunDriveStore)(nil)
