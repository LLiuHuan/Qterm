package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	oneDriveTokenFileName          = "onedrive-token.qbc"
	oneDriveDefaultAuthBase        = "https://login.microsoftonline.com/common/oauth2/v2.0"
	oneDriveAuthScope              = "Files.ReadWrite.AppFolder offline_access"
	oneDriveAuthRequestTimeout     = 30 * time.Second
	oneDriveMaxPendingAuth         = 16
	oneDriveAuthPendingRetention   = 15 * time.Minute
	oneDriveTokenRefreshSkew       = 2 * time.Minute
	oneDriveTokenResponseLimit     = 1 << 20
	formatOneDriveTokenRecord      = "qterm-backup-onedrive-token"
	labelOneDriveTokenRecord       = "qterm/backup/v1/local/onedrive-token"
	aadOneDriveTokenRecord         = "qterm/backup/v1/aad/onedrive-token"
	oneDriveDeviceCodeGrantType    = "urn:ietf:params:oauth:grant-type:device_code"
	oneDriveDefaultDeviceCodeScope = oneDriveAuthScope
)

const (
	OneDriveAuthStatusPending   = "pending"
	OneDriveAuthStatusSlowDown  = "slow_down"
	OneDriveAuthStatusCompleted = "completed"
	OneDriveAuthStatusDeclined  = "declined"
	OneDriveAuthStatusExpired   = "expired"
)

type OneDriveAuthChallenge struct {
	AuthID          string    `json:"authId"`
	UserCode        string    `json:"userCode"`
	VerificationURI string    `json:"verificationUri"`
	ExpiresAt       time.Time `json:"expiresAt"`
	IntervalSeconds int       `json:"intervalSeconds"`
	Message         string    `json:"message,omitempty"`
}

type OneDriveAuthPoll struct {
	AuthID          string `json:"authId"`
	Status          string `json:"status"`
	IntervalSeconds int    `json:"intervalSeconds"`
}

type oneDrivePendingAuth struct {
	mu              sync.Mutex
	AuthID          string
	ClientID        string
	DeviceCode      string
	IntervalSeconds int
	ExpiresAt       time.Time
	Status          string
	RefreshToken    string
	CompletedAt     time.Time
}

func WithOneDriveEndpoints(authBase, graphBase string) Option {
	return func(m *Manager) {
		if strings.TrimSpace(authBase) != "" {
			m.oneDriveAuthBase = strings.TrimRight(strings.TrimSpace(authBase), "/")
		}
		if strings.TrimSpace(graphBase) != "" {
			m.oneDriveGraphBase = strings.TrimRight(strings.TrimSpace(graphBase), "/")
		}
	}
}

func WithOneDriveUploadLimits(threshold, chunkSize int64) Option {
	return func(m *Manager) {
		if threshold > 0 {
			m.oneDriveUploadThreshold = threshold
		}
		if chunkSize > 0 && chunkSize%(320<<10) == 0 {
			m.oneDriveChunkSize = chunkSize
		}
	}
}

func WithOneDriveAuthClient(client *http.Client) Option {
	return func(m *Manager) {
		if client != nil {
			m.oneDriveAuthClient = client
		}
	}
}

func WithCloudStoreEndpoints(gistBase, giteeBase string) Option {
	return func(m *Manager) {
		if strings.TrimSpace(gistBase) != "" {
			m.gistBaseURL = strings.TrimRight(strings.TrimSpace(gistBase), "/")
		}
		if strings.TrimSpace(giteeBase) != "" {
			m.giteeBaseURL = strings.TrimRight(strings.TrimSpace(giteeBase), "/")
		}
	}
}

type oneDriveDeviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int64  `json:"expires_in"`
	Interval        int    `json:"interval"`
	Message         string `json:"message"`
}

type oneDriveTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

