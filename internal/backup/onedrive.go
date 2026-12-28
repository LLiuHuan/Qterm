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
	"sync"
	"time"
)

const (
	oneDriveDefaultGraphBase       = "https://graph.microsoft.com/v1.0"
	oneDriveDefaultUploadThreshold = 4 << 20
	oneDriveDefaultChunkSize       = 10 << 20
	oneDriveHTTPTimeout            = 2 * time.Minute
	oneDriveMetadataLimit          = 16 << 20
	oneDriveProbeContent           = "qterm-backup-probe"
	oneDriveMaxListPages           = 1000
)

var (
	errOneDriveFolderStale = errors.New("onedrive folder cache stale")

	errOneDriveItemParentMissing = errors.New("onedrive parent folder missing")
)

type OneDriveStoreOptions struct {
	BaseURL         string
	Namespace       string
	AccessToken     func(ctx context.Context, force bool) (string, error)
	Client          *http.Client
	UploadThreshold int64
	ChunkSize       int64
}

type OneDriveStore struct {
	base      *url.URL
	namespace string
	rootPath  string
	access    func(ctx context.Context, force bool) (string, error)
	client    *http.Client
	threshold int64
	chunk     int64

	folderMu sync.Mutex
	folders  map[string]string
}

var _ Store = (*OneDriveStore)(nil)

func NewOneDriveStore(opts OneDriveStoreOptions) (*OneDriveStore, error) {
	base, err := parseOneDriveBaseURL(opts.BaseURL)
	if err != nil {
		return nil, ErrInvalidInput
	}
	namespace := normalizeOneDriveNamespace(opts.Namespace)
	if !validOneDriveNamespace(namespace) {
		return nil, ErrInvalidInput
	}
	if opts.AccessToken == nil {
		return nil, ErrInvalidInput
	}
	threshold := opts.UploadThreshold
	if threshold <= 0 {
		threshold = oneDriveDefaultUploadThreshold
	}
	chunk := opts.ChunkSize
	if chunk <= 0 {
		chunk = oneDriveDefaultChunkSize
	}
	client := opts.Client
	if client == nil {
		client = newOneDriveHTTPClient()
	}
	return &OneDriveStore{
		base:      base,
		namespace: namespace,
		rootPath:  namespace + "/qterm-backup/v1",
		access:    opts.AccessToken,
		client:    client,
		threshold: threshold,
		chunk:     chunk,
		folders:   make(map[string]string),
	}, nil
}

func parseOneDriveBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = oneDriveDefaultGraphBase
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, ErrInvalidInput
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return nil, ErrInvalidInput
	}
	copyURL := *u
	copyURL.Path = strings.TrimRight(copyURL.Path, "/")
	copyURL.RawPath = ""
	return &copyURL, nil
}

func newOneDriveHTTPClient() *http.Client {
	return &http.Client{
		Timeout: oneDriveHTTPTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return errors.New("too many redirects")
			}

			if req.Method != http.MethodGet && req.Method != http.MethodHead {
				return http.ErrUseLastResponse
			}
			if len(via) > 0 && !strings.EqualFold(via[len(via)-1].URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

func (s *OneDriveStore) pathURL(rel, tail string) *url.URL {
	u := *s.base
	u.Path = strings.TrimRight(s.base.Path, "/") + "/me/drive/special/approot:/" + rel + tail
	u.RawPath = ""
	u.RawQuery = ""
	return &u
}

func (s *OneDriveStore) itemURL(id, tail string) *url.URL {
	u := *s.base
	u.Path = strings.TrimRight(s.base.Path, "/") + "/me/drive/items/" + url.PathEscape(id) + tail
	u.RawPath = ""
	u.RawQuery = ""
	return &u
}

func (s *OneDriveStore) appRootChildrenURL() *url.URL {
	u := *s.base
	u.Path = strings.TrimRight(s.base.Path, "/") + "/me/drive/special/approot/children"
	u.RawPath = ""
	u.RawQuery = ""
	return &u
}

func (s *OneDriveStore) folderPath(relDir string) string {
	if relDir == "" {
		return s.rootPath
	}
	return s.rootPath + "/" + relDir
}

func (s *OneDriveStore) oneDriveTransportError(ctx context.Context, err error) error {
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(ctxErr, context.Canceled) {
				return ctxErr
			}
			return newTargetTransportError(ctxErr)
		}
	}
	return newTargetTransportError(err)
}

