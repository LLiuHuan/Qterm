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
	"sort"
	"strings"
	"time"
)

const (
	dropboxDefaultAPIBase     = "https://api.dropboxapi.com/2"
	dropboxDefaultContentBase = "https://content.dropboxapi.com/2"
	dropboxDefaultTokenURL    = "https://api.dropboxapi.com/oauth2/token"
	dropboxHTTPTimeout        = 2 * time.Minute
	dropboxSimpleUploadLimit  = 150 << 20
	dropboxSessionChunkUnit   = 4 << 20
	dropboxProbeBody          = "qterm-backup-probe"
	dropboxResponseLimit      = 32 << 20
	dropboxErrorBodyLimit     = 64 << 10
	dropboxListLimit          = 1000
	dropboxListMaxPages       = 10000
)

var errDropboxPathConflict = errors.New("dropbox path conflict")

type DropboxStoreOptions struct {
	APIBaseURL      string
	ContentBaseURL  string
	Root            string
	AccessToken     func(ctx context.Context, force bool) (string, error)
	Client          *http.Client
	UploadThreshold int64
	ChunkSize       int64
}

type DropboxStore struct {
	apiBaseURL      string
	contentBaseURL  string
	rootSegments    []string
	accessToken     func(ctx context.Context, force bool) (string, error)
	client          *http.Client
	uploadThreshold int64
	chunkSize       int64
}

func NewDropboxStore(opts DropboxStoreOptions) (*DropboxStore, error) {
	if opts.AccessToken == nil {
		return nil, ErrInvalidInput
	}
	apiBase := strings.TrimRight(strings.TrimSpace(opts.APIBaseURL), "/")
	if apiBase == "" {
		apiBase = dropboxDefaultAPIBase
	}
	contentBase := strings.TrimRight(strings.TrimSpace(opts.ContentBaseURL), "/")
	if contentBase == "" {
		contentBase = dropboxDefaultContentBase
	}
	if !isHTTPURL(apiBase) || !isHTTPURL(contentBase) {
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
	if chunk <= 0 || chunk < dropboxSessionChunkUnit || chunk%dropboxSessionChunkUnit != 0 {
		chunk = driveDefaultChunkSize
	}
	client := opts.Client
	if client == nil {
		client = defaultCloudStoreClient()
	}
	return &DropboxStore{
		apiBaseURL:      apiBase,
		contentBaseURL:  contentBase,
		rootSegments:    segments,
		accessToken:     opts.AccessToken,
		client:          client,
		uploadThreshold: threshold,
		chunkSize:       chunk,
	}, nil
}

func (s *DropboxStore) rootPath() string {
	return "/" + strings.Join(s.rootSegments, "/")
}

func (s *DropboxStore) objectPath(key string) string {
	return s.rootPath() + "/" + key
}

func (s *DropboxStore) folderPath(prefix string) string {
	trimmed := strings.TrimSuffix(prefix, "/")
	if trimmed == "" {
		return s.rootPath()
	}
	return s.rootPath() + "/" + trimmed
}

func (s *DropboxStore) doRequest(ctx context.Context, method, rawURL string, body []byte, headers map[string]string, force bool) (*http.Response, error) {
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
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.ContentLength = int64(len(body))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, newTargetTransportError(ctx.Err())
		}
		return nil, newTargetTransportError(err)
	}
	if resp.StatusCode == http.StatusUnauthorized && !force {
		drainAndClose(resp.Body, dropboxErrorBodyLimit)
		return s.doRequest(ctx, method, rawURL, body, headers, true)
	}
	return resp, nil
}

func (s *DropboxStore) rpc(ctx context.Context, endpoint string, arg any, out any) error {
	payload, err := json.Marshal(arg)
	if err != nil {
		return ErrTargetRejected
	}
	resp, err := s.doRequest(ctx, http.MethodPost, s.apiBaseURL+endpoint, payload,
		map[string]string{"Content-Type": "application/json"}, false)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return dropboxResponseError(resp)
	}
	defer drainAndClose(resp.Body, dropboxErrorBodyLimit)
	data, err := io.ReadAll(io.LimitReader(resp.Body, dropboxResponseLimit+1))
	if err != nil {
		if ctx.Err() != nil {
			return newTargetTransportError(ctx.Err())
		}
		return newTargetTransportError(err)
	}
	if len(data) > dropboxResponseLimit {
		return fmt.Errorf("%w: dropbox response too large", ErrTargetRejected)
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: dropbox response", ErrTargetRejected)
	}
	return nil
}

func dropboxResponseError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, dropboxErrorBodyLimit))
	drainAndClose(resp.Body, dropboxErrorBodyLimit)
	return classifyDropboxError(resp.StatusCode, body)
}

