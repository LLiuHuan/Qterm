package sftp

import (
	"context"
	"log/slog"

	"changeme/internal/model"
	sessionapp "changeme/internal/session"
	tunnelpkg "changeme/internal/tunnel"
)

type transferSessionDirectory interface {
	HostIDForSession(ctx context.Context, sessionID string) string
	SessionIDForHost(ctx context.Context, hostID string) string
	SessionConnected(ctx context.Context, sessionID string) bool
}

func (m *SFTPTransferManager) SetSessionDirectory(directory transferSessionDirectory) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.sessionDirectory = directory
	m.mu.Unlock()
}

func (m *SFTPTransferManager) SetResumeStore(store *sftpTransferResumeStore) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.resumeStore = store
	m.mu.Unlock()
}

func (m *SFTPTransferManager) LoadPersistedDownloads() error {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	store := m.resumeStore
	m.mu.RUnlock()
	if store == nil {
		return nil
	}
	records, err := store.load()
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, record := range records {
		snapshot := record.Transfer
		if snapshot.ID == "" || snapshot.Direction != model.SFTPTransferDownload ||
			record.HostID == "" || record.LocalPath == "" || !record.Resume.Local {
			continue
		}
		if snapshot.Total <= 0 || snapshot.Total != record.Resume.Size || record.Resume.TempPath == "" {
			continue
		}
		if _, exists := m.tasks[snapshot.ID]; exists {
			continue
		}
		if !tunnelpkg.RestoreSFTPResumeManifest(snapshot.ID, record.Resume) {
			continue
		}
		snapshot.SessionID = ""
		snapshot.State = model.SFTPTransferPaused
		snapshot.Resumable = true
		snapshot.RateBytesPerSecond = 0
		snapshot.Stage = ""
		snapshot.Error = ""
		task := &managedSFTPTransfer{
			snapshot: snapshot,
			request: SFTPTransferRequest{
				SessionID:  "",
				BatchID:    snapshot.ID,
				Direction:  model.SFTPTransferDownload,
				LocalPath:  record.LocalPath,
				LocalName:  snapshot.LocalName,
				RemotePath: snapshot.RemotePath,
				Total:      snapshot.Total,
				ResumeKey:  snapshot.ID,
			},
			overwrite: record.Overwrite,
			hostID:    record.HostID,
		}
		m.tasks[snapshot.ID] = task
	}
	return nil
}

func (m *SFTPTransferManager) persistPausedResumes() {
	if m == nil {
		return
	}
	m.persistMu.Lock()
	defer m.persistMu.Unlock()
	m.mu.RLock()
	store := m.resumeStore
	tasks := make([]*managedSFTPTransfer, 0, len(m.tasks))
	for _, task := range m.tasks {
		tasks = append(tasks, task)
	}
	m.mu.RUnlock()
	if store == nil {
		return
	}
	records := make([]sftpTransferResumeRecord, 0, len(tasks))
	for _, task := range tasks {
		task.mu.RLock()
		snapshot := task.snapshot
		request := task.request
		hostID := task.hostID
		overwrite := task.overwrite
		task.mu.RUnlock()
		if snapshot.State != model.SFTPTransferPaused || !snapshot.Resumable ||
			request.Direction != model.SFTPTransferDownload || hostID == "" || request.ResumeKey == "" {
			continue
		}
		resume, ok := tunnelpkg.SnapshotSFTPResumeManifest(request.ResumeKey)
		if !ok || !resume.Local {
			continue
		}
		snapshot.SessionID = ""
		records = append(records, sftpTransferResumeRecord{
			Transfer:  snapshot,
			HostID:    hostID,
			LocalPath: request.LocalPath,
			Overwrite: overwrite,
			Resume:    resume,
		})
	}
	if err := store.save(records); err != nil {
		slog.Warn("sftp transfer resume store save failed", "event", "sftp.transfer.resume_store_failed", "err", err)
	}
}

func (m *SFTPTransferManager) transferSessionDisconnected(ctx context.Context, sessionID string) bool {
	if m == nil || sessionID == "" {
		return false
	}
	m.mu.RLock()
	directory := m.sessionDirectory
	m.mu.RUnlock()
	if directory == nil {
		return false
	}
	return !directory.SessionConnected(ctx, sessionID)
}

func resolveSessionForResumeLocked(ctx context.Context, directory transferSessionDirectory, task *managedSFTPTransfer) error {
	if directory == nil {
		return nil
	}
	sessionID := task.request.SessionID
	connected := sessionID != "" && directory.SessionConnected(ctx, sessionID)
	if !connected && task.hostID != "" {
		next := directory.SessionIDForHost(ctx, task.hostID)
		if next != "" {
			task.request.SessionID = next
			task.snapshot.SessionID = next
			sessionID = next
			connected = true
		}
	}
	if !connected {
		return sessionapp.ErrSessionNotConnected
	}
	return nil
}