func oneDriveStatusError(status int) error {
	detail := targetHTTPStatusDetail("", status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return withTargetDetail(fmt.Errorf("%w: oneDrive status %d", ErrTargetAuth, status), detail)
	case status == http.StatusNotFound:
		return ErrObjectNotFound
	case status == http.StatusConflict || status == http.StatusPreconditionFailed:
		return withTargetDetail(fmt.Errorf("%w: oneDrive status %d", ErrTargetRejected, status), detail)
	case status == http.StatusRequestEntityTooLarge || status == http.StatusInsufficientStorage:
		return withTargetDetail(fmt.Errorf("%w: oneDrive status %d", ErrTargetCapacity, status), detail)
	case status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		return withTargetDetail(fmt.Errorf("%w: oneDrive status %d", ErrTargetTransport, status), detail)
	default:
		return withTargetDetail(fmt.Errorf("%w: oneDrive status %d", ErrTargetRejected, status), detail)
	}
}

func (s *OneDriveStore) doAPI(ctx context.Context, method string, u *url.URL, body []byte, contentType string, limit int64) (int, http.Header, []byte, error) {
	if limit <= 0 {
		limit = oneDriveMetadataLimit
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := s.access(ctx, attempt > 0)
		if err != nil {
			return 0, nil, nil, err
		}
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
		if err != nil {
			return 0, nil, nil, ErrInvalidInput
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return 0, nil, nil, s.oneDriveTransportError(ctx, err)
		}
		data, readErr := readOneDriveLimited(resp.Body, limit)
		_ = resp.Body.Close()
		if readErr != nil {
			if ctx != nil && ctx.Err() != nil {
				return 0, nil, nil, s.oneDriveTransportError(ctx, readErr)
			}
			if errors.Is(readErr, ErrTargetRejected) || errors.Is(readErr, ErrTargetCapacity) {
				return 0, nil, nil, readErr
			}
			return 0, nil, nil, newTargetTransportError(readErr)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		return resp.StatusCode, resp.Header, data, nil
	}
	return 0, nil, nil, ErrTargetAuth
}

func readOneDriveLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: oneDrive response too large", ErrTargetRejected)
	}
	return data, nil
}

func (s *OneDriveStore) cachedFolder(path string) (string, bool) {
	s.folderMu.Lock()
	defer s.folderMu.Unlock()
	id, ok := s.folders[path]
	return id, ok && id != ""
}

func (s *OneDriveStore) cacheFolder(path, id string) {
	if id == "" {
		return
	}
	s.folderMu.Lock()
	if s.folders == nil {
		s.folders = make(map[string]string)
	}
	s.folders[path] = id
	s.folderMu.Unlock()
}

func (s *OneDriveStore) invalidateFolder(path string) {
	s.folderMu.Lock()
	delete(s.folders, path)
	s.folderMu.Unlock()
}

func (s *OneDriveStore) clearFolderCache() {
	s.folderMu.Lock()
	s.folders = make(map[string]string)
	s.folderMu.Unlock()
}

func (s *OneDriveStore) fetchFolder(ctx context.Context, path string) (id string, found bool, err error) {
	u := s.pathURL(path, "")
	status, _, data, err := s.doAPI(ctx, http.MethodGet, u, nil, "", oneDriveMetadataLimit)
	if err != nil {
		return "", false, err
	}
	if status == http.StatusNotFound {
		s.invalidateFolder(path)
		return "", false, nil
	}
	if status < 200 || status >= 300 {
		return "", false, oneDriveStatusError(status)
	}
	var item oneDriveItem
	if err := json.Unmarshal(data, &item); err != nil || item.ID == "" {
		return "", false, fmt.Errorf("%w: oneDrive folder metadata", ErrTargetRejected)
	}
	s.cacheFolder(path, item.ID)
	return item.ID, true, nil
}

func (s *OneDriveStore) resolveFolder(ctx context.Context, path string) (string, bool, error) {
	if id, ok := s.cachedFolder(path); ok {
		return id, true, nil
	}
	return s.fetchFolder(ctx, path)
}

func (s *OneDriveStore) ensureFolder(ctx context.Context, relDir string) (string, error) {
	full := s.folderPath(relDir)
	for attempt := 0; attempt < 3; attempt++ {
		id, err := s.ensureFolderPath(ctx, full)
		if err == nil {
			return id, nil
		}
		if errors.Is(err, errOneDriveFolderStale) {
			s.clearFolderCache()
			continue
		}
		return "", err
	}
	return "", fmt.Errorf("%w: oneDrive folder resolution", ErrTargetRejected)
}

