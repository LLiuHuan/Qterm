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
	"strings"
)

const (
	MaxGiteeObjectBytes = 4 << 20

	giteeDefaultBaseURL = "https://gitee.com/api/v5"
	maxGiteeFiles       = 10
)

type GiteeStoreOptions struct {
	Token string

	SnippetID string

	BaseURL string

	Client *http.Client
}

type GiteeStore struct {
	token     string
	snippetID string
	base      *url.URL
	client    *http.Client
}

var _ Store = (*GiteeStore)(nil)

func NewGiteeStore(opts GiteeStoreOptions) (Store, error) {
	if !gistValidSecret(opts.Token) || !gistValidIdentifier(opts.SnippetID) {
		return nil, ErrInvalidInput
	}
	base, err := gistParseBaseURL(opts.BaseURL, giteeDefaultBaseURL)
	if err != nil {
		return nil, ErrInvalidInput
	}
	return &GiteeStore{
		token:     opts.Token,
		snippetID: opts.SnippetID,
		base:      base,
		client:    gistNewHTTPClient(opts.Client),
	}, nil
}

func (s *GiteeStore) apiURL() *url.URL {
	u := *s.base
	u.Path = strings.TrimRight(u.Path, "/") + "/gists/" + url.PathEscape(s.snippetID)
	u.RawPath = ""
	u.RawQuery = url.Values{"access_token": {s.token}}.Encode()
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return &u
}

func (s *GiteeStore) rawURL(filename string) *url.URL {
	u := *s.base
	u.Path = strings.TrimRight(u.Path, "/") + "/gists/" + url.PathEscape(s.snippetID) +
		"/raw/" + url.PathEscape(filename)
	u.RawPath = ""
	u.RawQuery = url.Values{"access_token": {s.token}}.Encode()
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return &u
}

func (s *GiteeStore) do(ctx context.Context, method string, body []byte, limit int64) ([]byte, int, bool, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.apiURL().String(), reader)
	if err != nil {

		return nil, 0, false, fmt.Errorf("%w: invalid request", ErrTargetRejected)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", gistUserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return gistDoRequest(s.client, req, limit)
}

func (s *GiteeStore) Test(ctx context.Context) error {
	data, err := s.getSnippetData(ctx)
	if err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) == 0 {
		return fmt.Errorf("%w: invalid snippet response", ErrTargetRejected)
	}
	return nil
}

func (s *GiteeStore) Get(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	snippet, err := s.fetchSnippet(ctx)
	if err != nil {
		return nil, err
	}
	filename := gistObjectFileName(key)
	file, ok := snippet.Files[filename]
	if !ok {
		return nil, ErrObjectNotFound
	}
	return s.resolveContent(ctx, snippet, filename, file)
}

func (s *GiteeStore) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	if len(data) > MaxGiteeObjectBytes {
		return fmt.Errorf("%w: object exceeds size limit", ErrTargetCapacity)
	}
	filename := gistObjectFileName(key)
	snippet, err := s.fetchSnippet(ctx)
	if err != nil {
		return err
	}
	_, exists := snippet.Files[filename]
	if !exists && (snippet.Truncated || len(snippet.Files) >= maxGiteeFiles) {
		return newTargetSlotCapacityError("snippet file limit reached")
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

func (s *GiteeStore) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return err
	}
	filename := gistObjectFileName(key)
	snippet, err := s.fetchSnippet(ctx)
	if err != nil {
		return err
	}
	if _, ok := snippet.Files[filename]; !ok {
		if snippet.Truncated {
			return fmt.Errorf("%w: truncated snippet response", ErrTargetCapacity)
		}
		return nil
	}
	if len(snippet.Files) <= 1 {
		if snippet.Truncated {
			return fmt.Errorf("%w: truncated snippet response", ErrTargetCapacity)
		}
		return fmt.Errorf("%w: refusing to remove last snippet file", ErrTargetRejected)
	}
	payload, err := json.Marshal(gistPatchRequest{
		Files: map[string]*gistPatchFile{filename: nil},
	})
	if err != nil {
		return fmt.Errorf("%w: encode request", ErrTargetRejected)
	}
	return s.patch(ctx, payload)
}

