package app

import (
	"context"
	"errors"
	"log/slog"

	"changeme/internal/errno"
)

func (s *Service) runAutoAuxiliarySync(ctx context.Context) {
	if s == nil || s.syncs == nil || ctx == nil || ctx.Err() != nil {
		return
	}
	core, err := s.syncs.Status(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("automatic auxiliary sync skipped: sync status failed", "event", "sync.auto.auxiliary_status_failed", "errorKey", autoSyncErrorKey(err))
		}
		return
	}

	if !core.Configured || !core.Enabled || !core.AutoSync ||
		core.DeviceRevoked || !core.TargetConfigured || core.TargetUnsupported || core.TargetMismatch {
		return
	}

	if history, err := s.GetHistorySyncStatus(ctx); err == nil {
		if history.Enabled && history.E2EConfigured && history.E2EEnabled &&
			!history.E2EDeviceRevoked && !history.TargetUnsupported {
			if _, err := s.SyncHistoryNow(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				slog.Warn("automatic history sync failed", "event", "sync.auto.history_failed", "errorKey", autoSyncErrorKey(err))
			}
		}
	} else if ctx.Err() == nil {
		slog.Warn("automatic history sync skipped: history status failed", "event", "sync.auto.history_status_failed", "errorKey", autoSyncErrorKey(err))
	}
	if ctx.Err() != nil {
		return
	}

	if recording, err := s.GetRecordingSyncStatus(ctx); err == nil {
		if recording.Enabled && recording.E2EReady {
			if _, err := s.SyncRecordingsNow(ctx); err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				slog.Warn("automatic recording sync failed", "event", "sync.auto.recording_failed", "errorKey", autoSyncErrorKey(err))
			}
		}
	} else if ctx.Err() == nil {
		slog.Warn("automatic recording sync skipped: recording status failed", "event", "sync.auto.recording_status_failed", "errorKey", autoSyncErrorKey(err))
	}
}

func autoSyncErrorKey(err error) string {
	if err == nil {
		return ""
	}
	if appErr := errno.Extract(err); appErr != nil && appErr.MessageKey != "" {
		return appErr.MessageKey
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "error.cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "error.timeout"
	default:
		return "error.unknown"
	}
}
