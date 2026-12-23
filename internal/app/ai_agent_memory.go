package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"

	"changeme/internal/ai"
	"changeme/internal/errno"
)

const aiRememberedToolsPreferenceKey = "qterm.aiRememberedTools.v1"

func (s *Service) loadRememberedAITools(ctx context.Context) []string {
	if s == nil || s.preferences == nil {
		return nil
	}
	raw, ok, err := s.preferences.Get(ctx, aiRememberedToolsPreferenceKey)
	if err != nil {
		slog.Warn("ai remembered tools unreadable; starting with none", "error", err)
		return nil
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		slog.Warn("ai remembered tools are corrupt; starting with none", "error", err)
		return nil
	}
	return normalizeRememberedAITools(names)
}

func normalizeRememberedAITools(names []string) []string {
	seen := make(map[string]bool, len(names))
	tools := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || !ai.RememberableToolKind(ai.StepKind(name)) {
			continue
		}
		seen[name] = true
		tools = append(tools, name)
	}
	sort.Strings(tools)
	return tools
}

func (s *Service) saveRememberedAITools(ctx context.Context, names []string) error {
	if s == nil || s.preferences == nil {
		return errno.New(errno.CodeStoreFailed, "ai.remembered_tools.unavailable", "")
	}
	normalized := normalizeRememberedAITools(names)
	if normalized == nil {
		normalized = []string{}
	}
	payload, err := json.Marshal(normalized)
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "ai.remembered_tools.save_failed", "")
	}
	if err := s.preferences.Set(ctx, aiRememberedToolsPreferenceKey, string(payload)); err != nil {
		return errno.New(errno.CodeStoreFailed, "ai.remembered_tools.save_failed", "")
	}
	return nil
}

func (s *Service) rememberApprovedAITools(ctx context.Context, allowed []string) error {
	if s == nil || s.preferences == nil {
		return nil
	}
	s.aiRememberedMu.Lock()
	defer s.aiRememberedMu.Unlock()
	merged := append([]string(nil), s.loadRememberedAITools(ctx)...)
	merged = append(merged, allowed...)
	return s.saveRememberedAITools(ctx, merged)
}

func (s *Service) AIAgentApprovedTools() ([]string, error) {
	if s == nil || s.preferences == nil {
		return []string{}, nil
	}
	tools := s.loadRememberedAITools(context.Background())
	if tools == nil {
		tools = []string{}
	}
	return tools, nil
}

func (s *Service) AIAgentForgetApprovedTools() error {
	if s == nil || s.preferences == nil {
		return nil
	}
	s.aiRememberedMu.Lock()
	defer s.aiRememberedMu.Unlock()
	return publicError(s.saveRememberedAITools(context.Background(), nil))
}
