package app

import (
	"context"

	"changeme/internal/errno"
	"changeme/internal/model"
)

func (s *Service) ListCredentialPromptRules() ([]model.CredentialPromptRule, error) {
	s.assetMu.RLock()
	defer s.assetMu.RUnlock()
	return publicValue(s.hosts.ListCredentialPromptRules())
}

func (s *Service) CreateCredentialPromptRule(input model.CredentialPromptRuleInput) (model.CredentialPromptRule, error) {
	s.assetMu.RLock()
	rule, err := s.hosts.CreateCredentialPromptRule(input)
	s.assetMu.RUnlock()
	if err != nil {
		return model.CredentialPromptRule{}, publicError(err)
	}
	s.markBackupDirty()
	return rule, nil
}

func (s *Service) UpdateCredentialPromptRule(id string, input model.CredentialPromptRuleInput) (model.CredentialPromptRule, error) {
	s.assetMu.RLock()
	rule, err := s.hosts.UpdateCredentialPromptRule(id, input)
	s.assetMu.RUnlock()
	if err != nil {
		return model.CredentialPromptRule{}, publicError(err)
	}
	s.markBackupDirty()
	return rule, nil
}

func (s *Service) DeleteCredentialPromptRule(id string) error {
	s.assetMu.RLock()
	err := s.hosts.DeleteCredentialPromptRule(id)
	s.assetMu.RUnlock()
	if err != nil {
		return publicError(err)
	}
	s.markBackupDirty()
	return nil
}

func (s *Service) TypeCredentialIntoSession(sessionID string, credentialID string) error {
	if s == nil || s.sessions == nil {
		return publicError(errno.New(errno.CodeSessionClosed, "session.not_ready", ""))
	}
	return publicError(s.sessions.InjectCredentialIntoSession(context.Background(), sessionID, credentialID))
}
