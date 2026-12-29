package mcpaccess

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const preferenceKey = "qterm.mcpAccess.v1"

type Mode string

const (
	ModeObserve Mode = "observe"

	ModeAsk Mode = "ask"

	ModeAllowAll Mode = "allow-all"
)

const (
	TransportHTTP    = "http"
	TransportStdio   = "stdio"
	TransportUnknown = "unknown"
)

func NormalizeTransport(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case TransportHTTP:
		return TransportHTTP
	case TransportStdio:
		return TransportStdio
	default:
		return TransportUnknown
	}
}

type Settings struct {
	Mode         Mode     `json:"mode"`
	AllowedTools []string `json:"allowedTools"`
	AllowedHosts []string `json:"allowedHosts"`

	TransferRoot string `json:"transferRoot"`
}

type AuditEntry struct {
	ID        string `json:"id"`
	Time      string `json:"time"`
	Tool      string `json:"tool"`
	Transport string `json:"transport,omitempty"`
	HostID    string `json:"hostId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Target    string `json:"target,omitempty"`

	TargetRedacted bool   `json:"targetRedacted,omitempty"`
	Decision       string `json:"decision"`
	Outcome        string `json:"outcome"`
	ErrorCode      string `json:"errorCode,omitempty"`
}

type State struct {
	Settings Settings     `json:"settings"`
	Audit    []AuditEntry `json:"audit"`
}

type Authorization struct {
	Tool      string `json:"tool"`
	Transport string `json:"transport,omitempty"`
	HostID    string `json:"hostId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Target    string `json:"target,omitempty"`
}

type Decision struct {
	Allowed bool   `json:"allowed"`
	AuditID string `json:"auditId,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type PendingApproval struct {
	ID        string `json:"id"`
	Tool      string `json:"tool"`
	HostID    string `json:"hostId,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Target    string `json:"target,omitempty"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
}

type approvalResolution struct {
	Decision Decision
}

type approvalWaiter struct {
	view   PendingApproval
	result chan approvalResolution
}

type Store interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key string, value string) error
}

type Service struct {
	store       Store
	mu          sync.Mutex
	state       State
	loaded      bool
	now         func() time.Time
	approvals   map[string]*approvalWaiter
	lockedCheck func() bool

	approvalTimeout time.Duration
}

const (
	maxAuditEntries             = 200
	ApprovalTimeout             = 120 * time.Second
	pendingApprovalPollInterval = 200 * time.Millisecond
)

var ErrApprovalNotFound = errors.New("MCP approval is not pending")

func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now, approvals: make(map[string]*approvalWaiter), approvalTimeout: ApprovalTimeout}
}

func (s *Service) approvalTimeoutValue() time.Duration {
	if s.approvalTimeout > 0 {
		return s.approvalTimeout
	}
	return ApprovalTimeout
}

func DefaultSettings() Settings {
	return Settings{Mode: ModeObserve, AllowedTools: []string{}, AllowedHosts: []string{}, TransferRoot: ""}
}

func NormalizeSettings(value Settings) Settings {
	mode := Mode(strings.TrimSpace(string(value.Mode)))
	if mode != ModeAllowAll && mode != ModeAsk {
		mode = ModeObserve
	}
	return Settings{
		Mode:         mode,
		AllowedTools: cleanList(value.AllowedTools),
		AllowedHosts: cleanList(value.AllowedHosts),
		TransferRoot: strings.TrimSpace(value.TransferRoot),
	}
}

