package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"changeme/internal/cliapi"
)

const (
	mcpServerName    = "qterm"
	mcpServerVersion = "1.0.0"

	mcpDefaultProtocolVersion = "2025-11-25"

	mcpMaxLineBytes = 4 << 20
)

var mcpSupportedProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const mcpInstructions = "Qterm is a desktop SSH/SFTP client that owns the user's saved hosts and credentials. " +
	"Call status first to confirm the app is reachable and unlocked; when a tool reports that Qterm is unreachable or locked, ask the user to start and unlock the Qterm app. " +
	"Use hosts (with an optional query) to find a host id, open_session to connect, exec to run one non-interactive command on an SSH session, sftp_list/sftp_read/sftp_write for remote files, and close_session when done. " +
	"Interactive shells and TUI programs are not available through these tools; run long-lived work under tmux, nohup, or systemd on the remote host. " +
	"Prefer read-only commands and explain destructive actions before running them. The user's command guard applies to exec and may reject a command; never retry a rejected command automatically. " +
	"An exec result with a non-zero exitCode is still a successful tool call; inspect exitCode, output, and truncated."

const mcpUsage = `qterm-cli mcp — 以 MCP stdio 服务方式暴露本机 Qterm 能力

用法:
  qterm-cli [--handshake <path>] [--timeout 60s] mcp [--read-only]

说明:
  在标准输入/输出上提供 MCP（Model Context Protocol，JSON-RPC 2.0）服务，
  供 Claude Code、Codex、Cursor 等客户端通过 stdio 接入。
  不要求 Qterm 在启动时已运行：每次工具调用时才读取握手文件，应用重启后也能继续用。
  工具与 qterm-cli 子命令同源（status/hosts/sessions/open/close/exec/sftp），
  锁屏校验与 exec 命令闸门与 CLI 完全一致。
  --read-only 只暴露只读工具（status、hosts、sessions、sftp_list、sftp_read）。

客户端配置示例（Claude Code）:
  claude mcp add qterm -- qterm-cli mcp

其它客户端（配置里的 command/args 形状）:
  {
    "mcpServers": {
      "qterm": { "command": "qterm-cli", "args": ["mcp"] }
    }
  }

边界:
  stdout 只输出 JSON-RPC 消息；日志写 stderr。应用未运行/锁屏/握手失效时，
  工具调用返回 isError 结果（不会让服务进程退出），由客户端提示用户处理。
`

func (c *client) cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	readOnly := fs.Bool("read-only", false, "only expose read-only tools")
	var help, helpShort bool
	fs.BoolVar(&help, "help", false, "show help")
	fs.BoolVar(&helpShort, "h", false, "show help")
	if err := fs.Parse(args); err != nil {
		return usageError(fmt.Sprintf("mcp: %v", err))
	}
	if help || helpShort {
		_, _ = io.WriteString(c.stdout, mcpUsage)
		return nil
	}
	if fs.NArg() != 0 {
		return usageError("mcp: unexpected arguments")
	}
	stdin := c.stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	timeout := c.timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	server := &mcpServer{
		handshakePath: c.handshakePath,
		timeout:       timeout,
		readOnly:      *readOnly,
		stdin:         stdin,
		stdout:        c.stdout,
		stderr:        c.stderr,
		pending:       make(map[string]context.CancelFunc),
	}
	return server.serve(context.Background())
}

type mcpServer struct {
	handshakePath string
	timeout       time.Duration
	readOnly      bool
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]context.CancelFunc
	wg        sync.WaitGroup
}

func (s *mcpServer) serve(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	scanner := bufio.NewScanner(s.stdin)
	scanner.Buffer(make([]byte, 0, 64<<10), mcpMaxLineBytes)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		s.handleLine(ctx, line)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("mcp: read stdin: %w", err)
	}

	s.wg.Wait()
	return nil
}

type rpcRequestEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (s *mcpServer) handleLine(parent context.Context, line []byte) {

	if line[0] == '[' {
		s.writeRPCError(nil, -32600, "Invalid Request: batch requests are not supported")
		return
	}
	var envelope rpcRequestEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		s.writeRPCError(nil, -32700, "Parse error")
		return
	}

	if envelope.Method == "" {
		return
	}
	id := bytes.TrimSpace(envelope.ID)

	hasID := len(id) > 0 && !bytes.Equal(id, []byte("null"))
	if envelope.JSONRPC != "2.0" {
		if hasID {
			s.writeRPCError(id, -32600, `Invalid Request: jsonrpc must be "2.0"`)
		}
		return
	}
	if !hasID {
		s.handleNotification(envelope.Method, envelope.Params)
		return
	}

	key := canonicalRPCID(id)
	requestCtx, cancel := context.WithCancel(parent)
	s.pendingMu.Lock()
	s.pending[key] = cancel
	s.pendingMu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		defer func() {
			s.pendingMu.Lock()
			delete(s.pending, key)
			s.pendingMu.Unlock()
		}()
		outcome := s.handleRequest(requestCtx, envelope.Method, envelope.Params)

		if requestCtx.Err() != nil {
			return
		}
		s.writeOutcome(id, outcome)
	}()
}

