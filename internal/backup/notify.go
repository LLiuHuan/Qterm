package backup

import "time"

type FailureEvent struct {
	At                  time.Time    `json:"at"`
	Trigger             SnapshotKind `json:"trigger"`
	ErrorCode           string       `json:"errorCode"`
	ErrorKey            string       `json:"errorKey"`
	ConsecutiveFailures int          `json:"consecutiveFailures"`
	NextRetryAt         *time.Time   `json:"nextRetryAt,omitempty"`
}

type FailureNotifier func(FailureEvent)

func WithFailureNotifier(notifier FailureNotifier) Option {
	return func(m *Manager) {
		m.failureNotifier = notifier
	}
}

func nextRetryAtForConfig(cfg Config) *time.Time {
	if cfg.BackupDisabled || !cfg.AutoBackup || cfg.ConsecutiveFailures <= 0 || cfg.LastAttemptAt == nil {
		return nil
	}
	next := cfg.LastAttemptAt.Add(backoffDuration(cfg.ConsecutiveFailures))
	return &next
}

func (m *Manager) notifyFailure(cfg Config, trigger SnapshotKind, at time.Time) {
	if m.failureNotifier == nil || cfg.BackupDisabled || !cfg.NotifyOnFailure || cfg.ConsecutiveFailures != 1 {
		return
	}
	switch trigger {
	case SnapshotScheduled, SnapshotChange:
	default:
		return
	}
	m.failureNotifier(FailureEvent{
		At:                  at,
		Trigger:             trigger,
		ErrorCode:           cfg.LastErrorCode,
		ErrorKey:            cfg.LastErrorKey,
		ConsecutiveFailures: cfg.ConsecutiveFailures,
		NextRetryAt:         nextRetryAtForConfig(cfg),
	})
}

func (m *Manager) notifyFailureEvent(event FailureEvent) {
	if m.failureNotifier == nil {
		return
	}
	m.failureNotifier(event)
}
