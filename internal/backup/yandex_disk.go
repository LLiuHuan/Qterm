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
	"time"
)

const (
	yandexDiskDefaultAPIBase  = "https://cloud-api.yandex.net/v1/disk"
	yandexDiskDefaultTokenURL = "https://oauth.yandex.com/token"
	yandexDiskHTTPTimeout     = 2 * time.Minute
	yandexDiskResponseLimit   = 8 << 20
	yandexDiskListPageSize    = 1000
	yandexDiskMaxListPages    = 1000
)

type YandexDiskStoreOptions struct {
	APIBaseURL string
	Root       string

	AppFolder   bool
	AccessToken func(ctx context.Context, force bool) (string, error)
	Client      *http.Client
}

type YandexDiskStore struct {
	apiBaseURL   string
	rootSegments []string
	container    string
	accessToken  func(ctx context.Context, force bool) (string, error)
	client       *http.Client
}

func NewYandexDiskStore(opts YandexDiskStoreOptions) (*YandexDiskStore, error) {
	if opts.AccessToken == nil {
		return nil, ErrInvalidInput
	}
	base := strings.TrimRight(strings.TrimSpace(opts.APIBaseURL), "/")
	if base == "" {
		base = yandexDiskDefaultAPIBase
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
	container := "disk:"
	if opts.AppFolder {
		container = "app:"
	}
	return &YandexDiskStore{apiBaseURL: base, rootSegments: segments, container: container, accessToken: opts.AccessToken, client: client}, nil
}

type yandexDiskResource struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	Embedded *struct {
		Items  []yandexDiskResource `json:"items"`
		Limit  int                  `json:"limit"`
		Offset int                  `json:"offset"`
		Total  int                  `json:"total"`
	} `json:"_embedded"`
}

type yandexDiskLink struct {
	Href      string `json:"href"`
	Method    string `json:"method"`
	Templated bool   `json:"templated"`
}

func yandexDiskErrorCode(body []byte) string {
	var env struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &env) != nil {
		return ""
	}
	code := strings.TrimSpace(env.Error)
	if code == "" || len(code) > 64 {
		return ""
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-') {
			return ""
		}
	}
	return code
}

func yandexDiskStatusError(method string, status int, body []byte) error {
	detail := targetHTTPStatusDetail(method, status)
	if code := yandexDiskErrorCode(body); code != "" {
		detail += " (" + code + ")"
	}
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

func (s *YandexDiskStore) api(ctx context.Context, method, suffix string, query url.Values, out any) error {
	target := s.apiBaseURL + suffix
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := s.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, target, nil)
		if err != nil {
			return ErrTargetRejected
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "OAuth "+token)
		resp, err := s.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return newTargetTransportError(err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, yandexDiskResponseLimit+1))
		drainAndClose(resp.Body, yandexDiskResponseLimit)
		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return newTargetTransportError(readErr)
		}
		if len(raw) > yandexDiskResponseLimit {
			return ErrTargetRejected
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return yandexDiskStatusError(method, resp.StatusCode, raw)
		}
		if out == nil || len(raw) == 0 {
			return nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("%w: yandex disk response", ErrTargetRejected)
		}
		return nil
	}
	return ErrTargetAuth
}

func (s *YandexDiskStore) objectPath(segments []string) string {
	return s.container + "/" + strings.Join(segments, "/")
}

func (s *YandexDiskStore) getResource(ctx context.Context, path string) (*yandexDiskResource, error) {
	var res yandexDiskResource
	err := s.api(ctx, http.MethodGet, "/resources", url.Values{"path": {path}}, &res)
	if errors.Is(err, ErrObjectNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *YandexDiskStore) ensureFolders(ctx context.Context, segments []string) error {
	cur := make([]string, 0, len(segments))
	for _, segment := range segments {
		cur = append(cur, segment)
		path := s.objectPath(cur)
		res, err := s.getResource(ctx, path)
		if err == nil && res != nil {
			if res.Type != "dir" {
				return fmt.Errorf("%w: yandex disk path is not a folder", ErrTargetRejected)
			}
			continue
		}
		if err != nil {
			return err
		}
		createErr := s.api(ctx, http.MethodPut, "/resources", url.Values{"path": {path}}, nil)
		if createErr == nil {
			continue
		}
		res, getErr := s.getResource(ctx, path)
		if getErr == nil && res != nil && res.Type == "dir" {
			continue
		}
		return createErr
	}
	return nil
}

func (s *YandexDiskStore) ensureParent(ctx context.Context, key string) (string, error) {
	parts := strings.Split(key, "/")
	segments := append(append([]string{}, s.rootSegments...), parts[:len(parts)-1]...)
	if err := s.ensureFolders(ctx, segments); err != nil {
		return "", err
	}
	return s.objectPath(append(segments, parts[len(parts)-1])), nil
}

func yandexDiskModTime(raw string) time.Time {
	if raw == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t
	}
	return time.Time{}
}