func (s *mcpServer) handleNotification(method string, params json.RawMessage) {
	if method != "notifications/cancelled" {
		return
	}
	var payload struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if err := json.Unmarshal(params, &payload); err != nil || len(bytes.TrimSpace(payload.RequestID)) == 0 {
		return
	}
	key := canonicalRPCID(payload.RequestID)
	s.pendingMu.Lock()
	cancel := s.pending[key]
	s.pendingMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func canonicalRPCID(raw []byte) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var text string
		if json.Unmarshal(trimmed, &text) == nil {
			return "s:" + text
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()
	var number json.Number
	if decoder.Decode(&number) == nil {
		return "n:" + number.String()
	}
	return "r:" + string(trimmed)
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpOutcome struct {
	result   any
	rpcError *mcpRPCError
}

func mcpResultOutcome(result any) mcpOutcome {
	return mcpOutcome{result: result}
}

func mcpErrorOutcome(code int, message string) mcpOutcome {
	return mcpOutcome{rpcError: &mcpRPCError{Code: code, Message: message}}
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

func (s *mcpServer) writeOutcome(id json.RawMessage, outcome mcpOutcome) {
	if outcome.rpcError != nil {
		s.writeRPCError(id, outcome.rpcError.Code, outcome.rpcError.Message)
		return
	}
	s.writeMessage(mcpResponse{JSONRPC: "2.0", ID: id, Result: outcome.result})
}

func (s *mcpServer) writeRPCError(id json.RawMessage, code int, message string) {
	if len(bytes.TrimSpace(id)) == 0 {
		id = json.RawMessage("null")
	}
	s.writeMessage(mcpResponse{JSONRPC: "2.0", ID: id, Error: &mcpRPCError{Code: code, Message: message}})
}

func (s *mcpServer) writeMessage(response mcpResponse) {
	encoded, err := json.Marshal(response)
	if err != nil {

		fmt.Fprintf(s.stderr, "qterm-cli mcp: encode response: %v\n", err)
		return
	}
	encoded = append(encoded, '\n')
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.stdout.Write(encoded); err != nil {
		fmt.Fprintf(s.stderr, "qterm-cli mcp: write response: %v\n", err)
	}
}

func (s *mcpServer) handleRequest(ctx context.Context, method string, params json.RawMessage) mcpOutcome {
	switch method {
	case "initialize":
		return mcpResultOutcome(s.initializeResult(params))
	case "ping":
		return mcpResultOutcome(map[string]any{})
	case "tools/list":
		return mcpResultOutcome(map[string]any{"tools": s.visibleTools()})
	case "tools/call":
		return s.callTool(ctx, params)
	default:
		return mcpErrorOutcome(-32601, fmt.Sprintf("Method not found: %s", method))
	}
}

func (s *mcpServer) visibleTools() []mcpTool {
	tools := s.toolDefinitions()
	if !s.readOnly {
		return tools
	}
	filtered := make([]mcpTool, 0, len(tools))
	for _, tool := range tools {
		if tool.readOnly {
			filtered = append(filtered, tool)
		}
	}
	return filtered
}

func (s *mcpServer) initializeResult(params json.RawMessage) map[string]any {
	var payload struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(bytes.TrimSpace(params)) > 0 {
		_ = json.Unmarshal(params, &payload)
	}
	return map[string]any{
		"protocolVersion": negotiateMCPProtocolVersion(payload.ProtocolVersion),
		"capabilities": map[string]any{
			"tools": map[string]any{},
		},
		"serverInfo": map[string]any{
			"name":    mcpServerName,
			"version": mcpServerVersion,
		},
		"instructions": mcpInstructions,
	}
}

func negotiateMCPProtocolVersion(requested string) string {
	for _, version := range mcpSupportedProtocolVersions {
		if requested == version {
			return version
		}
	}
	return mcpDefaultProtocolVersion
}

type mcpContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpCallResult struct {
	Content []mcpContent `json:"content"`
	IsError bool         `json:"isError,omitempty"`
}

func mcpTextResult(text string) mcpCallResult {
	return mcpCallResult{Content: []mcpContent{{Type: "text", Text: text}}}
}

func mcpJSONResult(raw []byte) mcpCallResult {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		text = "{}"
	}
	return mcpTextResult(text)
}

func mcpJSONValue(value any) mcpCallResult {
	encoded, err := json.Marshal(value)
	if err != nil {
		return mcpToolError("encode result: " + err.Error())
	}
	return mcpTextResult(string(encoded))
}

func mcpToolError(text string) mcpCallResult {
	return mcpCallResult{
		Content: []mcpContent{{Type: "text", Text: text}},
		IsError: true,
	}
}

type mcpToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

type mcpTool struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	InputSchema map[string]any      `json:"inputSchema"`
	Annotations *mcpToolAnnotations `json:"annotations,omitempty"`
	readOnly    bool                `json:"-"`
	handler     mcpToolHandler      `json:"-"`
}

type mcpToolHandler func(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError)

func (s *mcpServer) toolDefinitions() []mcpTool {
	return []mcpTool{
		{
			Name: "status",
			Description: "Check that the Qterm desktop app is reachable and unlocked. " +
				"Returns app version, pid, and host/session counts. Call this first; " +
				"if it fails, ask the user to start and unlock the Qterm app.",
			InputSchema: mcpInputSchema(map[string]any{}),
			Annotations: mcpAnnotations("Qterm status", true, false, true, false),
			readOnly:    true,
			handler:     s.toolStatus,
		},
		{
			Name: "hosts",
			Description: "List saved assets (hosts) without any credential fields. " +
				"Optional query filters case-insensitively by id, name, address, group, or tags. " +
				"Use an id from this list with open_session.",
			InputSchema: mcpInputSchema(map[string]any{
				"query": mcpStringProperty("Optional case-insensitive keyword filter."),
			}),
			Annotations: mcpAnnotations("List hosts", true, false, true, false),
			readOnly:    true,
			handler:     s.toolHosts,
		},
		{
			Name:        "sessions",
			Description: "List currently open sessions. Use a session id with exec, sftp_* and close_session.",
			InputSchema: mcpInputSchema(map[string]any{}),
			Annotations: mcpAnnotations("List sessions", true, false, true, false),
			readOnly:    true,
			handler:     s.toolSessions,
		},
		{
			Name: "open_session",
			Description: "Open a new connection session for a saved host and return the session view. " +
				"This creates a real session visible in the Qterm app (it may open a new tab). " +
				"Close sessions you opened with close_session when done.",
			InputSchema: mcpInputSchema(map[string]any{
				"hostId": mcpStringProperty("Host id from hosts."),
			}, "hostId"),
			Annotations: mcpAnnotations("Open session", false, false, false, true),
			readOnly:    false,
			handler:     s.toolOpenSession,
		},
		{
			Name: "close_session",
			Description: "Close an open session. Close sessions you created; " +
				"do not close sessions the user opened by hand unless they asked you to.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id from sessions or open_session."),
			}, "sessionId"),
			Annotations: mcpAnnotations("Close session", false, true, false, true),
			readOnly:    false,
			handler:     s.toolCloseSession,
		},
		{
			Name: "exec",
			Description: "Run one non-interactive command on an existing SSH session and wait for it to finish. " +
				"Only SSH sessions are supported; command max 8 KiB; timeout 120 s. " +
				"Output merges stdout and stderr in write order; there is no stdin. " +
				"Returns JSON {exitCode, output, truncated}; a non-zero exitCode means the remote command failed, not the tool call. " +
				"The user's command guard applies and can reject the command (returned as a tool error); never retry a rejected command automatically. " +
				"Not suitable for interactive or TUI programs; run long-lived work under tmux, nohup, or systemd on the remote host. " +
				"A timeout does not prove the command never ran; check remote state before retrying side effects.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("SSH session id from sessions or open_session."),
				"command":   mcpStringProperty("Command line to execute on the remote host."),
			}, "sessionId", "command"),
			Annotations: mcpAnnotations("Run command", false, true, false, true),
			readOnly:    false,
			handler:     s.toolExec,
		},
		{
			Name: "sftp_list",
			Description: "List a remote directory on a session. " +
				"Returns JSON {path, entries:[{name,type,size,modTime}], truncated} (up to 300 entries).",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id from sessions or open_session."),
				"path":      mcpStringProperty("Absolute remote directory path, e.g. /etc."),
			}, "sessionId", "path"),
			Annotations: mcpAnnotations("List remote directory", true, false, true, true),
			readOnly:    true,
			handler:     s.toolSftpList,
		},
		{
			Name: "sftp_read",
			Description: "Read a remote text file (max 64 KiB; binary files are rejected). " +
				"Returns JSON {path, content, size, truncated, hash}. " +
				"Pass hash as expectedHash to sftp_write to avoid overwriting concurrent edits.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id from sessions or open_session."),
				"path":      mcpStringProperty("Absolute remote file path."),
			}, "sessionId", "path"),
			Annotations: mcpAnnotations("Read remote file", true, false, true, true),
			readOnly:    true,
			handler:     s.toolSftpRead,
		},
		{
			Name: "sftp_write",
			Description: "Overwrite a remote text file (max 256 KiB). " +
				"Read first and pass expectedHash from sftp_read; omit expectedHash (or pass an empty string) to create a new file. " +
				"Returns JSON {saved, conflict, currentHash}; a hash conflict is reported as a tool error with currentHash so you can re-read and retry.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId":    mcpStringProperty("Session id from sessions or open_session."),
				"path":         mcpStringProperty("Absolute remote file path."),
				"content":      mcpStringProperty("Full new file content."),
				"expectedHash": mcpStringProperty("Hash returned by sftp_read; empty or omitted when creating a new file."),
			}, "sessionId", "path", "content"),
			Annotations: mcpAnnotations("Write remote file", false, true, false, true),
			readOnly:    false,
			handler:     s.toolSftpWrite,
		},
	}
}

func mcpInputSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func mcpStringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func mcpAnnotations(title string, readOnly, destructive, idempotent, openWorld bool) *mcpToolAnnotations {
	return &mcpToolAnnotations{
		Title:           title,
		ReadOnlyHint:    &readOnly,
		DestructiveHint: &destructive,
		IdempotentHint:  &idempotent,
		OpenWorldHint:   &openWorld,
	}
}

func (s *mcpServer) callTool(ctx context.Context, params json.RawMessage) mcpOutcome {
	var payload struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &payload); err != nil {
		return mcpErrorOutcome(-32602, fmt.Sprintf("Invalid params: %v", err))
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		return mcpErrorOutcome(-32602, "Invalid params: tool name is required")
	}
	var selected *mcpTool
	for _, tool := range s.toolDefinitions() {
		if tool.Name == name {
			toolCopy := tool
			selected = &toolCopy
			break
		}
	}
	if selected == nil {
		return mcpErrorOutcome(-32602, fmt.Sprintf("Unknown tool: %s", name))
	}
	if s.readOnly && !selected.readOnly {

		return mcpResultOutcome(mcpToolError("tool " + name + " is disabled because this MCP server was started with --read-only"))
	}
	result, rpcErr := selected.handler(ctx, payload.Arguments)
	if rpcErr != nil {
		return mcpOutcome{rpcError: rpcErr}
	}
	return mcpResultOutcome(result)
}