func cleanList(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

type ToolInfo struct {
	Name     string `json:"name"`
	ReadOnly bool   `json:"readOnly"`
}

var toolCatalog = []ToolInfo{
	{Name: "status", ReadOnly: true},
	{Name: "hosts", ReadOnly: true},
	{Name: "sessions", ReadOnly: true},
	{Name: "open_session", ReadOnly: false},
	{Name: "close_session", ReadOnly: false},
	{Name: "exec", ReadOnly: false},
	{Name: "sftp_list", ReadOnly: true},
	{Name: "sftp_read", ReadOnly: true},
	{Name: "sftp_write", ReadOnly: false},
	{Name: "sftp_upload", ReadOnly: false},
	{Name: "sftp_download", ReadOnly: false},
	{Name: "terminal_read", ReadOnly: true},
	{Name: "terminal_send", ReadOnly: false},
	{Name: "terminal_start", ReadOnly: false},
	{Name: "terminal_poll", ReadOnly: true},
	{Name: "terminal_stop", ReadOnly: false},
	{Name: "terminal_jobs", ReadOnly: true},
	{Name: "terminal_shell_open", ReadOnly: false},
	{Name: "terminal_shell_send", ReadOnly: false},
	{Name: "terminal_shell_poll", ReadOnly: true},
	{Name: "terminal_shell_stop", ReadOnly: false},
	{Name: "terminal_sudo_exec", ReadOnly: false},
}

func ToolCatalog() []ToolInfo {
	return append([]ToolInfo(nil), toolCatalog...)
}

func IsReadOnlyTool(tool string) bool {
	for _, item := range toolCatalog {
		if item.Name == tool {
			return item.ReadOnly
		}
	}
	return false
}

func RequiresAllowAll(tool string) bool {
	switch tool {
	case "terminal_shell_open", "terminal_shell_send", "terminal_shell_poll", "terminal_shell_stop", "terminal_sudo_exec":
		return true
	default:
		return false
	}
}

func (s *Service) nowTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Service) ensureLoadedLocked(ctx context.Context) error {
	if s.loaded {
		return nil
	}
	s.state = State{Settings: DefaultSettings(), Audit: []AuditEntry{}}
	if s.store != nil {
		raw, ok, err := s.store.Get(ctx, preferenceKey)
		if err != nil {
			return fmt.Errorf("load MCP access settings: %w", err)
		}
		if ok && strings.TrimSpace(raw) != "" {
			var loaded State
			if err := json.Unmarshal([]byte(raw), &loaded); err != nil {
				return fmt.Errorf("decode MCP access state: %w", err)
			}
			loaded.Settings = NormalizeSettings(loaded.Settings)
			if loaded.Audit == nil {
				loaded.Audit = []AuditEntry{}
			}
			s.state = loaded
		}
	}
	s.loaded = true

	if s.sanitizeAuditTargetsLocked() {
		if err := s.persistLocked(ctx); err != nil {
			s.loaded = false
			return fmt.Errorf("persist sanitized MCP audit state: %w", err)
		}
	}
	return nil
}

func (s *Service) sanitizeAuditTargetsLocked() bool {
	changed := false
	for i := range s.state.Audit {
		entry := &s.state.Audit[i]
		if entry.TargetRedacted {
			continue
		}
		target := auditEntryTarget(entry.Tool, entry.Target)
		redacted := target != ""
		if entry.Target != target || entry.TargetRedacted != redacted {
			entry.Target = target
			entry.TargetRedacted = redacted
			changed = true
		}
	}
	return changed
}

func (s *Service) persistLocked(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	encoded, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	return s.store.Set(ctx, preferenceKey, string(encoded))
}

func cloneState(state State) State {
	out := State{Settings: state.Settings, Audit: make([]AuditEntry, len(state.Audit))}
	out.Settings.AllowedTools = append([]string{}, state.Settings.AllowedTools...)
	out.Settings.AllowedHosts = append([]string{}, state.Settings.AllowedHosts...)
	copy(out.Audit, state.Audit)
	for i := range out.Audit {

		out.Audit[i].Transport = NormalizeTransport(out.Audit[i].Transport)
	}
	return out
}

func (s *Service) State(ctx context.Context) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return State{}, err
	}
	return cloneState(s.state), nil
}

