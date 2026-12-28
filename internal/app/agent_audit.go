package app

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"changeme/internal/ai"
	"changeme/internal/errno"
)

const (
	agentAuditFileName = "ai-agent-audit.json"

	agentAuditVersion = 2
)

type agentAuditFile struct {
	Version int                  `json:"version"`
	Entries []ai.AgentAuditEntry `json:"entries"`
}

func (s *Service) setupAgentAudit() {
	if s == nil || s.agents == nil || s.security == nil {
		return
	}
	root := s.security.Root()
	if root == "" {
		return
	}
	s.agentAuditPath = filepath.Join(root, agentAuditFileName)
	s.loadAgentAudit(s.agentAuditPath)
}

func (s *Service) loadAgentAudit(path string) {
	if s == nil || s.agents == nil || path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var payload agentAuditFile
	if err := json.Unmarshal(data, &payload); err != nil {
		slog.Warn("ai agent audit file is corrupted", "error", err.Error())
		return
	}
	entries := payload.Entries
	if payload.Version < agentAuditVersion {

		for left, right := 0, len(entries)-1; left < right; left, right = left+1, right-1 {
			entries[left], entries[right] = entries[right], entries[left]
		}
	}
	s.agents.RestoreAudit(entries)
}

func (s *Service) persistAgentAudit() {
	if s == nil || s.agents == nil || s.agentAuditPath == "" {
		return
	}
	s.agentAuditMu.Lock()
	defer s.agentAuditMu.Unlock()

	entries := s.agents.Audit(0)
	for left, right := 0, len(entries)-1; left < right; left, right = left+1, right-1 {
		entries[left], entries[right] = entries[right], entries[left]
	}
	payload := agentAuditFile{Version: agentAuditVersion, Entries: entries}
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	temp := s.agentAuditPath + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		slog.Warn("write ai agent audit failed", "error", err.Error())
		return
	}
	if err := os.Rename(temp, s.agentAuditPath); err != nil {
		slog.Warn("replace ai agent audit failed", "error", err.Error())
	}
}

func (s *Service) AIAgentAuditExport() (bool, error) {
	if s == nil || s.agents == nil {
		return false, errno.New(errno.CodeStoreFailed, "ai.agent.audit_export_failed", "")
	}
	if s.fileDialogs == nil {
		return false, errno.New(errno.CodeInvalidArg, "ai.rules.dialog_unavailable", "")
	}
	path, err := s.fileDialogs.ChooseAgentAuditFile()
	if err != nil {
		return false, publicError(err)
	}
	if strings.TrimSpace(path) == "" {
		return false, nil
	}
	document := agentAuditFile{Version: agentAuditVersion, Entries: s.agents.Audit(0)}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return false, errno.New(errno.CodeStoreFailed, "ai.agent.audit_export_failed", "")
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		slog.Warn("export ai agent audit failed", "error", err.Error())
		return false, errno.New(errno.CodeStoreFailed, "ai.agent.audit_export_failed", "")
	}

	s.persistAgentAudit()
	return true, nil
}