func (s *GiteeStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	data, err := s.getSnippetData(ctx)
	if err != nil {
		return nil, err
	}
	snippet, err := parseGiteeResponse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid snippet response", ErrTargetCapacity)
	}
	if snippet.Truncated || len(snippet.Files) > maxGiteeFiles {
		return nil, fmt.Errorf("%w: snippet listing truncated or exceeds file limit", ErrTargetCapacity)
	}
	out := make([]ObjectInfo, 0, len(snippet.Files))
	for name, file := range snippet.Files {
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
			if file.Content != nil && *file.Content != "" {
				if raw, err := gistDecodeObjectText(*file.Content, MaxGiteeObjectBytes); err == nil {
					size = int64(len(raw))
				}
			}
		}
		updatedAt := file.UpdatedAt
		if updatedAt == "" {
			updatedAt = snippet.UpdatedAt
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

type giteeResponse struct {
	ID        string               `json:"id"`
	Truncated bool                 `json:"truncated"`
	UpdatedAt string               `json:"updated_at"`
	Files     map[string]giteeFile `json:"files"`
}

type giteeFile struct {
	Filename  string          `json:"filename"`
	Content   *string         `json:"content"`
	RawURL    string          `json:"raw_url"`
	Size      gistFlexibleInt `json:"size"`
	UpdatedAt string          `json:"updated_at"`
	Truncated bool            `json:"truncated"`
}

func parseGiteeResponse(data []byte) (*giteeResponse, error) {
	var resp giteeResponse
	if err := json.Unmarshal(data, &resp); err != nil || resp.Files == nil {
		return nil, gistErrInvalidShape
	}
	return &resp, nil
}

func (s *GiteeStore) getSnippetData(ctx context.Context) ([]byte, error) {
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
	return data, nil
}

func (s *GiteeStore) fetchSnippet(ctx context.Context) (*giteeResponse, error) {
	data, err := s.getSnippetData(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := parseGiteeResponse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid snippet response", ErrTargetRejected)
	}
	return resp, nil
}

func (s *GiteeStore) patch(ctx context.Context, payload []byte) error {
	_, status, _, err := s.do(ctx, http.MethodPatch, payload, int64(gistMaxPatchResponse))
	if err != nil {
		return err
	}
	if status >= 200 && status < 300 {
		return nil
	}
	return gistStatusError(http.MethodPatch, status)
}

func (s *GiteeStore) resolveContent(ctx context.Context, snippet *giteeResponse, filename string, file giteeFile) ([]byte, error) {
	needRaw := snippet.Truncated || file.Truncated || file.Content == nil
	if !needRaw {
		text := *file.Content
		if int64(file.Size) > 0 && int64(len(text)) < int64(file.Size) {
			needRaw = true
		} else {
			raw, err := gistDecodeObjectText(text, MaxGiteeObjectBytes)
			if err == nil {
				return raw, nil
			}
			if errors.Is(err, gistErrObjectTooLarge) {
				return nil, fmt.Errorf("%w: object exceeds size limit", ErrTargetCapacity)
			}
			needRaw = true
		}
	}
	rawText, rawErr := s.fetchRaw(ctx, filename)
	if rawErr == nil {
		raw, err := gistDecodeObjectText(string(rawText), MaxGiteeObjectBytes)
		if err != nil {
			if errors.Is(err, gistErrObjectTooLarge) {
				return nil, fmt.Errorf("%w: object exceeds size limit", ErrTargetCapacity)
			}
			return nil, fmt.Errorf("%w: invalid snippet content", ErrTargetCapacity)
		}
		return raw, nil
	}
	if errors.Is(rawErr, ErrObjectNotFound) {
		if file.Content == nil {
			return nil, ErrObjectNotFound
		}
		return nil, fmt.Errorf("%w: snippet content unavailable", ErrTargetCapacity)
	}
	return nil, rawErr
}

func (s *GiteeStore) fetchRaw(ctx context.Context, filename string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.rawURL(filename).String(), nil)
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