func (s *Service) Policy(ctx context.Context) (Settings, error) {
	state, err := s.State(ctx)
	if err != nil {
		return Settings{}, err
	}
	return state.Settings, nil
}

func (s *Service) ApplySettings(ctx context.Context, value Settings) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return State{}, err
	}
	s.state.Settings = NormalizeSettings(value)

	for id, waiter := range s.approvals {
		delete(s.approvals, id)
		if entry := s.auditEntryLocked(id); entry != nil {
			entry.Decision = "denied"
			entry.Outcome = "denied"
			entry.ErrorCode = "MCP_ACCESS_CHANGED"
		}
		waiter.result <- approvalResolution{Decision: Decision{
			Allowed: false,
			AuditID: id,
			Reason:  "MCP access settings changed while waiting for approval",
		}}
	}
	if err := s.persistLocked(ctx); err != nil {
		return State{}, err
	}
	return cloneState(s.state), nil
}

func (s *Service) ClearAudit(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	s.state.Audit = []AuditEntry{}
	return s.persistLocked(ctx)
}

func newAuditID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("a%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}

func truncateRunes(value string, limit int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

const (
	auditTargetLimit      = 512
	auditCommandHeadLimit = 48
	auditPathSummaryLimit = 80
)

func auditEntryTarget(tool, target string) string {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return ""
	}
	switch tool {
	case "exec", "terminal_start", "terminal_sudo_exec":
		return summarizeAuditCommand(trimmed)
	case "terminal_send", "terminal_shell_send":
		return fmt.Sprintf("<input: %d bytes>", len(target))
	case "sftp_list", "sftp_read", "sftp_write", "sftp_upload", "sftp_download":
		return summarizeAuditPath(trimmed)
	default:
		return truncateRunes(trimmed, auditTargetLimit)
	}
}

func summarizeAuditCommand(command string) string {
	fields := strings.Fields(command)
	if len(fields) < 2 || !safeAuditCommandHead(fields[0]) {
		return "<command>"
	}
	return "<command> " + fields[0]
}

func safeAuditCommandHead(value string) bool {
	if value == "" || len(value) > auditCommandHeadLimit {
		return false
	}
	for i, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			continue
		case i > 0 && r >= '0' && r <= '9':
			continue
		case i > 0 && (r == '.' || r == '_' || r == '-' || r == '+'):
			continue
		default:
			return false
		}
	}
	return true
}

func summarizeAuditPath(target string) string {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return ""
	}
	separator := "/"
	if !strings.Contains(trimmed, "/") && strings.Contains(trimmed, "\\") {
		separator = "\\"
	}
	root := ""
	rest := trimmed
	if strings.HasPrefix(rest, separator) {
		root = separator
		rest = strings.TrimLeft(rest, separator)
	}
	isDir := strings.HasSuffix(rest, separator)
	rest = strings.TrimRight(rest, separator)
	if rest == "" {
		return "<path>"
	}
	parts := strings.Split(rest, separator)
	directories := parts
	if !isDir && len(parts) > 0 {
		directories = parts[:len(parts)-1]
	}
	if len(directories) == 0 {
		return "<path>"
	}
	if len(directories) > 2 {
		directories = directories[:2]
	}
	for _, part := range directories {
		if !safeAuditPathPart(part) {
			return "<path>"
		}
	}
	summary := "<path> " + root + strings.Join(directories, separator)
	if !strings.HasSuffix(summary, separator) {
		summary += separator
	}
	summary += "…"
	return truncateRunes(summary, auditPathSummaryLimit)
}

func safeAuditPathPart(part string) bool {
	if part == "" || len(part) > 64 {
		return false
	}
	for _, r := range part {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			continue
		case r == '.' || r == '_' || r == '-' || r == '@' || r == '+' || r == '~':
			continue
		default:
			return false
		}
	}
	return true
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func (s *Service) appendAuditLocked(entry AuditEntry) {
	s.state.Audit = append(s.state.Audit, entry)
	if len(s.state.Audit) > maxAuditEntries {
		s.state.Audit = append([]AuditEntry(nil), s.state.Audit[len(s.state.Audit)-maxAuditEntries:]...)
	}
}

