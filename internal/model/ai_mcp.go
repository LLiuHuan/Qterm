package model

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrInvalidAIMcpServer = errors.New("invalid ai mcp server")

func mcpValidationError(field, reason string) error {
	return &ValidationError{Field: field, Reason: reason, Err: ErrInvalidAIMcpServer}
}

const (
	AIMcpTransportStdio = "stdio"

	AIMcpTransportHTTP = "http"

	MaxAIMcpServers = 20

	MaxAIMcpNameLength        = 80
	MaxAIMcpIDLength          = 64
	MaxAIMcpCommandLength     = 512
	MaxAIMcpArgs              = 32
	MaxAIMcpArgLength         = 1024
	MaxAIMcpEnvVars           = 32
	MaxAIMcpEnvKeyLength      = 128
	MaxAIMcpEnvValueLength    = 4096
	MaxAIMcpHeaders           = 32
	MaxAIMcpHeaderNameLength  = 128
	MaxAIMcpHeaderValueLength = 8192
	MaxAIMcpURLLength         = 2048

	MaxAIMcpOAuthClientIDLength = 256
)

type AIMcpServer struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`

	OAuth bool `json:"oauth,omitempty"`

	OAuthClientID string `json:"oauthClientId,omitempty"`
	Enabled       bool   `json:"enabled"`
}

type AIMcpToolInfo struct {
	ServerID    string `json:"serverId,omitempty"`
	ServerName  string `json:"serverName,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ReadOnly    bool   `json:"readOnly,omitempty"`
	Destructive bool   `json:"destructive,omitempty"`
}

type AIMcpTestResult struct {
	ServerName      string          `json:"serverName"`
	ProtocolVersion string          `json:"protocolVersion,omitempty"`
	Tools           []AIMcpToolInfo `json:"tools"`
}

