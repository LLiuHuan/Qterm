package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"changeme/internal/errno"
	"changeme/internal/mcpclient"
	"changeme/internal/model"
	"changeme/internal/preferences"
)

const aiMcpServersPreferenceKey = "qterm.aiMcpServers.v1"

const aiMcpServersDocumentVersion = 1

const aiMcpTestTimeout = 20 * time.Second

type aiMcpServersDocument struct {
	Version int                 `json:"version"`
	Servers []model.AIMcpServer `json:"servers"`
}

func newAIMcpServerID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {

		return "mcp-" + hex.EncodeToString([]byte(time.Now().Format("150405")))[:12]
	}
	return "mcp-" + hex.EncodeToString(buf[:])
}

func cloneAIMcpServer(server model.AIMcpServer) model.AIMcpServer {
	out := server
	if len(server.Args) > 0 {
		out.Args = append([]string(nil), server.Args...)
	}
	out.Env = cloneAIMcpStringMap(server.Env)
	out.Headers = cloneAIMcpStringMap(server.Headers)
	return out
}

func cloneAIMcpStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

func cloneAIMcpServers(servers []model.AIMcpServer) []model.AIMcpServer {
	if len(servers) == 0 {
		return nil
	}
	out := make([]model.AIMcpServer, 0, len(servers))
	for _, server := range servers {
		out = append(out, cloneAIMcpServer(server))
	}
	return out
}

func loadAIMcpServers(ctx context.Context, store *preferences.Store) []model.AIMcpServer {
	if store == nil {
		return nil
	}
	raw, ok, err := store.Get(ctx, aiMcpServersPreferenceKey)
	if err != nil {
		slog.Warn("ai mcp servers load failed", "error", err)
		return nil
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var document aiMcpServersDocument
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		slog.Warn("ai mcp servers document is corrupt; ignoring it", "error", err)
		return nil
	}
	if document.Version != 0 && document.Version != aiMcpServersDocumentVersion {
		slog.Warn("ai mcp servers document has an unknown version; ignoring it", "version", document.Version)
		return nil
	}
	out := make([]model.AIMcpServer, 0, len(document.Servers))
	seen := make(map[string]struct{}, len(document.Servers))
	for _, stored := range document.Servers {
		normalized, normalizeErr := model.NormalizeAIMcpServer(stored)
		if normalizeErr != nil {
			slog.Warn("ai mcp server entry is invalid; skipped", "id", stored.ID)
			continue
		}
		if normalized.ID == "" {

			normalized.ID = newAIMcpServerID()
		}
		if _, dup := seen[normalized.ID]; dup {
			slog.Warn("ai mcp server entry has a duplicate id; skipped", "id", normalized.ID)
			continue
		}
		seen[normalized.ID] = struct{}{}
		out = append(out, normalized)
		if len(out) >= model.MaxAIMcpServers {
			break
		}
	}
	return out
}

func saveAIMcpServers(ctx context.Context, store *preferences.Store, servers []model.AIMcpServer) error {
	if store == nil {
		return errno.New(errno.CodeStoreFailed, "ai.mcp.save_failed", "")
	}
	doc := aiMcpServersDocument{
		Version: aiMcpServersDocumentVersion,
		Servers: cloneAIMcpServers(servers),
	}
	if doc.Servers == nil {
		doc.Servers = []model.AIMcpServer{}
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "ai.mcp.save_failed", "")
	}
	if err := store.Set(ctx, aiMcpServersPreferenceKey, string(data)); err != nil {
		slog.Warn("ai mcp servers save failed", "error", err)
		return errno.New(errno.CodeStoreFailed, "ai.mcp.save_failed", "")
	}
	return nil
}

func aiMcpServerIndexByID(servers []model.AIMcpServer, id string) int {
	for index, server := range servers {
		if server.ID == id {
			return index
		}
	}
	return -1
}

func aiMcpValidationError(err error) error {
	var validation *model.ValidationError
	if errors.As(err, &validation) {
		detail := validation.Field + ": " + validation.Reason
		if !utf8.ValidString(detail) {
			detail = ""
		}
		return errno.New(errno.CodeInvalidArg, "ai.mcp.invalid_config", detail)
	}
	return publicError(err)
}

