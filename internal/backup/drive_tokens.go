package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	googleDriveTokenFileName        = "google-drive-token.qbc"
	aliyunDriveTokenFileName        = "aliyun-drive-token.qbc"
	formatGoogleDriveTokenRecord    = "qterm-backup-google-drive-token"
	labelGoogleDriveTokenRecord     = "qterm/backup/v1/local/google-drive-token"
	aadGoogleDriveTokenRecord       = "qterm/backup/v1/aad/google-drive-token"
	formatAliyunDriveTokenRecord    = "qterm-backup-aliyun-drive-token"
	labelAliyunDriveTokenRecord     = "qterm/backup/v1/local/aliyun-drive-token"
	aadAliyunDriveTokenRecord       = "qterm/backup/v1/aad/aliyun-drive-token"
	dropboxTokenFileName            = "dropbox-token.qbc"
	formatDropboxTokenRecord        = "qterm-backup-dropbox-token"
	labelDropboxTokenRecord         = "qterm/backup/v1/local/dropbox-token"
	aadDropboxTokenRecord           = "qterm/backup/v1/aad/dropbox-token"
	pan123TokenFileName             = "pan123-token.qbc"
	formatPan123TokenRecord         = "qterm-backup-pan123-token"
	labelPan123TokenRecord          = "qterm/backup/v1/local/pan123-token"
	aadPan123TokenRecord            = "qterm/backup/v1/aad/pan123-token"
	yandexDiskTokenFileName         = "yandex-disk-token.qbc"
	formatYandexDiskTokenRecord     = "qterm-backup-yandex-disk-token"
	labelYandexDiskTokenRecord      = "qterm/backup/v1/local/yandex-disk-token"
	aadYandexDiskTokenRecord        = "qterm/backup/v1/aad/yandex-disk-token"
	driveTokenRefreshSkew           = 2 * time.Minute
	driveTokenResponseLimit         = 1 << 20
	driveTokenRequestTimeout        = 30 * time.Second
	driveTokenDefaultExpiresSeconds = int64(3600)
)

