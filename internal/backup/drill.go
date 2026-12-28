package backup

import (
	"context"
	"errors"
	"strings"
	"time"

	"changeme/internal/errno"
)

func (m *Manager) RunRestoreDrill(ctx context.Context) (RestoreDrillResult, error) {
	result, err := m.runRestoreDrill(ctx)
	if err != nil {
		return RestoreDrillResult{}, classifyError(err)
	}
	return result, nil
}

func (m *Manager) runRestoreDrill(ctx context.Context) (RestoreDrillResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return RestoreDrillResult{}, err
	}
	if !m.opMu.TryLock() {
		return RestoreDrillResult{}, ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	if err := ctx.Err(); err != nil {
		return RestoreDrillResult{}, err
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return RestoreDrillResult{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return RestoreDrillResult{}, err
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return RestoreDrillResult{}, err
	}
	result, err := m.verifyLatestRemoteSnapshot(ctx, cfg, dek)
	if err != nil {
		m.recordDrillFailure(ctx, dek, err, false)
		return RestoreDrillResult{}, err
	}
	now := m.now().UTC().Truncate(time.Second)
	applyDrillSuccess(&cfg, now)
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return RestoreDrillResult{}, err
	}
	result.VerifiedAt = now
	return result, nil
}

func (m *Manager) verifyLatestRemoteSnapshot(ctx context.Context, cfg Config, dek []byte) (RestoreDrillResult, error) {
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return RestoreDrillResult{}, err
	}
	defer clear(urk)
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return RestoreDrillResult{}, err
	}
	infos, err := m.listStoreSnapshots(ctx, store, urk, "remote")
	if err != nil {
		return RestoreDrillResult{}, err
	}

	entries, err := store.List(ctx, snapshotsPrefix)
	if err != nil {
		return RestoreDrillResult{}, err
	}
	readable := make(map[string]struct{}, len(infos))
	maxReadableID := ""
	for _, info := range infos {
		readable[info.SnapshotID] = struct{}{}
		if info.SnapshotID > maxReadableID {
			maxReadableID = info.SnapshotID
		}
	}
	newerUnreadable := false
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Key, ".manifest") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(entry.Key, snapshotsPrefix), ".manifest")
		if !validSnapshotID(id) {
			continue
		}
		if _, ok := readable[id]; ok {
			continue
		}
		if len(infos) == 0 || id > maxReadableID {
			newerUnreadable = true
			break
		}
	}
	if newerUnreadable {
		return RestoreDrillResult{}, ErrEnvelopeAuth
	}

	if _, err := m.observeTargetGeneration(cfg.Target, maxSnapshotGeneration(infos)); err != nil {
		return RestoreDrillResult{}, err
	}
	if len(infos) == 0 {
		return RestoreDrillResult{}, ErrSnapshotNotFound
	}
	ordered := append([]SnapshotInfo(nil), infos...)
	sortSnapshotInfosDesc(ordered)
	latest := ordered[0]
	payload, manifest, err := m.loadSealedForRestore(ctx, store, latest.SnapshotID, urk, false)
	if err != nil {
		return RestoreDrillResult{}, err
	}
	defer payload.Assets.Clear()
	return RestoreDrillResult{
		SnapshotID:         manifest.SnapshotID,
		SnapshotCreatedAt:  manifest.CreatedAt,
		SizeBytes:          manifest.Payload.Size,
		Counts:             manifest.Counts,
		IncludeCredentials: manifest.IncludeCredentials,
		AppVersion:         manifest.AppVersion,
		ObjectsVerified:    2,
	}, nil
}

func applyDrillSuccess(cfg *Config, now time.Time) {
	cfg.LastDrillAt = &now
	cfg.LastDrillErrorCode = ""
	cfg.LastDrillErrorKey = ""
	cfg.DrillFailures = 0
	if cfg.AutoDrill {
		cfg.AutoDrillSince = &now
	}
}

func (m *Manager) recordDrillFailure(ctx context.Context, dek []byte, drillErr error, auto bool) {
	if drillErr == nil || ctx.Err() != nil || errors.Is(drillErr, context.Canceled) || errors.Is(drillErr, context.DeadlineExceeded) {
		return
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return
	}
	code, key := classifiedErrorFields(drillErr)
	now := m.now().UTC().Truncate(time.Second)
	cfg.LastDrillAt = &now
	cfg.LastDrillErrorCode = code
	cfg.LastDrillErrorKey = key
	if cfg.DrillFailures < 1000 {
		cfg.DrillFailures++
	}
	_ = m.saveConfigWithDEK(dek, cfg)
	if auto && cfg.DrillFailures == 1 && cfg.NotifyOnFailure && ctx.Err() == nil {
		retryAt := now.Add(backoffDuration(cfg.DrillFailures))
		m.notifyFailureEvent(FailureEvent{
			At:                  now,
			Trigger:             SnapshotRestoreDrill,
			ErrorCode:           code,
			ErrorKey:            key,
			ConsecutiveFailures: cfg.DrillFailures,
			NextRetryAt:         &retryAt,
		})
	}
}

func classifiedErrorFields(err error) (string, string) {
	if appErr := errno.Extract(classifyError(err)); appErr != nil {
		if appErr.Code != "" {
			return string(appErr.Code), appErr.MessageKey
		}
	}
	return string(errno.CodeUnknown), "backup.error.failed"
}