func mcpSafeDetail(err error) string {
	if err == nil {
		return ""
	}
	text := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(err.Error()))
	if utf8.RuneCountInString(text) > 240 {
		text = string([]rune(text)[:240]) + "…"
	}
	return text
}

func aiMcpConfig(server model.AIMcpServer) mcpclient.Config {
	cfg := mcpclient.Config{
		Transport: server.Transport,
		Command:   server.Command,
		Args:      append([]string(nil), server.Args...),
		Env:       cloneAIMcpStringMap(server.Env),
		URL:       server.URL,
		Headers:   cloneAIMcpStringMap(server.Headers),
	}

	if strings.EqualFold(strings.TrimSpace(server.Transport), "http") && strings.TrimSpace(server.ID) != "" {
		cfg.ReuseSession = true
		cfg.SessionKey = server.ID
	}
	return cfg
}

func aiMcpToolInfos(serverID, serverName string, tools []mcpclient.ToolInfo) []model.AIMcpToolInfo {
	out := make([]model.AIMcpToolInfo, 0, len(tools))
	for _, tool := range tools {
		out = append(out, model.AIMcpToolInfo{
			ServerID:    serverID,
			ServerName:  serverName,
			Name:        tool.Name,
			Description: tool.Description,
			ReadOnly:    tool.ReadOnly,
			Destructive: tool.Destructive,
		})
	}
	return out
}

func mapMcpConnectError(ctx context.Context, err error) error {
	detail := mcpSafeDetail(err)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		detail = "timed out"
	}
	if detail == "" {
		detail = "connection failed"
	}
	return errno.New(errno.CodeConnFailed, "ai.mcp.test_failed", detail)
}