func (s *OneDriveStore) ensureFolderPath(ctx context.Context, full string) (string, error) {
	segments := strings.Split(full, "/")
	parentID := ""
	for i, seg := range segments {
		path := strings.Join(segments[:i+1], "/")
		if id, ok := s.cachedFolder(path); ok {
			parentID = id
			continue
		}
		id, found, err := s.fetchFolder(ctx, path)
		if err != nil {
			return "", err
		}
		if found {
			parentID = id
			continue
		}
		var createURL *url.URL
		if i == 0 {
			createURL = s.appRootChildrenURL()
		} else {
			if parentID == "" {
				return "", errOneDriveFolderStale
			}
			createURL = s.itemURL(parentID, "/children")
		}
		body, _ := json.Marshal(map[string]any{
			"name":                              seg,
			"folder":                            map[string]any{},
			"@microsoft.graph.conflictBehavior": "fail",
		})
		status, _, data, err := s.doAPI(ctx, http.MethodPost, createURL, body, "application/json", oneDriveMetadataLimit)
		if err != nil {
			return "", err
		}
		switch status {
		case http.StatusOK, http.StatusCreated:
			var item oneDriveItem
			if err := json.Unmarshal(data, &item); err != nil || item.ID == "" {
				return "", fmt.Errorf("%w: oneDrive folder create", ErrTargetRejected)
			}
			s.cacheFolder(path, item.ID)
			parentID = item.ID
		case http.StatusConflict:

			id, found, err := s.fetchFolder(ctx, path)
			if err != nil {
				return "", err
			}
			if !found {
				return "", errOneDriveFolderStale
			}
			parentID = id
		case http.StatusNotFound:

			return "", errOneDriveFolderStale
		default:
			return "", oneDriveStatusError(status)
		}
	}
	if parentID == "" {
		return "", fmt.Errorf("%w: oneDrive folder resolution", ErrTargetRejected)
	}
	return parentID, nil
}

func (s *OneDriveStore) Test(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.ensureFolder(ctx, ""); err != nil {
		return err
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("generate oneDrive probe key: %w", err)
	}
	probeKey := "qterm-probe-" + hex.EncodeToString(raw)
	content := []byte(oneDriveProbeContent)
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
		return fmt.Errorf("%w: oneDrive probe mismatch", ErrTargetRejected)
	}

	_ = s.Delete(ctx, probeKey)
	return nil
}

func (s *OneDriveStore) Put(ctx context.Context, key string, data []byte) error {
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
		return fmt.Errorf("%w: oneDrive object too large", ErrTargetCapacity)
	}
	dir, name := splitOneDriveKey(key)
	for attempt := 0; attempt < 2; attempt++ {
		folderID, err := s.ensureFolder(ctx, dir)
		if err != nil {
			return err
		}
		err = s.putToFolder(ctx, folderID, name, data)
		if err == nil {
			return nil
		}
		if errors.Is(err, errOneDriveItemParentMissing) {
			s.invalidateFolder(s.folderPath(dir))
			continue
		}
		return err
	}
	return fmt.Errorf("%w: oneDrive parent folder unavailable", ErrTargetRejected)
}

func splitOneDriveKey(key string) (dir, name string) {
	if idx := strings.LastIndex(key, "/"); idx >= 0 {
		return key[:idx], key[idx+1:]
	}
	return "", key
}

func (s *OneDriveStore) putToFolder(ctx context.Context, folderID, name string, data []byte) error {
	if int64(len(data)) <= s.threshold {
		u := s.itemURL(folderID, ":/"+name+":/content")
		status, _, _, err := s.doAPI(ctx, http.MethodPut, u, data, "application/octet-stream", oneDriveMetadataLimit)
		if err != nil {
			return err
		}
		switch {
		case status == http.StatusOK || status == http.StatusCreated || status == http.StatusNoContent:
			return nil
		case status == http.StatusNotFound:
			return errOneDriveItemParentMissing
		default:
			return oneDriveStatusError(status)
		}
	}
	return s.putWithUploadSession(ctx, folderID, name, data)
}

type oneDriveUploadSession struct {
	UploadURL string `json:"uploadUrl"`
}

type oneDriveUploadStatus struct {
	NextExpectedRanges []string `json:"nextExpectedRanges"`
}