func (s *Service) auditEntryLocked(id string) *AuditEntry {
	for i := range s.state.Audit {
		if s.state.Audit[i].ID == id {
			return &s.state.Audit[i]
		}
	}
	return nil
}

func (s *Service) SetLockedCheck(locked func() bool) {
	s.mu.Lock()
	s.lockedCheck = locked
	s.mu.Unlock()
}

func (s *Service) lockedNow() bool {
	s.mu.Lock()
	fn := s.lockedCheck
	s.mu.Unlock()
	return fn != nil && fn()
}

func (s *Service) PendingApprovals() []PendingApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PendingApproval, 0, len(s.approvals))
	for _, waiter := range s.approvals {
		out = append(out, waiter.view)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out
}

func (s *Service) Authorize(ctx context.Context, request Authorization) (Decision, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		s.mu.Unlock()
		return Decision{}, err
	}
	tool := strings.TrimSpace(request.Tool)
	settings := s.state.Settings
	reason := ""
	switch {
	case tool == "":
		reason = "tool name is required"
	case len(settings.AllowedTools) > 0 && !contains(settings.AllowedTools, tool):
		reason = "tool is not in the MCP tool allowlist"
	case RequiresAllowAll(tool) && settings.Mode != ModeAllowAll:
		reason = "this tool requires allow-all MCP access"
	case settings.Mode == ModeObserve && !IsReadOnlyTool(tool):
		reason = "MCP access is read-only (observe mode)"
	case request.HostID != "" && len(settings.AllowedHosts) > 0 && !contains(settings.AllowedHosts, request.HostID):
		reason = "host is not in the MCP host allowlist"
	}
	redactedTarget := auditEntryTarget(tool, request.Target)
	entry := AuditEntry{
		ID:        newAuditID(),
		Time:      s.nowTime().UTC().Format(time.RFC3339),
		Tool:      tool,
		Transport: NormalizeTransport(request.Transport),
		HostID:    request.HostID,
		SessionID: request.SessionID,
		Target:    redactedTarget,

		TargetRedacted: redactedTarget != "",
		Decision:       "allowed",
		Outcome:        "pending",
	}
	if reason != "" {
		entry.Decision = "denied"
		entry.Outcome = "denied"
		entry.ErrorCode = "MCP_ACCESS_DENIED"
		s.appendAuditLocked(entry)
		if err := s.persistLocked(ctx); err != nil {
			s.mu.Unlock()
			return Decision{}, err
		}
		s.mu.Unlock()
		return Decision{Allowed: false, Reason: reason, AuditID: entry.ID}, nil
	}

	if settings.Mode == ModeAsk && !IsReadOnlyTool(tool) {
		now := s.nowTime()
		entry.Decision = "pending"
		entry.Outcome = "pending"
		s.appendAuditLocked(entry)
		if s.approvals == nil {
			s.approvals = make(map[string]*approvalWaiter)
		}
		waiter := &approvalWaiter{
			view: PendingApproval{
				ID:        entry.ID,
				Tool:      tool,
				HostID:    request.HostID,
				SessionID: request.SessionID,
				Target:    truncateRunes(request.Target, 512),
				CreatedAt: now.UTC().Format(time.RFC3339Nano),
				ExpiresAt: now.Add(s.approvalTimeoutValue()).UTC().Format(time.RFC3339Nano),
			},
			result: make(chan approvalResolution, 1),
		}
		s.approvals[entry.ID] = waiter
		if err := s.persistLocked(ctx); err != nil {
			delete(s.approvals, entry.ID)
			s.mu.Unlock()
			return Decision{}, err
		}
		s.mu.Unlock()
		return s.waitForApproval(ctx, entry.ID, waiter)
	}

	s.appendAuditLocked(entry)
	if err := s.persistLocked(ctx); err != nil {
		s.mu.Unlock()
		return Decision{}, err
	}
	s.mu.Unlock()
	return Decision{Allowed: true, AuditID: entry.ID}, nil
}