func (s *Service) AIMcpServers() ([]model.AIMcpServer, error) {
	if s == nil {
		return nil, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	servers := loadAIMcpServers(context.Background(), s.preferences)
	return cloneAIMcpServers(servers), nil
}

func (s *Service) AIMcpSaveServer(input model.AIMcpServer) (model.AIMcpServer, error) {
	if s == nil {
		return model.AIMcpServer{}, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	normalized, err := model.NormalizeAIMcpServer(input)
	if err != nil {
		return model.AIMcpServer{}, aiMcpValidationError(err)
	}
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	ctx := context.Background()
	servers := loadAIMcpServers(ctx, s.preferences)
	var previous model.AIMcpServer
	hadPrevious := false
	if normalized.ID == "" {
		if len(servers) >= model.MaxAIMcpServers {
			return model.AIMcpServer{}, errno.New(errno.CodeInvalidArg, "ai.mcp.too_many", "")
		}
		normalized.ID = newAIMcpServerID()
		for aiMcpServerIndexByID(servers, normalized.ID) >= 0 {
			normalized.ID = newAIMcpServerID()
		}
		servers = append(servers, normalized)
	} else {
		index := aiMcpServerIndexByID(servers, normalized.ID)
		if index < 0 {
			return model.AIMcpServer{}, errno.New(errno.CodeNotFound, "ai.mcp.not_found", "")
		}
		previous = servers[index]
		hadPrevious = true
		servers[index] = normalized
	}
	if err := saveAIMcpServers(ctx, s.preferences, servers); err != nil {
		return model.AIMcpServer{}, err
	}
	if hadPrevious && (previous.URL != normalized.URL ||
		previous.Transport != normalized.Transport ||
		previous.OAuth != normalized.OAuth ||
		previous.OAuthClientID != normalized.OAuthClientID) {

		s.clearAIMcpOAuthForServer(normalized.ID)
	}
	return cloneAIMcpServer(normalized), nil
}

func (s *Service) AIMcpDeleteServer(serverID string) error {
	if s == nil {
		return errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return errno.New(errno.CodeInvalidArg, "ai.mcp.not_found", "")
	}
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	ctx := context.Background()
	servers := loadAIMcpServers(ctx, s.preferences)
	index := aiMcpServerIndexByID(servers, id)
	if index < 0 {
		return errno.New(errno.CodeNotFound, "ai.mcp.not_found", "")
	}
	servers = append(servers[:index], servers[index+1:]...)
	if err := saveAIMcpServers(ctx, s.preferences, servers); err != nil {
		return err
	}

	policies := loadAIMcpToolPolicies(ctx, s.preferences)
	kept := make([]model.AIMcpToolPolicy, 0, len(policies))
	for _, policy := range policies {
		if policy.ServerID != id {
			kept = append(kept, policy)
		}
	}
	if len(kept) != len(policies) {
		if err := saveAIMcpToolPolicies(ctx, s.preferences, kept); err != nil {
			return err
		}
	}

	s.clearAIMcpOAuthForServer(id)
	return nil
}

func (s *Service) AIMcpTestServer(input model.AIMcpServer) (model.AIMcpTestResult, error) {
	if s == nil {
		return model.AIMcpTestResult{}, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	normalized, err := model.NormalizeAIMcpServer(input)
	if err != nil {
		return model.AIMcpTestResult{}, aiMcpValidationError(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), aiMcpTestTimeout)
	defer cancel()
	cfg, cfgErr := s.aiMcpConfigFor(ctx, normalized)
	if cfgErr != nil {
		return model.AIMcpTestResult{}, cfgErr
	}
	info, tools, inspectErr := mcpclient.Inspect(ctx, cfg)
	if inspectErr != nil {
		return model.AIMcpTestResult{}, mapMcpConnectError(ctx, inspectErr)
	}
	return model.AIMcpTestResult{
		ServerName:      normalized.Name,
		ProtocolVersion: info.ProtocolVersion,
		Tools:           aiMcpToolInfos(normalized.ID, normalized.Name, tools),
	}, nil
}

func (s *Service) AIMcpServerTools(serverID string) (model.AIMcpTestResult, error) {
	if s == nil {
		return model.AIMcpTestResult{}, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return model.AIMcpTestResult{}, errno.New(errno.CodeInvalidArg, "ai.mcp.not_found", "")
	}
	s.aiMcpMu.Lock()
	servers := loadAIMcpServers(context.Background(), s.preferences)
	s.aiMcpMu.Unlock()
	index := aiMcpServerIndexByID(servers, id)
	if index < 0 {
		return model.AIMcpTestResult{}, errno.New(errno.CodeNotFound, "ai.mcp.not_found", "")
	}
	server := servers[index]
	ctx, cancel := context.WithTimeout(context.Background(), aiMcpTestTimeout)
	defer cancel()
	cfg, cfgErr := s.aiMcpConfigFor(ctx, server)
	if cfgErr != nil {
		return model.AIMcpTestResult{}, cfgErr
	}
	info, tools, inspectErr := mcpclient.Inspect(ctx, cfg)
	if inspectErr != nil {
		return model.AIMcpTestResult{}, mapMcpConnectError(ctx, inspectErr)
	}
	return model.AIMcpTestResult{
		ServerName:      server.Name,
		ProtocolVersion: info.ProtocolVersion,
		Tools:           aiMcpToolInfos(server.ID, server.Name, tools),
	}, nil
}

func shellDisplayArg(value string) string {
	if value == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(value, " \t\"") {
			return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
		}
		return value
	}
	if !strings.ContainsAny(value, " \t'\"\\$`&|;()<>*?[]{}!#~") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (s *Service) AIExternalAgentAccess() (model.AIExternalAgentAccess, error) {
	if s == nil {
		return model.AIExternalAgentAccess{}, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	cli := "qterm-cli"
	if state := s.cliToolService().StateOrZero(); strings.TrimSpace(state.BinaryPath) != "" && state.BinaryAvailable {
		cli = state.BinaryPath
	}
	quoted := shellDisplayArg(cli)
	return model.AIExternalAgentAccess{
		Command:         quoted,
		ClaudeReadWrite: "claude mcp add qterm -- " + quoted + " mcp",
		ClaudeReadOnly:  "claude mcp add qterm -- " + quoted + " mcp --read-only",
		JSONReadWrite:   model.ExternalAgentJSON(cli, []string{"mcp"}),
		JSONReadOnly:    model.ExternalAgentJSON(cli, []string{"mcp", "--read-only"}),
	}, nil
}
