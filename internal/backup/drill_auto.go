package backup

import (
	"context"
	"time"
)

func autoDrillDue(cfg Config, now time.Time) bool {
	if cfg.BackupDisabled || !cfg.AutoDrill || cfg.AutoDrillSince == nil {
		return false
	}
	if cfg.DrillFailures > 0 {
		if cfg.LastDrillAt == nil {
			return true
		}
		return !now.Before(cfg.LastDrillAt.Add(backoffDuration(cfg.DrillFailures)))
	}
	interval := time.Duration(effectiveDrillIntervalDays(cfg)) * 24 * time.Hour
	return !now.Before(cfg.AutoDrillSince.Add(interval))
}

func nextDrillAtForConfig(cfg Config) *time.Time {
	if cfg.BackupDisabled || !cfg.AutoDrill || cfg.AutoDrillSince == nil {
		return nil
	}
	if cfg.DrillFailures > 0 {
		if cfg.LastDrillAt == nil {
			return nil
		}
		next := cfg.LastDrillAt.Add(backoffDuration(cfg.DrillFailures))
		return &next
	}
	interval := time.Duration(effectiveDrillIntervalDays(cfg)) * 24 * time.Hour
	next := cfg.AutoDrillSince.Add(interval)
	return &next
}

func (m *Manager) autoDrillTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return
	}
	cfg, err := m.loadConfigWithDEK(dek)
	clear(dek)
	if err != nil || !autoDrillDue(cfg, m.now()) {
		return
	}
	if !m.opMu.TryLock() {
		return
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	if ctx.Err() != nil {
		return
	}

	dek, err = m.dataKey(ctx)
	if err != nil {
		return
	}
	defer clear(dek)
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil || !autoDrillDue(cfg, m.now()) {
		return
	}
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {

		return
	}
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil || !autoDrillDue(cfg, m.now()) {
		return
	}
	_, _ = m.runAutoDrillLocked(ctx, dek, cfg)
}

func (m *Manager) runAutoDrillLocked(ctx context.Context, dek []byte, cfg Config) (RestoreDrillResult, error) {
	if err := ctx.Err(); err != nil {
		return RestoreDrillResult{}, err
	}
	result, err := m.verifyLatestRemoteSnapshot(ctx, cfg, dek)
	if err != nil {
		m.recordDrillFailure(ctx, dek, err, true)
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
