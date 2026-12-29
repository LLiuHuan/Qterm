package mcpserver

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"changeme/internal/cliapi"
)

const (
	mcpShellOutputLimit        = 2 << 20
	mcpShellOutputDefaultBytes = 16 << 10
	mcpShellOutputMaxBytes     = 64 << 10
	mcpShellMaxInputBytes      = 64 << 10
	mcpShellIdleTimeout        = 30 * time.Minute
	mcpShellFinishedRetention  = 10 * time.Minute
	mcpShellMaxColumns         = 1000
	mcpShellMaxRows            = 1000
	mcpShellFrameWriteTimeout  = 20 * time.Second
)

type mcpShellOutput struct {
	Output     string `json:"output"`
	BaseOffset int64  `json:"baseOffset"`
	NextOffset int64  `json:"nextOffset"`
	TotalBytes int64  `json:"totalBytes"`
	Lost       bool   `json:"lost"`
	Truncated  bool   `json:"truncated"`
}

type mcpShellView struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	State      string `json:"state"`
	Columns    int    `json:"columns"`
	Rows       int    `json:"rows"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	Message    string `json:"message,omitempty"`
	StartedAt  string `json:"startedAt"`
	LastUsedAt string `json:"lastUsedAt"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

type persistentShell struct {
	id        string
	sessionID string
	columns   int
	rows      int
	conn      *websocket.Conn
	cancel    context.CancelFunc
	writeMu   sync.Mutex

	output      []byte
	total       int64
	state       string
	exitCode    int
	exitCodeSet bool
	message     string
	started     time.Time
	lastUsed    time.Time
	finished    time.Time
}

func (s *mcpServer) shellToolEnabled(name string) bool {
	switch name {
	case "terminal_shell_open", "terminal_shell_send", "terminal_shell_poll", "terminal_shell_stop":
		return s.allowShell
	case "terminal_sudo_exec":
		return s.allowSudo && s.sudoNoPassword
	default:
		return true
	}
}

