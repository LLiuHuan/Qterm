package backup

import (
	"context"
	"errors"
	"time"
)

const (
	defaultChangeDebounce = 60 * time.Second

	defaultChangeMinInterval = 5 * time.Minute
)

func WithChangeDebounce(d time.Duration) Option {
	return func(m *Manager) {
		if d > 0 {
			m.changeDebounce = d
		}
	}
}

func WithChangeMinInterval(d time.Duration) Option {
	return func(m *Manager) {
		if d > 0 {
			m.changeMinInterval = d
		}
	}
}

func (m *Manager) NotifyChange() {
	if m == nil {
		return
	}
	m.lifeMu.Lock()
	closed := m.closed
	m.lifeMu.Unlock()
	if closed {
		return
	}
	now := m.now()
	m.changeMu.Lock()
	m.changeSeq++
	m.changePending = true
	m.changeDue = now.Add(m.changeDebounce)
	m.changeMu.Unlock()
	m.wake()
}

func (m *Manager) changeSeqSnapshot() uint64 {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	return m.changeSeq
}

func (m *Manager) changeWakeDeadline() (time.Time, bool) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	if !m.changePending {
		return time.Time{}, false
	}
	due := m.changeDue
	if m.changeRetryAt.After(due) {
		due = m.changeRetryAt
	}
	if !m.lastChangeAttemptAt.IsZero() {
		if minNext := m.lastChangeAttemptAt.Add(m.changeMinInterval); minNext.After(due) {
			due = minNext
		}
	}
	return due, true
}

func (m *Manager) changeReady(now time.Time) bool {
	due, ok := m.changeWakeDeadline()
	return ok && !now.Before(due)
}

func (m *Manager) beginChangeAttempt(now time.Time) {
	m.changeMu.Lock()
	m.lastChangeAttemptAt = now
	m.changeMu.Unlock()
}

func (m *Manager) setChangeRetryAt(at time.Time) {
	m.changeMu.Lock()
	m.changeRetryAt = at
	m.changeMu.Unlock()
}

func (m *Manager) clearChangePending(seq uint64) {
	m.changeMu.Lock()
	if m.changeSeq == seq {
		m.changePending = false
		m.changeDue = time.Time{}
		m.changeRetryAt = time.Time{}
	}
	m.changeMu.Unlock()
}

func (m *Manager) recordRunFailure(cfg Config, now time.Time) {
	m.changeMu.Lock()
	m.changeRetryAt = now.Add(backoffDuration(cfg.ConsecutiveFailures))
	m.changeMu.Unlock()
}

func (m *Manager) recordRunSuccess(seq uint64) {
	m.changeMu.Lock()
	m.changeRetryAt = time.Time{}
	if m.changeSeq == seq {
		m.changePending = false
		m.changeDue = time.Time{}
	}
	m.changeMu.Unlock()
}

func (m *Manager) changeTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	now := m.now()
	if !m.changeReady(now) {
		return
	}
	seq := m.changeSeqSnapshot()

	dek, err := m.dataKey(ctx)
	if err != nil {
		m.setChangeRetryAt(m.now().Add(m.pollInterval))
		return
	}
	cfg, err := m.loadConfigWithDEK(dek)
	clear(dek)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {

			m.clearChangePending(seq)
			return
		}

		m.setChangeRetryAt(m.now().Add(m.pollInterval))
		return
	}
	if cfg.BackupDisabled || !cfg.AutoBackup {

		m.clearChangePending(seq)
		return
	}
	if !m.changeReady(m.now()) {
		return
	}
	if cfg.ConsecutiveFailures > 0 && cfg.LastAttemptAt != nil {
		retryAt := cfg.LastAttemptAt.Add(backoffDuration(cfg.ConsecutiveFailures))
		if m.now().Before(retryAt) {

			m.setChangeRetryAt(retryAt)
			return
		}
	}

	if !m.opMu.TryLock() {

		m.setChangeRetryAt(m.now().Add(m.pollInterval))
		return
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()

	dek, err = m.dataKey(ctx)
	if err != nil {
		return
	}
	defer clear(dek)
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			m.clearChangePending(seq)
		}
		return
	}
	if cfg.BackupDisabled || !cfg.AutoBackup {
		m.clearChangePending(seq)
		return
	}
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {

		m.setChangeRetryAt(m.now().Add(m.pollInterval))
		return
	}
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil {
		if errors.Is(err, ErrNotConfigured) {
			m.clearChangePending(seq)
		}
		return
	}
	if cfg.BackupDisabled || !cfg.AutoBackup {
		m.clearChangePending(seq)
		return
	}
	if !m.changeReady(m.now()) {
		return
	}
	if cfg.ConsecutiveFailures > 0 && cfg.LastAttemptAt != nil {
		retryAt := cfg.LastAttemptAt.Add(backoffDuration(cfg.ConsecutiveFailures))
		if m.now().Before(retryAt) {
			m.setChangeRetryAt(retryAt)
			return
		}
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {

		m.setChangeRetryAt(m.now().Add(backoffDuration(1)))
		return
	}
	defer clear(urk)
	m.beginChangeAttempt(m.now())
	_, _ = m.runWithState(ctx, dek, cfg, urk, SnapshotChange)
}
