package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"changeme/internal/cliapi"
	"changeme/internal/mcpaccess"
)

const (
	mcpServerName    = "qterm"
	mcpServerVersion = "1.0.0"

	mcpDefaultProtocolVersion = "2025-11-25"

	mcpMaxLineBytes = 4 << 20
)

var mcpSupportedProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const Usage = mcpUsage

const mcpInstructions = "Qterm is a desktop SSH/SFTP client that owns the user's saved hosts and credentials. " +
	"Call status first to confirm the app is reachable and unlocked; when a tool reports that Qterm is unreachable or locked, ask the user to start and unlock the Qterm app. " +
	"Use hosts (with an optional query) to find a host id, open_session to connect, exec to run one non-interactive command on an SSH session, sftp_list/sftp_read/sftp_write for remote files, and close_session when done. " +
	"By default only one-shot commands are available; when the server is started with --allow-shell and access mode allow-all, persistent shell tools (terminal_shell_open/send/poll/stop) can keep interactive state. " +
	"Prefer read-only commands and explain destructive actions before running them. The user's command guard applies to exec and may reject a command; never retry a rejected command automatically. " +
	"An exec result with a non-zero exitCode is still a successful tool call; inspect exitCode, output, and truncated."

const mcpUsage = `qterm-cli mcp — 以 MCP stdio 服务方式暴露本机 Qterm 能力

用法:
  qterm-cli [--handshake <path>] [--timeout 60s] mcp [--read-only] [--allow-shell] [--allow-sudo --sudo-nopasswd]

说明:
  在标准输入/输出上提供 MCP（Model Context Protocol，JSON-RPC 2.0）服务，
  供 Claude Code、Codex、Cursor 等客户端通过 stdio 接入。
  不要求 Qterm 在启动时已运行：每次工具调用时才读取握手文件，应用重启后也能继续用。
  工具与 qterm-cli 子命令同源（status/hosts/sessions/open/close/exec/sftp），
  锁屏校验与 exec 命令闸门与 CLI 完全一致。
  --read-only 只暴露只读工具（status、hosts、sessions、sftp_list、sftp_read）。
  --allow-shell 在 allow-all 模式下额外暴露持久 shell（terminal_shell_*）；
  需要 --allow-sudo --sudo-nopasswd 才暴露无密码 sudo（terminal_sudo_exec）。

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

type mcpServer struct {
	handshakePath  string
	timeout        time.Duration
	transport      string
	readOnly       bool
	allowShell     bool
	allowSudo      bool
	sudoNoPassword bool
	stdin          io.Reader
	stdout         io.Writer
	stderr         io.Writer

	writeMu sync.Mutex

	pendingMu sync.Mutex
	pending   map[string]context.CancelFunc
	wg        sync.WaitGroup

	shellMu sync.Mutex
	shells  map[string]*persistentShell

	trackJobs   bool
	jobMu       sync.Mutex
	managedJobs map[string]struct{}
}

func (s *mcpServer) serve(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	defer s.closeAllShells()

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
		return mcpResultOutcome(map[string]any{"tools": s.visibleTools(ctx)})
	case "tools/call":
		return s.callTool(ctx, params)
	default:
		return mcpErrorOutcome(-32601, fmt.Sprintf("Method not found: %s", method))
	}
}

func (s *mcpServer) visibleTools(ctx context.Context) []mcpTool {
	allTools := s.toolDefinitions()
	tools := make([]mcpTool, 0, len(allTools))
	for _, tool := range allTools {
		if mcpaccess.RequiresAllowAll(tool.Name) && !s.shellToolEnabled(tool.Name) {
			continue
		}
		tools = append(tools, tool)
	}
	policy, err := s.accessPolicy(ctx)
	if err == nil && policy != nil {
		filtered := make([]mcpTool, 0, len(tools))
		for _, tool := range tools {
			if s.readOnly && !tool.readOnly {
				continue
			}
			if tool.readOnly == false && policy.Mode == mcpaccess.ModeObserve {
				continue
			}
			if (tool.Name == "sftp_upload" || tool.Name == "sftp_download") && strings.TrimSpace(policy.TransferRoot) == "" {
				continue
			}
			if mcpaccess.RequiresAllowAll(tool.Name) && policy.Mode != mcpaccess.ModeAllowAll {
				continue
			}
			if len(policy.AllowedTools) > 0 && !slices.Contains(policy.AllowedTools, tool.Name) {
				continue
			}
			filtered = append(filtered, tool)
		}
		return filtered
	}

	if !s.readOnly {
		filtered := make([]mcpTool, 0, len(tools))
		for _, tool := range tools {

			if mcpaccess.RequiresAllowAll(tool.Name) {
				continue
			}
			filtered = append(filtered, tool)
		}
		return filtered
	}
	filtered := make([]mcpTool, 0, len(tools))
	for _, tool := range tools {
		if mcpaccess.RequiresAllowAll(tool.Name) {
			continue
		}
		if tool.readOnly {
			filtered = append(filtered, tool)
		}
	}
	return filtered
}

func (s *mcpServer) accessPolicy(ctx context.Context) (*mcpaccess.Settings, error) {
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/mcp/access", nil)
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.status == http.StatusNotFound && apiErr.message == "unknown route" {
			return nil, nil
		}
		return nil, err
	}
	var settings mcpaccess.Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("decode MCP access policy: %w", err)
	}
	return &settings, nil
}

func mcpAuthorizationForCall(tool string, rawArgs json.RawMessage) mcpaccess.Authorization {
	request := mcpaccess.Authorization{Tool: tool}
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		return request
	}
	var fields map[string]any
	if err := json.Unmarshal(rawArgs, &fields); err != nil {
		return request
	}
	text := func(key string) string {
		value, _ := fields[key].(string)
		return value
	}
	request.HostID = text("hostId")
	request.SessionID = text("sessionId")
	switch {
	case tool == "exec" || tool == "terminal_start" || tool == "terminal_sudo_exec":
		request.Target = text("command")
	case tool == "sftp_upload":
		request.Target = text("localPath")
	case tool == "sftp_download":
		request.Target = text("remotePath")
	case strings.HasPrefix(tool, "sftp_"):
		request.Target = text("path")
	case tool == "terminal_poll" || tool == "terminal_stop":
		request.Target = text("jobId")
	case tool == "terminal_shell_poll" || tool == "terminal_shell_stop":
		request.Target = text("shellId")
	case tool == "terminal_shell_send":
		request.Target = text("data")
	case tool == "terminal_shell_open":
		request.Target = text("sessionId")
	case tool == "terminal_send":
		request.Target = text("data")
	case tool == "open_session":
		request.Target = text("hostId")
	}
	return request
}

func (s *mcpServer) authorizeToolCall(ctx context.Context, tool string, rawArgs json.RawMessage) (mcpaccess.Decision, bool, error) {
	policy, err := s.accessPolicy(ctx)
	if err != nil {
		return mcpaccess.Decision{}, false, err
	}
	if policy == nil {
		return mcpaccess.Decision{}, false, nil
	}

	timeout := s.timeout
	if timeout < mcpaccess.ApprovalTimeout+30*time.Second {
		timeout = mcpaccess.ApprovalTimeout + 30*time.Second
	}
	request := mcpAuthorizationForCall(tool, rawArgs)
	request.Transport = mcpaccess.NormalizeTransport(s.transport)
	raw, err := s.callAPIWithTimeout(ctx, timeout, http.MethodPost, "/v1/mcp/authorize", request)
	if err != nil {
		return mcpaccess.Decision{}, false, err
	}
	var decision mcpaccess.Decision
	if err := json.Unmarshal(raw, &decision); err != nil {
		return mcpaccess.Decision{}, false, fmt.Errorf("decode MCP authorization: %w", err)
	}
	return decision, true, nil
}

func (s *mcpServer) completeToolCall(ctx context.Context, auditID string, ok bool, errorCode string) {
	if auditID == "" {
		return
	}

	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if _, err := s.callAPI(auditCtx, http.MethodPost, "/v1/mcp/audit/complete", map[string]any{
		"auditId":   auditID,
		"ok":        ok,
		"errorCode": errorCode,
	}); err != nil {
		fmt.Fprintf(s.stderr, "qterm mcp: complete MCP audit: %v\n", err)
	}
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
		{
			Name: "sftp_upload",
			Description: "Upload one regular local file (max 64 MiB) to a remote absolute path over SFTP. " +
				"The local path must stay inside the transfer root configured in Qterm's MCP access settings; " +
				"a relative path is resolved inside that root. The remote target must not already exist; nothing is overwritten. " +
				"The call waits for completion and returns JSON {bytes}. For larger files use the SFTP panel in Qterm.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId":  mcpStringProperty("SSH session id from sessions or open_session."),
				"localPath":  mcpStringProperty("Local file path inside the configured MCP transfer root."),
				"remotePath": mcpStringProperty("Absolute remote destination file path. Must not already exist."),
			}, "sessionId", "localPath", "remotePath"),
			Annotations: mcpAnnotations("Upload local file via SFTP", false, true, false, true),
			readOnly:    false,
			handler:     s.toolSftpUpload,
		},
		{
			Name: "sftp_download",
			Description: "Download one remote regular file (max 64 MiB) over SFTP to a local path inside the transfer root " +
				"configured in Qterm's MCP access settings; a relative path is resolved inside that root. " +
				"The local target must not already exist; nothing is overwritten. " +
				"The call waits for completion and returns JSON {bytes}. For larger files use the SFTP panel in Qterm.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId":  mcpStringProperty("SSH session id from sessions or open_session."),
				"remotePath": mcpStringProperty("Absolute remote source file path."),
				"localPath":  mcpStringProperty("Local destination path inside the configured MCP transfer root."),
			}, "sessionId", "remotePath", "localPath"),
			Annotations: mcpAnnotations("Download remote file via SFTP", false, true, false, true),
			readOnly:    false,
			handler:     s.toolSftpDownload,
		},
		{
			Name: "terminal_read",
			Description: "Read recent terminal output for a session without attaching to or changing the user's view. " +
				"Offset 0 returns the latest window (default 16 KiB, max 64 KiB). " +
				"Pass the previous nextOffset as after to fetch new bytes. Returns JSON " +
				"{output, baseOffset, nextOffset, totalBytes, lost, truncated}; lost=true means some requested bytes " +
				"have already fallen out of the session's replay buffer.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id from sessions or open_session."),
				"after":     mcpNumberProperty("Return bytes after this absolute offset (from a previous nextOffset). Omit or 0 for the latest window."),
				"maxBytes":  mcpNumberProperty("Maximum bytes to return (default 16384, max 65536)."),
			}, "sessionId"),
			Annotations: mcpAnnotations("Read terminal output", true, false, true, true),
			readOnly:    true,
			handler:     s.toolTerminalRead,
		},
		{
			Name: "terminal_send",
			Description: "Write raw input to a session terminal without waiting for output. Use for interactive prompts " +
				"(y/n, menus, Ctrl-C, arrow keys, passwords). Data is sent verbatim; no newline is added unless included. " +
				"Use exec or terminal_start for non-interactive shell commands instead.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id from sessions or open_session."),
				"data":      mcpStringProperty("Raw terminal input to write (max 64 KiB)."),
			}, "sessionId", "data"),
			Annotations: mcpAnnotations("Send terminal input", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalSend,
		},
		{
			Name: "terminal_start",
			Description: "Start a long-running command in a dedicated SSH exec channel and return immediately with a job handle. " +
				"Poll output with terminal_poll and stop with terminal_stop. One running job per session; " +
				"only SSH sessions are supported; command max 8 KiB. The latest 2 MiB of output are retained. " +
				"A non-zero exit code appears in the job, not as a tool error. For interactive or TUI programs use terminal_send.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("SSH session id from sessions or open_session."),
				"command":   mcpStringProperty("Command line to run; max 8 KiB, no control characters."),
			}, "sessionId", "command"),
			Annotations: mcpAnnotations("Start terminal job", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalStart,
		},
		{
			Name: "terminal_poll",
			Description: "Get a job's status and new output since after. Returns JSON " +
				"{job:{id,sessionId,command,state,exitCode,startedAt,finishedAt}, output, baseOffset, nextOffset, totalBytes, lost, truncated}. " +
				"state is running, completed, cancelled or failed; completed includes exitCode. Finished jobs stay readable for 10 minutes. " +
				"Requires both sessionId and jobId; the job must belong to that session.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id that the job belongs to."),
				"jobId":     mcpStringProperty("Job id returned by terminal_start or terminal_jobs."),
				"after":     mcpNumberProperty("Return output after this absolute offset (use the previous nextOffset). Omit or 0 for the start of the retained buffer."),
				"maxBytes":  mcpNumberProperty("Maximum bytes to return (default 16384, max 65536)."),
			}, "sessionId", "jobId"),
			Annotations: mcpAnnotations("Poll terminal job", true, false, true, true),
			readOnly:    true,
			handler:     s.toolTerminalPoll,
		},
		{
			Name: "terminal_stop",
			Description: "Request a running job to stop: sends SIGINT to the remote command, waits briefly, then closes the channel if needed. " +
				"Jobs may still complete on their own; poll to confirm. Requires sessionId and jobId; the job must belong to that session.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id that the job belongs to."),
				"jobId":     mcpStringProperty("Job id returned by terminal_start or terminal_jobs."),
			}, "sessionId", "jobId"),
			Annotations: mcpAnnotations("Stop terminal job", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalStop,
		},
		{
			Name: "terminal_jobs",
			Description: "List terminal jobs in this app process (running plus jobs finished within the last 10 minutes). " +
				"Returns JSON {jobs:[{id,sessionId,command,state,exitCode?,startedAt,finishedAt,?}]}.",
			InputSchema: mcpInputSchema(map[string]any{}),
			Annotations: mcpAnnotations("List terminal jobs", true, false, true, true),
			readOnly:    true,
			handler:     s.toolTerminalJobs,
		},
		{
			Name: "terminal_shell_open",
			Description: "Open a persistent auxiliary shell on an SSH session. It runs in a separate PTY (never replaces the user's visible terminal) " +
				"and is owned by this MCP session. Returns {shell:{id,sessionId,state,columns,rows,startedAt,lastUsedAt}}. " +
				"Use terminal_shell_send/poll/stop with the returned shell id. Idle shells close after 30 minutes. " +
				"Only available with --allow-shell when MCP access mode is allow-all.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("SSH session id to open the persistent shell on."),
				"columns":   mcpNumberProperty("Initial terminal columns (optional, default 80)."),
				"rows":      mcpNumberProperty("Initial terminal rows (optional, default 24)."),
			}, "sessionId"),
			Annotations: mcpAnnotations("Open persistent terminal shell", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalShellOpen,
		},
		{
			Name: "terminal_shell_send",
			Description: "Send raw input to a persistent shell opened by terminal_shell_open. Data is sent verbatim; " +
				"set enter=true to append a carriage return. Returns {written:true,shell:{...}}. " +
				"Only available with --allow-shell when MCP access mode is allow-all.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id the shell belongs to."),
				"shellId":   mcpStringProperty("Shell id returned by terminal_shell_open."),
				"data":      mcpStringProperty("Raw input to write to the shell."),
				"enter":     map[string]any{"type": "boolean", "description": "Append a carriage return after the data."},
			}, "sessionId", "shellId", "data"),
			Annotations: mcpAnnotations("Send persistent shell input", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalShellSend,
		},
		{
			Name: "terminal_shell_poll",
			Description: "Read new output from a persistent shell. Returns {shell:{id,sessionId,state,columns,rows,exitCode?,message?,startedAt,lastUsedAt,finishedAt?}, " +
				"output,baseOffset,nextOffset,totalBytes,lost,truncated}. Pass the previous nextOffset as after. " +
				"state is running, exited, failed, stopped or expired. Finished shells remain readable for 10 minutes. " +
				"Only available with --allow-shell when MCP access mode is allow-all.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id the shell belongs to."),
				"shellId":   mcpStringProperty("Shell id returned by terminal_shell_open."),
				"after":     mcpNumberProperty("Return output after this absolute offset (use the previous nextOffset)."),
				"maxBytes":  mcpNumberProperty("Maximum bytes to return (default 16384, max 65536)."),
			}, "sessionId", "shellId"),
			Annotations: mcpAnnotations("Poll persistent shell", true, false, true, true),
			readOnly:    true,
			handler:     s.toolTerminalShellPoll,
		},
		{
			Name: "terminal_shell_stop",
			Description: "Close a persistent shell opened by terminal_shell_open. Its PTY and remote shell process are ended; " +
				"poll once more if you need the final output. Only available with --allow-shell when MCP access mode is allow-all.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("Session id the shell belongs to."),
				"shellId":   mcpStringProperty("Shell id returned by terminal_shell_open."),
			}, "sessionId", "shellId"),
			Annotations: mcpAnnotations("Stop persistent shell", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalShellStop,
		},
		{
			Name: "terminal_sudo_exec",
			Description: "Run a command through passwordless sudo (sudo -n -- sh -c ...) on an SSH session. " +
				"Returns the same JSON as exec: {exitCode,output,truncated}. Password prompts are never attempted. " +
				"Only available with --allow-sudo --sudo-nopasswd when MCP access mode is allow-all; the desktop command guard still applies.",
			InputSchema: mcpInputSchema(map[string]any{
				"sessionId": mcpStringProperty("SSH session id to run sudo on."),
				"command":   mcpStringProperty("Shell command to run through sudo."),
			}, "sessionId", "command"),
			Annotations: mcpAnnotations("Run command with passwordless sudo", false, true, false, true),
			readOnly:    false,
			handler:     s.toolTerminalSudoExec,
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

func mcpNumberProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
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
	if mcpaccess.RequiresAllowAll(name) && !s.shellToolEnabled(name) {
		return mcpResultOutcome(mcpToolError("tool " + name + " is disabled: start qterm-cli mcp with the matching --allow-shell / --allow-sudo --sudo-nopasswd flags"))
	}

	arguments, argErr := normalizeMCPArguments(selected, payload.Arguments)
	if argErr != nil {
		return mcpOutcome{rpcError: argErr}
	}
	decision, hasPolicy, policyErr := s.authorizeToolCall(ctx, name, arguments)
	if policyErr != nil {

		if !errors.Is(policyErr, errHandshake) && !errors.Is(policyErr, errConnect) && !errors.Is(policyErr, errAuth) {
			return mcpResultOutcome(s.toolErrorResult(policyErr))
		}
		hasPolicy = false
	}
	if hasPolicy && !decision.Allowed {
		reason := strings.TrimSpace(decision.Reason)
		if reason == "" {
			reason = "denied by the MCP access policy"
		}
		return mcpResultOutcome(mcpToolError("tool " + name + " is not allowed: " + reason))
	}
	if mcpaccess.RequiresAllowAll(name) && !hasPolicy {
		return mcpResultOutcome(mcpToolError("tool " + name + " requires MCP access mode allow-all"))
	}
	result, rpcErr := selected.handler(ctx, arguments)
	if hasPolicy {
		ok := rpcErr == nil && !result.IsError
		errorCode := ""
		switch {
		case rpcErr != nil:
			errorCode = "MCP_RPC_ERROR"
		case result.IsError:
			errorCode = "MCP_TOOL_ERROR"
		}
		s.completeToolCall(ctx, decision.AuditID, ok, errorCode)
	}
	if rpcErr != nil {
		return mcpOutcome{rpcError: rpcErr}
	}
	return mcpResultOutcome(result)
}

func mcpInvalidParams(message string) *mcpRPCError {
	return &mcpRPCError{Code: -32602, Message: message}
}

func normalizeMCPArguments(tool *mcpTool, raw json.RawMessage) (json.RawMessage, *mcpRPCError) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	properties, _ := tool.InputSchema["properties"].(map[string]any)
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	token, err := decoder.Token()
	if err != nil {
		return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: %v", err))
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, mcpInvalidParams("Invalid arguments: arguments must be a JSON object")
	}
	fields := make(map[string]json.RawMessage, len(properties))
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: %v", err))
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, mcpInvalidParams("Invalid arguments: field name must be a string")
		}
		schema, allowed := properties[key]
		if !allowed {
			return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: unknown field %q", key))
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: duplicate field %q", key))
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: %v", err))
		}
		property, _ := schema.(map[string]any)
		if argErr := validateMCPArgumentType(key, value, property); argErr != nil {
			return nil, argErr
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: %v", err))
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, mcpInvalidParams("Invalid arguments: unexpected trailing data")
	}
	if required, ok := tool.InputSchema["required"].([]string); ok {
		for _, key := range required {
			if _, present := fields[key]; !present {
				return nil, mcpInvalidParams("Invalid arguments: " + key + " is required")
			}
		}
	}
	normalized, err := json.Marshal(fields)
	if err != nil {
		return nil, mcpInvalidParams(fmt.Sprintf("Invalid arguments: %v", err))
	}
	return normalized, nil
}

func validateMCPArgumentType(key string, raw json.RawMessage, schema map[string]any) *mcpRPCError {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return mcpInvalidParams(fmt.Sprintf("Invalid arguments: %s has an invalid type", key))
	}
	kind, _ := schema["type"].(string)
	switch kind {
	case "string":
		var text string
		if err := json.Unmarshal(value, &text); err != nil {
			return mcpInvalidParams(fmt.Sprintf("Invalid arguments: %s must be a string", key))
		}
	case "integer":
		var signed int64
		if err := json.Unmarshal(value, &signed); err != nil {
			var unsigned uint64
			if err := json.Unmarshal(value, &unsigned); err != nil {
				return mcpInvalidParams(fmt.Sprintf("Invalid arguments: %s must be an integer", key))
			}
		}
	case "boolean":
		var boolean bool
		if err := json.Unmarshal(value, &boolean); err != nil {
			return mcpInvalidParams(fmt.Sprintf("Invalid arguments: %s must be a boolean", key))
		}
	default:

		return mcpInvalidParams(fmt.Sprintf("Invalid arguments: %s has an unsupported schema type", key))
	}
	return nil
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
	return s.callAPIWithTimeout(ctx, s.timeout, method, path, payload)
}

func (s *mcpServer) callAPIWithTimeout(ctx context.Context, timeout time.Duration, method, path string, payload any) ([]byte, error) {
	handshake, err := cliapi.ReadHandshake(s.handshakePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errHandshake, err)
	}
	if timeout <= 0 {
		timeout = s.timeout
	}
	callClient := &client{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", handshake.Port),
		token:   handshake.Token,
		http:    &http.Client{Timeout: timeout},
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
	policy, err := s.accessPolicy(ctx)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	if policy != nil && len(policy.AllowedHosts) > 0 {
		allowed := make([]cliapi.HostView, 0, len(filtered))
		for _, host := range filtered {
			if slices.Contains(policy.AllowedHosts, host.ID) {
				allowed = append(allowed, host)
			}
		}
		filtered = allowed
	}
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
	policy, err := s.accessPolicy(ctx)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	if policy != nil && len(policy.AllowedHosts) > 0 {
		sessions, decodeErr := decodeMCPResult[[]cliapi.SessionView](raw)
		if decodeErr != nil {
			return mcpToolError("decode sessions response: " + decodeErr.Error()), nil
		}
		filtered := make([]cliapi.SessionView, 0, len(sessions))
		for _, current := range sessions {
			if slices.Contains(policy.AllowedHosts, current.HostID) {
				filtered = append(filtered, current)
			}
		}
		return mcpJSONValue(filtered), nil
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

type mcpSftpUploadArgs struct {
	SessionID  string `json:"sessionId"`
	LocalPath  string `json:"localPath"`
	RemotePath string `json:"remotePath"`
}

type mcpSftpDownloadArgs struct {
	SessionID  string `json:"sessionId"`
	RemotePath string `json:"remotePath"`
	LocalPath  string `json:"localPath"`
}

type mcpTerminalReadArgs struct {
	SessionID string `json:"sessionId"`
	After     uint64 `json:"after"`
	MaxBytes  int    `json:"maxBytes"`
}

type mcpTerminalSendArgs struct {
	SessionID string `json:"sessionId"`
	Data      string `json:"data"`
}

type mcpTerminalStartArgs struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
}

type mcpTerminalJobArgs struct {
	SessionID string `json:"sessionId"`
	JobID     string `json:"jobId"`
}

type mcpTerminalPollArgs struct {
	SessionID string `json:"sessionId"`
	JobID     string `json:"jobId"`
	After     int64  `json:"after"`
	MaxBytes  int    `json:"maxBytes"`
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

func (s *mcpServer) toolSftpUpload(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpSftpUploadArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if strings.TrimSpace(args.LocalPath) == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: localPath is required")
	}
	if strings.TrimSpace(args.RemotePath) == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: remotePath is required")
	}
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/sftp/upload", map[string]string{
		"sessionId":  sessionID,
		"localPath":  args.LocalPath,
		"remotePath": args.RemotePath,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolSftpDownload(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpSftpDownloadArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if strings.TrimSpace(args.RemotePath) == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: remotePath is required")
	}
	if strings.TrimSpace(args.LocalPath) == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: localPath is required")
	}
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/sftp/download", map[string]string{
		"sessionId":  sessionID,
		"remotePath": args.RemotePath,
		"localPath":  args.LocalPath,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func terminalQuery(sessionID string, after uint64, maxBytes int) url.Values {
	query := url.Values{"sessionId": {sessionID}}
	if after > 0 {
		query.Set("after", strconv.FormatUint(after, 10))
	}
	if maxBytes != 0 {
		query.Set("maxBytes", strconv.Itoa(maxBytes))
	}
	return query
}

func (s *mcpServer) toolTerminalRead(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpTerminalReadArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if args.MaxBytes < 0 {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: maxBytes must not be negative")
	}
	query := terminalQuery(sessionID, args.After, args.MaxBytes)
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/terminal/output?"+query.Encode(), nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolTerminalSend(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpTerminalSendArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if args.Data == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: data is required")
	}
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/terminal/input", map[string]string{
		"sessionId": sessionID,
		"data":      args.Data,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolTerminalStart(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpTerminalStartArgs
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
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/terminal/start", map[string]string{
		"sessionId": sessionID,
		"command":   args.Command,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	if s.trackJobs {
		var job cliapi.TerminalJob
		if json.Unmarshal(raw, &job) == nil && job.ID != "" {
			s.jobMu.Lock()
			if s.managedJobs == nil {
				s.managedJobs = make(map[string]struct{})
			}
			s.managedJobs[job.ID] = struct{}{}
			s.jobMu.Unlock()
		}
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) validateTerminalJobSession(ctx context.Context, jobID, sessionID string) (mcpCallResult, bool) {
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/terminal/jobs", nil)
	if err != nil {
		return s.toolErrorResult(err), false
	}
	list, err := decodeMCPResult[cliapi.TerminalJobList](raw)
	if err != nil {
		return mcpToolError("decode terminal jobs response: " + err.Error()), false
	}
	for _, job := range list.Jobs {
		if job.ID != jobID {
			continue
		}
		if job.SessionID != sessionID {
			return mcpToolError("the terminal job does not belong to the given sessionId"), false
		}
		return mcpCallResult{}, true
	}
	return mcpToolError("unknown terminal job id: " + jobID + " (it may have expired; call terminal_jobs)"), false
}

func (s *mcpServer) toolTerminalPoll(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpTerminalPollArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	jobID := strings.TrimSpace(args.JobID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if jobID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: jobId is required")
	}
	if args.After < 0 {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: after must not be negative")
	}
	if args.MaxBytes < 0 {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: maxBytes must not be negative")
	}
	if result, ok := s.validateTerminalJobSession(ctx, jobID, sessionID); !ok {
		return result, nil
	}
	query := url.Values{}
	if args.After > 0 {
		query.Set("after", strconv.FormatInt(args.After, 10))
	}
	if args.MaxBytes != 0 {
		query.Set("maxBytes", strconv.Itoa(args.MaxBytes))
	}
	suffix := ""
	if len(query) > 0 {
		suffix = "?" + query.Encode()
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/terminal/jobs/"+url.PathEscape(jobID)+suffix, nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolTerminalStop(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpTerminalJobArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	jobID := strings.TrimSpace(args.JobID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	if jobID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: jobId is required")
	}
	if result, ok := s.validateTerminalJobSession(ctx, jobID, sessionID); !ok {
		return result, nil
	}
	raw, err := s.callAPI(ctx, http.MethodPost, "/v1/terminal/jobs/"+url.PathEscape(jobID)+"/stop", nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}

func (s *mcpServer) toolTerminalJobs(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args struct{}
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	raw, err := s.callAPI(ctx, http.MethodGet, "/v1/terminal/jobs", nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	policy, err := s.accessPolicy(ctx)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	if policy == nil || len(policy.AllowedHosts) == 0 {
		return mcpJSONResult(raw), nil
	}
	list, err := decodeMCPResult[cliapi.TerminalJobList](raw)
	if err != nil {
		return mcpToolError("decode terminal jobs response: " + err.Error()), nil
	}
	sessionsRaw, err := s.callAPI(ctx, http.MethodGet, "/v1/sessions", nil)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	sessions, err := decodeMCPResult[[]cliapi.SessionView](sessionsRaw)
	if err != nil {
		return mcpToolError("decode sessions response: " + err.Error()), nil
	}
	allowedSessions := make(map[string]bool, len(sessions))
	for _, current := range sessions {
		if slices.Contains(policy.AllowedHosts, current.HostID) {
			allowedSessions[current.ID] = true
		}
	}
	filtered := make([]cliapi.TerminalJob, 0, len(list.Jobs))
	for _, job := range list.Jobs {
		if allowedSessions[job.SessionID] {
			filtered = append(filtered, job)
		}
	}
	return mcpJSONValue(cliapi.TerminalJobList{Jobs: filtered}), nil
}

func NegotiateProtocolVersion(requested string) string { return negotiateMCPProtocolVersion(requested) }
