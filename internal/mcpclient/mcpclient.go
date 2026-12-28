package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	DefaultProtocolVersion = "2025-06-18"

	clientName    = "qterm"
	clientVersion = "0.2.0"

	maxMessageBytes = 4 << 20

	maxToolPages = 5
	maxTools     = 200

	maxResourcePages = 5
	maxResources     = 200
	maxPromptPages   = 5
	maxPrompts       = 200

	defaultCallTimeout = 60 * time.Second
)

var (
	ErrTransport = errors.New("mcp transport error")

	ErrProtocol = errors.New("mcp protocol error")

	ErrUnsupportedTransport = errors.New("unsupported mcp transport")

	ErrSessionExpired = errors.New("mcp session expired")
)

type Config struct {
	Transport string
	Command   string
	Args      []string
	Env       map[string]string
	URL       string
	Headers   map[string]string

	ReuseSession bool

	SessionKey string
}

type ToolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`

	ReadOnly    bool `json:"readOnly,omitempty"`
	Destructive bool `json:"destructive,omitempty"`
}

type ServerInfo struct {
	Name            string `json:"name"`
	Version         string `json:"version,omitempty"`
	ProtocolVersion string `json:"protocolVersion"`
}

type CallResult struct {
	Text string

	Structured json.RawMessage

	IsError bool
}

type RPCError struct {
	Code    int
	Message string
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("mcp error %d: %s", e.Code, e.Message)
}

type ResourceInfo struct {
	URI         string `json:"uri"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type ResourceTemplateInfo struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type ResourceResult struct {
	Text string
}

