package backup

import (
	"bytes"
	"context"
	"encoding/base64"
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
	MaxGistObjectBytes = 4 << 20

	gistDefaultBaseURL   = "https://api.github.com"
	gistAPIVersion       = "2022-11-28"
	gistAcceptHeader     = "application/vnd.github+json"
	gistMaxFiles         = 300
	gistObjectNamePrefix = "qterm-"
	gistObjectNameSuffix = ".blob"
	gistDefaultTimeout   = 2 * time.Minute
	gistMaxSecretLen     = 4096
	gistMaxIdentifierLen = 128
	gistMaxAPIResponse   = 64 << 20
	gistMaxRawResponse   = 8 << 20
	gistMaxPatchResponse = 1 << 20
	gistUserAgent        = "Qterm-Backup"
)

var (
	gistErrRedirectBlocked = errors.New("cloud redirect blocked")

	gistErrObjectTooLarge = errors.New("cloud object exceeds size limit")

	gistErrInvalidShape = errors.New("invalid cloud response shape")
)

type GistStoreOptions struct {
	Token string

	GistID string

	BaseURL string

	Client *http.Client
}

type GistStore struct {
	token  string
	gistID string
	base   *url.URL
	client *http.Client
}

var _ Store = (*GistStore)(nil)

func NewGistStore(opts GistStoreOptions) (Store, error) {
	if !gistValidSecret(opts.Token) || !gistValidIdentifier(opts.GistID) {
		return nil, ErrInvalidInput
	}
	base, err := gistParseBaseURL(opts.BaseURL, gistDefaultBaseURL)
	if err != nil {
		return nil, ErrInvalidInput
	}
	return &GistStore{
		token:  opts.Token,
		gistID: opts.GistID,
		base:   base,
		client: gistNewHTTPClient(opts.Client),
	}, nil
}

func (s *GistStore) gistURL() *url.URL {
	u := *s.base
	u.Path = strings.TrimRight(u.Path, "/") + "/gists/" + url.PathEscape(s.gistID)
	u.RawPath = ""
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return &u
}

func (s *GistStore) do(ctx context.Context, method string, body []byte, limit int64) ([]byte, int, bool, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.gistURL().String(), reader)
	if err != nil {

		return nil, 0, false, fmt.Errorf("%w: invalid request", ErrTargetRejected)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Accept", gistAcceptHeader)
	req.Header.Set("X-GitHub-Api-Version", gistAPIVersion)

	req.Header.Set("User-Agent", gistUserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return gistDoRequest(s.client, req, limit)
}

func (s *GistStore) Test(ctx context.Context) error {
	data, status, overflow, err := s.do(ctx, http.MethodGet, nil, int64(gistMaxAPIResponse))
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return gistStatusError(http.MethodGet, status)
	}
	if overflow {
		return fmt.Errorf("%w: response exceeds size limit", ErrTargetCapacity)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) == 0 {
		return fmt.Errorf("%w: invalid gist response", ErrTargetRejected)
	}
	return nil
}

func (s *GistStore) Get(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	gist, err := s.fetchGist(ctx)
	if err != nil {
		return nil, err
	}
	filename := gistObjectFileName(key)
	file, ok := gist.Files[filename]
	if !ok {
		return nil, ErrObjectNotFound
	}
	return s.decodeFile(ctx, gist, file)
}

func (s *GistStore) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if len(data) > MaxGistObjectBytes {
		return fmt.Errorf("%w: object exceeds size limit", ErrTargetCapacity)
	}
	filename := gistObjectFileName(key)
	gist, err := s.fetchGist(ctx)
	if err != nil {
		return err
	}
	_, exists := gist.Files[filename]
	if !exists && (gist.Truncated || len(gist.Files) >= gistMaxFiles) {
		return newTargetSlotCapacityError("gist file limit reached or listing truncated")
	}
	payload, err := json.Marshal(gistPatchRequest{
		Files: map[string]*gistPatchFile{
			filename: {Content: base64.StdEncoding.EncodeToString(data)},
		},
	})
	if err != nil {
		return fmt.Errorf("%w: encode request", ErrTargetRejected)
	}
	return s.patch(ctx, payload)
}