type driveTokenRecord struct {
	ClientID             string    `json:"clientId"`
	RefreshToken         string    `json:"refreshToken"`
	AccessToken          string    `json:"accessToken,omitempty"`
	AccessTokenExpiresAt time.Time `json:"accessTokenExpiresAt,omitempty"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

type driveTokenFileSpec struct {
	fileName string
	format   string
	label    string
	aad      string

	allowEmptyRefresh bool
}

var (
	googleDriveTokenSpec = driveTokenFileSpec{
		fileName: googleDriveTokenFileName,
		format:   formatGoogleDriveTokenRecord,
		label:    labelGoogleDriveTokenRecord,
		aad:      aadGoogleDriveTokenRecord,
	}
	aliyunDriveTokenSpec = driveTokenFileSpec{
		fileName: aliyunDriveTokenFileName,
		format:   formatAliyunDriveTokenRecord,
		label:    labelAliyunDriveTokenRecord,
		aad:      aadAliyunDriveTokenRecord,
	}
	dropboxTokenSpec = driveTokenFileSpec{
		fileName: dropboxTokenFileName,
		format:   formatDropboxTokenRecord,
		label:    labelDropboxTokenRecord,
		aad:      aadDropboxTokenRecord,
	}
	pan123TokenSpec = driveTokenFileSpec{
		fileName:          pan123TokenFileName,
		format:            formatPan123TokenRecord,
		label:             labelPan123TokenRecord,
		aad:               aadPan123TokenRecord,
		allowEmptyRefresh: true,
	}
	yandexDiskTokenSpec = driveTokenFileSpec{
		fileName: yandexDiskTokenFileName,
		format:   formatYandexDiskTokenRecord,
		label:    labelYandexDiskTokenRecord,
		aad:      aadYandexDiskTokenRecord,
	}
)

func WithDriveStoreEndpoints(googleFilesBase, googleUploadBase, googleTokenBase, aliyunBase string) Option {
	return func(m *Manager) {
		if v := strings.TrimRight(strings.TrimSpace(googleFilesBase), "/"); v != "" {
			m.googleDriveFilesBase = v
		}
		if v := strings.TrimRight(strings.TrimSpace(googleUploadBase), "/"); v != "" {
			m.googleDriveUploadBase = v
		}
		if v := strings.TrimSpace(googleTokenBase); v != "" {
			m.googleDriveTokenURL = v
		}
		if v := strings.TrimRight(strings.TrimSpace(aliyunBase), "/"); v != "" {
			m.aliyunDriveBase = v
		}
	}
}

func WithDropboxEndpoints(apiBase, contentBase, tokenURL string) Option {
	return func(m *Manager) {
		if v := strings.TrimRight(strings.TrimSpace(apiBase), "/"); v != "" {
			m.dropboxAPIBase = v
		}
		if v := strings.TrimRight(strings.TrimSpace(contentBase), "/"); v != "" {
			m.dropboxContentBase = v
		}
		if v := strings.TrimSpace(tokenURL); v != "" {
			m.dropboxTokenURL = v
		}
	}
}

func WithPan123Endpoint(base string) Option {
	return func(m *Manager) {
		if v := strings.TrimRight(strings.TrimSpace(base), "/"); v != "" {
			m.pan123Base = v
		}
	}
}

func WithYandexDiskEndpoints(apiBase, tokenURL string) Option {
	return func(m *Manager) {
		if v := strings.TrimRight(strings.TrimSpace(apiBase), "/"); v != "" {
			m.yandexDiskAPIBase = v
		}
		if v := strings.TrimSpace(tokenURL); v != "" {
			m.yandexDiskTokenURL = v
		}
	}
}

func WithDriveUploadLimits(threshold, chunkSize int64) Option {
	return func(m *Manager) {
		if threshold > 0 {
			m.driveUploadThreshold = threshold
		}
		if chunkSize > 0 {
			m.driveChunkSize = chunkSize
		}
	}
}

func (m *Manager) driveTokenPath(spec driveTokenFileSpec) string {
	return filepath.Join(m.backupDir(), spec.fileName)
}

func defaultDriveOAuthClient() *http.Client {
	return &http.Client{
		Timeout: driveTokenRequestTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {

			return http.ErrUseLastResponse
		},
	}
}

func (m *Manager) readDriveTokenFile(dek []byte, spec driveTokenFileSpec) (driveTokenRecord, bool, error) {
	data, err := readPrivateFile(m.driveTokenPath(spec), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return driveTokenRecord{}, false, nil
		}
		return driveTokenRecord{}, false, fmt.Errorf("%w: drive token file", ErrInvalidInput)
	}
	_, plain, err := openLocalRecord(dek, spec.format, spec.label, spec.aad, data, false)
	if err != nil {
		return driveTokenRecord{}, false, ErrEnvelopeAuth
	}
	defer clear(plain)
	var rec driveTokenRecord
	if err := json.Unmarshal(plain, &rec); err != nil {
		return driveTokenRecord{}, false, ErrEnvelopeAuth
	}
	if rec.ClientID == "" || (!spec.allowEmptyRefresh && rec.RefreshToken == "") {
		return driveTokenRecord{}, false, ErrEnvelopeAuth
	}
	return rec, true, nil
}

func (m *Manager) writeDriveTokenFile(dek []byte, spec driveTokenFileSpec, rec driveTokenRecord) error {
	rec.UpdatedAt = m.now().UTC()
	plain, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode drive token record: %w", err)
	}
	defer clear(plain)
	sealed, err := sealLocalRecord(dek, spec.format, spec.label, spec.aad, "", plain)
	if err != nil {
		return err
	}
	defer clear(sealed)
	if err := writePrivateFile(m.driveTokenPath(spec), sealed); err != nil {
		return fmt.Errorf("%w: drive token write", ErrTargetRejected)
	}
	return nil
}

func (m *Manager) storeDriveRefreshToken(dek []byte, spec driveTokenFileSpec, clientID, refreshToken, accessToken string) error {
	existing, found, err := m.readDriveTokenFile(dek, spec)
	if err != nil {
		return err
	}
	rec := driveTokenRecord{ClientID: clientID, RefreshToken: refreshToken}
	if found && existing.ClientID == clientID && existing.RefreshToken == refreshToken {
		rec.AccessToken = existing.AccessToken
		rec.AccessTokenExpiresAt = existing.AccessTokenExpiresAt
	}
	if accessToken != "" {
		rec.AccessToken = accessToken
		rec.AccessTokenExpiresAt = time.Time{}
	}
	return m.writeDriveTokenFile(dek, spec, rec)
}

type driveTokenFileBackup struct {
	path    string
	existed bool
	data    []byte
	mode    os.FileMode
}

func (m *Manager) backupDriveTokenFile(spec driveTokenFileSpec) (driveTokenFileBackup, error) {
	path := m.driveTokenPath(spec)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return driveTokenFileBackup{path: path}, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return driveTokenFileBackup{}, fmt.Errorf("%w: drive token backup", ErrInvalidInput)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return driveTokenFileBackup{}, fmt.Errorf("%w: drive token backup", ErrInvalidInput)
	}
	return driveTokenFileBackup{path: path, existed: true, data: data, mode: info.Mode()}, nil
}

func (b driveTokenFileBackup) restore() error {
	if !b.existed {
		if err := os.Remove(b.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: drive token rollback", ErrTargetRejected)
		}
		return nil
	}
	if err := writePrivateFile(b.path, b.data); err != nil {
		return fmt.Errorf("%w: drive token rollback", ErrTargetRejected)
	}
	if b.mode != 0 {
		_ = os.Chmod(b.path, b.mode.Perm())
	}
	return nil
}

type driveTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

func classifyDriveOAuthStatus(status int) error {
	detail := "OAuth " + targetHTTPStatusDetail("", status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusBadRequest:
		return withTargetDetail(ErrTargetAuth, detail)
	case status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		return withTargetDetail(ErrTargetTransport, detail)
	default:
		return withTargetDetail(ErrTargetRejected, detail)
	}
}

func readDriveTokenResponse(resp *http.Response, httpClient *http.Client) (driveTokenResponse, error) {
	if resp == nil || resp.Body == nil {
		return driveTokenResponse{}, withTargetDetail(ErrTargetTransport, "empty OAuth response")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, driveTokenResponseLimit+1))
	if err != nil {
		return driveTokenResponse{}, newTargetTransportError(err)
	}
	if len(body) > driveTokenResponseLimit {
		return driveTokenResponse{}, ErrTargetRejected
	}
	defer clear(body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = httpClient
		return driveTokenResponse{}, classifyDriveOAuthStatus(resp.StatusCode)
	}
	var out driveTokenResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return driveTokenResponse{}, fmt.Errorf("%w: drive token response", ErrTargetAuth)
	}
	if strings.TrimSpace(out.AccessToken) == "" {
		return driveTokenResponse{}, fmt.Errorf("%w: drive token response", ErrTargetAuth)
	}
	return out, nil
}

func (m *Manager) googleDriveAccessToken(ctx context.Context, clientID, clientSecret, fallbackRefreshToken string, force bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	now := m.now().UTC()
	rec, found, err := m.readDriveTokenFile(dek, googleDriveTokenSpec)
	if err != nil {
		return "", err
	}
	if found && rec.ClientID != clientID {
		found = false
		rec = driveTokenRecord{}
	}
	refreshToken := ""
	if found {
		refreshToken = rec.RefreshToken
	}
	if refreshToken == "" {
		refreshToken = fallbackRefreshToken
	}
	if refreshToken == "" {
		return "", ErrTargetAuth
	}
	if !force && found && rec.AccessToken != "" &&
		(rec.AccessTokenExpiresAt.IsZero() || now.Before(rec.AccessTokenExpiresAt.Add(-driveTokenRefreshSkew))) {
		return rec.AccessToken, nil
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("refresh_token", refreshToken)
	tokenURL := strings.TrimSpace(m.googleDriveTokenURL)
	if tokenURL == "" {
		tokenURL = googleDriveDefaultTokenURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: google drive token request", ErrTargetAuth)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := defaultDriveOAuthClient()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", newTargetTransportError(ctx.Err())
		}
		return "", newTargetTransportError(err)
	}
	parsed, err := readDriveTokenResponse(resp, client)
	if err != nil {
		return "", err
	}
	nextRefresh := parsed.RefreshToken
	if nextRefresh == "" {
		nextRefresh = refreshToken
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = driveTokenDefaultExpiresSeconds
	}
	next := driveTokenRecord{
		ClientID:             clientID,
		RefreshToken:         nextRefresh,
		AccessToken:          parsed.AccessToken,
		AccessTokenExpiresAt: now.Add(time.Duration(expiresIn) * time.Second),
	}
	if err := m.writeDriveTokenFile(dek, googleDriveTokenSpec, next); err != nil {
		return "", err
	}
	return parsed.AccessToken, nil
}

func (m *Manager) aliyunDriveAccessToken(ctx context.Context, clientID, clientSecret, fallbackRefreshToken string, force bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	now := m.now().UTC()
	rec, found, err := m.readDriveTokenFile(dek, aliyunDriveTokenSpec)
	if err != nil {
		return "", err
	}
	if found && rec.ClientID != clientID {
		found = false
		rec = driveTokenRecord{}
	}
	refreshToken := ""
	if found {
		refreshToken = rec.RefreshToken
	}
	if refreshToken == "" {
		refreshToken = fallbackRefreshToken
	}
	if refreshToken == "" {
		return "", ErrTargetAuth
	}
	if !force && found && rec.AccessToken != "" &&
		(rec.AccessTokenExpiresAt.IsZero() || now.Before(rec.AccessTokenExpiresAt.Add(-driveTokenRefreshSkew))) {
		return rec.AccessToken, nil
	}
	body, err := json.Marshal(struct {
		RefreshToken string `json:"refresh_token"`
		GrantType    string `json:"grant_type"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}{refreshToken, "refresh_token", clientID, clientSecret})
	if err != nil {
		return "", fmt.Errorf("%w: aliyun drive token request", ErrTargetAuth)
	}
	defer clear(body)
	base := strings.TrimRight(strings.TrimSpace(m.aliyunDriveBase), "/")
	if base == "" {
		base = aliyunDriveDefaultBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/oauth/access_token", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("%w: aliyun drive token request", ErrTargetAuth)
	}
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	client := defaultDriveOAuthClient()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", newTargetTransportError(ctx.Err())
		}
		return "", newTargetTransportError(err)
	}
	parsed, err := readDriveTokenResponse(resp, client)
	if err != nil {
		return "", err
	}
	nextRefresh := parsed.RefreshToken
	if nextRefresh == "" {
		nextRefresh = refreshToken
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = driveTokenDefaultExpiresSeconds
	}
	next := driveTokenRecord{
		ClientID:             clientID,
		RefreshToken:         nextRefresh,
		AccessToken:          parsed.AccessToken,
		AccessTokenExpiresAt: now.Add(time.Duration(expiresIn) * time.Second),
	}
	if err := m.writeDriveTokenFile(dek, aliyunDriveTokenSpec, next); err != nil {
		return "", err
	}
	return parsed.AccessToken, nil
}