type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type PromptInfo struct {
	Name        string           `json:"name"`
	Title       string           `json:"title,omitempty"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

type PromptResult struct {
	Description string
	Text        string
}

func Inspect(ctx context.Context, cfg Config) (ServerInfo, []ToolInfo, error) {
	sess, err := newSession(ctx, cfg)
	if err != nil {
		return ServerInfo{}, nil, err
	}
	defer sess.close()
	tools, err := sess.listTools(ctx)
	if err != nil {
		return sess.info, nil, err
	}
	return sess.info, tools, nil
}

func Call(ctx context.Context, cfg Config, tool string, arguments json.RawMessage) (CallResult, error) {
	name := strings.TrimSpace(tool)
	if name == "" {
		return CallResult{}, fmt.Errorf("%w: tool name is empty", ErrProtocol)
	}
	if len(arguments) == 0 || string(bytes.TrimSpace(arguments)) == "null" {
		arguments = json.RawMessage(`{}`)
	}
	if !json.Valid(arguments) {
		return CallResult{}, fmt.Errorf("%w: arguments are not valid JSON", ErrProtocol)
	}
	sess, err := newSession(ctx, cfg)
	if err != nil {
		return CallResult{}, err
	}
	defer sess.close()
	return sess.callTool(ctx, name, arguments)
}

func ListResources(ctx context.Context, cfg Config) ([]ResourceInfo, []ResourceTemplateInfo, error) {
	sess, err := newSession(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	defer sess.close()
	resources, err := sess.listResources(ctx)
	if err != nil {
		return nil, nil, err
	}
	templates, err := sess.listResourceTemplates(ctx)
	if err != nil {
		return nil, nil, err
	}
	return resources, templates, nil
}

func ReadResource(ctx context.Context, cfg Config, uri string) (ResourceResult, error) {
	resourceURI := strings.TrimSpace(uri)
	if resourceURI == "" {
		return ResourceResult{}, fmt.Errorf("%w: resource uri is empty", ErrProtocol)
	}
	if len(resourceURI) > 2048 {
		return ResourceResult{}, fmt.Errorf("%w: resource uri is too long", ErrProtocol)
	}
	sess, err := newSession(ctx, cfg)
	if err != nil {
		return ResourceResult{}, err
	}
	defer sess.close()
	return sess.readResource(ctx, resourceURI)
}

func ListPrompts(ctx context.Context, cfg Config) ([]PromptInfo, error) {
	sess, err := newSession(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer sess.close()
	return sess.listPrompts(ctx)
}

func GetPrompt(ctx context.Context, cfg Config, name string, arguments map[string]string) (PromptResult, error) {
	promptName := strings.TrimSpace(name)
	if promptName == "" {
		return PromptResult{}, fmt.Errorf("%w: prompt name is empty", ErrProtocol)
	}
	if len(promptName) > 128 {
		return PromptResult{}, fmt.Errorf("%w: prompt name is too long", ErrProtocol)
	}
	sess, err := newSession(ctx, cfg)
	if err != nil {
		return PromptResult{}, err
	}
	defer sess.close()
	return sess.getPrompt(ctx, promptName, arguments)
}

func isMethodNotFound(err error) bool {
	var rpcErr *RPCError
	return errors.As(err, &rpcErr) && rpcErr.Code == -32601
}

type transport interface {
	request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	setProtocolVersion(version string)
	close() error
}

type session struct {
	tr     transport
	nextID int64
	info   ServerInfo
	shared *sharedHTTPSession
}

func newSession(ctx context.Context, cfg Config) (*session, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultCallTimeout)
		defer cancel()
	}
	transportKind := strings.ToLower(strings.TrimSpace(cfg.Transport))
	if transportKind == "http" && cfg.ReuseSession {
		return acquireSharedHTTPSession(ctx, cfg)
	}
	var tr transport
	var err error
	switch transportKind {
	case "", "stdio":
		tr, err = startStdio(ctx, cfg)
	case "http":
		tr = newHTTPTransport(cfg)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedTransport, transportKind)
	}
	if err != nil {
		return nil, err
	}
	sess := &session{tr: tr}
	if err := sess.initialize(ctx); err != nil {
		_ = tr.close()
		return nil, err
	}
	return sess, nil
}

const sharedSessionIdleTTL = 5 * time.Minute

var (
	sharedSessionsMu sync.Mutex
	sharedSessions   = map[string]*sharedHTTPSession{}
)

type sharedHTTPSession struct {
	mu       sync.Mutex
	tr       *httpTransport
	info     ServerInfo
	ready    bool
	lastUsed time.Time
}

func sharedSessionCacheKey(cfg Config) string {
	payload, _ := json.Marshal(struct {
		Transport string
		Command   string
		Args      []string
		Env       map[string]string
		URL       string
		Headers   map[string]string
	}{
		Transport: strings.ToLower(strings.TrimSpace(cfg.Transport)),
		Command:   cfg.Command,
		Args:      cfg.Args,
		Env:       cfg.Env,
		URL:       cfg.URL,
		Headers:   cfg.Headers,
	})
	return cfg.SessionKey + ":" + fmt.Sprintf("%x", sha256.Sum256(payload))
}

func acquireSharedHTTPSession(ctx context.Context, cfg Config) (*session, error) {
	key := sharedSessionCacheKey(cfg)
	sharedSessionsMu.Lock()
	entry := sharedSessions[key]
	if entry == nil {
		entry = &sharedHTTPSession{}
		sharedSessions[key] = entry
	}
	sharedSessionsMu.Unlock()

	entry.mu.Lock()
	if entry.ready && time.Since(entry.lastUsed) > sharedSessionIdleTTL {
		_ = entry.tr.close()
		entry.tr = nil
		entry.ready = false
	}
	if !entry.ready {
		tr := newHTTPTransport(cfg)
		s := &session{tr: tr}
		if err := s.initialize(ctx); err != nil {
			_ = tr.close()
			entry.mu.Unlock()
			return nil, err
		}
		entry.tr = tr
		entry.info = s.info
		entry.ready = true
		tr.onSessionExpired = func() {
			if entry.ready && entry.tr == tr {
				entry.ready = false
				entry.tr = nil
			}
		}
	}
	entry.lastUsed = time.Now()

	return &session{tr: entry.tr, info: entry.info, shared: entry}, nil
}

func (e *sharedHTTPSession) release() {
	e.lastUsed = time.Now()
	e.mu.Unlock()
}

func (s *session) close() {
	if s != nil && s.shared != nil {
		s.shared.release()
		s.shared = nil
		return
	}
	if s == nil || s.tr == nil {
		return
	}
	_ = s.tr.close()
}

func (s *session) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	s.nextID++
	return s.tr.request(ctx, s.nextID, method, params)
}

func (s *session) initialize(ctx context.Context) error {
	params := map[string]any{
		"protocolVersion": DefaultProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    clientName,
			"version": clientVersion,
		},
	}
	raw, err := s.request(ctx, "initialize", params)
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	var result struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("%w: invalid initialize result", ErrProtocol)
	}
	version := strings.TrimSpace(result.ProtocolVersion)
	if version == "" {
		return fmt.Errorf("%w: server did not negotiate a protocol version", ErrProtocol)
	}
	if len(version) > 64 {
		return fmt.Errorf("%w: protocol version too long", ErrProtocol)
	}
	s.tr.setProtocolVersion(version)
	s.info = ServerInfo{
		Name:            sanitizeShort(result.ServerInfo.Name),
		Version:         sanitizeShort(result.ServerInfo.Version),
		ProtocolVersion: version,
	}
	if err := s.tr.notify(ctx, "notifications/initialized", nil); err != nil {
		return fmt.Errorf("notifications/initialized: %w", err)
	}
	return nil
}

func (s *session) listTools(ctx context.Context) ([]ToolInfo, error) {
	all := make([]ToolInfo, 0, 16)
	seen := make(map[string]struct{}, 16)
	cursor := ""
	for page := 0; page < maxToolPages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.request(ctx, "tools/list", params)
		if err != nil {
			return nil, fmt.Errorf("tools/list: %w", err)
		}
		var result struct {
			Tools []struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				InputSchema json.RawMessage `json:"inputSchema"`
				Annotations *struct {
					ReadOnlyHint    *bool `json:"readOnlyHint"`
					DestructiveHint *bool `json:"destructiveHint"`
				} `json:"annotations"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: invalid tools/list result", ErrProtocol)
		}
		for _, item := range result.Tools {
			name := strings.TrimSpace(item.Name)
			if name == "" {
				continue
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			info := ToolInfo{
				Name:        name,
				Description: strings.TrimSpace(item.Description),
			}
			if len(item.InputSchema) > 0 && string(bytes.TrimSpace(item.InputSchema)) != "null" {
				info.InputSchema = append(json.RawMessage(nil), item.InputSchema...)
			} else {
				info.InputSchema = json.RawMessage(`{"type":"object"}`)
			}
			if item.Annotations != nil {
				if item.Annotations.ReadOnlyHint != nil {
					info.ReadOnly = *item.Annotations.ReadOnlyHint
				}
				if item.Annotations.DestructiveHint != nil {
					info.Destructive = *item.Annotations.DestructiveHint
				}
			}
			all = append(all, info)
			if len(all) >= maxTools {
				return all, nil
			}
		}
		cursor = strings.TrimSpace(result.NextCursor)
		if cursor == "" {
			break
		}
	}
	return all, nil
}