func (s *YandexDiskStore) fetchLink(ctx context.Context, suffix string, query url.Values) (string, error) {
	var link yandexDiskLink
	if err := s.api(ctx, http.MethodGet, suffix, query, &link); err != nil {
		return "", err
	}
	if !isHTTPURL(link.Href) {
		return "", fmt.Errorf("%w: yandex disk link", ErrTargetRejected)
	}
	return link.Href, nil
}

func (s *YandexDiskStore) Test(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return fmt.Errorf("%w: yandex disk probe", ErrTargetRejected)
	}
	key := "qterm-probe-" + hex.EncodeToString(random)
	probe := []byte("qterm-yandex-disk-probe")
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
		return fmt.Errorf("%w: yandex disk probe mismatch", ErrTargetRejected)
	}
	return nil
}

func (s *YandexDiskStore) Get(ctx context.Context, key string) ([]byte, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	path := s.objectPath(append(append([]string{}, s.rootSegments...), strings.Split(key, "/")...))
	href, err := s.fetchLink(ctx, "/resources/download", url.Values{"path": {path}})
	if err != nil {
		return nil, err
	}
	return s.getFromLink(ctx, href)
}

func (s *YandexDiskStore) getFromLink(ctx context.Context, href string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, href, nil)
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
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, yandexDiskStatusError(http.MethodGet, resp.StatusCode, raw)
	}
	if resp.ContentLength > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: yandex disk object too large", ErrTargetCapacity)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, storeMaxObjectBytes+1))
	if err != nil {
		return nil, newTargetTransportError(err)
	}
	if len(out) > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: yandex disk object too large", ErrTargetCapacity)
	}
	return out, nil
}

func (s *YandexDiskStore) Put(ctx context.Context, key string, data []byte) error {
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
		return fmt.Errorf("%w: yandex disk object too large", ErrTargetCapacity)
	}
	path, err := s.ensureParent(ctx, key)
	if err != nil {
		return err
	}
	href, err := s.fetchLink(ctx, "/resources/upload", url.Values{"path": {path}, "overwrite": {"true"}})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, href, bytes.NewReader(data))
	if err != nil {
		return ErrTargetRejected
	}
	req.ContentLength = int64(len(data))
	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return newTargetTransportError(err)
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	drainAndClose(resp.Body, 64<<10)
	if readErr != nil {
		return newTargetTransportError(readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return yandexDiskStatusError(http.MethodPut, resp.StatusCode, raw)
	}
	return nil
}

func (s *YandexDiskStore) Delete(ctx context.Context, key string) error {
	if ctx == nil {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateObjectKey(key); err != nil {
		return err
	}
	path := s.objectPath(append(append([]string{}, s.rootSegments...), strings.Split(key, "/")...))
	err := s.api(ctx, http.MethodDelete, "/resources", url.Values{"path": {path}, "permanently": {"true"}}, nil)
	if errors.Is(err, ErrObjectNotFound) {
		return nil
	}
	return err
}

func (s *YandexDiskStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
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
	path := s.objectPath(segments)
	out := make([]ObjectInfo, 0)
	seen := make(map[string]struct{})
	offset := 0
	for page := 0; page < yandexDiskMaxListPages; page++ {
		var res yandexDiskResource
		err := s.api(ctx, http.MethodGet, "/resources", url.Values{
			"path":   {path},
			"limit":  {fmt.Sprintf("%d", yandexDiskListPageSize)},
			"offset": {fmt.Sprintf("%d", offset)},
			"sort":   {"name"},
		}, &res)
		if errors.Is(err, ErrObjectNotFound) {
			return []ObjectInfo{}, nil
		}
		if err != nil {
			return nil, err
		}
		if res.Type != "dir" || res.Embedded == nil {
			return nil, fmt.Errorf("%w: yandex disk list is not a folder", ErrTargetRejected)
		}
		items := res.Embedded.Items
		for _, item := range items {
			if item.Type != "file" || item.Name == "" {
				continue
			}
			key := prefix + item.Name
			if validateObjectKey(key) != nil {
				continue
			}
			if _, dup := seen[key]; dup {
				return nil, fmt.Errorf("%w: yandex disk duplicate entries", ErrTargetRejected)
			}
			seen[key] = struct{}{}
			out = append(out, ObjectInfo{Key: key, Size: item.Size, ModTime: yandexDiskModTime(item.Modified)})
		}
		total := res.Embedded.Total
		offset += len(items)
		if len(items) == 0 || total <= 0 || offset >= total {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

var _ Store = (*YandexDiskStore)(nil)
