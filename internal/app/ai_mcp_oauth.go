package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"changeme/internal/errno"
	"changeme/internal/mcpclient"
	"changeme/internal/model"
	"changeme/internal/security"
)

const (
	aiMcpOAuthStoreFileName    = "ai-mcp-oauth.json"
	aiMcpOAuthStoreVersion     = 1
	aiMcpOAuthCipherDomain     = "ai-mcp-oauth"
	aiMcpOAuthRedirectURI      = "http://127.0.0.1:53682/oauth/callback"
	aiMcpOAuthPendingTTL       = 10 * time.Minute
	aiMcpOAuthNetworkTimeout   = 20 * time.Second
	aiMcpOAuthRefreshSkew      = 60 * time.Second
	aiMcpOAuthCallbackMaxBytes = 8 << 10
)

type aiMcpOAuthPending struct {
	state       string
	verifier    string
	redirectURI string
	client      mcpclient.OAuthClientCredentials
	metadata    mcpclient.OAuthServerMetadata
	expiresAt   time.Time
}

type aiMcpOAuthTokenFile struct {
	Version int               `json:"version"`
	Tokens  map[string]string `json:"tokens"`
}

func aiMcpOAuthErr(code errno.Code, key, detail string) error {
	return errno.New(code, key, detail)
}

func aiMcpOAuthNetworkDetail(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timed out"
	}
	return mcpSafeDetail(err)
}

func (s *Service) loadAIMcpOAuthServersForRun(ctx context.Context) []model.AIMcpServer {
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	return loadAIMcpServers(ctx, s.preferences)
}

func (s *Service) aiMcpOAuthTokenPath() string {
	if s == nil || s.security == nil || strings.TrimSpace(s.security.Root()) == "" {
		return ""
	}
	return filepath.Join(s.security.Root(), aiMcpOAuthStoreFileName)
}

