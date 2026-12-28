package app

import (
	"context"

	"changeme/internal/backup"
)

func (s *Service) StartOneDriveAuth(ctx context.Context, clientID string) (backup.OneDriveAuthChallenge, error) {
	if err := contextReady(ctx); err != nil {
		return backup.OneDriveAuthChallenge{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.OneDriveAuthChallenge{}, publicError(err)
	}
	challenge, err := s.backups.StartOneDriveAuth(ctx, clientID)
	if err != nil {
		return backup.OneDriveAuthChallenge{}, publicError(err)
	}
	return challenge, nil
}

func (s *Service) PollOneDriveAuth(ctx context.Context, authID string) (backup.OneDriveAuthPoll, error) {
	if err := contextReady(ctx); err != nil {
		return backup.OneDriveAuthPoll{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.OneDriveAuthPoll{}, publicError(err)
	}
	poll, err := s.backups.PollOneDriveAuth(ctx, authID)
	if err != nil {
		return backup.OneDriveAuthPoll{}, publicError(err)
	}
	return poll, nil
}

func (s *Service) CancelOneDriveAuth(ctx context.Context, authID string) error {
	if err := contextReady(ctx); err != nil {
		return err
	}
	if err := s.backupUnavailable(); err != nil {
		return publicError(err)
	}
	if err := s.backups.CancelOneDriveAuth(authID); err != nil {
		return publicError(err)
	}
	return nil
}