func mcpInvalidParams(message string) *mcpRPCError {
	return &mcpRPCError{Code: -32602, Message: message}
}

func decodeMCPArgs(raw json.RawMessage, target any) *mcpRPCError {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return mcpInvalidParams(fmt.Sprintf("Invalid arguments: %v", err))
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return mcpInvalidParams("Invalid arguments: unexpected trailing data")
	}
	return nil
}

func (s *mcpServer) callAPI(ctx context.Context, method, path string, payload any) ([]byte, error) {
	handshake, err := cliapi.ReadHandshake(s.handshakePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errHandshake, err)
	}
	callClient := &client{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", handshake.Port),
		token:   handshake.Token,
		http:    &http.Client{Timeout: s.timeout},
		stdout:  io.Discard,
		stderr:  io.Discard,
	}
	return callClient.callContext(ctx, method, path, payload)
}

func (s *mcpServer) toolErrorResult(err error) mcpCallResult {
	var apiErr *apiError
	switch {
	case errors.Is(err, errHandshake):
		return mcpToolError("Qterm is not reachable: the CLI handshake file is missing or unreadable (" + err.Error() +
			"). Ask the user to start and unlock the Qterm desktop app, then retry.")
	case errors.Is(err, errConnect):
		return mcpToolError("Cannot reach the Qterm desktop app (" + err.Error() +
			"). Ask the user to start and unlock the app, then retry.")
	case errors.Is(err, errAuth):
		return mcpToolError("The Qterm desktop app rejected the handshake token (it may have restarted). Retry once; " +
			"if it keeps failing, ask the user to check the app.")
	case errors.As(err, &apiErr):
		return mcpToolError(describeMCPAPIError(apiErr))
	case errors.Is(err, context.Canceled):
		return mcpToolError("The request was cancelled.")
	default:
		return mcpToolError("Qterm request failed: " + err.Error())
	}
}

func describeMCPAPIError(apiErr *apiError) string {
	text := fmt.Sprintf("Qterm refused the request: %s: %s (HTTP %d).", apiErr.code, apiErr.message, apiErr.status)
	key := strings.ToLower(apiErr.message)
	switch {
	case apiErr.code == "APP_LOCKED":
		text += " The Qterm app is locked; ask the user to unlock it and retry."
	case strings.Contains(key, "execdenied"):
		text += " The user's command rule blocked this command. Ask the user to run it in the Qterm app or change their command rules; do not retry it automatically."
	case strings.Contains(key, "execneedsapproval"):
		text += " Strict command checking blocked this command because only conservative read-only commands are allowed. Ask the user to run it in the Qterm app."
	case strings.Contains(key, "execguardunavailable"):
		text += " The app could not evaluate command rules, so it refused the command for safety. Ask the user to check the command-line settings."
	case strings.Contains(key, "host.not_found"):
		text += " Call hosts to list valid host ids."
	case strings.Contains(key, "session.not_found"):
		text += " Call sessions to list open session ids."
	case strings.Contains(key, "session.closed") || apiErr.code == "SESSION_CLOSED":
		text += " The session is closed; open a new session with open_session."
	case apiErr.code == "CAPABILITY_UNAVAILABLE":
		text += " The operation is not available for this session (for example exec only works on SSH sessions)."
	case apiErr.code == "NOT_FOUND":
		text += " Check the id or path with sessions or sftp_list."
	case apiErr.code == "INVALID_ARG":
		text += " Check the arguments and limits: command <= 8 KiB, SFTP read <= 64 KiB, SFTP write <= 256 KiB."
	case apiErr.code == "CONN_FAILED" || apiErr.code == "TIMEOUT":
		text += " The remote host did not respond in time; check connectivity. A timed-out command may still be running."
	}
	return text
}