func (s *Service) aiMcpOAuthCipher(ctx context.Context) (*security.PayloadCipher, error) {
	if s == nil || s.security == nil || strings.TrimSpace(s.security.Root()) == "" {
		return nil, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	key, err := s.security.DataKey(ctx)
	if err != nil {
		return nil, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	defer clear(key)
	codec, err := security.NewPayloadCipher(key)
	if err != nil {
		return nil, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	return codec, nil
}

func (s *Service) readAIMcpOAuthFileLocked() (aiMcpOAuthTokenFile, error) {
	file := aiMcpOAuthTokenFile{Version: aiMcpOAuthStoreVersion, Tokens: map[string]string{}}
	path := s.aiMcpOAuthTokenPath()
	if path == "" {
		return file, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return file, nil
	}
	if err != nil {
		return file, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	if err := json.Unmarshal(raw, &file); err != nil || file.Version != aiMcpOAuthStoreVersion {
		slog.Warn("ai mcp oauth token file is invalid; ignoring")
		return aiMcpOAuthTokenFile{Version: aiMcpOAuthStoreVersion, Tokens: map[string]string{}}, nil
	}
	if file.Tokens == nil {
		file.Tokens = map[string]string{}
	}
	return file, nil
}

func (s *Service) loadAIMcpOAuthTokensLocked(ctx context.Context) (map[string]mcpclient.OAuthToken, error) {
	file, err := s.readAIMcpOAuthFileLocked()
	if err != nil {
		return nil, err
	}
	out := make(map[string]mcpclient.OAuthToken, len(file.Tokens))
	if len(file.Tokens) == 0 {
		return out, nil
	}
	codec, err := s.aiMcpOAuthCipher(ctx)
	if err != nil {
		return nil, err
	}
	for serverID, encoded := range file.Tokens {
		sealed, decodeErr := base64.StdEncoding.DecodeString(encoded)
		if decodeErr != nil {
			continue
		}
		plain, openErr := codec.Open(aiMcpOAuthCipherDomain, serverID, sealed)
		if openErr != nil {
			continue
		}
		var token mcpclient.OAuthToken
		unmarshalErr := json.Unmarshal(plain, &token)
		clear(plain)
		if unmarshalErr != nil || strings.TrimSpace(token.AccessToken) == "" {
			continue
		}
		out[serverID] = token
	}
	return out, nil
}

func (s *Service) writeAIMcpOAuthFileLocked(file aiMcpOAuthTokenFile) error {
	path := s.aiMcpOAuthTokenPath()
	if path == "" {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	defer clear(raw)
	temp, err := os.CreateTemp(dir, ".ai-mcp-oauth-*")
	if err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	if _, err := temp.Write(raw); err != nil {
		_ = temp.Close()
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	if err := temp.Close(); err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	if err := os.Rename(tempName, path); err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	return nil
}

func (s *Service) saveAIMcpOAuthTokenLocked(ctx context.Context, serverID string, token mcpclient.OAuthToken) error {
	codec, err := s.aiMcpOAuthCipher(ctx)
	if err != nil {
		return err
	}
	plain, err := json.Marshal(token)
	if err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	defer clear(plain)
	sealed, err := codec.Seal(aiMcpOAuthCipherDomain, serverID, plain)
	if err != nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_store_failed", "")
	}
	file, err := s.readAIMcpOAuthFileLocked()
	if err != nil {
		return err
	}
	if file.Tokens == nil {
		file.Tokens = map[string]string{}
	}
	file.Tokens[serverID] = base64.StdEncoding.EncodeToString(sealed)
	return s.writeAIMcpOAuthFileLocked(file)
}

func (s *Service) deleteAIMcpOAuthTokenLocked(serverID string) error {
	file, err := s.readAIMcpOAuthFileLocked()
	if err != nil {
		return err
	}
	if _, ok := file.Tokens[serverID]; !ok {
		return nil
	}
	delete(file.Tokens, serverID)
	return s.writeAIMcpOAuthFileLocked(file)
}

func (s *Service) clearAIMcpOAuthForServer(serverID string) {
	if s == nil {
		return
	}
	s.aiMcpOAuthMu.Lock()
	defer s.aiMcpOAuthMu.Unlock()
	delete(s.aiMcpOAuthPending, serverID)
	if err := s.deleteAIMcpOAuthTokenLocked(serverID); err != nil {
		slog.Warn("ai mcp oauth token cleanup failed", "serverId", serverID)
	}
}

func (s *Service) AIMcpOAuthStart(serverID string) (model.AIMcpOAuthStart, error) {
	if s == nil {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.not_found", "")
	}
	servers := s.loadAIMcpOAuthServersForRun(context.Background())
	index := aiMcpServerIndexByID(servers, id)
	if index < 0 {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeNotFound, "ai.mcp.not_found", "")
	}
	server := servers[index]
	if !server.OAuth || !strings.EqualFold(server.Transport, model.AIMcpTransportHTTP) {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.oauth_not_configured", "")
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiMcpOAuthNetworkTimeout)
	defer cancel()
	metadata, err := mcpclient.DiscoverOAuth(ctx, server.URL)
	if err != nil {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeConnFailed, "ai.mcp.oauth_discovery_failed", aiMcpOAuthNetworkDetail(ctx, err))
	}
	client := mcpclient.OAuthClientCredentials{ClientID: strings.TrimSpace(server.OAuthClientID)}
	if client.ClientID == "" {
		registered, registerErr := mcpclient.RegisterOAuthClient(ctx, metadata, aiMcpOAuthRedirectURI)
		if registerErr != nil {
			return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeConnFailed, "ai.mcp.oauth_register_failed", aiMcpOAuthNetworkDetail(ctx, registerErr))
		}
		client = registered
	}
	state, err := mcpclient.GenerateOAuthState()
	if err != nil {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeUnknown, "ai.mcp.oauth_discovery_failed", "")
	}
	verifier, challenge, err := mcpclient.GenerateOAuthPKCE()
	if err != nil {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeUnknown, "ai.mcp.oauth_discovery_failed", "")
	}
	authURL, err := mcpclient.BuildOAuthAuthorizeURL(metadata, client.ClientID, aiMcpOAuthRedirectURI, state, challenge, metadata.ScopesSupported, metadata.Resource)
	if err != nil {
		return model.AIMcpOAuthStart{}, aiMcpOAuthErr(errno.CodeUnknown, "ai.mcp.oauth_discovery_failed", mcpSafeDetail(err))
	}
	expiresAt := time.Now().Add(aiMcpOAuthPendingTTL)
	s.aiMcpOAuthMu.Lock()
	if s.aiMcpOAuthPending == nil {
		s.aiMcpOAuthPending = map[string]*aiMcpOAuthPending{}
	}
	s.aiMcpOAuthPending[id] = &aiMcpOAuthPending{
		state:       state,
		verifier:    verifier,
		redirectURI: aiMcpOAuthRedirectURI,
		client:      client,
		metadata:    metadata,
		expiresAt:   expiresAt,
	}
	s.aiMcpOAuthMu.Unlock()
	return model.AIMcpOAuthStart{AuthURL: authURL, ExpiresAt: expiresAt}, nil
}