func (s *session) callTool(ctx context.Context, name string, arguments json.RawMessage) (CallResult, error) {
	raw, err := s.request(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": arguments,
	})
	if err != nil {
		return CallResult{}, fmt.Errorf("tools/call: %w", err)
	}
	var result struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			URI      string `json:"uri"`
			MimeType string `json:"mimeType"`
			Resource *struct {
				URI      string `json:"uri"`
				MimeType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"resource"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return CallResult{}, fmt.Errorf("%w: invalid tools/call result", ErrProtocol)
	}
	parts := make([]string, 0, len(result.Content))
	for _, block := range result.Content {
		switch strings.ToLower(block.Type) {
		case "text":
			if block.Text != "" {
				parts = append(parts, block.Text)
			}
		case "resource":
			if block.Resource != nil {
				if block.Resource.Text != "" {
					parts = append(parts, block.Resource.Text)
				} else if block.Resource.URI != "" {
					parts = append(parts, fmt.Sprintf("[resource: %s]", block.Resource.URI))
				}
			} else if block.URI != "" {
				parts = append(parts, fmt.Sprintf("[resource: %s]", block.URI))
			}
		case "image", "audio":
			if block.MimeType != "" {
				parts = append(parts, fmt.Sprintf("[%s: %s]", block.Type, block.MimeType))
			} else {
				parts = append(parts, fmt.Sprintf("[%s]", block.Type))
			}
		}
	}
	out := CallResult{
		Text:    strings.Join(parts, "\n"),
		IsError: result.IsError,
	}
	if len(result.StructuredContent) > 0 && string(bytes.TrimSpace(result.StructuredContent)) != "null" {
		out.Structured = append(json.RawMessage(nil), result.StructuredContent...)
	}
	return out, nil
}