func (s *Service) waitForApproval(ctx context.Context, id string, waiter *approvalWaiter) (Decision, error) {
	timer := time.NewTimer(s.approvalTimeoutValue())
	defer timer.Stop()
	ticker := time.NewTicker(pendingApprovalPollInterval)
	defer ticker.Stop()
	for {
		if s.lockedNow() {
			if decision, won, err := s.denyPendingApproval(ctx, id, "MCP_APP_LOCKED", "the application was locked before approval"); won {
				return decision, err
			}
			return (<-waiter.result).Decision, nil
		}
		select {
		case resolution := <-waiter.result:
			return resolution.Decision, nil
		case <-ctx.Done():
			if decision, won, err := s.denyPendingApproval(ctx, id, "MCP_APPROVAL_CANCELLED", "the request was cancelled before approval"); won {
				return decision, err
			}
			return (<-waiter.result).Decision, nil
		case <-timer.C:
			if decision, won, err := s.denyPendingApproval(ctx, id, "MCP_APPROVAL_TIMEOUT", "the approval request timed out after 120 seconds"); won {
				return decision, err
			}
			return (<-waiter.result).Decision, nil
		case <-ticker.C:
		}
	}
}

func (s *Service) denyPendingApproval(ctx context.Context, id, code, reason string) (Decision, bool, error) {
	s.mu.Lock()
	waiter, ok := s.approvals[id]
	if !ok {
		s.mu.Unlock()
		return Decision{}, false, nil
	}
	delete(s.approvals, id)
	if entry := s.auditEntryLocked(id); entry != nil {
		entry.Decision = "denied"
		entry.Outcome = "denied"
		entry.ErrorCode = code
	}
	persistCtx := ctx
	if ctx != nil {
		persistCtx = context.WithoutCancel(ctx)
	} else {
		persistCtx = context.Background()
	}
	err := s.persistLocked(persistCtx)
	decision := Decision{Allowed: false, AuditID: id, Reason: reason}
	waiter.result <- approvalResolution{Decision: decision}
	s.mu.Unlock()
	return decision, true, err
}

func (s *Service) DecideApproval(ctx context.Context, id string, approve bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	waiter, ok := s.approvals[id]
	if !ok {
		return ErrApprovalNotFound
	}
	decision := Decision{Allowed: approve, AuditID: id}
	if approve {
		if entry := s.auditEntryLocked(id); entry != nil {
			entry.Decision = "allowed"
			entry.Outcome = "pending"
			entry.ErrorCode = ""
		}
	} else {
		if entry := s.auditEntryLocked(id); entry != nil {
			entry.Decision = "denied"
			entry.Outcome = "denied"
			entry.ErrorCode = "MCP_APPROVAL_DENIED"
		}
		decision.Reason = "the user denied the MCP tool call"
	}
	if err := s.persistLocked(ctx); err != nil {
		return err
	}
	delete(s.approvals, id)
	waiter.result <- approvalResolution{Decision: decision}
	return nil
}

func (s *Service) Complete(ctx context.Context, auditID string, ok bool, errorCode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(ctx); err != nil {
		return err
	}
	for i := range s.state.Audit {
		if s.state.Audit[i].ID != auditID {
			continue
		}
		if ok {
			s.state.Audit[i].Outcome = "success"
			s.state.Audit[i].ErrorCode = ""
		} else {
			s.state.Audit[i].Outcome = "error"
			s.state.Audit[i].ErrorCode = truncateRunes(errorCode, 120)
		}
		return s.persistLocked(ctx)
	}
	return nil
}

var ErrInvalidSettings = errors.New("invalid MCP access settings")