func (s *Service) AIMcpOAuthComplete(serverID, callback string) (model.AIMcpOAuthStatus, error) {
	if s == nil {
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.not_found", "")
	}
	if len(callback) > aiMcpOAuthCallbackMaxBytes {
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.oauth_callback_invalid", "")
	}
	s.aiMcpOAuthMu.Lock()
	defer s.aiMcpOAuthMu.Unlock()
	pending := s.aiMcpOAuthPending[id]
	if pending == nil {
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.oauth_not_started", "")
	}
	if time.Now().After(pending.expiresAt) {
		delete(s.aiMcpOAuthPending, id)
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeTimeout, "ai.mcp.oauth_not_started", "authorization request expired")
	}
	code, err := mcpclient.ParseOAuthCallback(callback, pending.state)
	if err != nil {

		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.oauth_callback_invalid", mcpSafeDetail(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiMcpOAuthNetworkTimeout)
	defer cancel()
	token, err := mcpclient.ExchangeOAuthCode(ctx, pending.metadata, pending.client, pending.redirectURI, code, pending.verifier)
	if err != nil {
		delete(s.aiMcpOAuthPending, id)
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeConnFailed, "ai.mcp.oauth_exchange_failed", aiMcpOAuthNetworkDetail(ctx, err))
	}
	if err := s.saveAIMcpOAuthTokenLocked(ctx, id, token); err != nil {
		delete(s.aiMcpOAuthPending, id)
		return model.AIMcpOAuthStatus{}, err
	}
	delete(s.aiMcpOAuthPending, id)
	return model.AIMcpOAuthStatus{Authorized: true}, nil
}

func (s *Service) AIMcpOAuthStatus(serverID string) (model.AIMcpOAuthStatus, error) {
	if s == nil {
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return model.AIMcpOAuthStatus{}, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.not_found", "")
	}
	s.aiMcpOAuthMu.Lock()
	defer s.aiMcpOAuthMu.Unlock()
	tokens, err := s.loadAIMcpOAuthTokensLocked(context.Background())
	if err != nil {
		return model.AIMcpOAuthStatus{}, err
	}
	token, ok := tokens[id]
	if !ok || strings.TrimSpace(token.AccessToken) == "" {
		return model.AIMcpOAuthStatus{Authorized: false}, nil
	}

	if !token.ExpiresAt.IsZero() && !time.Now().Before(token.ExpiresAt) && strings.TrimSpace(token.RefreshToken) == "" {
		return model.AIMcpOAuthStatus{Authorized: false}, nil
	}
	return model.AIMcpOAuthStatus{Authorized: true}, nil
}

func (s *Service) AIMcpOAuthDisconnect(serverID string) error {
	if s == nil {
		return aiMcpOAuthErr(errno.CodeStoreFailed, "ai.mcp.oauth_unavailable", "")
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.not_found", "")
	}
	s.aiMcpOAuthMu.Lock()
	defer s.aiMcpOAuthMu.Unlock()
	delete(s.aiMcpOAuthPending, id)
	return s.deleteAIMcpOAuthTokenLocked(id)
}

func (s *Service) aiMcpOAuthAccessTokenLocked(ctx context.Context, serverID string) (mcpclient.OAuthToken, error) {
	tokens, err := s.loadAIMcpOAuthTokensLocked(ctx)
	if err != nil {
		return mcpclient.OAuthToken{}, err
	}
	token, ok := tokens[serverID]
	if !ok || strings.TrimSpace(token.AccessToken) == "" {
		return mcpclient.OAuthToken{}, aiMcpOAuthErr(errno.CodePermissionDenied, "ai.mcp.oauth_required", "")
	}
	needsRefresh := !token.ExpiresAt.IsZero() && time.Now().Add(aiMcpOAuthRefreshSkew).After(token.ExpiresAt)
	if !needsRefresh {
		return token, nil
	}
	if strings.TrimSpace(token.RefreshToken) == "" {
		return mcpclient.OAuthToken{}, aiMcpOAuthErr(errno.CodePermissionDenied, "ai.mcp.oauth_required", "")
	}
	refreshCtx, cancel := context.WithTimeout(context.Background(), aiMcpOAuthNetworkTimeout)
	defer cancel()
	refreshed, refreshErr := mcpclient.RefreshOAuthToken(refreshCtx, token)
	if refreshErr != nil {
		return mcpclient.OAuthToken{}, aiMcpOAuthErr(errno.CodeConnFailed, "ai.mcp.oauth_refresh_failed", aiMcpOAuthNetworkDetail(refreshCtx, refreshErr))
	}
	if saveErr := s.saveAIMcpOAuthTokenLocked(refreshCtx, serverID, refreshed); saveErr != nil {
		return mcpclient.OAuthToken{}, saveErr
	}
	return refreshed, nil
}

func (s *Service) aiMcpConfigFor(ctx context.Context, server model.AIMcpServer) (mcpclient.Config, error) {
	cfg := aiMcpConfig(server)
	if !server.OAuth {
		return cfg, nil
	}
	if !strings.EqualFold(server.Transport, model.AIMcpTransportHTTP) || strings.TrimSpace(server.ID) == "" {
		return cfg, aiMcpOAuthErr(errno.CodeInvalidArg, "ai.mcp.oauth_required", "")
	}
	s.aiMcpOAuthMu.Lock()
	token, err := s.aiMcpOAuthAccessTokenLocked(ctx, server.ID)
	s.aiMcpOAuthMu.Unlock()
	if err != nil {
		return cfg, err
	}
	if cfg.Headers == nil {
		cfg.Headers = map[string]string{}
	}
	cfg.Headers["Authorization"] = "Bearer " + token.AccessToken
	return cfg, nil
}