func (s *session) listResources(ctx context.Context) ([]ResourceInfo, error) {
	all := make([]ResourceInfo, 0, 16)
	seen := make(map[string]struct{}, 16)
	cursor := ""
	for page := 0; page < maxResourcePages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.request(ctx, "resources/list", params)
		if err != nil {
			if isMethodNotFound(err) {
				return all, nil
			}
			return nil, fmt.Errorf("resources/list: %w", err)
		}
		var result struct {
			Resources []struct {
				URI         string `json:"uri"`
				Name        string `json:"name"`
				Title       string `json:"title"`
				Description string `json:"description"`
				MimeType    string `json:"mimeType"`
			} `json:"resources"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: invalid resources/list result", ErrProtocol)
		}
		for _, item := range result.Resources {
			uri := strings.TrimSpace(item.URI)
			if uri == "" {
				continue
			}
			if _, dup := seen[uri]; dup {
				continue
			}
			seen[uri] = struct{}{}
			all = append(all, ResourceInfo{
				URI:         uri,
				Name:        strings.TrimSpace(item.Name),
				Title:       strings.TrimSpace(item.Title),
				Description: strings.TrimSpace(item.Description),
				MimeType:    strings.TrimSpace(item.MimeType),
			})
			if len(all) >= maxResources {
				return all, nil
			}
		}
		cursor = strings.TrimSpace(result.NextCursor)
		if cursor == "" {
			break
		}
	}
	return all, nil
}

func (s *session) listResourceTemplates(ctx context.Context) ([]ResourceTemplateInfo, error) {
	all := make([]ResourceTemplateInfo, 0, 8)
	seen := make(map[string]struct{}, 8)
	cursor := ""
	for page := 0; page < maxResourcePages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.request(ctx, "resources/templates/list", params)
		if err != nil {
			if isMethodNotFound(err) {
				return all, nil
			}
			return nil, fmt.Errorf("resources/templates/list: %w", err)
		}
		var result struct {
			ResourceTemplates []struct {
				URITemplate string `json:"uriTemplate"`
				Name        string `json:"name"`
				Title       string `json:"title"`
				Description string `json:"description"`
				MimeType    string `json:"mimeType"`
			} `json:"resourceTemplates"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: invalid resources/templates/list result", ErrProtocol)
		}
		for _, item := range result.ResourceTemplates {
			template := strings.TrimSpace(item.URITemplate)
			if template == "" {
				continue
			}
			if _, dup := seen[template]; dup {
				continue
			}
			seen[template] = struct{}{}
			all = append(all, ResourceTemplateInfo{
				URITemplate: template,
				Name:        strings.TrimSpace(item.Name),
				Title:       strings.TrimSpace(item.Title),
				Description: strings.TrimSpace(item.Description),
				MimeType:    strings.TrimSpace(item.MimeType),
			})
			if len(all) >= maxResources {
				return all, nil
			}
		}
		cursor = strings.TrimSpace(result.NextCursor)
		if cursor == "" {
			break
		}
	}
	return all, nil
}

