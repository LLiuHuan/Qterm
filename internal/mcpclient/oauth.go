package mcpclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	oauthBodyLimit = 256 << 10

	oauthMaxCallbackInput = 8 << 10

	oauthStateBytes = 32
)

var (
	ErrOAuth = errors.New("mcp oauth error")

	ErrOAuthRegistrationUnsupported = errors.New("mcp oauth dynamic client registration is not supported")
)

type OAuthServerMetadata struct {
	Issuer                string
	AuthorizationEndpoint string
	TokenEndpoint         string
	RegistrationEndpoint  string
	ScopesSupported       []string
	Resource              string
}

type OAuthClientCredentials struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret,omitempty"`
}

type OAuthToken struct {
	AccessToken   string    `json:"accessToken"`
	RefreshToken  string    `json:"refreshToken,omitempty"`
	TokenType     string    `json:"tokenType,omitempty"`
	Scope         string    `json:"scope,omitempty"`
	ExpiresAt     time.Time `json:"expiresAt,omitempty"`
	TokenEndpoint string    `json:"tokenEndpoint"`
	ClientID      string    `json:"clientId"`
	ClientSecret  string    `json:"clientSecret,omitempty"`
	Resource      string    `json:"resource,omitempty"`
}

type oauthProtectedResourceMetadata struct {
	Resource               string   `json:"resource"`
	AuthorizationServers   []string `json:"authorization_servers"`
	ScopesSupported        []string `json:"scopes_supported"`
	BearerMethodsSupported []string `json:"bearer_methods_supported"`
}

type oauthAuthorizationServerMetadata struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	ScopesSupported       []string `json:"scopes_supported"`
	CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
}

var oauthHTTPClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func GenerateOAuthPKCE() (verifier, challenge string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("%w: generate pkce: %v", ErrOAuth, err)
	}
	verifier = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func GenerateOAuthState() (string, error) {
	raw := make([]byte, oauthStateBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("%w: generate state: %v", ErrOAuth, err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func DiscoverOAuth(ctx context.Context, serverURL string) (OAuthServerMetadata, error) {
	base, err := parseOAuthHTTPURL(serverURL)
	if err != nil {
		return OAuthServerMetadata{}, fmt.Errorf("%w: invalid server url", ErrOAuth)
	}
	origin := base.Scheme + "://" + base.Host
	prmCandidates := make([]string, 0, 2)
	if base.Path != "" && base.Path != "/" {
		prmCandidates = append(prmCandidates, origin+"/.well-known/oauth-protected-resource"+base.EscapedPath())
	}
	prmCandidates = append(prmCandidates, origin+"/.well-known/oauth-protected-resource")

	var resource oauthProtectedResourceMetadata
	resourceFound := false
	for _, candidate := range prmCandidates {
		if err := oauthGetJSON(ctx, candidate, &resource); err == nil {
			resourceFound = true
			break
		}
	}
	if !resourceFound {
		return OAuthServerMetadata{}, fmt.Errorf("%w: protected resource metadata not available", ErrOAuth)
	}

	issuer := origin
	for _, raw := range resource.AuthorizationServers {
		if strings.TrimSpace(raw) != "" {
			issuer = strings.TrimRight(strings.TrimSpace(raw), "/")
			break
		}
	}
	issuerURL, err := parseOAuthHTTPURL(issuer)
	if err != nil {
		return OAuthServerMetadata{}, fmt.Errorf("%w: invalid authorization server", ErrOAuth)
	}
	issuerOrigin := issuerURL.Scheme + "://" + issuerURL.Host
	issuerPath := strings.TrimRight(issuerURL.EscapedPath(), "/")
	asCandidates := make([]string, 0, 4)
	if issuerPath != "" {
		asCandidates = append(asCandidates, issuerOrigin+"/.well-known/oauth-authorization-server"+issuerPath)
	}
	asCandidates = append(asCandidates,
		issuer+"/.well-known/oauth-authorization-server",
		issuerOrigin+"/.well-known/oauth-authorization-server",
		issuer+"/.well-known/openid-configuration",
	)

	var server oauthAuthorizationServerMetadata
	serverFound := false
	for _, candidate := range asCandidates {
		var current oauthAuthorizationServerMetadata
		if err := oauthGetJSON(ctx, candidate, &current); err != nil {
			continue
		}
		if current.AuthorizationEndpoint == "" || current.TokenEndpoint == "" {
			continue
		}
		server = current
		serverFound = true
		break
	}
	if !serverFound {
		return OAuthServerMetadata{}, fmt.Errorf("%w: authorization server metadata not available", ErrOAuth)
	}
	if _, err := parseOAuthHTTPURL(server.AuthorizationEndpoint); err != nil {
		return OAuthServerMetadata{}, fmt.Errorf("%w: invalid authorization endpoint", ErrOAuth)
	}
	if _, err := parseOAuthHTTPURL(server.TokenEndpoint); err != nil {
		return OAuthServerMetadata{}, fmt.Errorf("%w: invalid token endpoint", ErrOAuth)
	}
	if server.RegistrationEndpoint != "" {
		if _, err := parseOAuthHTTPURL(server.RegistrationEndpoint); err != nil {
			server.RegistrationEndpoint = ""
		}
	}

	if len(server.CodeChallengeMethods) > 0 {
		supportsS256 := false
		for _, method := range server.CodeChallengeMethods {
			if strings.EqualFold(strings.TrimSpace(method), "S256") {
				supportsS256 = true
				break
			}
		}
		if !supportsS256 {
			return OAuthServerMetadata{}, fmt.Errorf("%w: authorization server does not support PKCE S256", ErrOAuth)
		}
	}
	scopes := server.ScopesSupported
	if len(scopes) == 0 {
		scopes = resource.ScopesSupported
	}
	resourceValue := strings.TrimSpace(resource.Resource)
	if resourceValue == "" {
		resourceValue = serverURL
	}
	return OAuthServerMetadata{
		Issuer:                issuer,
		AuthorizationEndpoint: server.AuthorizationEndpoint,
		TokenEndpoint:         server.TokenEndpoint,
		RegistrationEndpoint:  server.RegistrationEndpoint,
		ScopesSupported:       append([]string(nil), scopes...),
		Resource:              resourceValue,
	}, nil
}

func RegisterOAuthClient(ctx context.Context, metadata OAuthServerMetadata, redirectURI string) (OAuthClientCredentials, error) {
	if metadata.RegistrationEndpoint == "" {
		return OAuthClientCredentials{}, ErrOAuthRegistrationUnsupported
	}
	payload := map[string]any{
		"client_name":                "Qterm",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return OAuthClientCredentials{}, fmt.Errorf("%w: encode registration", ErrOAuth)
	}
	raw, err := oauthDo(ctx, http.MethodPost, metadata.RegistrationEndpoint, "application/json", body)
	if err != nil {
		return OAuthClientCredentials{}, err
	}
	var response struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || strings.TrimSpace(response.ClientID) == "" {
		return OAuthClientCredentials{}, fmt.Errorf("%w: invalid client registration response", ErrOAuth)
	}
	return OAuthClientCredentials{
		ClientID:     strings.TrimSpace(response.ClientID),
		ClientSecret: strings.TrimSpace(response.ClientSecret),
	}, nil
}

func BuildOAuthAuthorizeURL(metadata OAuthServerMetadata, clientID, redirectURI, state, codeChallenge string, scopes []string, resource string) (string, error) {
	endpoint, err := url.Parse(metadata.AuthorizationEndpoint)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		return "", fmt.Errorf("%w: invalid authorization endpoint", ErrOAuth)
	}
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(redirectURI) == "" ||
		strings.TrimSpace(state) == "" || strings.TrimSpace(codeChallenge) == "" {
		return "", fmt.Errorf("%w: incomplete authorization request", ErrOAuth)
	}
	query := endpoint.Query()
	query.Set("response_type", "code")
	query.Set("client_id", clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("state", state)
	query.Set("code_challenge", codeChallenge)
	query.Set("code_challenge_method", "S256")
	if len(scopes) > 0 {
		query.Set("scope", strings.Join(scopes, " "))
	}
	if strings.TrimSpace(resource) != "" {
		query.Set("resource", resource)
	}
	endpoint.RawQuery = query.Encode()
	return endpoint.String(), nil
}

func ExchangeOAuthCode(ctx context.Context, metadata OAuthServerMetadata, client OAuthClientCredentials, redirectURI, code, codeVerifier string) (OAuthToken, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", client.ClientID)
	form.Set("code_verifier", codeVerifier)
	if metadata.Resource != "" {
		form.Set("resource", metadata.Resource)
	}
	if client.ClientSecret != "" {
		form.Set("client_secret", client.ClientSecret)
	}
	token, err := oauthTokenRequest(ctx, metadata.TokenEndpoint, form)
	if err != nil {
		return OAuthToken{}, err
	}
	token.TokenEndpoint = metadata.TokenEndpoint
	token.ClientID = client.ClientID
	token.ClientSecret = client.ClientSecret
	token.Resource = metadata.Resource
	return token, nil
}

func RefreshOAuthToken(ctx context.Context, token OAuthToken) (OAuthToken, error) {
	if strings.TrimSpace(token.RefreshToken) == "" {
		return OAuthToken{}, fmt.Errorf("%w: no refresh token", ErrOAuth)
	}
	if strings.TrimSpace(token.TokenEndpoint) == "" || strings.TrimSpace(token.ClientID) == "" {
		return OAuthToken{}, fmt.Errorf("%w: incomplete refresh context", ErrOAuth)
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", token.RefreshToken)
	form.Set("client_id", token.ClientID)
	if token.ClientSecret != "" {
		form.Set("client_secret", token.ClientSecret)
	}
	if token.Resource != "" {
		form.Set("resource", token.Resource)
	}
	refreshed, err := oauthTokenRequest(ctx, token.TokenEndpoint, form)
	if err != nil {
		return OAuthToken{}, err
	}
	refreshed.TokenEndpoint = token.TokenEndpoint
	refreshed.ClientID = token.ClientID
	refreshed.ClientSecret = token.ClientSecret
	refreshed.Resource = token.Resource
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = token.RefreshToken
	}
	if refreshed.Scope == "" {
		refreshed.Scope = token.Scope
	}
	return refreshed, nil
}

func ParseOAuthCallback(input, expectedState string) (string, error) {
	value := strings.TrimSpace(input)
	if value == "" {
		return "", fmt.Errorf("%w: empty callback", ErrOAuth)
	}
	if len(value) > oauthMaxCallbackInput {
		return "", fmt.Errorf("%w: callback is too long", ErrOAuth)
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return "", fmt.Errorf("%w: invalid callback url", ErrOAuth)
		}
		params := parsed.Query()
		if len(params) == 0 && parsed.Fragment != "" {
			params, _ = url.ParseQuery(parsed.Fragment)
		}
		if errCode := strings.TrimSpace(params.Get("error")); errCode != "" {
			description := strings.TrimSpace(params.Get("error_description"))
			if description == "" {
				description = errCode
			}
			return "", fmt.Errorf("%w: authorization was denied (%s)", ErrOAuth, safeOAuthText(description))
		}
		state := strings.TrimSpace(params.Get("state"))
		if state == "" || expectedState == "" || state != expectedState {
			return "", fmt.Errorf("%w: state mismatch", ErrOAuth)
		}
		code := strings.TrimSpace(params.Get("code"))
		if code == "" || !utf8.ValidString(code) || strings.ContainsAny(code, "\r\n\t ") {
			return "", fmt.Errorf("%w: authorization code is missing", ErrOAuth)
		}
		return code, nil
	}

	if !utf8.ValidString(value) || strings.ContainsAny(value, " \t\r\n\x00") {
		return "", fmt.Errorf("%w: authorization code is invalid", ErrOAuth)
	}
	return value, nil
}

func oauthTokenRequest(ctx context.Context, endpoint string, form url.Values) (OAuthToken, error) {
	raw, err := oauthDo(ctx, http.MethodPost, endpoint, "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return OAuthToken{}, err
	}
	var response struct {
		AccessToken  string          `json:"access_token"`
		TokenType    string          `json:"token_type"`
		RefreshToken string          `json:"refresh_token"`
		Scope        string          `json:"scope"`
		ExpiresIn    json.RawMessage `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return OAuthToken{}, fmt.Errorf("%w: invalid token response", ErrOAuth)
	}
	if strings.TrimSpace(response.AccessToken) == "" {
		return OAuthToken{}, fmt.Errorf("%w: token response has no access token", ErrOAuth)
	}
	tokenType := strings.TrimSpace(response.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}
	if !strings.EqualFold(tokenType, "Bearer") {
		return OAuthToken{}, fmt.Errorf("%w: unsupported token type", ErrOAuth)
	}
	token := OAuthToken{
		AccessToken:  response.AccessToken,
		RefreshToken: strings.TrimSpace(response.RefreshToken),
		TokenType:    "Bearer",
		Scope:        strings.TrimSpace(response.Scope),
	}
	if seconds := parseOAuthExpiresIn(response.ExpiresIn); seconds > 0 {
		token.ExpiresAt = time.Now().Add(time.Duration(seconds) * time.Second)
	}
	return token, nil
}

func parseOAuthExpiresIn(raw json.RawMessage) int64 {
	value := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if value == "" || value == "null" {
		return 0
	}
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds <= 0 {
		return 0
	}
	return seconds
}

func oauthGetJSON(ctx context.Context, endpoint string, target any) error {
	raw, err := oauthDo(ctx, http.MethodGet, endpoint, "", nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("%w: invalid metadata response", ErrOAuth)
	}
	return nil
}

func oauthDo(ctx context.Context, method, endpoint, contentType string, body []byte) ([]byte, error) {
	parsed, err := parseOAuthHTTPURL(endpoint)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid endpoint", ErrOAuth)
	}
	request, err := http.NewRequestWithContext(ctx, method, parsed.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: build request", ErrOAuth)
	}
	request.Header.Set("Accept", "application/json")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := oauthHTTPClient.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: request failed: %v", ErrOAuth, ctx.Err())
		}
		return nil, fmt.Errorf("%w: request failed", ErrOAuth)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, oauthBodyLimit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read response failed", ErrOAuth)
	}
	if len(raw) > oauthBodyLimit {
		return nil, fmt.Errorf("%w: response is too large", ErrOAuth)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: endpoint returned HTTP %d", ErrOAuth, response.StatusCode)
	}
	return raw, nil
}

func parseOAuthHTTPURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("%w: invalid url", ErrOAuth)
	}
	return parsed, nil
}

func safeOAuthText(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	if utf8.RuneCountInString(value) > 160 {
		runes := []rune(value)
		value = string(runes[:160]) + "…"
	}
	return value
}
