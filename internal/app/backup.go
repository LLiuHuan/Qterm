package app

import (
	"context"
	"errors"
	"runtime/debug"
	"strings"

	"changeme/internal/backup"
	"changeme/internal/errno"
)

func (s *Service) backupUnavailable() error {
	if s == nil || s.backups == nil {
		return errno.New(errno.CodeStoreFailed, "backup.error.notConfigured", "")
	}
	return nil
}

func (s *Service) appVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		version := strings.TrimSpace(info.Main.Version)
		if version != "" && version != "(devel)" {
			return version
		}
	}
	return "dev"
}

func (s *Service) GetBackupStatus(ctx context.Context) (backup.Status, error) {
	if err := contextReady(ctx); err != nil {
		return backup.Status{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.Status{}, publicError(err)
	}
	status, err := s.backups.Status(ctx)
	if err != nil {
		return backup.Status{}, publicError(err)
	}
	return status, nil
}

func (s *Service) ConfigureBackup(ctx context.Context, input backup.ConfigureInput) (backup.ConfigureResult, error) {
	if err := contextReady(ctx); err != nil {
		return backup.ConfigureResult{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.ConfigureResult{}, publicError(err)
	}
	result, err := s.backups.Configure(ctx, input)
	if err != nil {
		return backup.ConfigureResult{}, publicError(err)
	}
	return result, nil
}

func (s *Service) SetBackupEnabled(ctx context.Context, enabled bool) (backup.Status, error) {
	if err := contextReady(ctx); err != nil {
		return backup.Status{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.Status{}, publicError(err)
	}
	status, err := s.backups.SetBackupEnabled(ctx, enabled)
	if err != nil {
		return backup.Status{}, publicError(err)
	}
	return status, nil
}

func (s *Service) RunBackupNow(ctx context.Context) (backup.RunResult, error) {
	if err := contextReady(ctx); err != nil {
		return backup.RunResult{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.RunResult{}, publicError(err)
	}
	result, err := s.backups.RunNow(ctx)
	if err != nil {
		return backup.RunResult{}, publicError(err)
	}
	return result, nil
}

func (s *Service) ListBackupSnapshots(ctx context.Context) (backup.SnapshotList, error) {
	if err := contextReady(ctx); err != nil {
		return backup.SnapshotList{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.SnapshotList{}, publicError(err)
	}
	list, err := s.backups.ListSnapshots(ctx)
	if err != nil {
		return backup.SnapshotList{}, publicError(err)
	}
	return list, nil
}

func (s *Service) restoreBlockedBySync(ctx context.Context) error {
	if s.syncs == nil {
		return nil
	}
	status, err := s.syncs.Status(ctx)
	if err != nil {

		return syncPublicError(err)
	}
	if status.Configured {
		return errno.New(errno.CodeInvalidArg, "backup.error.syncResetRequired", "")
	}
	return nil
}

func (s *Service) RestoreBackup(ctx context.Context, snapshotID string) (backup.RestoreResult, error) {
	if err := contextReady(ctx); err != nil {
		return backup.RestoreResult{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.RestoreResult{}, publicError(err)
	}
	if err := s.restoreBlockedBySync(ctx); err != nil {
		return backup.RestoreResult{}, err
	}
	result, err := s.backups.Restore(ctx, snapshotID)
	if err != nil {
		return backup.RestoreResult{}, publicError(err)
	}
	return result, nil
}

func (s *Service) RunRestoreDrill(ctx context.Context) (backup.RestoreDrillResult, error) {
	if err := contextReady(ctx); err != nil {
		return backup.RestoreDrillResult{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.RestoreDrillResult{}, publicError(err)
	}
	result, err := s.backups.RunRestoreDrill(ctx)
	if err != nil {
		return backup.RestoreDrillResult{}, publicError(err)
	}
	return result, nil
}

func (s *Service) RevealBackupRecoveryKey(ctx context.Context) (string, error) {
	if err := contextReady(ctx); err != nil {
		return "", err
	}
	if err := s.backupUnavailable(); err != nil {
		return "", publicError(err)
	}
	key, err := s.backups.RevealRecoveryKey(ctx)
	if err != nil {
		return "", publicError(err)
	}
	return key, nil
}

func (s *Service) SelectBackupDirectory(ctx context.Context) (string, error) {
	if err := contextReady(ctx); err != nil {
		return "", err
	}
	if s == nil || s.fileDialogs == nil {
		return "", publicError(errno.New(errno.CodeStoreFailed, "backup.error.dialogUnavailable", ""))
	}
	value, err := s.fileDialogs.ChooseBackupDirectory()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return "", publicError(err)
		}
		return "", publicError(err)
	}
	return strings.TrimSpace(value), nil
}

func (s *Service) SetBackupPassword(ctx context.Context, password string) (backup.Status, error) {
	if err := contextReady(ctx); err != nil {
		return backup.Status{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.Status{}, publicError(err)
	}
	status, err := s.backups.SetPassword(ctx, password)
	if err != nil {
		return backup.Status{}, publicError(err)
	}
	return status, nil
}

func (s *Service) RemoveBackupPassword(ctx context.Context) (backup.Status, error) {
	if err := contextReady(ctx); err != nil {
		return backup.Status{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.Status{}, publicError(err)
	}
	status, err := s.backups.RemovePassword(ctx)
	if err != nil {
		return backup.Status{}, publicError(err)
	}
	return status, nil
}

func (s *Service) ReplaceBackupRecoveryKey(ctx context.Context) (backup.RecoveryKeyResult, error) {
	if err := contextReady(ctx); err != nil {
		return backup.RecoveryKeyResult{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.RecoveryKeyResult{}, publicError(err)
	}
	result, err := s.backups.ReplaceRecoveryKey(ctx)
	if err != nil {
		return backup.RecoveryKeyResult{}, publicError(err)
	}
	return result, nil
}

func (s *Service) RotateBackupURK(ctx context.Context, input backup.RotateURKInput) (backup.RotateURKResult, error) {
	if err := contextReady(ctx); err != nil {
		return backup.RotateURKResult{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.RotateURKResult{}, publicError(err)
	}
	result, err := s.backups.RotateURK(ctx, input)
	if err != nil {
		return backup.RotateURKResult{}, publicError(err)
	}
	return result, nil
}

func (s *Service) ResumeBackupKeyOperation(ctx context.Context) (backup.Status, error) {
	if err := contextReady(ctx); err != nil {
		return backup.Status{}, err
	}
	if err := s.backupUnavailable(); err != nil {
		return backup.Status{}, publicError(err)
	}
	status, err := s.backups.ResumePendingKeyOperation(ctx)
	if err != nil {
		return backup.Status{}, publicError(err)
	}
	return status, nil
}