func newMCPShellID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("sh%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}

func (s *mcpServer) sweepShells(now time.Time) {
	type expiredShell struct {
		cancel context.CancelFunc
		conn   *websocket.Conn
	}
	var expired []expiredShell
	s.shellMu.Lock()
	for id, sh := range s.shells {
		switch {
		case sh.state == "running" && now.Sub(sh.lastUsed) > mcpShellIdleTimeout:
			sh.state = "expired"
			sh.finished = now
			expired = append(expired, expiredShell{sh.cancel, sh.conn})
		case sh.state != "running" && !sh.finished.IsZero() && now.Sub(sh.finished) > mcpShellFinishedRetention:
			delete(s.shells, id)
		}
	}
	s.shellMu.Unlock()
	for _, item := range expired {
		item.cancel()
		if item.conn != nil {
			_ = item.conn.Close(websocket.StatusNormalClosure, "shell closed")
		}
	}
}

func (s *mcpServer) closeAllShells() {
	s.shellMu.Lock()
	shells := s.shells
	s.shells = nil
	now := time.Now()
	for _, sh := range shells {
		if sh.state == "running" {
			sh.state = "stopped"
			sh.finished = now
		}
	}
	s.shellMu.Unlock()
	for _, sh := range shells {
		sh.cancel()
		if sh.conn != nil {
			_ = sh.conn.Close(websocket.StatusNormalClosure, "shell closed")
		}
	}
}

func (s *mcpServer) appendShellOutput(sh *persistentShell, data []byte) {
	if len(data) == 0 {
		return
	}
	s.shellMu.Lock()
	sh.total += int64(len(data))
	sh.output = append(sh.output, data...)
	if len(sh.output) > mcpShellOutputLimit {
		sh.output = append([]byte(nil), sh.output[len(sh.output)-mcpShellOutputLimit:]...)
	}
	s.shellMu.Unlock()
}

func (s *mcpServer) finishShell(sh *persistentShell, state string, exitCode int, exitCodeSet bool, message string) {
	s.shellMu.Lock()
	if sh.state == "running" {
		sh.state = state
		sh.exitCode = exitCode
		sh.exitCodeSet = exitCodeSet
		sh.message = message
		sh.finished = time.Now()
	}
	s.shellMu.Unlock()
}

func (s *mcpServer) readShellLoop(ctx context.Context, sh *persistentShell) {
	for {
		_, payload, err := sh.conn.Read(ctx)
		if err != nil {
			s.finishShell(sh, "failed", 0, false, "terminal connection closed")
			return
		}
		var frame shellServerFrame
		if err := json.Unmarshal(payload, &frame); err != nil {
			continue
		}
		switch frame.Type {
		case "output":
			data, err := base64.StdEncoding.DecodeString(frame.Data)
			if err == nil {
				s.appendShellOutput(sh, data)
			}
		case "exit":
			code := 0
			if len(frame.Code) > 0 {
				_ = json.Unmarshal(frame.Code, &code)
			}
			s.finishShell(sh, "exited", code, true, "")
			return
		case "error":
			code := "SHELL_FAILED"
			var value string
			if json.Unmarshal(frame.Code, &value) == nil && strings.TrimSpace(value) != "" {
				code = strings.TrimSpace(value)
			}
			if strings.TrimSpace(frame.MessageKey) != "" {
				code += " (" + frame.MessageKey + ")"
			}
			s.finishShell(sh, "failed", 0, false, code)
			return
		}
	}
}

func (s *mcpServer) shellViewLocked(sh *persistentShell) mcpShellView {
	view := mcpShellView{
		ID:         sh.id,
		SessionID:  sh.sessionID,
		State:      sh.state,
		Columns:    sh.columns,
		Rows:       sh.rows,
		Message:    sh.message,
		StartedAt:  sh.started.UTC().Format(time.RFC3339),
		LastUsedAt: sh.lastUsed.UTC().Format(time.RFC3339),
	}
	if sh.exitCodeSet {
		code := sh.exitCode
		view.ExitCode = &code
	}
	if !sh.finished.IsZero() {
		view.FinishedAt = sh.finished.UTC().Format(time.RFC3339)
	}
	return view
}

func (s *mcpServer) shellOutputLocked(sh *persistentShell, after int64, maxBytes int) mcpShellOutput {
	limit := maxBytes
	if limit <= 0 {
		limit = mcpShellOutputDefaultBytes
	}
	if limit > mcpShellOutputMaxBytes {
		limit = mcpShellOutputMaxBytes
	}
	total := sh.total
	base := total - int64(len(sh.output))
	start := after
	lost := false
	switch {
	case after <= 0:
		start = base
	case after < base:
		lost = true
		start = base
	case after > total:
		lost = true
		start = total
	}
	end := start + int64(limit)
	if end > total {
		end = total
	}
	data := []byte(nil)
	if start < end {
		data = append([]byte(nil), sh.output[start-base:end-base]...)
	}
	return mcpShellOutput{
		Output:     string(data),
		BaseOffset: base,
		NextOffset: end,
		TotalBytes: total,
		Lost:       lost,
		Truncated:  end < total,
	}
}

type mcpShellOpenArgs struct {
	SessionID string `json:"sessionId"`
	Columns   int    `json:"columns"`
	Rows      int    `json:"rows"`
}

type mcpShellInputArgs struct {
	SessionID string `json:"sessionId"`
	ShellID   string `json:"shellId"`
	Data      string `json:"data"`
	Enter     bool   `json:"enter"`
}

type mcpShellPollArgs struct {
	SessionID string `json:"sessionId"`
	ShellID   string `json:"shellId"`
	After     int64  `json:"after"`
	MaxBytes  int    `json:"maxBytes"`
}

type mcpShellRefArgs struct {
	SessionID string `json:"sessionId"`
	ShellID   string `json:"shellId"`
}

type mcpSudoExecArgs struct {
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
}

func (s *mcpServer) shellClient() (*client, error) {
	handshake, err := cliapi.ReadHandshake(s.handshakePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errHandshake, err)
	}
	return &client{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", handshake.Port),
		token:   handshake.Token,
		timeout: s.timeout,
		stdout:  io.Discard,
		stderr:  io.Discard,
	}, nil
}

