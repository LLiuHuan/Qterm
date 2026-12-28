package e2esync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (m *Manager) ResetLocalSync(ctx context.Context) (Status, error) {
	if ctx == nil || m == nil || providersMissing(m.provider, m.targets) {
		return Status{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	if !m.opMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer m.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}

	syncDir := m.syncDir()
	info, err := os.Lstat(syncDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Status{}, fmt.Errorf("%w: inspect sync directory", ErrResetFailed)
		}

		m.clearChangeState()
		status, statusErr := m.Status(context.WithoutCancel(ctx))
		if statusErr != nil {
			return Status{}, statusErr
		}
		return status, nil
	}
	if !info.IsDir() {

		return Status{}, fmt.Errorf("%w: sync path is not a directory", ErrResetFailed)
	}

	backupPath, err := m.nextResetBackupPath()
	if err != nil {
		return Status{}, fmt.Errorf("%w: allocate backup directory", ErrResetFailed)
	}

	if err := os.Rename(syncDir, backupPath); err != nil {
		return Status{}, fmt.Errorf("%w: rename sync directory", ErrResetFailed)
	}
	m.clearChangeState()

	status, statusErr := m.Status(context.WithoutCancel(ctx))
	if statusErr != nil {
		return Status{}, statusErr
	}
	return status, nil
}

func (m *Manager) nextResetBackupPath() (string, error) {
	stamp := m.now().UTC().Format("20060102-150405")
	base := filepath.Join(m.root, "sync.reset-"+stamp)
	candidate := base
	for i := 2; i <= 1000; i++ {
		_, err := os.Lstat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return "", errors.New("reset backup name exhausted")
}