type dropboxErrorEnvelope struct {
	ErrorSummary string `json:"error_summary"`
	Error        struct {
		Tag  string `json:".tag"`
		Path struct {
			Tag string `json:".tag"`
		} `json:"path"`
	} `json:"error"`
}

func dropboxErrorTag(body []byte) string {
	var env dropboxErrorEnvelope
	if json.Unmarshal(body, &env) != nil {
		return ""
	}
	tag := strings.TrimSpace(env.Error.Tag)
	if tag == "" {
		summary := strings.TrimSpace(env.ErrorSummary)
		if i := strings.IndexByte(summary, '/'); i > 0 {
			tag = summary[:i]
		}
	}
	if tag == "path" {
		if pathTag := strings.TrimSpace(env.Error.Path.Tag); pathTag != "" {
			tag += "/" + pathTag
		}
	}
	if tag == "" || len(tag) > 64 {
		return ""
	}
	for i := 0; i < len(tag); i++ {
		c := tag[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '/') {
			return ""
		}
	}
	return tag
}

func dropboxSafeDetail(status int, tag string) string {
	detail := targetHTTPStatusDetail(http.MethodPost, status)
	if tag != "" {
		detail += " (" + tag + ")"
	}
	return detail
}

func classifyDropboxError(status int, body []byte) error {
	tag := dropboxErrorTag(body)
	detail := dropboxSafeDetail(status, tag)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return withTargetDetail(ErrTargetAuth, detail)
	case status == http.StatusRequestEntityTooLarge || status == 507:
		return withTargetDetail(ErrTargetCapacity, detail)
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
		return withTargetDetail(ErrTargetTransport, detail)
	case status == http.StatusConflict:
		switch tag {
		case "path/not_found", "not_found":
			return ErrObjectNotFound
		case "path/insufficient_space", "insufficient_space":
			return withTargetDetail(ErrTargetCapacity, detail)
		case "too_many_write_operations", "too_many_requests":
			return withTargetDetail(ErrTargetTransport, detail)
		case "path/conflict":
			return withTargetDetail(errors.Join(ErrTargetRejected, errDropboxPathConflict), detail)
		default:

			if tag == "path/not_folder" {
				return ErrObjectNotFound
			}
			return withTargetDetail(ErrTargetRejected, detail)
		}
	default:
		return withTargetDetail(ErrTargetRejected, detail)
	}
}

func (s *DropboxStore) contentHeaderArg(arg any) (string, error) {
	raw, err := json.Marshal(arg)
	if err != nil {
		return "", ErrTargetRejected
	}
	return string(raw), nil
}

func (s *DropboxStore) ensureFolders(ctx context.Context, segments []string) error {
	path := ""
	for _, seg := range segments {
		if err := validateObjectKey(seg); err != nil {
			return err
		}
		path += "/" + seg
		arg := struct {
			Path       string `json:"path"`
			Autorename bool   `json:"autorename"`
			ForceAsync bool   `json:"force_async,omitempty"`
		}{Path: path, Autorename: false}
		err := s.rpc(ctx, "/files/create_folder_v2", arg, nil)
		if err != nil {
			if errors.Is(err, errDropboxPathConflict) {
				continue
			}
			return err
		}
	}
	return nil
}

func (s *DropboxStore) ensureParent(ctx context.Context, key string) error {
	parts := strings.Split(key, "/")
	segments := make([]string, 0, len(s.rootSegments)+len(parts))
	segments = append(segments, s.rootSegments...)
	segments = append(segments, parts[:len(parts)-1]...)
	return s.ensureFolders(ctx, segments)
}

func (s *DropboxStore) Test(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("%w: dropbox probe", ErrTargetRejected)
	}
	probe := "qterm-probe-" + hex.EncodeToString(raw)
	if err := s.Put(ctx, probe, []byte(dropboxProbeBody)); err != nil {
		return err
	}
	defer func() { _ = s.Delete(context.WithoutCancel(ctx), probe) }()
	got, err := s.Get(ctx, probe)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, []byte(dropboxProbeBody)) {
		return fmt.Errorf("%w: dropbox probe mismatch", ErrTargetRejected)
	}
	return nil
}

