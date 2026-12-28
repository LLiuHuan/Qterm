package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type WebDAVStore struct {
	base   *url.URL
	user   string
	pass   string
	client *http.Client
}

func NewWebDAVStore(baseURL, username, password string) (*WebDAVStore, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, ErrInvalidInput
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	store := &WebDAVStore{base: u, user: username, pass: password}
	store.client = &http.Client{
		Timeout: 10 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many webdav redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("webdav redirect scheme rejected")
			}

			for _, prev := range via {
				if prev.URL.Scheme == "https" && req.URL.Scheme != "https" {
					return errors.New("webdav https downgrade redirect rejected")
				}
			}

			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				return errors.New("webdav cross-host redirect rejected")
			}

			if len(via) > 0 && req.Method != via[0].Method {
				return errors.New("webdav redirect method change rejected")
			}
			return nil
		},
	}
	return store, nil
}

func (s *WebDAVStore) urlFor(key string) (*url.URL, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, err
	}
	u := *s.base
	u.Path = strings.TrimRight(u.Path, "/") + "/qterm-backup/v1/" + key
	u.RawPath = ""
	return &u, nil
}

func (s *WebDAVStore) collectionURL(prefix string) (*url.URL, error) {
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	u := *s.base
	u.Path = strings.TrimRight(u.Path, "/") + "/qterm-backup/v1/"
	if prefix != "" {
		u.Path += prefix
	}
	u.RawPath = ""
	return &u, nil
}

func (s *WebDAVStore) do(ctx context.Context, method string, target *url.URL, body []byte, headers map[string]string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return nil, 0, newTargetTransportError(err)
	}
	if s.user != "" || s.pass != "" {
		req.SetBasicAuth(s.user, s.pass)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, newTargetTransportError(err)
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, storeMaxObjectBytes+1)
	data, readErr := io.ReadAll(limited)
	if readErr != nil {
		return nil, resp.StatusCode, newTargetTransportError(readErr)
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return nil, resp.StatusCode, fmt.Errorf("%w: response too large", ErrTargetRejected)
	}
	return data, resp.StatusCode, nil
}

func webdavStatusError(method string, status int) error {
	detail := targetHTTPStatusDetail(method, status)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return withTargetDetail(fmt.Errorf("%w: %s HTTP %d", ErrTargetAuth, method, status), detail)
	case http.StatusNotFound:
		return ErrObjectNotFound
	default:
		return withTargetDetail(fmt.Errorf("%w: %s HTTP %d", ErrTargetRejected, method, status), detail)
	}
}

func (s *WebDAVStore) ensureCollection(ctx context.Context, key string) error {

	if err := validateObjectKey(key); err != nil {
		return err
	}
	u := *s.base
	basePath := strings.TrimRight(u.Path, "/")
	parts := []string{"qterm-backup", "v1"}
	if strings.HasPrefix(key, "snapshots/") {
		parts = append(parts, "snapshots")
	}
	current := basePath
	for _, part := range parts {
		current += "/" + part
		u.Path = current
		_, status, err := s.do(ctx, "MKCOL", &u, nil, nil)
		if err != nil && !errors.Is(err, ErrObjectNotFound) {
			return err
		}
		switch status {
		case http.StatusCreated, http.StatusOK, http.StatusNoContent, http.StatusMethodNotAllowed:
			continue
		case http.StatusUnauthorized, http.StatusForbidden:
			return webdavStatusError("MKCOL", status)
		default:
			return webdavStatusError("MKCOL", status)
		}
	}
	return nil
}