func (s *GistStore) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	filename := gistObjectFileName(key)
	gist, err := s.fetchGist(ctx)
	if err != nil {
		return err
	}
	if _, ok := gist.Files[filename]; !ok {

		if gist.Truncated {
			return fmt.Errorf("%w: truncated gist response", ErrTargetCapacity)
		}
		return nil
	}
	if len(gist.Files) <= 1 {
		if gist.Truncated {
			return fmt.Errorf("%w: truncated gist response", ErrTargetCapacity)
		}
		return fmt.Errorf("%w: refusing to remove last gist file", ErrTargetRejected)
	}
	payload, err := json.Marshal(gistPatchRequest{
		Files: map[string]*gistPatchFile{filename: nil},
	})
	if err != nil {
		return fmt.Errorf("%w: encode request", ErrTargetRejected)
	}
	return s.patch(ctx, payload)
}

func (s *GistStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	gist, err := s.fetchGist(ctx)
	if err != nil {
		return nil, err
	}
	if gist.Truncated || len(gist.Files) > gistMaxFiles {
		return nil, fmt.Errorf("%w: gist listing truncated or exceeds file limit", ErrTargetCapacity)
	}
	out := make([]ObjectInfo, 0, len(gist.Files))
	for name, file := range gist.Files {
		key, ok := gistObjectKeyFromFileName(name)
		if !ok {
			continue
		}
		if prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		size := int64(file.Size)
		if size <= 0 {
			size = 0

			if file.Content != "" {
				if raw, err := gistDecodeObjectText(file.Content, MaxGistObjectBytes); err == nil {
					size = int64(len(raw))
				}
			}
		}
		updatedAt := file.UpdatedAt
		if updatedAt == "" {
			updatedAt = gist.UpdatedAt
		}
		out = append(out, ObjectInfo{
			Key:     key,
			Size:    size,
			ModTime: gistParseTime(updatedAt),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

type gistPatchRequest struct {
	Files map[string]*gistPatchFile `json:"files"`
}

type gistPatchFile struct {
	Content string `json:"content"`
}

type gistResponse struct {
	ID        string              `json:"id"`
	Truncated bool                `json:"truncated"`
	UpdatedAt string              `json:"updated_at"`
	Files     map[string]gistFile `json:"files"`
}

type gistFile struct {
	Filename  string          `json:"filename"`
	RawURL    string          `json:"raw_url"`
	Size      gistFlexibleInt `json:"size"`
	Truncated bool            `json:"truncated"`
	Content   string          `json:"content"`
	UpdatedAt string          `json:"updated_at"`
}

type gistFlexibleInt int64

func (n *gistFlexibleInt) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "" || text == "null" {
		*n = 0
		return nil
	}
	if strings.HasPrefix(text, "\"") {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		text = strings.TrimSpace(s)
		if text == "" {
			*n = 0
			return nil
		}
	}
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return err
	}
	*n = gistFlexibleInt(v)
	return nil
}

func parseGistResponse(data []byte) (*gistResponse, error) {
	var resp gistResponse
	if err := json.Unmarshal(data, &resp); err != nil || resp.Files == nil {
		return nil, fmt.Errorf("%w: invalid gist response", ErrTargetRejected)
	}
	return &resp, nil
}

func (s *GistStore) fetchGist(ctx context.Context) (*gistResponse, error) {
	data, status, overflow, err := s.do(ctx, http.MethodGet, nil, int64(gistMaxAPIResponse))
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, gistStatusError(http.MethodGet, status)
	}
	if overflow {
		return nil, fmt.Errorf("%w: response exceeds size limit", ErrTargetCapacity)
	}
	return parseGistResponse(data)
}

func (s *GistStore) patch(ctx context.Context, payload []byte) error {
	for attempt := 0; attempt < 2; attempt++ {
		data, status, _, err := s.do(ctx, http.MethodPatch, payload, int64(gistMaxPatchResponse))
		if err != nil {
			return err
		}
		switch {
		case status >= 200 && status < 300:
			return nil
		case status == http.StatusConflict && attempt == 0 && gistCannotBeUpdated(data):
			continue
		default:
			return gistStatusError(http.MethodPatch, status)
		}
	}
	return fmt.Errorf("%w: gist update conflict", ErrTargetRejected)
}

func gistCannotBeUpdated(data []byte) bool {
	return bytes.Contains(bytes.ToLower(data), []byte("gist cannot be updated"))
}

func (s *GistStore) decodeFile(ctx context.Context, gist *gistResponse, file gistFile) ([]byte, error) {
	needRaw := gist.Truncated || file.Truncated || int64(len(file.Content)) < int64(file.Size)
	if !needRaw {
		raw, err := gistDecodeObjectText(file.Content, MaxGistObjectBytes)
		if err == nil {
			return raw, nil
		}
		if errors.Is(err, gistErrObjectTooLarge) {
			return nil, fmt.Errorf("%w: object exceeds size limit", ErrTargetCapacity)
		}

		needRaw = true
	}
	if file.RawURL == "" {
		if needRaw {
			return nil, fmt.Errorf("%w: truncated gist content", ErrTargetCapacity)
		}
		return []byte{}, nil
	}
	rawText, err := s.fetchRaw(ctx, file.RawURL)
	if err != nil {
		if errors.Is(err, ErrObjectNotFound) {
			return nil, fmt.Errorf("%w: truncated gist content", ErrTargetCapacity)
		}
		return nil, err
	}
	raw, err := gistDecodeObjectText(string(rawText), MaxGistObjectBytes)
	if err != nil {
		if errors.Is(err, gistErrObjectTooLarge) {
			return nil, fmt.Errorf("%w: object exceeds size limit", ErrTargetCapacity)
		}
		return nil, fmt.Errorf("%w: truncated gist content", ErrTargetCapacity)
	}
	return raw, nil
}

func (s *GistStore) fetchRaw(ctx context.Context, rawURL string) ([]byte, error) {
	target, err := gistValidateRawURL(rawURL, s.base)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid raw request", ErrTargetRejected)
	}
	req.Header.Set("User-Agent", gistUserAgent)

	data, status, overflow, err := gistDoRequest(s.client, req, int64(gistMaxRawResponse))
	if err != nil {
		return nil, err
	}
	switch status {
	case http.StatusOK:
		if overflow {
			return nil, fmt.Errorf("%w: raw response exceeds size limit", ErrTargetCapacity)
		}
		return data, nil
	case http.StatusNotFound:
		return nil, ErrObjectNotFound
	default:
		return nil, gistStatusError(http.MethodGet, status)
	}
}