func (m *Manager) dropboxAccessToken(ctx context.Context, clientID, clientSecret, fallbackRefreshToken string, force bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	now := m.now().UTC()
	rec, found, err := m.readDriveTokenFile(dek, dropboxTokenSpec)
	if err != nil {
		return "", err
	}
	if found && rec.ClientID != clientID {
		found = false
		rec = driveTokenRecord{}
	}
	refreshToken := ""
	if found {
		refreshToken = rec.RefreshToken
	}
	if refreshToken == "" {
		refreshToken = fallbackRefreshToken
	}
	if refreshToken == "" {
		return "", ErrTargetAuth
	}
	if !force && found && rec.AccessToken != "" &&
		(rec.AccessTokenExpiresAt.IsZero() || now.Before(rec.AccessTokenExpiresAt.Add(-driveTokenRefreshSkew))) {
		return rec.AccessToken, nil
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	tokenURL := strings.TrimSpace(m.dropboxTokenURL)
	if tokenURL == "" {
		tokenURL = dropboxDefaultTokenURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: dropbox token request", ErrTargetAuth)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := defaultDriveOAuthClient()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", newTargetTransportError(ctx.Err())
		}
		return "", newTargetTransportError(err)
	}
	parsed, err := readDriveTokenResponse(resp, client)
	if err != nil {
		return "", err
	}
	nextRefresh := parsed.RefreshToken
	if nextRefresh == "" {
		nextRefresh = refreshToken
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = driveTokenDefaultExpiresSeconds
	}
	next := driveTokenRecord{
		ClientID:             clientID,
		RefreshToken:         nextRefresh,
		AccessToken:          parsed.AccessToken,
		AccessTokenExpiresAt: now.Add(time.Duration(expiresIn) * time.Second),
	}
	if err := m.writeDriveTokenFile(dek, dropboxTokenSpec, next); err != nil {
		return "", err
	}
	return parsed.AccessToken, nil
}

