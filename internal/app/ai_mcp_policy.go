package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"changeme/internal/ai"
	"changeme/internal/errno"
	"changeme/internal/model"
	"changeme/internal/preferences"
)

const (
	aiMcpToolPoliciesPreferenceKey   = "qterm.aiMcpToolPolicies.v1"
	aiMcpToolPoliciesDocumentVersion = 1
)

type aiMcpToolPoliciesDocument struct {
	Version  int                     `json:"version"`
	Policies []model.AIMcpToolPolicy `json:"policies"`
}

func cloneAIMcpToolPolicies(policies []model.AIMcpToolPolicy) []model.AIMcpToolPolicy {
	if len(policies) == 0 {
		return nil
	}
	out := make([]model.AIMcpToolPolicy, len(policies))
	copy(out, policies)
	return out
}

func aiMcpToolPolicyKey(serverID, tool string) string {
	return serverID + "\x00" + tool
}

func aiMcpToolPolicyIndex(policies []model.AIMcpToolPolicy, serverID, tool string) int {
	for index, policy := range policies {
		if policy.ServerID == serverID && policy.Tool == tool {
			return index
		}
	}
	return -1
}

func loadAIMcpToolPolicies(ctx context.Context, store *preferences.Store) []model.AIMcpToolPolicy {
	if store == nil {
		return nil
	}
	raw, ok, err := store.Get(ctx, aiMcpToolPoliciesPreferenceKey)
	if err != nil {
		slog.Warn("ai mcp tool policies load failed", "error", err)
		return nil
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var document aiMcpToolPoliciesDocument
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		slog.Warn("ai mcp tool policies document is corrupt; ignoring it", "error", err)
		return nil
	}
	if document.Version != 0 && document.Version != aiMcpToolPoliciesDocumentVersion {
		slog.Warn("ai mcp tool policies document has an unknown version; ignoring it", "version", document.Version)
		return nil
	}
	out := make([]model.AIMcpToolPolicy, 0, len(document.Policies))
	seen := make(map[string]int, len(document.Policies))
	for _, stored := range document.Policies {
		normalized, normalizeErr := model.NormalizeAIMcpToolPolicy(stored)
		if normalizeErr != nil {
			slog.Warn("ai mcp tool policy entry is invalid; skipped", "serverId", stored.ServerID, "tool", stored.Tool)
			continue
		}
		key := aiMcpToolPolicyKey(normalized.ServerID, normalized.Tool)
		if index, exists := seen[key]; exists {
			out[index] = normalized
			continue
		}
		if len(out) >= model.MaxAIMcpToolPolicies {
			break
		}
		seen[key] = len(out)
		out = append(out, normalized)
	}
	return out
}

func saveAIMcpToolPolicies(ctx context.Context, store *preferences.Store, policies []model.AIMcpToolPolicy) error {
	if store == nil {
		return errno.New(errno.CodeStoreFailed, "ai.mcp.save_failed", "")
	}
	doc := aiMcpToolPoliciesDocument{
		Version:  aiMcpToolPoliciesDocumentVersion,
		Policies: cloneAIMcpToolPolicies(policies),
	}
	if doc.Policies == nil {
		doc.Policies = []model.AIMcpToolPolicy{}
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "ai.mcp.save_failed", "")
	}
	if err := store.Set(ctx, aiMcpToolPoliciesPreferenceKey, string(data)); err != nil {
		slog.Warn("ai mcp tool policies save failed", "error", err)
		return errno.New(errno.CodeStoreFailed, "ai.mcp.save_failed", "")
	}
	return nil
}

func (s *Service) loadAIMcpToolPoliciesForRun(ctx context.Context) []ai.AgentMcpToolPolicy {
	if s == nil {
		return nil
	}
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	policies := loadAIMcpToolPolicies(ctx, s.preferences)
	if len(policies) == 0 {
		return nil
	}
	out := make([]ai.AgentMcpToolPolicy, 0, len(policies))
	for _, policy := range policies {
		out = append(out, ai.AgentMcpToolPolicy{
			ServerID: policy.ServerID,
			Tool:     policy.Tool,
			Policy:   policy.Policy,
		})
	}
	return out
}

func (s *Service) AIMcpToolPolicies() ([]model.AIMcpToolPolicy, error) {
	if s == nil {
		return nil, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	return cloneAIMcpToolPolicies(loadAIMcpToolPolicies(context.Background(), s.preferences)), nil
}

func (s *Service) AIMcpSetToolPolicy(serverID, tool, policy string) ([]model.AIMcpToolPolicy, error) {
	if s == nil {
		return nil, errno.New(errno.CodeStoreFailed, "ai.mcp.unavailable", "")
	}
	serverID = strings.TrimSpace(serverID)
	tool = strings.TrimSpace(tool)
	policy = strings.ToLower(strings.TrimSpace(policy))
	if serverID == "" || tool == "" {
		return nil, errno.New(errno.CodeInvalidArg, "ai.mcp.invalid_config", "serverId and tool are required")
	}
	s.aiMcpMu.Lock()
	defer s.aiMcpMu.Unlock()
	ctx := context.Background()
	if aiMcpServerIndexByID(loadAIMcpServers(ctx, s.preferences), serverID) < 0 {
		return nil, errno.New(errno.CodeNotFound, "ai.mcp.not_found", "")
	}
	policies := loadAIMcpToolPolicies(ctx, s.preferences)
	index := aiMcpToolPolicyIndex(policies, serverID, tool)
	if policy == "" {
		if index >= 0 {
			policies = append(policies[:index], policies[index+1:]...)
		}
	} else {
		normalized, err := model.NormalizeAIMcpToolPolicy(model.AIMcpToolPolicy{
			ServerID: serverID,
			Tool:     tool,
			Policy:   policy,
		})
		if err != nil {
			return nil, aiMcpValidationError(err)
		}
		if index >= 0 {
			policies[index] = normalized
		} else {
			if len(policies) >= model.MaxAIMcpToolPolicies {
				return nil, errno.New(errno.CodeInvalidArg, "ai.mcp.too_many_policies", "")
			}
			policies = append(policies, normalized)
		}
	}
	if err := saveAIMcpToolPolicies(ctx, s.preferences, policies); err != nil {
		return nil, err
	}
	return cloneAIMcpToolPolicies(policies), nil
}