func gistObjectFileName(key string) string {
	return gistObjectNamePrefix + base64.RawURLEncoding.EncodeToString([]byte(key)) + gistObjectNameSuffix
}

func gistObjectKeyFromFileName(name string) (string, bool) {
	if !strings.HasPrefix(name, gistObjectNamePrefix) || !strings.HasSuffix(name, gistObjectNameSuffix) {
		return "", false
	}
	encoded := name[len(gistObjectNamePrefix) : len(name)-len(gistObjectNameSuffix)]
	if encoded == "" {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return "", false
	}

	if base64.RawURLEncoding.EncodeToString(raw) != encoded {
		return "", false
	}
	key := string(raw)
	if validateObjectKey(key) != nil {
		return "", false
	}
	return key, true
}

func gistDecodeObjectText(text string, maxRaw int) ([]byte, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return []byte{}, nil
	}
	if len(trimmed) > base64.StdEncoding.EncodedLen(maxRaw)+4 {
		return nil, gistErrObjectTooLarge
	}
	raw, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxRaw {
		return nil, gistErrObjectTooLarge
	}
	return raw, nil
}

func gistValidSecret(token string) bool {
	if token == "" || len(token) > gistMaxSecretLen {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

func gistValidIdentifier(id string) bool {
	if id == "" || len(id) > gistMaxIdentifierLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

func gistParseBaseURL(raw, fallback string) (*url.URL, error) {
	if raw == "" {
		raw = fallback
	}
	if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "?#") {
		return nil, ErrInvalidInput
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return nil, ErrInvalidInput
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return nil, ErrInvalidInput
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, ErrInvalidInput
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, ErrInvalidInput
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u, nil
}

func gistNewHTTPClient(given *http.Client) *http.Client {
	cp := &http.Client{}
	if given != nil {
		*cp = *given
	}
	if cp.Timeout <= 0 {
		cp.Timeout = gistDefaultTimeout
	}
	orig := cp.CheckRedirect
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) == 0 || len(via) >= 10 {
			return fmt.Errorf("%w: redirect chain rejected", gistErrRedirectBlocked)
		}
		first := via[0].URL
		if first == nil || req.URL == nil {
			return fmt.Errorf("%w: redirect target rejected", gistErrRedirectBlocked)
		}
		if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
			return fmt.Errorf("%w: redirect scheme rejected", gistErrRedirectBlocked)
		}

		if !strings.EqualFold(req.URL.Host, first.Host) {
			return fmt.Errorf("%w: cross-host redirect rejected", gistErrRedirectBlocked)
		}
		if first.Scheme == "https" && req.URL.Scheme != "https" {
			return fmt.Errorf("%w: https downgrade rejected", gistErrRedirectBlocked)
		}
		if orig != nil {
			if err := orig(req, via); err != nil {

				return fmt.Errorf("%w: redirect rejected", gistErrRedirectBlocked)
			}
		}
		return nil
	}
	return cp
}