type pan123ResponseEnvelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (m *Manager) pan123AccessToken(ctx context.Context, clientID, clientSecret string, force bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	now := m.now().UTC()
	rec, found, err := m.readDriveTokenFile(dek, pan123TokenSpec)
	if err != nil {
		return "", err
	}
	if found && rec.ClientID != clientID {
		found = false
		rec = driveTokenRecord{}
	}
	if !force && found && rec.AccessToken != "" &&
		(rec.AccessTokenExpiresAt.IsZero() || now.Before(rec.AccessTokenExpiresAt.Add(-driveTokenRefreshSkew))) {
		return rec.AccessToken, nil
	}
	body, err := json.Marshal(struct {
		ClientID     string `json:"clientID"`
		ClientSecret string `json:"clientSecret"`
	}{clientID, clientSecret})
	if err != nil {
		return "", fmt.Errorf("%w: pan123 token request", ErrTargetAuth)
	}
	defer clear(body)
	base := strings.TrimRight(strings.TrimSpace(m.pan123Base), "/")
	if base == "" {
		base = pan123DefaultBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/access_token", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("%w: pan123 token request", ErrTargetAuth)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Platform", "open_platform")
	client := defaultDriveOAuthClient()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", newTargetTransportError(ctx.Err())
		}
		return "", newTargetTransportError(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		drainAndClose(resp.Body, 64<<10)
		return "", classifyDriveOAuthStatus(resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, driveTokenResponseLimit+1))
	drainAndClose(resp.Body, driveTokenResponseLimit)
	if err != nil {
		return "", newTargetTransportError(err)
	}
	defer clear(raw)
	if len(raw) > driveTokenResponseLimit {
		return "", ErrTargetRejected
	}
	var env pan123ResponseEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("%w: pan123 token response", ErrTargetAuth)
	}
	if env.Code != 0 {
		return "", classifyPan123Code(env.Code)
	}
	var data struct {
		AccessToken string          `json:"accessToken"`
		ExpiredAt   json.RawMessage `json:"expiredAt"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil || strings.TrimSpace(data.AccessToken) == "" {
		return "", fmt.Errorf("%w: pan123 token response", ErrTargetAuth)
	}
	next := driveTokenRecord{
		ClientID:             clientID,
		AccessToken:          strings.TrimSpace(data.AccessToken),
		AccessTokenExpiresAt: pan123ExpiryTime(data.ExpiredAt, now),
	}
	if err := m.writeDriveTokenFile(dek, pan123TokenSpec, next); err != nil {
		return "", err
	}
	return next.AccessToken, nil
}

func pan123ExpiryTime(raw json.RawMessage, now time.Time) time.Time {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return now.Add(time.Hour)
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			s = strings.TrimSpace(text)
			for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
				if t, err := time.Parse(layout, s); err == nil {
					return t
				}
			}
			s = text
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1_000_000_000_000 {
			return time.UnixMilli(n)
		}
		return time.Unix(n, 0)
	}
	return now.Add(time.Hour)
}

func (m *Manager) yandexDiskAccessToken(ctx context.Context, clientID, clientSecret, fallbackRefreshToken string, force bool) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	m.tokenMu.Lock()
	defer m.tokenMu.Unlock()
	now := m.now().UTC()
	rec, found, err := m.readDriveTokenFile(dek, yandexDiskTokenSpec)
	if err != nil {
		return "", err
	}
	if found && rec.ClientID != clientID {
		found = false
		rec = driveTokenRecord{}
	}
	refreshToken := ""
	if found {
		refreshToken = rec.RefreshToken
	}
	if refreshToken == "" {
		refreshToken = fallbackRefreshToken
	}
	if refreshToken == "" {
		return "", ErrTargetAuth
	}
	if !force && found && rec.AccessToken != "" &&
		(rec.AccessTokenExpiresAt.IsZero() || now.Before(rec.AccessTokenExpiresAt.Add(-driveTokenRefreshSkew))) {
		return rec.AccessToken, nil
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	tokenURL := strings.TrimSpace(m.yandexDiskTokenURL)
	if tokenURL == "" {
		tokenURL = yandexDiskDefaultTokenURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: yandex disk token request", ErrTargetAuth)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := defaultDriveOAuthClient()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", newTargetTransportError(ctx.Err())
		}
		return "", newTargetTransportError(err)
	}
	parsed, err := readDriveTokenResponse(resp, client)
	if err != nil {
		return "", err
	}
	nextRefresh := parsed.RefreshToken
	if nextRefresh == "" {
		nextRefresh = refreshToken
	}
	expiresIn := parsed.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = driveTokenDefaultExpiresSeconds
	}
	next := driveTokenRecord{
		ClientID:             clientID,
		RefreshToken:         nextRefresh,
		AccessToken:          parsed.AccessToken,
		AccessTokenExpiresAt: now.Add(time.Duration(expiresIn) * time.Second),
	}
	if err := m.writeDriveTokenFile(dek, yandexDiskTokenSpec, next); err != nil {
		return "", err
	}
	return parsed.AccessToken, nil
}
