package backup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	upgradeStateFileName = "upgrade-state.json"
	upgradeStateFormat   = "qterm-backup-upgrade-state"
	upgradeStateVersion  = 1
)

type upgradeSnapshotState struct {
	Format         string     `json:"format"`
	Version        int        `json:"version"`
	LastAppVersion string     `json:"lastAppVersion"`
	PendingVersion string     `json:"pendingVersion,omitempty"`
	LastAttemptAt  *time.Time `json:"lastAttemptAt,omitempty"`
	LastSuccessAt  *time.Time `json:"lastSuccessAt,omitempty"`
	LastSnapshotID string     `json:"lastSnapshotId,omitempty"`
	Failures       int        `json:"failures,omitempty"`
	LastErrorCode  string     `json:"lastErrorCode,omitempty"`
	LastErrorKey   string     `json:"lastErrorKey,omitempty"`
	NextRetryAt    *time.Time `json:"nextRetryAt,omitempty"`
}

func (m *Manager) upgradeStatePath() string {
	return filepath.Join(m.backupDir(), upgradeStateFileName)
}

func (m *Manager) loadUpgradeState() (upgradeSnapshotState, bool, error) {
	raw, err := readPrivateFile(m.upgradeStatePath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return upgradeSnapshotState{}, false, nil
		}
		return upgradeSnapshotState{}, false, err
	}
	var state upgradeSnapshotState
	if err := json.Unmarshal(raw, &state); err != nil {
		return upgradeSnapshotState{}, false, err
	}
	if state.Format != upgradeStateFormat || state.Version != upgradeStateVersion ||
		state.Failures < 0 || state.Failures > 1000 ||
		len(state.LastAppVersion) > 128 || len(state.PendingVersion) > 128 ||
		len(state.LastSnapshotID) > 128 || len(state.LastErrorCode) > 64 || len(state.LastErrorKey) > 160 {
		return upgradeSnapshotState{}, false, ErrInvalidInput
	}
	return state, true, nil
}

func (m *Manager) saveUpgradeState(state upgradeSnapshotState) error {
	state.Format = upgradeStateFormat
	state.Version = upgradeStateVersion
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return writePrivateFile(m.upgradeStatePath(), raw)
}

func (m *Manager) setUpgradeRetry(at time.Time) {
	m.upgradeRetryAt = at
}

func (m *Manager) preUpgradeTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	current := strings.TrimSpace(m.provider.AppVersion())
	if current == "" {
		return
	}
	if m.upgradeResolvedVersion == current && m.upgradeRetryAt.IsZero() {
		return
	}
	now := m.now().UTC().Truncate(time.Second)
	if !m.upgradeRetryAt.IsZero() && now.Before(m.upgradeRetryAt) {
		return
	}

	state, exists, err := m.loadUpgradeState()
	if err != nil {

		state = upgradeSnapshotState{Format: upgradeStateFormat, Version: upgradeStateVersion}
		exists = true
	}
	if !exists {
		m.resetUpgradeBaselineLocked(current, now)
		return
	}
	if state.LastAppVersion == current {
		m.upgradeResolvedVersion = current
		m.upgradeRetryAt = time.Time{}
		return
	}
	if state.NextRetryAt != nil && now.Before(*state.NextRetryAt) {
		m.setUpgradeRetry(*state.NextRetryAt)
		return
	}
	if !m.opMu.TryLock() {

		m.setUpgradeRetry(now.Add(m.pollInterval))
		return
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	if ctx.Err() != nil {
		return
	}

	state, exists, err = m.loadUpgradeState()
	if err != nil {
		state = upgradeSnapshotState{Format: upgradeStateFormat, Version: upgradeStateVersion}
		exists = true
	}
	if !exists {
		m.resetUpgradeBaselineLocked(current, now)
		return
	}
	if state.LastAppVersion == current {
		m.upgradeResolvedVersion = current
		m.upgradeRetryAt = time.Time{}
		return
	}
	if state.NextRetryAt != nil && m.now().Before(*state.NextRetryAt) {
		m.setUpgradeRetry(*state.NextRetryAt)
		return
	}
	m.attemptPreUpgradeLocked(ctx, current, &state, now)
}