func (s *DropboxStore) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	arg, err := s.contentHeaderArg(struct {
		Path string `json:"path"`
	}{Path: s.objectPath(key)})
	if err != nil {
		return nil, err
	}
	resp, err := s.doRequest(ctx, http.MethodPost, s.contentBaseURL+"/files/download", []byte{},
		map[string]string{"Dropbox-API-Arg": arg, "Content-Type": "application/octet-stream"}, false)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, dropboxResponseError(resp)
	}
	defer resp.Body.Close()
	if resp.ContentLength > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: dropbox object too large", ErrTargetRejected)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, storeMaxObjectBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, newTargetTransportError(ctx.Err())
		}
		return nil, newTargetTransportError(err)
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: dropbox object too large", ErrTargetRejected)
	}
	return data, nil
}

func (s *DropboxStore) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	err := s.rpc(ctx, "/files/delete_v2", struct {
		Path string `json:"path"`
	}{Path: s.objectPath(key)}, nil)
	if err == nil || errors.Is(err, ErrObjectNotFound) {
		return nil
	}
	return err
}

func (s *DropboxStore) Put(ctx context.Context, key string, data []byte) error {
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
		return fmt.Errorf("%w: dropbox object too large", ErrTargetCapacity)
	}
	if err := s.ensureParent(ctx, key); err != nil {
		return err
	}
	size := int64(len(data))

	if (size <= s.uploadThreshold || size <= s.chunkSize) && size <= dropboxSimpleUploadLimit {
		return s.uploadSimple(ctx, key, data)
	}
	return s.uploadSession(ctx, key, data)
}

func (s *DropboxStore) uploadSimple(ctx context.Context, key string, data []byte) error {
	arg, err := s.contentHeaderArg(struct {
		Path           string `json:"path"`
		Mode           string `json:"mode"`
		Autorename     bool   `json:"autorename"`
		Mute           bool   `json:"mute"`
		StrictConflict bool   `json:"strict_conflict"`
	}{Path: s.objectPath(key), Mode: "overwrite", Autorename: false, Mute: true, StrictConflict: true})
	if err != nil {
		return err
	}
	resp, err := s.doRequest(ctx, http.MethodPost, s.contentBaseURL+"/files/upload", data,
		map[string]string{"Dropbox-API-Arg": arg, "Content-Type": "application/octet-stream"}, false)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return dropboxResponseError(resp)
	}
	drainAndClose(resp.Body, dropboxErrorBodyLimit)
	return nil
}

func (s *DropboxStore) uploadSession(ctx context.Context, key string, data []byte) error {
	chunk := int(s.chunkSize)
	if chunk <= 0 || len(data) <= chunk {
		return s.uploadSimple(ctx, key, data)
	}
	startArg, err := s.contentHeaderArg(struct {
		Close bool `json:"close"`
	}{Close: false})
	if err != nil {
		return err
	}
	startBody := data[:chunk]
	resp, err := s.doRequest(ctx, http.MethodPost, s.contentBaseURL+"/files/upload_session/start", startBody,
		map[string]string{"Dropbox-API-Arg": startArg, "Content-Type": "application/octet-stream"}, false)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return dropboxResponseError(resp)
	}
	var started struct {
		SessionID string `json:"session_id"`
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, dropboxResponseLimit))
	_ = resp.Body.Close()
	if readErr != nil {
		return newTargetTransportError(readErr)
	}
	if err := json.Unmarshal(body, &started); err != nil || started.SessionID == "" {
		return fmt.Errorf("%w: dropbox upload session", ErrTargetRejected)
	}
	offset := chunk
	for len(data)-offset > chunk {
		appendArg, err := s.contentHeaderArg(struct {
			Cursor struct {
				SessionID string `json:"session_id"`
				Offset    int    `json:"offset"`
			} `json:"cursor"`
			Close bool `json:"close"`
		}{
			Cursor: struct {
				SessionID string `json:"session_id"`
				Offset    int    `json:"offset"`
			}{SessionID: started.SessionID, Offset: offset},
			Close: false,
		})
		if err != nil {
			return err
		}
		resp, err := s.doRequest(ctx, http.MethodPost, s.contentBaseURL+"/files/upload_session/append_v2", data[offset:offset+chunk],
			map[string]string{"Dropbox-API-Arg": appendArg, "Content-Type": "application/octet-stream"}, false)
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return dropboxResponseError(resp)
		}
		drainAndClose(resp.Body, dropboxErrorBodyLimit)
		offset += chunk
	}
	finishArg, err := s.contentHeaderArg(struct {
		Cursor struct {
			SessionID string `json:"session_id"`
			Offset    int    `json:"offset"`
		} `json:"cursor"`
		Commit struct {
			Path           string `json:"path"`
			Mode           string `json:"mode"`
			Autorename     bool   `json:"autorename"`
			Mute           bool   `json:"mute"`
			StrictConflict bool   `json:"strict_conflict"`
		} `json:"commit"`
	}{
		Cursor: struct {
			SessionID string `json:"session_id"`
			Offset    int    `json:"offset"`
		}{SessionID: started.SessionID, Offset: offset},
		Commit: struct {
			Path           string `json:"path"`
			Mode           string `json:"mode"`
			Autorename     bool   `json:"autorename"`
			Mute           bool   `json:"mute"`
			StrictConflict bool   `json:"strict_conflict"`
		}{Path: s.objectPath(key), Mode: "overwrite", Autorename: false, Mute: true, StrictConflict: true},
	})
	if err != nil {
		return err
	}
	resp, err = s.doRequest(ctx, http.MethodPost, s.contentBaseURL+"/files/upload_session/finish", data[offset:],
		map[string]string{"Dropbox-API-Arg": finishArg, "Content-Type": "application/octet-stream"}, false)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return dropboxResponseError(resp)
	}
	drainAndClose(resp.Body, dropboxErrorBodyLimit)
	return nil
}