func (s *mcpServer) startShell(ctx context.Context, sessionID string, columns, rows int) (mcpShellView, error) {
	s.sweepShells(time.Now())
	c, err := s.shellClient()
	if err != nil {
		return mcpShellView{}, err
	}
	conn, err := c.dialShell(ctx, sessionID, columns, rows)
	if err != nil {
		return mcpShellView{}, err
	}
	shellCtx, cancel := context.WithCancel(context.Background())
	now := time.Now()
	sh := &persistentShell{
		id:        newMCPShellID(),
		sessionID: sessionID,
		columns:   columns,
		rows:      rows,
		conn:      conn,
		cancel:    cancel,
		state:     "running",
		started:   now,
		lastUsed:  now,
	}
	s.shellMu.Lock()
	if s.shells == nil {
		s.shells = make(map[string]*persistentShell)
	}
	s.shells[sh.id] = sh
	view := s.shellViewLocked(sh)
	s.shellMu.Unlock()
	go s.readShellLoop(shellCtx, sh)
	return view, nil
}

func (s *mcpServer) toolTerminalShellOpen(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpShellOpenArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	if sessionID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId is required")
	}
	columns, rows := args.Columns, args.Rows
	if columns < 0 || rows < 0 {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: columns and rows must not be negative")
	}
	if columns == 0 {
		columns = 80
	}
	if rows == 0 {
		rows = 24
	}
	if columns > mcpShellMaxColumns || rows > mcpShellMaxRows {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: columns and rows are too large")
	}
	view, err := s.startShell(ctx, sessionID, columns, rows)
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONValue(map[string]any{"shell": view}), nil
}

func (s *mcpServer) shellForInput(shellID, sessionID string) (*persistentShell, string) {
	s.sweepShells(time.Now())
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	sh := s.shells[shellID]
	if sh == nil {
		return nil, "unknown shell id: " + shellID + " (it may have expired; open a new shell)"
	}
	if sessionID != "" && sh.sessionID != sessionID {
		return nil, "the shell does not belong to the given sessionId"
	}
	if sh.state != "running" {
		return nil, "the shell is not running (state=" + sh.state + ")"
	}
	sh.lastUsed = time.Now()
	return sh, ""
}

func (s *mcpServer) writeShellFrame(ctx context.Context, sh *persistentShell, frame shellInputFrame) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, mcpShellFrameWriteTimeout)
	defer cancel()
	sh.writeMu.Lock()
	defer sh.writeMu.Unlock()
	return sh.conn.Write(ctx, websocket.MessageText, payload)
}

func (s *mcpServer) toolTerminalShellSend(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpShellInputArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	shellID := strings.TrimSpace(args.ShellID)
	if sessionID == "" || shellID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId and shellId are required")
	}
	data := args.Data
	if args.Enter {
		data += "\r"
	}
	if data == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: data is required")
	}
	if len(data) > mcpShellMaxInputBytes {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: data is too large (max 64 KiB)")
	}
	sh, message := s.shellForInput(shellID, sessionID)
	if sh == nil {
		return mcpToolError(message), nil
	}
	err := s.writeShellFrame(ctx, sh, shellInputFrame{
		Type: "input",
		Data: base64.StdEncoding.EncodeToString([]byte(data)),
	})
	if err != nil {
		return mcpToolError("failed to write to the persistent shell: " + err.Error()), nil
	}
	s.shellMu.Lock()
	view := s.shellViewLocked(sh)
	s.shellMu.Unlock()
	return mcpJSONValue(map[string]any{"written": true, "shell": view}), nil
}