func (m *Manager) resetUpgradeBaselineLocked(current string, now time.Time) {
	baseline := upgradeSnapshotState{
		Format:         upgradeStateFormat,
		Version:        upgradeStateVersion,
		LastAppVersion: current,
	}
	if err := m.saveUpgradeState(baseline); err != nil {
		m.setUpgradeRetry(now.Add(m.pollInterval))
		return
	}
	m.upgradeResolvedVersion = current
	m.upgradeRetryAt = time.Time{}
}

func (m *Manager) attemptPreUpgradeLocked(ctx context.Context, current string, state *upgradeSnapshotState, now time.Time) {
	dek, err := m.dataKey(ctx)
	if err != nil {
		m.failPreUpgrade(ctx, current, state, nil, err, now)
		return
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		clear(dek)
		if errors.Is(err, ErrNotConfigured) {

			m.resetUpgradeBaselineLocked(current, now)
			return
		}
		m.failPreUpgrade(ctx, current, state, nil, err, now)
		return
	}
	if cfg.BackupDisabled {

		clear(dek)
		m.resetUpgradeBaselineLocked(current, now)
		return
	}
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		clear(dek)

		m.setUpgradeRetry(m.now().Add(m.pollInterval))
		return
	}
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil {
		clear(dek)
		m.failPreUpgrade(ctx, current, state, nil, err, now)
		return
	}
	if cfg.BackupDisabled {
		clear(dek)
		m.resetUpgradeBaselineLocked(current, now)
		return
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		clear(dek)
		m.failPreUpgrade(ctx, current, state, &cfg, err, now)
		return
	}
	result, err := m.executeRun(ctx, cfg, urk, SnapshotPreUpgrade)
	clear(urk)
	if err != nil {
		clear(dek)
		m.failPreUpgrade(ctx, current, state, &cfg, err, now)
		return
	}

	state.LastAppVersion = current
	state.PendingVersion = ""
	state.LastAttemptAt = &now
	state.LastSuccessAt = &now
	state.LastSnapshotID = result.SnapshotID
	state.Failures = 0
	state.LastErrorCode = ""
	state.LastErrorKey = ""
	state.NextRetryAt = nil
	if err := m.saveUpgradeState(*state); err != nil {

		m.setUpgradeRetry(now.Add(backoffDuration(1)))
		m.upgradeResolvedVersion = ""
		return
	}
	cfg.LastSuccessAt = &now
	cfg.LastAttemptAt = &now
	cfg.LastErrorCode = ""
	cfg.LastErrorKey = ""
	cfg.ConsecutiveFailures = 0
	_ = m.saveConfigWithDEK(dek, cfg)
	clear(dek)
	m.upgradeResolvedVersion = current
	m.upgradeRetryAt = time.Time{}
}

func (m *Manager) failPreUpgrade(ctx context.Context, current string, state *upgradeSnapshotState, cfg *Config, cause error, now time.Time) {
	if ctx.Err() != nil || errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		m.setUpgradeRetry(now.Add(m.pollInterval))
		return
	}
	state.Format = upgradeStateFormat
	state.Version = upgradeStateVersion
	state.PendingVersion = current
	state.LastAttemptAt = &now
	if state.Failures < 1000 {
		state.Failures++
	}
	code, key := classifiedErrorFields(cause)
	state.LastErrorCode = code
	state.LastErrorKey = key
	retryAt := now.Add(backoffDuration(state.Failures))
	state.NextRetryAt = &retryAt
	_ = m.saveUpgradeState(*state)

	notifyEnabled := true
	if cfg != nil {
		notifyEnabled = cfg.NotifyOnFailure
	}
	if state.Failures == 1 && notifyEnabled {
		m.notifyFailureEvent(FailureEvent{
			At:                  now,
			Trigger:             SnapshotPreUpgrade,
			ErrorCode:           code,
			ErrorKey:            key,
			ConsecutiveFailures: state.Failures,
			NextRetryAt:         &retryAt,
		})
	}
	m.setUpgradeRetry(retryAt)
	m.upgradeResolvedVersion = ""
}