func (s *WebDAVStore) Test(ctx context.Context) error {
	if err := s.ensureCollection(ctx, "keyring.json"); err != nil {
		return err
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	key := "qterm-probe-" + hex.EncodeToString(raw)
	u, err := s.urlFor(key)
	if err != nil {
		return err
	}
	_, status, err := s.do(ctx, http.MethodPut, u, []byte("qterm-backup-probe"), map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusCreated && status != http.StatusNoContent {
		return webdavStatusError(http.MethodPut, status)
	}

	_, _, _ = s.do(ctx, http.MethodDelete, u, nil, nil)
	return nil
}

func (s *WebDAVStore) Get(ctx context.Context, key string) ([]byte, error) {
	u, err := s.urlFor(key)
	if err != nil {
		return nil, err
	}
	data, status, err := s.do(ctx, http.MethodGet, u, nil, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, webdavStatusError(http.MethodGet, status)
	}
	if int64(len(data)) > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: object too large", ErrTargetRejected)
	}
	return data, nil
}

func (s *WebDAVStore) Put(ctx context.Context, key string, data []byte) error {
	u, err := s.urlFor(key)
	if err != nil {
		return err
	}
	if err := s.ensureCollection(ctx, key); err != nil {
		return err
	}
	_, status, err := s.do(ctx, http.MethodPut, u, data, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusCreated && status != http.StatusNoContent {
		return webdavStatusError(http.MethodPut, status)
	}
	return nil
}

func (s *WebDAVStore) Delete(ctx context.Context, key string) error {
	u, err := s.urlFor(key)
	if err != nil {
		return err
	}
	_, status, err := s.do(ctx, http.MethodDelete, u, nil, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return nil
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return webdavStatusError(http.MethodDelete, status)
	}
	return nil
}

type davMultistatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href     string        `xml:"href"`
	Propstat []davPropstat `xml:"propstat"`
}

type davPropstat struct {
	Status string  `xml:"status"`
	Prop   davProp `xml:"prop"`
}

type davProp struct {
	ContentLength string          `xml:"getcontentlength"`
	LastModified  string          `xml:"getlastmodified"`
	ResourceType  davResourceType `xml:"resourcetype"`
}

type davResourceType struct {
	Collection *struct{} `xml:"collection"`
}

func (s *WebDAVStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	u, err := s.collectionURL(prefix)
	if err != nil {
		return nil, err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`)
	data, status, err := s.do(ctx, "PROPFIND", u, body, map[string]string{
		"Content-Type": "application/xml; charset=utf-8",
		"Depth":        "1",
	})
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return nil, webdavStatusError("PROPFIND", status)
	}
	var multi davMultistatus
	if err := xml.Unmarshal(data, &multi); err != nil {
		return nil, fmt.Errorf("%w: invalid PROPFIND response", ErrTargetRejected)
	}
	seen := make(map[string]struct{})
	out := make([]ObjectInfo, 0, len(multi.Responses))
	for _, r := range multi.Responses {
		href, err := url.Parse(strings.TrimSpace(r.Href))
		if err != nil {
			continue
		}
		name := path.Base(strings.TrimRight(href.Path, "/"))
		if name == "" || name == "." || name == "/" {
			continue
		}
		var info ObjectInfo
		isCollection := false
		for _, ps := range r.Propstat {
			if ps.Prop.ResourceType.Collection != nil {
				isCollection = true
			}
			if info.Size == 0 && ps.Prop.ContentLength != "" {
				if size, err := strconv.ParseInt(strings.TrimSpace(ps.Prop.ContentLength), 10, 64); err == nil && size >= 0 {
					info.Size = size
				}
			}
			if info.ModTime.IsZero() && ps.Prop.LastModified != "" {
				if t, err := http.ParseTime(strings.TrimSpace(ps.Prop.LastModified)); err == nil {
					info.ModTime = t
				} else if t, err := time.Parse(time.RFC3339, strings.TrimSpace(ps.Prop.LastModified)); err == nil {
					info.ModTime = t
				}
			}
		}
		if isCollection || name == "snapshots" {
			continue
		}
		key := prefix + name
		if err := validateObjectKey(key); err != nil {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		info.Key = key
		out = append(out, info)
	}
	return out, nil
}
