package app

import (
	"context"

	"changeme/internal/e2esync"
	"changeme/internal/errno"
)

func (s *Service) syncUnavailable() error {
	if s == nil || s.syncs == nil {
		return errno.New(errno.CodeStoreFailed, "sync.error.notConfigured", "")
	}
	return nil
}

func syncPublicError(err error) error {
	return publicError(e2esync.ClassifyError(err))
}

func (s *Service) GetSyncStatus(ctx context.Context) (e2esync.Status, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.Status{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	status, err := s.syncs.Status(ctx)
	if err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	return status, nil
}

func (s *Service) ConfigureSync(ctx context.Context, input e2esync.ConfigureInput) (e2esync.Status, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.Status{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	status, err := s.syncs.Configure(ctx, input)
	if err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	return status, nil
}

func (s *Service) SyncNow(ctx context.Context) (e2esync.SyncResult, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.SyncResult{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.SyncResult{}, syncPublicError(err)
	}
	result, err := s.syncs.SyncNow(ctx)
	if err != nil {
		return e2esync.SyncResult{}, syncPublicError(err)
	}
	return result, nil
}

func (s *Service) ResetLocalSync(ctx context.Context) (e2esync.Status, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.Status{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	status, err := s.syncs.ResetLocalSync(ctx)
	if err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	return status, nil
}

func (s *Service) CreateSyncInvite(ctx context.Context, deviceName string) (e2esync.Invite, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.Invite{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.Invite{}, syncPublicError(err)
	}
	invite, err := s.syncs.CreateSyncInvite(ctx, deviceName)
	if err != nil {
		return e2esync.Invite{}, syncPublicError(err)
	}
	return invite, nil
}

func (s *Service) JoinSync(ctx context.Context, code string) (e2esync.Status, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.Status{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}

	var deviceName string
	if s.backups != nil {
		backupStatus, err := s.backups.Status(ctx)
		if err != nil {
			return e2esync.Status{}, publicError(err)
		}
		deviceName = backupStatus.DeviceName
	}
	status, err := s.syncs.JoinSyncWithDeviceName(ctx, code, deviceName)
	if err != nil {
		return e2esync.Status{}, syncPublicError(err)
	}
	return status, nil
}

func (s *Service) RevokeSyncDevice(ctx context.Context, deviceID string) error {
	if err := contextReady(ctx); err != nil {
		return err
	}
	if err := s.syncUnavailable(); err != nil {
		return syncPublicError(err)
	}
	if err := s.syncs.RevokeDevice(ctx, deviceID); err != nil {
		return syncPublicError(err)
	}
	return nil
}

func (s *Service) ListSyncConflicts(ctx context.Context) ([]e2esync.ConflictInfo, error) {
	if err := contextReady(ctx); err != nil {
		return nil, err
	}
	if err := s.syncUnavailable(); err != nil {
		return nil, syncPublicError(err)
	}
	conflicts, err := s.syncs.ListConflicts(ctx)
	if err != nil {
		return nil, syncPublicError(err)
	}
	return conflicts, nil
}

func (s *Service) GetSyncConflictDiff(ctx context.Context, conflictID string) (e2esync.SyncConflictDiff, error) {
	if err := contextReady(ctx); err != nil {
		return e2esync.SyncConflictDiff{}, err
	}
	if err := s.syncUnavailable(); err != nil {
		return e2esync.SyncConflictDiff{}, syncPublicError(err)
	}
	diff, err := s.syncs.GetConflictDiff(ctx, conflictID)
	if err != nil {
		return e2esync.SyncConflictDiff{}, syncPublicError(err)
	}
	return diff, nil
}

func (s *Service) ResolveSyncConflict(ctx context.Context, conflictID string, keep bool) error {
	if err := contextReady(ctx); err != nil {
		return err
	}
	if err := s.syncUnavailable(); err != nil {
		return syncPublicError(err)
	}
	if err := s.syncs.ResolveConflict(ctx, conflictID, keep); err != nil {
		return syncPublicError(err)
	}
	return nil
}