type dropboxListEntry struct {
	Tag            string `json:".tag"`
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	ServerModified string `json:"server_modified"`
	ClientModified string `json:"client_modified"`
}

type dropboxListPage struct {
	Entries []dropboxListEntry `json:"entries"`
	Cursor  string             `json:"cursor"`
	HasMore bool               `json:"has_more"`
}

func (s *DropboxStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	root := s.rootPath()
	if folder := strings.TrimSuffix(prefix, "/"); folder != "" {
		root += "/" + folder
	}
	page, err := s.rpcList(ctx, root)
	if err != nil {
		if errors.Is(err, ErrObjectNotFound) {
			return []ObjectInfo{}, nil
		}
		return nil, err
	}
	objects := make([]ObjectInfo, 0, len(page.Entries))
	seen := make(map[string]struct{}, len(page.Entries))
	seenCursors := make(map[string]struct{})
	add := func(entries []dropboxListEntry) error {
		for _, entry := range entries {
			if entry.Tag != "file" || entry.Name == "" {
				continue
			}
			key := prefix + entry.Name
			if err := validateObjectKey(key); err != nil {
				continue
			}
			if _, dup := seen[key]; dup {
				return fmt.Errorf("%w: dropbox duplicate entries", ErrTargetRejected)
			}
			seen[key] = struct{}{}
			objects = append(objects, ObjectInfo{Key: key, Size: entry.Size, ModTime: parseDropboxTime(entry.ServerModified, entry.ClientModified)})
		}
		return nil
	}
	if err := add(page.Entries); err != nil {
		return nil, err
	}
	cursor := page.Cursor
	pages := 1
	for page.HasMore {
		if pages >= dropboxListMaxPages {
			return nil, fmt.Errorf("%w: dropbox listing too large", ErrTargetRejected)
		}
		if cursor == "" {
			return nil, fmt.Errorf("%w: dropbox missing cursor", ErrTargetRejected)
		}
		if _, loop := seenCursors[cursor]; loop {
			return nil, fmt.Errorf("%w: dropbox cursor loop", ErrTargetRejected)
		}
		seenCursors[cursor] = struct{}{}
		next, err := s.rpcListContinue(ctx, cursor)
		if err != nil {
			return nil, err
		}
		if err := add(next.Entries); err != nil {
			return nil, err
		}
		if next.HasMore && next.Cursor == cursor {
			return nil, fmt.Errorf("%w: dropbox cursor loop", ErrTargetRejected)
		}
		cursor = next.Cursor
		page = next
		pages++
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	return objects, nil
}

func (s *DropboxStore) rpcList(ctx context.Context, folder string) (dropboxListPage, error) {
	var page dropboxListPage
	err := s.rpc(ctx, "/files/list_folder", struct {
		Path                        string `json:"path"`
		Recursive                   bool   `json:"recursive"`
		IncludeDeleted              bool   `json:"include_deleted"`
		IncludeNonDownloadableFiles bool   `json:"include_non_downloadable_files"`
		Limit                       int    `json:"limit"`
	}{Path: folder, Recursive: false, IncludeDeleted: false, IncludeNonDownloadableFiles: false, Limit: dropboxListLimit}, &page)
	return page, err
}

func (s *DropboxStore) rpcListContinue(ctx context.Context, cursor string) (dropboxListPage, error) {
	var page dropboxListPage
	err := s.rpc(ctx, "/files/list_folder/continue", struct {
		Cursor string `json:"cursor"`
	}{Cursor: cursor}, &page)
	return page, err
}

func parseDropboxTime(values ...string) time.Time {
	for _, value := range values {
		if value == "" {
			continue
		}
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			return parsed
		}
		if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

var _ Store = (*DropboxStore)(nil)