func (s *OneDriveStore) putWithUploadSession(ctx context.Context, folderID, name string, data []byte) error {
	sessionURL := s.itemURL(folderID, ":/"+name+":/createUploadSession")
	body := []byte(`{"item":{"@microsoft.graph.conflictBehavior":"replace"}}`)
	status, _, respData, err := s.doAPI(ctx, http.MethodPost, sessionURL, body, "application/json", oneDriveMetadataLimit)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return errOneDriveItemParentMissing
	}
	if status < 200 || status >= 300 {
		return oneDriveStatusError(status)
	}
	var session oneDriveUploadSession
	if err := json.Unmarshal(respData, &session); err != nil || session.UploadURL == "" {
		return fmt.Errorf("%w: oneDrive upload session", ErrTargetRejected)
	}
	uploadURL, err := url.Parse(session.UploadURL)
	if err != nil || uploadURL.Host == "" || uploadURL.User != nil || (uploadURL.Scheme != "http" && uploadURL.Scheme != "https") {
		return fmt.Errorf("%w: oneDrive upload session", ErrTargetRejected)
	}
	total := int64(len(data))
	chunkSize := s.chunk
	if chunkSize <= 0 {
		chunkSize = oneDriveDefaultChunkSize
	}
	var offset int64
	failures := 0
	for offset < total {
		end := offset + chunkSize
		if end > total {
			end = total
		}
		chunk := data[offset:end]
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL.String(), bytes.NewReader(chunk))
		if err != nil {
			s.abortOneDriveUpload(ctx, uploadURL)
			return ErrInvalidInput
		}
		req.ContentLength = int64(len(chunk))
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, total))
		req.Header.Set("Content-Type", "application/octet-stream")

		resp, err := s.client.Do(req)
		if err != nil {
			s.abortOneDriveUpload(ctx, uploadURL)
			return s.oneDriveTransportError(ctx, err)
		}
		chunkResp, readErr := readOneDriveLimited(resp.Body, oneDriveMetadataLimit)
		_ = resp.Body.Close()
		if readErr != nil {
			s.abortOneDriveUpload(ctx, uploadURL)
			if ctx != nil && ctx.Err() != nil {
				return s.oneDriveTransportError(ctx, readErr)
			}
			if errors.Is(readErr, ErrTargetRejected) || errors.Is(readErr, ErrTargetCapacity) {
				return readErr
			}
			return newTargetTransportError(readErr)
		}
		switch {
		case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated:
			return nil
		case resp.StatusCode == http.StatusAccepted:
			failures = 0
			next := end
			var st oneDriveUploadStatus
			if json.Unmarshal(chunkResp, &st) == nil {
				if parsed, ok := parseOneDriveNextOffset(st.NextExpectedRanges, offset, total); ok {
					next = parsed
				}
			}
			if next <= offset {
				next = end
			}
			if next > total {
				next = total
			}
			offset = next
		case resp.StatusCode == http.StatusRequestEntityTooLarge:
			failures++
			if failures > 3 {
				s.abortOneDriveUpload(ctx, uploadURL)
				return fmt.Errorf("%w: oneDrive upload session", ErrTargetRejected)
			}
			var st oneDriveUploadStatus
			if json.Unmarshal(chunkResp, &st) != nil {
				s.abortOneDriveUpload(ctx, uploadURL)
				return fmt.Errorf("%w: oneDrive upload session", ErrTargetRejected)
			}
			next, ok := parseOneDriveNextOffset(st.NextExpectedRanges, offset, total)
			if !ok {
				s.abortOneDriveUpload(ctx, uploadURL)
				return fmt.Errorf("%w: oneDrive upload session", ErrTargetRejected)
			}

			if next != offset {
				offset = next
			}
		default:
			s.abortOneDriveUpload(ctx, uploadURL)
			return oneDriveStatusError(resp.StatusCode)
		}
	}
	return fmt.Errorf("%w: oneDrive upload incomplete", ErrTargetRejected)
}

func parseOneDriveNextOffset(ranges []string, current, total int64) (int64, bool) {
	for _, entry := range ranges {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		startText := entry
		if dash := strings.IndexByte(entry, '-'); dash >= 0 {
			startText = entry[:dash]
		}
		start, err := strconv.ParseInt(strings.TrimSpace(startText), 10, 64)
		if err != nil || start < 0 || start > total {
			continue
		}
		if start == current {

			return start, true
		}
		return start, true
	}
	return current, false
}

func (s *OneDriveStore) abortOneDriveUpload(ctx context.Context, uploadURL *url.URL) {
	if uploadURL == nil {
		return
	}

	cancelCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cancelCtx, http.MethodDelete, uploadURL.String(), nil)
	if err != nil {
		return
	}
	resp, err := s.client.Do(req)
	if err == nil && resp != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}
}

func (s *OneDriveStore) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	u := s.pathURL(s.rootPath+"/"+key, ":/content")
	status, _, data, err := s.doAPI(ctx, http.MethodGet, u, nil, "", storeMaxObjectBytes+1)
	if err != nil {
		return nil, err
	}
	switch {
	case status == http.StatusOK:
		if int64(len(data)) > storeMaxObjectBytes {
			return nil, fmt.Errorf("%w: oneDrive object too large", ErrTargetCapacity)
		}
		return data, nil
	case status == http.StatusNotFound:
		return nil, ErrObjectNotFound
	default:
		return nil, oneDriveStatusError(status)
	}
}