func gistDoRequest(client *http.Client, req *http.Request, limit int64) ([]byte, int, bool, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, false, gistTransportError(err)
	}
	defer resp.Body.Close()
	if limit < 0 {
		limit = 0
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if readErr != nil {
		return nil, resp.StatusCode, false, newTargetTransportError(readErr)
	}
	if int64(len(data)) > limit {
		return data[:limit], resp.StatusCode, true, nil
	}
	return data, resp.StatusCode, false, nil
}

func gistTransportError(err error) error {
	if err == nil {
		return nil
	}
	for {
		var ue *url.Error
		if !errors.As(err, &ue) || ue.Err == nil {
			break
		}
		err = ue.Err
	}
	if errors.Is(err, gistErrRedirectBlocked) {
		return fmt.Errorf("%w: redirect rejected", ErrTargetRejected)
	}
	return newTargetTransportError(err)
}

func gistStatusError(method string, status int) error {
	detail := targetHTTPStatusDetail(method, status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return withTargetDetail(fmt.Errorf("%w: %s HTTP %d", ErrTargetAuth, method, status), detail)
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500:
		return withTargetDetail(fmt.Errorf("%w: %s HTTP %d", ErrTargetTransport, method, status), detail)
	case status == http.StatusRequestEntityTooLarge:
		return withTargetDetail(fmt.Errorf("%w: %s HTTP %d", ErrTargetCapacity, method, status), detail)
	default:
		return withTargetDetail(fmt.Errorf("%w: %s HTTP %d", ErrTargetRejected, method, status), detail)
	}
}

func gistValidateRawURL(raw string, base *url.URL) (*url.URL, error) {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\r\n\t") {
		return nil, fmt.Errorf("%w: invalid raw url", ErrTargetRejected)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("%w: invalid raw url", ErrTargetRejected)
	}
	if u.Fragment != "" {
		return nil, fmt.Errorf("%w: invalid raw url", ErrTargetRejected)
	}
	switch u.Scheme {
	case "https":
		return u, nil
	case "http":

		if base == nil || base.Scheme != "http" || !strings.EqualFold(u.Host, base.Host) {
			return nil, fmt.Errorf("%w: insecure raw url", ErrTargetRejected)
		}
		return u, nil
	default:
		return nil, fmt.Errorf("%w: invalid raw url", ErrTargetRejected)
	}
}

func gistParseTime(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC()
	}
	return time.Time{}
}
