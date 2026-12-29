package sftp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"changeme/internal/model"
	tunnelpkg "changeme/internal/tunnel"
)

type sftpTransferResumeRecord struct {
	Transfer  model.SFTPTransfer           `json:"transfer"`
	HostID    string                       `json:"hostId"`
	LocalPath string                       `json:"localPath"`
	Overwrite bool                         `json:"overwrite"`
	Resume    tunnelpkg.SFTPResumeSnapshot `json:"resume"`
}

type sftpTransferResumeStore struct {
	path string
	mu   sync.Mutex
}

func newSFTPTransferResumeStore(path string) *sftpTransferResumeStore {
	return &sftpTransferResumeStore{path: path}
}

func (s *sftpTransferResumeStore) load() ([]sftpTransferResumeRecord, error) {
	if s == nil || s.path == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read sftp resume store: %w", err)
	}
	if len(data) == 0 {
		return nil, nil
	}
	var records []sftpTransferResumeRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("parse sftp resume store: %w", err)
	}
	return records, nil
}

func (s *sftpTransferResumeStore) save(records []sftpTransferResumeRecord) error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(records) == 0 {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("clear sftp resume store: %w", err)
		}
		return nil
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("encode sftp resume store: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create sftp resume store dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".sftp-resume-*.tmp")
	if err != nil {
		return fmt.Errorf("create sftp resume temp: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod sftp resume store: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write sftp resume store: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close sftp resume store: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {

		if removeErr := os.Remove(s.path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("replace sftp resume store: %w", err)
		}
		if renameErr := os.Rename(tmpPath, s.path); renameErr != nil {
			return fmt.Errorf("replace sftp resume store: %w", renameErr)
		}
	}
	committed = true
	return nil
}
