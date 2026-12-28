package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const (
	rollbackGuardFileName = "rollback-guard.json"
	rollbackGuardVersion  = 1
)

type rollbackGuardState struct {
	Version int               `json:"version"`
	Targets map[string]uint64 `json:"targets"`
}

func (m *Manager) guardPath() string {
	return filepath.Join(m.backupDir(), rollbackGuardFileName)
}

func (m *Manager) loadRollbackGuardLocked() (rollbackGuardState, error) {
	empty := rollbackGuardState{Version: rollbackGuardVersion, Targets: map[string]uint64{}}
	data, err := readPrivateFile(m.guardPath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return empty, nil
		}
		return rollbackGuardState{}, err
	}
	var state rollbackGuardState
	if err := json.Unmarshal(data, &state); err != nil {
		return rollbackGuardState{}, ErrEnvelopeAuth
	}
	if state.Version != rollbackGuardVersion {
		return rollbackGuardState{}, ErrEnvelopeAuth
	}
	if state.Targets == nil {
		state.Targets = map[string]uint64{}
	}
	return state, nil
}

func (m *Manager) saveRollbackGuardLocked(state rollbackGuardState) error {
	if state.Targets == nil {
		state.Targets = map[string]uint64{}
	}
	state.Version = rollbackGuardVersion
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return writePrivateFile(m.guardPath(), data)
}

func TargetFingerprint(t TargetConfig) string {
	parts := []string{string(t.Kind)}
	switch t.Kind {
	case TargetLocal:
		parts = append(parts, t.LocalPath)
	case TargetWebDAV:
		parts = append(parts, t.WebDAVURL, t.WebDAVUsername)
	case TargetS3:
		parts = append(parts, t.S3Endpoint, t.S3Region, t.S3Bucket, t.S3Prefix, t.S3AccessKeyID)
	case TargetOneDrive:
		parts = append(parts, t.OneDriveClientID, t.OneDriveNamespace)
	case TargetGitHubGist:
		parts = append(parts, t.GitHubGistID)
	case TargetGiteeSnippet:
		parts = append(parts, t.GiteeSnippetID)
	case TargetGoogleDrive:
		parts = append(parts, t.GoogleDriveClientID, t.GoogleDriveRoot)
	case TargetAliyunDrive:
		parts = append(parts, t.AliyunDriveClientID, t.AliyunDriveRoot, t.AliyunDriveDriveType)
	case TargetDropbox:
		parts = append(parts, t.DropboxClientID, t.DropboxRoot)
	case TargetPan123:
		parts = append(parts, t.Pan123ClientID, t.Pan123Root)
	case TargetYandexDisk:

		mode := "disk"
		if t.YandexDiskAppFolder {
			mode = "app"
		}
		parts = append(parts, t.YandexDiskClientID, t.YandexDiskRoot, mode)
	case TargetGitRepo:

		parts = append(parts, t.GitRepoURL, t.GitRepoBranch, t.GitRepoUsername, t.GitRepoRoot)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func targetFingerprint(t TargetConfig) string {
	return TargetFingerprint(t)
}

func sameOneDriveTargetIdentity(a TargetConfig, b TargetInput) bool {
	return a.Kind == TargetOneDrive && b.Kind == TargetOneDrive &&
		a.OneDriveClientID != "" && a.OneDriveClientID == b.OneDriveClientID
}

func sameS3TargetIdentity(a TargetConfig, b TargetInput) bool {
	if a.Kind != TargetS3 || b.Kind != TargetS3 {
		return false
	}
	return a.S3Endpoint == b.S3Endpoint &&
		a.S3Region == b.S3Region &&
		a.S3Bucket == b.S3Bucket &&
		a.S3Prefix == b.S3Prefix &&
		a.S3AccessKeyID == b.S3AccessKeyID
}

func maxSnapshotGeneration(infos []SnapshotInfo) uint64 {
	var max uint64
	for _, info := range infos {
		if info.Generation > max {
			max = info.Generation
		}
	}
	return max
}

func (m *Manager) observeTargetGeneration(target TargetConfig, maxGeneration uint64) (uint64, error) {
	m.guardMu.Lock()
	defer m.guardMu.Unlock()
	state, err := m.loadRollbackGuardLocked()
	if err != nil {
		return 0, err
	}
	fp := targetFingerprint(target)
	known := state.Targets[fp]
	if maxGeneration < known {
		return 0, ErrRollbackDetected
	}
	if maxGeneration > known {
		state.Targets[fp] = maxGeneration
		if err := m.saveRollbackGuardLocked(state); err != nil {
			return 0, err
		}
	}
	return maxGeneration, nil
}

func (m *Manager) recordTargetGeneration(target TargetConfig, generation uint64) error {
	m.guardMu.Lock()
	defer m.guardMu.Unlock()
	state, err := m.loadRollbackGuardLocked()
	if err != nil {
		return err
	}
	fp := targetFingerprint(target)
	known := state.Targets[fp]
	if generation < known {
		return ErrRollbackDetected
	}
	if generation == known {
		return nil
	}
	state.Targets[fp] = generation
	return m.saveRollbackGuardLocked(state)
}

func (m *Manager) resetTargetGeneration(target TargetConfig) error {
	m.guardMu.Lock()
	defer m.guardMu.Unlock()
	state, err := m.loadRollbackGuardLocked()
	if err != nil {
		return err
	}
	fp := targetFingerprint(target)
	if _, ok := state.Targets[fp]; !ok {
		return nil
	}
	delete(state.Targets, fp)
	return m.saveRollbackGuardLocked(state)
}