type oneDriveTokenRecord struct {
	ClientID             string    `json:"clientId"`
	RefreshToken         string    `json:"refreshToken"`
	AccessToken          string    `json:"accessToken,omitempty"`
	AccessTokenExpiresAt time.Time `json:"accessTokenExpiresAt,omitempty"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

func (m *Manager) oneDriveTokenPath() string {
	return filepath.Join(m.backupDir(), oneDriveTokenFileName)
}

func defaultOneDriveOAuthClient() *http.Client {
	return &http.Client{
		Timeout: oneDriveAuthRequestTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {

			return http.ErrUseLastResponse
		},
	}
}

func (m *Manager) oneDriveOAuthHTTPClient() *http.Client {
	if m.oneDriveAuthClient != nil {
		return m.oneDriveAuthClient
	}
	return defaultOneDriveOAuthClient()
}

func parseOneDriveAuthBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = oneDriveDefaultAuthBase
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, ErrInvalidInput
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, ErrInvalidInput
	}
	copyURL := *u
	copyURL.Path = strings.TrimRight(copyURL.Path, "/")
	copyURL.RawPath = ""
	return &copyURL, nil
}

func (m *Manager) oneDriveAuthEndpoint(suffix string) (string, error) {
	base, err := parseOneDriveAuthBaseURL(m.oneDriveAuthBase)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(base.String(), "/") + "/" + strings.TrimLeft(suffix, "/"), nil
}

func (m *Manager) oneDriveOAuthPost(ctx context.Context, endpoint string, form url.Values) (int, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, ErrInvalidInput
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := m.oneDriveOAuthHTTPClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, newTargetTransportError(ctx.Err())
		}
		return 0, nil, newTargetTransportError(err)
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, oneDriveTokenResponseLimit+1))
	if readErr != nil {
		if ctx.Err() != nil {
			return 0, nil, newTargetTransportError(ctx.Err())
		}
		return 0, nil, newTargetTransportError(readErr)
	}
	if len(data) > oneDriveTokenResponseLimit {
		return 0, nil, fmt.Errorf("%w: oneDrive authorization response", ErrTargetTransport)
	}
	return resp.StatusCode, data, nil
}

func mapOneDriveOAuthStatusError(status int) error {
	detail := "OAuth " + targetHTTPStatusDetail("", status)
	if status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500 {
		return withTargetDetail(fmt.Errorf("%w: oneDrive authorization status %d", ErrTargetTransport, status), detail)
	}
	return withTargetDetail(fmt.Errorf("%w: oneDrive authorization status %d", ErrTargetAuth, status), detail)
}

func parseOneDriveTokenResponse(status int, data []byte) (oneDriveTokenResponse, error) {
	var resp oneDriveTokenResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		if status >= 200 && status < 300 {
			return resp, fmt.Errorf("%w: oneDrive token response", ErrTargetTransport)
		}
		return resp, mapOneDriveOAuthStatusError(status)
	}
	return resp, nil
}

func oneDriveOAuthError(errName string) error {
	switch errName {
	case "temporarily_unavailable", "server_error":
		return withTargetDetail(fmt.Errorf("%w: oneDrive authorization", ErrTargetTransport), "OAuth server error")
	default:
		return fmt.Errorf("%w: oneDrive authorization", ErrTargetAuth)
	}
}

func (m *Manager) StartOneDriveAuth(ctx context.Context, clientID string) (OneDriveAuthChallenge, error) {
	challenge, err := m.startOneDriveAuth(ctx, clientID)
	if err != nil {
		return OneDriveAuthChallenge{}, classifyError(err)
	}
	return challenge, nil
}

func (m *Manager) startOneDriveAuth(ctx context.Context, clientID string) (OneDriveAuthChallenge, error) {
	if m == nil {
		return OneDriveAuthChallenge{}, ErrNotConfigured
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return OneDriveAuthChallenge{}, err
	}
	clientID = strings.TrimSpace(clientID)
	if !validOneDriveClientID(clientID) {
		return OneDriveAuthChallenge{}, ErrInvalidInput
	}
	endpoint, err := m.oneDriveAuthEndpoint("devicecode")
	if err != nil {
		return OneDriveAuthChallenge{}, err
	}
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("scope", oneDriveDefaultDeviceCodeScope)
	status, data, err := m.oneDriveOAuthPost(ctx, endpoint, form)
	if err != nil {
		return OneDriveAuthChallenge{}, err
	}
	if status < 200 || status >= 300 {
		var oauthErr oneDriveTokenResponse
		if json.Unmarshal(data, &oauthErr) == nil && oauthErr.Error != "" {
			return OneDriveAuthChallenge{}, oneDriveOAuthError(oauthErr.Error)
		}
		return OneDriveAuthChallenge{}, mapOneDriveOAuthStatusError(status)
	}
	var dc oneDriveDeviceCodeResponse
	if err := json.Unmarshal(data, &dc); err != nil {
		return OneDriveAuthChallenge{}, fmt.Errorf("%w: oneDrive device code response", ErrTargetTransport)
	}
	verificationURI := strings.TrimSpace(dc.VerificationURI)
	if verificationURI == "" {
		verificationURI = strings.TrimSpace(dc.VerificationURL)
	}
	if strings.TrimSpace(dc.DeviceCode) == "" || strings.TrimSpace(dc.UserCode) == "" || verificationURI == "" {
		return OneDriveAuthChallenge{}, fmt.Errorf("%w: oneDrive device code response", ErrTargetTransport)
	}
	if u, err := url.Parse(verificationURI); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return OneDriveAuthChallenge{}, fmt.Errorf("%w: oneDrive verification uri", ErrTargetTransport)
	}
	if dc.ExpiresIn <= 0 {
		dc.ExpiresIn = 900
	}
	if dc.Interval <= 0 {
		dc.Interval = 5
	}
	now := m.now().UTC()
	expiresAt := now.Add(time.Duration(dc.ExpiresIn) * time.Second)
	authID, err := randomOneDriveAuthID()
	if err != nil {
		return OneDriveAuthChallenge{}, fmt.Errorf("generate oneDrive auth id: %w", err)
	}
	pending := &oneDrivePendingAuth{
		AuthID:          authID,
		ClientID:        clientID,
		DeviceCode:      dc.DeviceCode,
		IntervalSeconds: dc.Interval,
		ExpiresAt:       expiresAt,
		Status:          OneDriveAuthStatusPending,
	}
	m.oneDriveAuthMu.Lock()
	m.purgeOneDriveAuthLocked(now)
	if m.oneDriveAuths == nil {
		m.oneDriveAuths = make(map[string]*oneDrivePendingAuth)
	}
	if len(m.oneDriveAuths) >= oneDriveMaxPendingAuth {
		m.oneDriveAuthMu.Unlock()
		return OneDriveAuthChallenge{}, ErrBusy
	}
	for m.oneDriveAuths[authID] != nil {
		authID, err = randomOneDriveAuthID()
		if err != nil {
			m.oneDriveAuthMu.Unlock()
			return OneDriveAuthChallenge{}, fmt.Errorf("generate oneDrive auth id: %w", err)
		}
		pending.AuthID = authID
	}
	m.oneDriveAuths[authID] = pending
	m.oneDriveAuthMu.Unlock()
	return OneDriveAuthChallenge{
		AuthID:          authID,
		UserCode:        strings.TrimSpace(dc.UserCode),
		VerificationURI: verificationURI,
		ExpiresAt:       expiresAt,
		IntervalSeconds: dc.Interval,
		Message:         dc.Message,
	}, nil
}

func randomOneDriveAuthID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func (m *Manager) purgeOneDriveAuthLocked(now time.Time) {
	for id, p := range m.oneDriveAuths {

		if p.ExpiresAt.Add(oneDriveAuthPendingRetention).Before(now) {
			delete(m.oneDriveAuths, id)
		}
	}
}

func (m *Manager) lookupOneDriveAuth(authID string) *oneDrivePendingAuth {
	m.oneDriveAuthMu.Lock()
	defer m.oneDriveAuthMu.Unlock()
	return m.oneDriveAuths[authID]
}

func (m *Manager) removeOneDriveAuth(authID string) {
	m.oneDriveAuthMu.Lock()
	delete(m.oneDriveAuths, authID)
	m.oneDriveAuthMu.Unlock()
}

func (m *Manager) PollOneDriveAuth(ctx context.Context, authID string) (OneDriveAuthPoll, error) {
	poll, err := m.pollOneDriveAuth(ctx, authID)
	if err != nil {
		return OneDriveAuthPoll{}, classifyError(err)
	}
	return poll, nil
}

func (m *Manager) pollOneDriveAuth(ctx context.Context, authID string) (OneDriveAuthPoll, error) {
	if m == nil {
		return OneDriveAuthPoll{}, ErrNotConfigured
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return OneDriveAuthPoll{}, err
	}
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return OneDriveAuthPoll{}, ErrInvalidInput
	}
	pending := m.lookupOneDriveAuth(authID)
	if pending == nil {
		return OneDriveAuthPoll{}, ErrInvalidInput
	}
	pending.mu.Lock()
	defer pending.mu.Unlock()

	if m.lookupOneDriveAuth(authID) != pending {
		return OneDriveAuthPoll{}, ErrInvalidInput
	}
	now := m.now().UTC()
	if !now.Before(pending.ExpiresAt) {
		pending.Status = OneDriveAuthStatusExpired
		return OneDriveAuthPoll{AuthID: authID, Status: OneDriveAuthStatusExpired, IntervalSeconds: pending.IntervalSeconds}, nil
	}
	switch pending.Status {
	case OneDriveAuthStatusCompleted, OneDriveAuthStatusDeclined, OneDriveAuthStatusExpired:
		return OneDriveAuthPoll{AuthID: authID, Status: pending.Status, IntervalSeconds: pending.IntervalSeconds}, nil
	}
	endpoint, err := m.oneDriveAuthEndpoint("token")
	if err != nil {
		return OneDriveAuthPoll{}, err
	}
	form := url.Values{}
	form.Set("grant_type", oneDriveDeviceCodeGrantType)
	form.Set("client_id", pending.ClientID)
	form.Set("device_code", pending.DeviceCode)
	status, data, err := m.oneDriveOAuthPost(ctx, endpoint, form)
	if err != nil {
		return OneDriveAuthPoll{}, err
	}
	resp, err := parseOneDriveTokenResponse(status, data)
	if err != nil {
		return OneDriveAuthPoll{}, err
	}
	if resp.Error != "" {
		switch resp.Error {
		case "authorization_pending":
			pending.Status = OneDriveAuthStatusPending
			return OneDriveAuthPoll{AuthID: authID, Status: OneDriveAuthStatusPending, IntervalSeconds: pending.IntervalSeconds}, nil
		case "slow_down":
			pending.IntervalSeconds += 5
			pending.Status = OneDriveAuthStatusSlowDown
			return OneDriveAuthPoll{AuthID: authID, Status: OneDriveAuthStatusSlowDown, IntervalSeconds: pending.IntervalSeconds}, nil
		case "authorization_declined", "access_denied":
			pending.Status = OneDriveAuthStatusDeclined
			return OneDriveAuthPoll{AuthID: authID, Status: OneDriveAuthStatusDeclined, IntervalSeconds: pending.IntervalSeconds}, nil
		case "expired_token":
			pending.Status = OneDriveAuthStatusExpired
			return OneDriveAuthPoll{AuthID: authID, Status: OneDriveAuthStatusExpired, IntervalSeconds: pending.IntervalSeconds}, nil
		default:
			return OneDriveAuthPoll{}, oneDriveOAuthError(resp.Error)
		}
	}
	if status < 200 || status >= 300 {
		return OneDriveAuthPoll{}, mapOneDriveOAuthStatusError(status)
	}
	if resp.RefreshToken == "" {

		m.removeOneDriveAuth(authID)
		return OneDriveAuthPoll{}, fmt.Errorf("%w: oneDrive token response", ErrTargetAuth)
	}
	if m.lookupOneDriveAuth(authID) != pending {
		return OneDriveAuthPoll{}, ErrInvalidInput
	}
	pending.RefreshToken = resp.RefreshToken
	pending.Status = OneDriveAuthStatusCompleted
	pending.CompletedAt = now
	return OneDriveAuthPoll{AuthID: authID, Status: OneDriveAuthStatusCompleted, IntervalSeconds: pending.IntervalSeconds}, nil
}

func (m *Manager) CancelOneDriveAuth(authID string) error {
	if err := m.cancelOneDriveAuth(authID); err != nil {
		return classifyError(err)
	}
	return nil
}

func (m *Manager) cancelOneDriveAuth(authID string) error {
	if m == nil {
		return ErrNotConfigured
	}
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return ErrInvalidInput
	}
	m.oneDriveAuthMu.Lock()
	defer m.oneDriveAuthMu.Unlock()
	if m.oneDriveAuths[authID] == nil {
		return ErrInvalidInput
	}
	delete(m.oneDriveAuths, authID)
	return nil
}

func (m *Manager) oneDriveCompletedAuthToken(authID, clientID string) (string, error) {
	pending := m.lookupOneDriveAuth(authID)
	if pending == nil {
		return "", ErrInvalidInput
	}
	pending.mu.Lock()
	defer pending.mu.Unlock()
	if m.lookupOneDriveAuth(authID) != pending {
		return "", ErrInvalidInput
	}
	now := m.now().UTC()
	if !now.Before(pending.ExpiresAt) || pending.Status != OneDriveAuthStatusCompleted || pending.RefreshToken == "" {
		return "", ErrInvalidInput
	}
	if clientID != "" && pending.ClientID != clientID {
		return "", ErrInvalidInput
	}
	return pending.RefreshToken, nil
}

func (m *Manager) readOneDriveTokenFile(dek []byte) (oneDriveTokenRecord, bool, error) {
	data, err := readPrivateFile(m.oneDriveTokenPath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return oneDriveTokenRecord{}, false, nil
		}
		return oneDriveTokenRecord{}, false, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	_, plain, err := openLocalRecord(dek, formatOneDriveTokenRecord, labelOneDriveTokenRecord, aadOneDriveTokenRecord, data, false)
	if err != nil {
		return oneDriveTokenRecord{}, false, ErrEnvelopeAuth
	}
	defer clear(plain)
	var rec oneDriveTokenRecord
	if err := json.Unmarshal(plain, &rec); err != nil {
		return oneDriveTokenRecord{}, false, ErrEnvelopeAuth
	}
	if rec.ClientID == "" || rec.RefreshToken == "" {
		return oneDriveTokenRecord{}, false, ErrEnvelopeAuth
	}
	return rec, true, nil
}

func (m *Manager) writeOneDriveTokenFile(dek []byte, rec oneDriveTokenRecord) error {
	rec.UpdatedAt = m.now().UTC()
	plain, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode oneDrive token record: %w", err)
	}
	defer clear(plain)
	sealed, err := sealLocalRecord(dek, formatOneDriveTokenRecord, labelOneDriveTokenRecord, aadOneDriveTokenRecord, "", plain)
	if err != nil {
		return err
	}
	defer clear(sealed)
	if err := writePrivateFile(m.oneDriveTokenPath(), sealed); err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	return nil
}

func (m *Manager) storeOneDriveRefreshToken(dek []byte, clientID, refreshToken string) error {
	existing, found, err := m.readOneDriveTokenFile(dek)
	if err != nil {
		return err
	}
	rec := oneDriveTokenRecord{ClientID: clientID, RefreshToken: refreshToken}
	if found && existing.ClientID == clientID && existing.RefreshToken == refreshToken {
		rec.AccessToken = existing.AccessToken
		rec.AccessTokenExpiresAt = existing.AccessTokenExpiresAt
	}
	return m.writeOneDriveTokenFile(dek, rec)
}

type oneDriveTokenFileBackup struct {
	path    string
	existed bool
	data    []byte
	mode    os.FileMode
}

func (m *Manager) backupOneDriveTokenFile() (oneDriveTokenFileBackup, error) {
	path := m.oneDriveTokenPath()
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return oneDriveTokenFileBackup{path: path}, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return oneDriveTokenFileBackup{}, fmt.Errorf("%w: onedrive token backup", ErrInvalidInput)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return oneDriveTokenFileBackup{}, fmt.Errorf("%w: onedrive token backup", ErrInvalidInput)
	}
	return oneDriveTokenFileBackup{path: path, existed: true, data: data, mode: info.Mode()}, nil
}

func (b oneDriveTokenFileBackup) restore() error {
	if !b.existed {
		if err := os.Remove(b.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: onedrive token rollback", ErrTargetRejected)
		}
		return nil
	}
	if err := writePrivateFile(b.path, b.data); err != nil {
		return fmt.Errorf("%w: onedrive token rollback", ErrTargetRejected)
	}
	if b.mode != 0 {
		_ = os.Chmod(b.path, b.mode.Perm())
	}
	return nil
}

func (m *Manager) oneDriveAccessToken(ctx context.Context, clientID, fallbackRefreshToken string, force bool) (string, error) {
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
	rec, found, err := m.readOneDriveTokenFile(dek)
	if err != nil {
		return "", err
	}
	if found && rec.ClientID != "" && rec.ClientID != clientID {

		found = false
		rec = oneDriveTokenRecord{}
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
	if !force && found && rec.AccessToken != "" && now.Before(rec.AccessTokenExpiresAt.Add(-oneDriveTokenRefreshSkew)) {
		return rec.AccessToken, nil
	}
	endpoint, err := m.oneDriveAuthEndpoint("token")
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", clientID)
	form.Set("refresh_token", refreshToken)
	form.Set("scope", oneDriveDefaultDeviceCodeScope)
	status, data, err := m.oneDriveOAuthPost(ctx, endpoint, form)
	if err != nil {
		return "", err
	}
	resp, err := parseOneDriveTokenResponse(status, data)
	if err != nil {
		return "", err
	}
	if resp.Error != "" {
		return "", oneDriveOAuthError(resp.Error)
	}
	if status < 200 || status >= 300 {
		return "", mapOneDriveOAuthStatusError(status)
	}
	if resp.AccessToken == "" {
		return "", fmt.Errorf("%w: oneDrive token response", ErrTargetAuth)
	}
	nextRefresh := resp.RefreshToken
	if nextRefresh == "" {
		nextRefresh = refreshToken
	}
	expiresIn := resp.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	next := oneDriveTokenRecord{
		ClientID:             clientID,
		RefreshToken:         nextRefresh,
		AccessToken:          resp.AccessToken,
		AccessTokenExpiresAt: now.Add(time.Duration(expiresIn) * time.Second),
	}

	if err := m.writeOneDriveTokenFile(dek, next); err != nil {
		return "", err
	}
	return resp.AccessToken, nil
}