type AIMcpOAuthStart struct {
	AuthURL   string    `json:"authUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type AIMcpOAuthStatus struct {
	Authorized bool `json:"authorized"`
}

type AIMcpToolPolicy struct {
	ServerID string `json:"serverId"`
	Tool     string `json:"tool"`
	Policy   string `json:"policy"`
}

const (
	AIMcpToolPolicyAllow = "allow"

	AIMcpToolPolicyDeny = "deny"

	MaxAIMcpToolPolicies = 1000

	MaxAIMcpToolNameLength = 128
)

func NormalizeAIMcpToolPolicy(input AIMcpToolPolicy) (AIMcpToolPolicy, error) {
	serverID := strings.TrimSpace(input.ServerID)
	if serverID == "" {
		return AIMcpToolPolicy{}, mcpValidationError("serverId", "服务器 ID 不能为空")
	}
	if utf8.RuneCountInString(serverID) > MaxAIMcpIDLength || strings.ContainsAny(serverID, " \t\r\n") {
		return AIMcpToolPolicy{}, mcpValidationError("serverId", "服务器 ID 不合法")
	}
	tool := strings.TrimSpace(input.Tool)
	if tool == "" {
		return AIMcpToolPolicy{}, mcpValidationError("tool", "工具名不能为空")
	}
	if utf8.RuneCountInString(tool) > MaxAIMcpToolNameLength || strings.ContainsAny(tool, "\r\n\t") {
		return AIMcpToolPolicy{}, mcpValidationError("tool", "工具名不合法")
	}
	policy := strings.ToLower(strings.TrimSpace(input.Policy))
	if policy != AIMcpToolPolicyAllow && policy != AIMcpToolPolicyDeny {
		return AIMcpToolPolicy{}, mcpValidationError("policy", "策略只能是 allow 或 deny")
	}
	return AIMcpToolPolicy{ServerID: serverID, Tool: tool, Policy: policy}, nil
}

type AIExternalAgentAccess struct {
	Command         string `json:"command"`
	ClaudeReadWrite string `json:"claudeReadWrite"`
	ClaudeReadOnly  string `json:"claudeReadOnly"`
	JSONReadWrite   string `json:"jsonReadWrite"`
	JSONReadOnly    string `json:"jsonReadOnly"`
}

var (
	aiMcpIDPattern       = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	aiMcpEnvKeyPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	aiMcpHeaderNameRegex = regexp.MustCompile(`^[!#$%&'*+\-.^_` + "`" + `|~0-9A-Za-z]+$`)
)

func NormalizeAIMcpServer(input AIMcpServer) (AIMcpServer, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return AIMcpServer{}, mcpValidationError("name", "名称不能为空")
	}
	if !utf8.ValidString(name) {
		return AIMcpServer{}, mcpValidationError("name", "名称必须是合法的 UTF-8")
	}
	if utf8.RuneCountInString(name) > MaxAIMcpNameLength {
		return AIMcpServer{}, mcpValidationError("name", "名称过长")
	}
	if strings.ContainsAny(name, "\r\n\t") {
		return AIMcpServer{}, mcpValidationError("name", "名称不能包含换行或制表符")
	}

	id := strings.TrimSpace(input.ID)
	if id != "" && !aiMcpIDPattern.MatchString(id) {
		return AIMcpServer{}, mcpValidationError("id", "ID 只能包含字母、数字、下划线和短横线")
	}

	transport := strings.ToLower(strings.TrimSpace(input.Transport))
	if transport == "" {
		transport = AIMcpTransportStdio
	}

	normalized := AIMcpServer{
		ID:        id,
		Name:      name,
		Transport: transport,
		Enabled:   input.Enabled,
	}
	switch transport {
	case AIMcpTransportStdio:
		command := strings.TrimSpace(input.Command)
		if command == "" {
			return AIMcpServer{}, mcpValidationError("command", "启动命令不能为空")
		}
		if !utf8.ValidString(command) {
			return AIMcpServer{}, mcpValidationError("command", "启动命令必须是合法的 UTF-8")
		}
		if utf8.RuneCountInString(command) > MaxAIMcpCommandLength {
			return AIMcpServer{}, mcpValidationError("command", "启动命令过长")
		}
		if strings.ContainsAny(command, "\x00\r\n") {
			return AIMcpServer{}, mcpValidationError("command", "启动命令不能包含换行或控制字符")
		}
		args := make([]string, 0, len(input.Args))
		for _, raw := range input.Args {
			arg := strings.TrimSpace(raw)
			if arg == "" {
				continue
			}
			if !utf8.ValidString(arg) {
				return AIMcpServer{}, mcpValidationError("args", "参数必须是合法的 UTF-8")
			}
			if strings.ContainsAny(arg, "\x00") {
				return AIMcpServer{}, mcpValidationError("args", "参数不能包含控制字符")
			}
			if utf8.RuneCountInString(arg) > MaxAIMcpArgLength {
				return AIMcpServer{}, mcpValidationError("args", "单个参数过长")
			}
			args = append(args, arg)
			if len(args) > MaxAIMcpArgs {
				return AIMcpServer{}, mcpValidationError("args", "参数数量过多")
			}
		}
		env, err := normalizeAIMcpPairs("env", input.Env, aiMcpEnvKeyPattern, MaxAIMcpEnvVars, MaxAIMcpEnvValueLength, false)
		if err != nil {
			return AIMcpServer{}, err
		}
		normalized.Command = command
		if len(args) > 0 {
			normalized.Args = args
		}
		if len(env) > 0 {
			normalized.Env = env
		}
	case AIMcpTransportHTTP:
		rawURL := strings.TrimSpace(input.URL)
		if rawURL == "" {
			return AIMcpServer{}, mcpValidationError("url", "服务器地址不能为空")
		}
		if utf8.RuneCountInString(rawURL) > MaxAIMcpURLLength {
			return AIMcpServer{}, mcpValidationError("url", "服务器地址过长")
		}
		if strings.ContainsAny(rawURL, "\x00\r\n") {
			return AIMcpServer{}, mcpValidationError("url", "服务器地址不能包含换行或控制字符")
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Host == "" || parsed.Scheme == "" {
			return AIMcpServer{}, mcpValidationError("url", "服务器地址格式不正确")
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return AIMcpServer{}, mcpValidationError("url", "服务器地址只支持 http 或 https")
		}
		headers, err := normalizeAIMcpPairs("headers", input.Headers, aiMcpHeaderNameRegex, MaxAIMcpHeaders, MaxAIMcpHeaderValueLength, true)
		if err != nil {
			return AIMcpServer{}, err
		}
		if input.OAuth {
			clientID := strings.TrimSpace(input.OAuthClientID)
			if !utf8.ValidString(clientID) {
				return AIMcpServer{}, mcpValidationError("oauthClientId", "Client ID 必须是合法的 UTF-8")
			}
			if utf8.RuneCountInString(clientID) > MaxAIMcpOAuthClientIDLength {
				return AIMcpServer{}, mcpValidationError("oauthClientId", "Client ID 过长")
			}
			if strings.ContainsAny(clientID, "\x00\r\n") {
				return AIMcpServer{}, mcpValidationError("oauthClientId", "Client ID 不能包含换行或控制字符")
			}
			normalized.OAuth = true
			normalized.OAuthClientID = clientID
		}
		normalized.URL = rawURL
		if len(headers) > 0 {
			normalized.Headers = headers
		}
	default:
		return AIMcpServer{}, mcpValidationError("transport", "传输方式只能是 stdio 或 http")
	}
	return normalized, nil
}

func normalizeAIMcpPairs(field string, pairs map[string]string, keyPattern *regexp.Regexp, maxPairs, maxValueLength int, trimValues bool) (map[string]string, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	if len(pairs) > maxPairs {
		return nil, mcpValidationError(field, "条目数量过多")
	}
	out := make(map[string]string, len(pairs))
	for rawKey, rawValue := range pairs {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		if !utf8.ValidString(key) {
			return nil, mcpValidationError(field, "键必须是合法的 UTF-8")
		}
		if utf8.RuneCountInString(key) > MaxAIMcpEnvKeyLength {
			return nil, mcpValidationError(field, "键过长")
		}
		if field == "headers" {
			key = headerCanonicalName(key)
		}
		if !keyPattern.MatchString(key) {
			return nil, mcpValidationError(field, "键格式不正确")
		}
		value := rawValue
		if trimValues {
			value = strings.TrimSpace(value)
		}
		if !utf8.ValidString(value) {
			return nil, mcpValidationError(field, "值必须是合法的 UTF-8")
		}
		if strings.ContainsAny(value, "\x00\r\n") {
			return nil, mcpValidationError(field, "值不能包含换行或控制字符")
		}
		if utf8.RuneCountInString(value) > maxValueLength {
			return nil, mcpValidationError(field, "值过长")
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func headerCanonicalName(name string) string {
	parts := strings.Split(strings.TrimSpace(name), "-")
	for index, part := range parts {
		if part == "" {
			continue
		}
		parts[index] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
	}
	return strings.Join(parts, "-")
}

func ExternalAgentJSON(command string, args []string) string {
	doc := map[string]any{
		"mcpServers": map[string]any{
			"qterm": map[string]any{
				"command": command,
				"args":    args,
			},
		},
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return ""
	}
	return string(data)
}
