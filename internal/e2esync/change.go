package e2esync

import (
	"context"
	"errors"
	"os"
	"time"
)

const (
	defaultChangeDebounce = 5 * time.Second

	maxAutoBackoff = 15 * time.Minute
)

func WithChangeDebounce(d time.Duration) Option {
	return func(m *Manager) {
		if d > 0 {
			m.changeDebounce = d
		}
	}
}

func (m *Manager) NotifyChange() {
	if m == nil {
		return
	}
	now := m.now().UTC()

	m.lifeMu.Lock()
	if m.closed {
		m.lifeMu.Unlock()
		return
	}
	m.changeMu.Lock()
	m.changeSeq++
	m.changePending = true
	m.changeDue = now.Add(m.changeDebounce)
	m.changeMu.Unlock()
	m.lifeMu.Unlock()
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
	return m.changeDue, true
}

func (m *Manager) autoRetryDeadline() time.Time {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	return m.autoRetryAt
}

func (m *Manager) recordAutoSuccess(seq uint64) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	m.autoFailures = 0
	m.autoRetryAt = time.Time{}
	if m.changeSeq == seq {
		m.changePending = false
		m.changeDue = time.Time{}
	}
}

func (m *Manager) recordAutoFailure(now time.Time) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	m.autoFailures++
	m.autoRetryAt = now.Add(autoBackoffDelay(m.autoFailures, m.autoEvery))
}

func autoBackoffDelay(failures int, base time.Duration) time.Duration {
	if failures < 1 {
		failures = 1
	}
	if base <= 0 {
		base = defaultAutoInterval
	}
	delay := base
	if delay >= maxAutoBackoff {
		return maxAutoBackoff
	}
	for i := 1; i < failures; i++ {
		delay *= 2
		if delay >= maxAutoBackoff {
			return maxAutoBackoff
		}
	}
	return delay
}

func (m *Manager) setAutoRetryAt(at time.Time) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	if at.After(m.autoRetryAt) {
		m.autoRetryAt = at
	}
}

func (m *Manager) clearChangePending(seq uint64) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	if m.changeSeq == seq {
		m.changePending = false
		m.changeDue = time.Time{}
	}
}

func (m *Manager) resetAutoBackoff() {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	m.autoFailures = 0
	m.autoRetryAt = time.Time{}
}

func (m *Manager) clearChangeState() {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	m.changePending = false
	m.changeDue = time.Time{}
	m.autoFailures = 0
	m.autoRetryAt = time.Time{}
}

func (m *Manager) busyRetryDelay() time.Duration {
	delay := m.poll
	if delay <= 0 || delay > time.Second {
		return time.Second
	}
	return delay
}

func (m *Manager) nextAutoDue(ctx context.Context, now time.Time) (time.Time, bool) {
	if !m.opMu.TryLock() {
		return now.Add(m.busyRetryDelay()), true
	}
	m.opMu.Unlock()
	statePath := m.statePath()
	if _, err := os.Stat(statePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return time.Time{}, false
		}
		return now.Add(m.poll), true
	}
	ss, err := openState(ctx, statePath)
	if err != nil {
		return now.Add(m.poll), true
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return now.Add(m.poll), true
	}
	if !configured || !cfg.Enabled || !cfg.AutoSync {
		return time.Time{}, false
	}
	due := now
	if cfg.LastAttemptAt != nil {
		due = cfg.LastAttemptAt.UTC().Add(m.autoEvery)
	}

	if changeDue, ok := m.changeWakeDeadline(); ok {
		candidate := changeDue
		if cfg.LastAttemptAt != nil {
			minNext := cfg.LastAttemptAt.UTC().Add(m.autoEvery)
			if minNext.After(candidate) {
				candidate = minNext
			}
		}
		due = candidate
	}
	if retry := m.autoRetryDeadline(); retry.After(due) {
		due = retry
	}
	return due, true
}