func (s *session) readResource(ctx context.Context, uri string) (ResourceResult, error) {
	raw, err := s.request(ctx, "resources/read", map[string]any{"uri": uri})
	if err != nil {
		return ResourceResult{}, fmt.Errorf("resources/read: %w", err)
	}
	var result struct {
		Contents []struct {
			URI      string `json:"uri"`
			MimeType string `json:"mimeType"`
			Text     string `json:"text"`
			Blob     string `json:"blob"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return ResourceResult{}, fmt.Errorf("%w: invalid resources/read result", ErrProtocol)
	}
	parts := make([]string, 0, len(result.Contents))
	for _, item := range result.Contents {
		switch {
		case item.Text != "":
			parts = append(parts, item.Text)
		case item.Blob != "":
			if item.MimeType != "" {
				parts = append(parts, fmt.Sprintf("[binary resource: %s]", item.MimeType))
			} else {
				parts = append(parts, "[binary resource]")
			}
		case strings.TrimSpace(item.URI) != "":
			parts = append(parts, fmt.Sprintf("[resource: %s]", strings.TrimSpace(item.URI)))
		}
	}
	return ResourceResult{Text: strings.Join(parts, "\n")}, nil
}

func (s *session) listPrompts(ctx context.Context) ([]PromptInfo, error) {
	all := make([]PromptInfo, 0, 8)
	seen := make(map[string]struct{}, 8)
	cursor := ""
	for page := 0; page < maxPromptPages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.request(ctx, "prompts/list", params)
		if err != nil {
			if isMethodNotFound(err) {
				return all, nil
			}
			return nil, fmt.Errorf("prompts/list: %w", err)
		}
		var result struct {
			Prompts []struct {
				Name        string `json:"name"`
				Title       string `json:"title"`
				Description string `json:"description"`
				Arguments   []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					Required    bool   `json:"required"`
				} `json:"arguments"`
			} `json:"prompts"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: invalid prompts/list result", ErrProtocol)
		}
		for _, item := range result.Prompts {
			name := strings.TrimSpace(item.Name)
			if name == "" {
				continue
			}
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			info := PromptInfo{
				Name:        name,
				Title:       strings.TrimSpace(item.Title),
				Description: strings.TrimSpace(item.Description),
			}
			for _, arg := range item.Arguments {
				argName := strings.TrimSpace(arg.Name)
				if argName == "" {
					continue
				}
				info.Arguments = append(info.Arguments, PromptArgument{
					Name:        argName,
					Description: strings.TrimSpace(arg.Description),
					Required:    arg.Required,
				})
			}
			all = append(all, info)
			if len(all) >= maxPrompts {
				return all, nil
			}
		}
		cursor = strings.TrimSpace(result.NextCursor)
		if cursor == "" {
			break
		}
	}
	return all, nil
}