func (s *mcpServer) toolTerminalShellPoll(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpShellPollArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	shellID := strings.TrimSpace(args.ShellID)
	if sessionID == "" || shellID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId and shellId are required")
	}
	if args.After < 0 {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: after must not be negative")
	}
	if args.MaxBytes < 0 {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: maxBytes must not be negative")
	}
	s.sweepShells(time.Now())
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	sh := s.shells[shellID]
	if sh == nil {
		return mcpToolError("unknown shell id: " + shellID + " (it may have expired)"), nil
	}
	if sh.sessionID != sessionID {
		return mcpToolError("the shell does not belong to the given sessionId"), nil
	}
	if sh.state == "running" {
		sh.lastUsed = time.Now()
	}
	output := s.shellOutputLocked(sh, args.After, args.MaxBytes)
	return mcpJSONValue(map[string]any{
		"shell":      s.shellViewLocked(sh),
		"output":     output.Output,
		"baseOffset": output.BaseOffset,
		"nextOffset": output.NextOffset,
		"totalBytes": output.TotalBytes,
		"lost":       output.Lost,
		"truncated":  output.Truncated,
	}), nil
}

func (s *mcpServer) toolTerminalShellStop(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpShellRefArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	shellID := strings.TrimSpace(args.ShellID)
	if sessionID == "" || shellID == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId and shellId are required")
	}
	s.sweepShells(time.Now())
	s.shellMu.Lock()
	sh := s.shells[shellID]
	if sh == nil {
		s.shellMu.Unlock()
		return mcpToolError("unknown shell id: " + shellID + " (it may have expired)"), nil
	}
	if sh.sessionID != sessionID {
		s.shellMu.Unlock()
		return mcpToolError("the shell does not belong to the given sessionId"), nil
	}
	if sh.state == "running" {
		sh.state = "stopped"
		sh.finished = time.Now()
	}
	view := s.shellViewLocked(sh)
	conn := sh.conn
	cancel := sh.cancel
	s.shellMu.Unlock()
	cancel()
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "shell closed")
	}
	return mcpJSONValue(map[string]any{"shell": view}), nil
}

func quotePOSIXShell(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

const mcpSudoCommandPrefix = "sudo -n -- sh -c "

func WrapMCPSudoCommand(command string) string {
	return mcpSudoCommandPrefix + quotePOSIXShell(command)
}

func UnwrapMCPSudoCommand(full string) (string, bool) {
	if !strings.HasPrefix(full, mcpSudoCommandPrefix) {
		return "", false
	}
	quoted := full[len(mcpSudoCommandPrefix):]
	if len(quoted) < 2 || quoted[0] != '\'' || quoted[len(quoted)-1] != '\'' {
		return "", false
	}
	inner := quoted[1 : len(quoted)-1]
	var decoded strings.Builder
	for len(inner) > 0 {
		nextQuote := strings.IndexByte(inner, '\'')
		if nextQuote < 0 {
			decoded.WriteString(inner)
			break
		}
		decoded.WriteString(inner[:nextQuote])

		if !strings.HasPrefix(inner[nextQuote:], `'\''`) {
			return "", false
		}
		decoded.WriteByte('\'')
		inner = inner[nextQuote+4:]
	}
	command := decoded.String()
	if WrapMCPSudoCommand(command) != full {
		return "", false
	}
	return command, true
}

func (s *mcpServer) toolTerminalSudoExec(ctx context.Context, rawArgs json.RawMessage) (mcpCallResult, *mcpRPCError) {
	var args mcpSudoExecArgs
	if rpcErr := decodeMCPArgs(rawArgs, &args); rpcErr != nil {
		return mcpCallResult{}, rpcErr
	}
	sessionID := strings.TrimSpace(args.SessionID)
	command := strings.TrimSpace(args.Command)
	if sessionID == "" || command == "" {
		return mcpCallResult{}, mcpInvalidParams("Invalid arguments: sessionId and command are required")
	}
	fullCommand := WrapMCPSudoCommand(command)
	raw, err := s.callAPI(ctx, "POST", "/v1/exec", map[string]string{
		"sessionId": sessionID,
		"command":   fullCommand,
	})
	if err != nil {
		return s.toolErrorResult(err), nil
	}
	return mcpJSONResult(raw), nil
}