func decodeMCPResult[T any](raw []byte) (T, error) {
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, err
	}
	return value, nil
}

type mcpHostsArgs struct {
	Query string `json:"query"`
}

func (s *mcpServer) toolStatus(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args struct{}
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/status", nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolHosts(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpHostsArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/hosts", nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	hosts, err := decodeMCPResult[[]cliapi.HostView](raw)
	if err != nil {
		return mcpToolError("decode hosts response: " + err.Error()), nil
	}

	filtered := filterHosts(hosts, args.Query)
	if filtered == nil {
		filtered = []cliapi.HostView{}
	}
	return mcpJSONValue(filtered), nil
}

func (s *mcpServer) toolSessions(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args struct{}
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/sessions", nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

type mcpOpenArgs struct {
	HostID string `json:"hostId"`
}

type mcpCloseArgs struct {
	SessionID string `json:"sessionId"`
}

type mcpExecArgs struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
}

type mcpSftpPathArgs struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
}

type mcpSftpWriteArgs struct {
	SessionID    string `json:"sessionId"`
	Path         string `json:"path"`
	Content      string `json:"content"`
	ExpectedHash string `json:"expectedHash"`
}

func (s *mcpServer) toolOpenSession(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpOpenArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	hostID := strings.TrimSpace(args.HostID)
	if hostID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: hostId is required")
	}
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/sessions", map[string]string{"hostId": hostID})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolCloseSession(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpCloseArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if _, err := s.callAPI(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(sessionID), nil); err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONValue(map[string]any{"sessionId": sessionID, "closed": true}), nil
}

func (s *mcpServer) toolExec(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpExecArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if strings.TrimSpace(args.Command) == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: command is required")
	}
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/exec", map[string]string{
		"sessionId": sessionID,
		"command":   args.Command,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolSftpList(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpSftpPathArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	query, rpcErr := mcpSftpQuery(args)
	if rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/sftp/list?"+query.Encode(), nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolSftpRead(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpSftpPathArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	query, rpcErr := mcpSftpQuery(args)
	if rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/sftp/read?"+query.Encode(), nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func mcpSftpQuery(args mcpSftpPathArgs) (url.Values, *mcpRPCError) {
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return nil, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if args.Path == "" {
		return nil, mcpInvalidParams("Invalid arguments: path is required")
	}
	return url.Values{"sessionId": {sessionID}, "path": {args.Path}}, nil
}

func (s *mcpServer) toolSftpWrite(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpSftpWriteArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if args.Path == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: path is required")
	}
	raw, err := s.callAPI(ctx, http.MethodPut, "/v1/sftp/write", map[string]string{
		"sessionId":    sessionID,
		"path":         args.Path,
		"content":      args.Content,
		"expectedHash": args.ExpectedHash,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	result, err := decodeMCPResult[cliapi.SftpWriteResponse](raw)
	if err != nil {
		return mcpToolError("decode sftp write response: " + err.Error()), nil
	}
	if result.Conflict {

		return mcpToolError(fmt.Sprintf(
			"write not saved: the remote file changed since expectedHash (currentHash=%s). Call sftp_read to get the current content and hash, then retry sftp_write with the new expectedHash.",
			result.CurrentHash)), nil
	}
	if !result.Saved {
		return mcpToolError("write not saved; the remote file was not modified. " + strings.TrimSpace(string(raw))), nil
	}
	return mcpJSONResult(raw), nil
}