func (s *session) getPrompt(ctx context.Context, name string, arguments map[string]string) (PromptResult, error) {
	params := map[string]any{"name": name}
	if len(arguments) > 0 {
		params["arguments"] = arguments
	}
	raw, err := s.request(ctx, "prompts/get", params)
	if err != nil {
		return PromptResult{}, fmt.Errorf("prompts/get: %w", err)
	}
	var result struct {
		Description string `json:"description"`
		Messages    []struct {
			Role    string `json:"role"`
			Content struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				MimeType string `json:"mimeType"`
				Resource *struct {
					URI      string `json:"uri"`
					MimeType string `json:"mimeType"`
					Text     string `json:"text"`
				} `json:"resource"`
				URI string `json:"uri"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return PromptResult{}, fmt.Errorf("%w: invalid prompts/get result", ErrProtocol)
	}
	parts := make([]string, 0, len(result.Messages))
	for _, msg := range result.Messages {
		block := msg.Content
		switch strings.ToLower(block.Type) {
		case "text":
			if block.Text != "" {
				parts = append(parts, block.Text)
			}
		case "image", "audio":
			if block.MimeType != "" {
				parts = append(parts, fmt.Sprintf("[%s: %s]", block.Type, block.MimeType))
			} else {
				parts = append(parts, fmt.Sprintf("[%s]", block.Type))
			}
		case "resource":
			switch {
			case block.Resource != nil && block.Resource.Text != "":
				parts = append(parts, block.Resource.Text)
			case block.Resource != nil && block.Resource.URI != "":
				parts = append(parts, fmt.Sprintf("[resource: %s]", block.Resource.URI))
			case block.URI != "":
				parts = append(parts, fmt.Sprintf("[resource: %s]", block.URI))
			}
		}
	}
	return PromptResult{
		Description: strings.TrimSpace(result.Description),
		Text:        strings.Join(parts, "\n"),
	}, nil
}

type stdioTransport struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	ctx    context.Context
	cancel context.CancelFunc

	closeOnce sync.Once
	waitOnce  sync.Once
	waitErr   error
}

func startStdio(ctx context.Context, cfg Config) (*stdioTransport, error) {
	command := strings.TrimSpace(cfg.Command)
	if command == "" {
		return nil, fmt.Errorf("%w: stdio transport requires a command", ErrProtocol)
	}
	runCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(runCtx, command, cfg.Args...)
	env := os.Environ()
	if len(cfg.Env) > 0 {
		keys := make([]string, 0, len(cfg.Env))
		for key := range cfg.Env {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			env = append(env, key+"="+cfg.Env[key])
		}
	}
	cmd.Env = env

	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: stdin pipe: %v", ErrTransport, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("%w: stdout pipe: %v", ErrTransport, err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("%w: start server: %v", ErrTransport, err)
	}
	return &stdioTransport{
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 64<<10),
		ctx:    runCtx,
		cancel: cancel,
	}, nil
}

func (t *stdioTransport) setProtocolVersion(string) {}

func (t *stdioTransport) close() error {
	t.closeOnce.Do(func() {
		_ = t.stdin.Close()
		t.cancel()
		t.waitOnce.Do(func() {
			t.waitErr = t.cmd.Wait()
		})
	})
	return nil
}

func (t *stdioTransport) request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	line, err := encodeRequest(id, method, params)
	if err != nil {
		return nil, err
	}
	if _, err := t.stdin.Write(append(line, '\n')); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("%w: write request: %v", ErrTransport, err)
	}
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		raw, err := readLineLimited(t.reader, maxMessageBytes)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("%w: server closed the connection", ErrTransport)
			}
			if errors.Is(err, ErrProtocol) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: read response: %v", ErrTransport, err)
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		result, matched, serverRequestID, err := parseMessage(raw, id)
		if err != nil {
			return nil, err
		}
		if matched {
			return result, nil
		}
		if serverRequestID != nil {

			reply := map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(serverRequestID),
				"error": map[string]any{
					"code":    -32601,
					"message": "method not supported by client",
				},
			}
			if data, marshalErr := json.Marshal(reply); marshalErr == nil {
				_, _ = t.stdin.Write(append(data, '\n'))
			}
		}
	}
}

func (t *stdioTransport) notify(ctx context.Context, method string, params any) error {
	line, err := encodeNotification(method, params)
	if err != nil {
		return err
	}
	if _, err := t.stdin.Write(append(line, '\n')); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("%w: write notification: %v", ErrTransport, err)
	}
	return nil
}

type httpTransport struct {
	cfg             Config
	client          *http.Client
	protocolVersion string
	sessionID       string

	onSessionExpired func()
}

func newHTTPTransport(cfg Config) *httpTransport {
	return &httpTransport{
		cfg: cfg,
		client: &http.Client{

			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (t *httpTransport) setProtocolVersion(version string) {
	t.protocolVersion = version
}

func (t *httpTransport) close() error { return nil }

func (t *httpTransport) request(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	body, err := encodeRequest(id, method, params)
	if err != nil {
		return nil, err
	}
	resp, err := t.post(ctx, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusNotFound && t.sessionID != "" {
			if t.onSessionExpired != nil {
				t.onSessionExpired()
			}
			return nil, fmt.Errorf("%w: http 404", ErrSessionExpired)
		}
		return nil, fmt.Errorf("%w: http status %d", ErrTransport, resp.StatusCode)
	}
	if value := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); value != "" {
		t.sessionID = value
	}
	mediaType := ""
	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, _ = mime.ParseMediaType(contentType)
	}
	if strings.EqualFold(mediaType, "text/event-stream") {
		return readSSEResponse(resp.Body, id)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMessageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read response: %v", ErrTransport, err)
	}
	if len(raw) > maxMessageBytes {
		return nil, fmt.Errorf("%w: response too large", ErrProtocol)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("%w: empty response", ErrProtocol)
	}
	result, matched, _, err := parseMessage(raw, id)
	if err != nil {
		return nil, err
	}
	if !matched {
		return nil, fmt.Errorf("%w: response id does not match request", ErrProtocol)
	}
	return result, nil
}

func (t *httpTransport) notify(ctx context.Context, method string, params any) error {
	body, err := encodeNotification(method, params)
	if err != nil {
		return err
	}
	resp, err := t.post(ctx, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: http status %d", ErrTransport, resp.StatusCode)
	}
	if value := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); value != "" {
		t.sessionID = value
	}
	return nil
}

func (t *httpTransport) post(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrTransport, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for key, value := range t.cfg.Headers {
		req.Header.Set(key, value)
	}
	if t.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", t.sessionID)
	}
	if t.protocolVersion != "" {
		req.Header.Set("MCP-Protocol-Version", t.protocolVersion)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("%w: http request failed", ErrTransport)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("%w: redirects are not allowed (http %d)", ErrTransport, resp.StatusCode)
	}
	return resp, nil
}

func readSSEResponse(body io.Reader, id int64) (json.RawMessage, error) {
	reader := bufio.NewReaderSize(body, 64<<10)
	total := 0
	var dataLines []string
	for {
		line, err := readLineLimited(reader, maxMessageBytes)
		if len(line) > 0 {
			total += len(line) + 1
			if total > maxMessageBytes {
				return nil, fmt.Errorf("%w: response too large", ErrProtocol)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(dataLines) > 0 {
					if result, done, eventErr := handleSSEData(dataLines, id); done {
						return result, eventErr
					}
				}
				return nil, fmt.Errorf("%w: event stream ended without response", ErrProtocol)
			}
			if errors.Is(err, ErrProtocol) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: read event stream: %v", ErrTransport, err)
		}
		text := string(line)
		if text == "" {
			if len(dataLines) == 0 {
				continue
			}
			result, done, eventErr := handleSSEData(dataLines, id)
			if done {
				return result, eventErr
			}
			dataLines = dataLines[:0]
			continue
		}
		if strings.HasPrefix(text, ":") {
			continue
		}
		field, value, found := strings.Cut(text, ":")
		if !found {
			field, value = text, ""
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "data":
			dataLines = append(dataLines, value)
		case "event", "id", "retry":

		}
	}
}

func handleSSEData(dataLines []string, id int64) (json.RawMessage, bool, error) {
	data := strings.Join(dataLines, "\n")
	if strings.TrimSpace(data) == "" {
		return nil, false, nil
	}
	result, matched, _, err := parseMessage([]byte(data), id)
	if err != nil {
		return nil, true, err
	}
	if matched {
		return result, true, nil
	}
	return nil, false, nil
}

type rpcErrorPayload struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func encodeRequest(id int64, method string, params any) ([]byte, error) {
	req := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("%w: encode request", ErrProtocol)
	}
	return data, nil
}

func encodeNotification(method string, params any) ([]byte, error) {
	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		req["params"] = params
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("%w: encode notification", ErrProtocol)
	}
	return data, nil
}

func parseMessage(raw []byte, expectedID int64) (json.RawMessage, bool, json.RawMessage, error) {
	var msg struct {
		JSONRPC string           `json:"jsonrpc"`
		ID      json.RawMessage  `json:"id"`
		Method  string           `json:"method"`
		Result  json.RawMessage  `json:"result"`
		Error   *rpcErrorPayload `json:"error"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, false, nil, fmt.Errorf("%w: invalid JSON-RPC message", ErrProtocol)
	}
	idText := strings.TrimSpace(string(msg.ID))
	hasID := idText != "" && idText != "null"
	if msg.Method != "" {
		if hasID {
			return nil, false, msg.ID, nil
		}

		return nil, false, nil, nil
	}
	if !hasID {
		return nil, false, nil, nil
	}
	if idText != strconv.FormatInt(expectedID, 10) {

		return nil, false, nil, nil
	}
	if msg.Error != nil {
		return nil, false, nil, &RPCError{
			Code:    msg.Error.Code,
			Message: sanitizeShort(msg.Error.Message),
		}
	}
	if len(msg.Result) == 0 {
		return nil, false, nil, fmt.Errorf("%w: response has neither result nor error", ErrProtocol)
	}
	return msg.Result, true, nil, nil
}

func readLineLimited(reader *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		frag, err := reader.ReadSlice('\n')
		if len(frag) > 0 {
			if len(buf)+len(frag) > max {
				return nil, fmt.Errorf("%w: message too large", ErrProtocol)
			}
			buf = append(buf, frag...)
		}
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(buf) == 0 {
				return nil, io.EOF
			}
			break
		}
		return nil, err
	}
	return bytes.TrimRight(buf, "\r\n"), nil
}

func sanitizeShort(text string) string {
	text = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(text))
	if utf8.RuneCountInString(text) > 300 {
		text = string([]rune(text)[:300]) + "…"
	}
	return text
}
