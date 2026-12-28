package app

import (
	"changeme/internal/model"
	"context"
)

func (s *Service) ListSnippetGroups(ctx context.Context) ([]model.Group, error) {
	s.assetMu.RLock()
	defer s.assetMu.RUnlock()
	return publicValue(s.hosts.ListSnippetGroups(ctx))
}

func (s *Service) CreateSnippetGroup(ctx context.Context, name string) (model.Group, error) {
	s.assetMu.RLock()
	group, err := s.hosts.CreateSnippetGroup(ctx, name)
	s.assetMu.RUnlock()
	if err != nil {
		return model.Group{}, publicError(err)
	}
	s.markBackupDirty()
	return group, nil
}

func (s *Service) RenameSnippetGroup(ctx context.Context, id, name string) (model.Group, error) {
	s.assetMu.RLock()
	group, err := s.hosts.RenameSnippetGroup(ctx, id, name)
	s.assetMu.RUnlock()
	if err != nil {
		return model.Group{}, publicError(err)
	}
	s.markBackupDirty()
	return group, nil
}

func (s *Service) DeleteSnippetGroup(ctx context.Context, id string) error {
	s.assetMu.RLock()
	err := s.hosts.DeleteSnippetGroup(ctx, id)
	s.assetMu.RUnlock()
	if err != nil {
		return publicError(err)
	}
	s.markBackupDirty()
	return nil
}

func (s *Service) ReorderSnippet(ctx context.Context, id, groupID, targetID, position string) error {
	s.assetMu.RLock()
	err := s.hosts.ReorderSnippet(ctx, id, groupID, targetID, position)
	s.assetMu.RUnlock()
	if err != nil {
		return publicError(err)
	}
	s.markBackupDirty()
	return nil
}