func (s *OneDriveStore) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	u := s.pathURL(s.rootPath+"/"+key, "")
	status, _, _, err := s.doAPI(ctx, http.MethodDelete, u, nil, "", oneDriveMetadataLimit)
	if err != nil {
		return err
	}
	switch {
	case status == http.StatusNotFound || status == http.StatusNoContent || status == http.StatusOK:
		return nil
	default:
		return oneDriveStatusError(status)
	}
}

type oneDriveItem struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Size                 int64  `json:"size"`
	LastModifiedDateTime string `json:"lastModifiedDateTime"`
	Folder               *struct {
		ChildCount int `json:"childCount"`
	} `json:"folder"`
	File *struct {
		MimeType string `json:"mimeType"`
	} `json:"file"`
}

type oneDriveListResponse struct {
	Value    []oneDriveItem `json:"value"`
	NextLink string         `json:"@odata.nextLink"`
}

func (s *OneDriveStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	folderRel := strings.TrimSuffix(prefix, "/")
	dirPath := s.folderPath(folderRel)
	for attempt := 0; attempt < 2; attempt++ {
		folderID, found, err := s.resolveFolder(ctx, dirPath)
		if err != nil {
			return nil, err
		}
		if !found {
			return []ObjectInfo{}, nil
		}
		pages, status, err := s.listOneDriveChildren(ctx, s.itemURL(folderID, "/children"))
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			s.invalidateFolder(dirPath)
			if attempt == 0 {
				continue
			}
			return []ObjectInfo{}, nil
		}
		if status < 200 || status >= 300 {
			return nil, oneDriveStatusError(status)
		}
		return s.oneDriveObjectsFromItems(prefix, pages)
	}
	return []ObjectInfo{}, nil
}

func (s *OneDriveStore) listOneDriveChildren(ctx context.Context, first *url.URL) ([]oneDriveItem, int, error) {
	var pages []oneDriveItem
	current := first
	seen := make(map[string]struct{})
	for page := 0; page < oneDriveMaxListPages; page++ {
		if current == nil {
			return nil, http.StatusBadGateway, fmt.Errorf("%w: oneDrive next link", ErrTargetRejected)
		}
		link := current.String()
		if _, dup := seen[link]; dup {
			return nil, 0, fmt.Errorf("%w: oneDrive next link loop", ErrTargetRejected)
		}
		seen[link] = struct{}{}
		status, _, data, err := s.doAPI(ctx, http.MethodGet, current, nil, "", oneDriveMetadataLimit)
		if err != nil {
			return nil, 0, err
		}
		if status < 200 || status >= 300 {
			return nil, status, nil
		}
		var list oneDriveListResponse
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, 0, fmt.Errorf("%w: oneDrive list response", ErrTargetRejected)
		}
		pages = append(pages, list.Value...)
		if list.NextLink == "" {
			return pages, http.StatusOK, nil
		}
		next, err := resolveOneDriveNextLink(s.base, list.NextLink)
		if err != nil {
			return nil, 0, err
		}
		current = next
	}
	return nil, 0, fmt.Errorf("%w: oneDrive list pagination", ErrTargetRejected)
}

func resolveOneDriveNextLink(base *url.URL, raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("%w: oneDrive next link", ErrTargetRejected)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: oneDrive next link", ErrTargetRejected)
	}
	if !parsed.IsAbs() {
		parsed = base.ResolveReference(parsed)
	}
	if parsed.User != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, base.Host) {
		return nil, fmt.Errorf("%w: oneDrive next link host", ErrTargetRejected)
	}
	if !strings.EqualFold(parsed.Scheme, base.Scheme) {
		return nil, fmt.Errorf("%w: oneDrive next link scheme", ErrTargetRejected)
	}
	return parsed, nil
}

func (s *OneDriveStore) oneDriveObjectsFromItems(prefix string, items []oneDriveItem) ([]ObjectInfo, error) {
	out := make([]ObjectInfo, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {

		if item.Folder != nil {
			continue
		}
		name := item.Name
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
			continue
		}
		key := prefix + name
		if err := validateObjectKey(key); err != nil {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		size := item.Size
		if size < 0 {
			continue
		}
		modTime := time.Time{}
		if item.LastModifiedDateTime != "" {
			if parsed, err := time.Parse(time.RFC3339, item.LastModifiedDateTime); err == nil {
				modTime = parsed
			}
		}
		out = append(out, ObjectInfo{Key: key, Size: size, ModTime: modTime})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
