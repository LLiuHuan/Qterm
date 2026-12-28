package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"changeme/internal/backup"
	"changeme/internal/e2esync"
	"changeme/internal/errno"
	"changeme/internal/host"
	"changeme/internal/model"
	"changeme/internal/recordingsync"
	"changeme/internal/security"
)

const (
	recordingSyncStateDomain = "recording-sync"
	recordingSyncStateID     = "recordings"
	recordingSyncStateDir    = "sync"
	recordingSyncStateFile   = "recordings.qbc"
	recordingSyncStateVer    = 1
	recordingSyncMaxBatch    = 16
	recordingSyncMaxStateLen = 4 << 20
)

type RecordingSyncStatus struct {
	Version           int        `json:"version"`
	Enabled           bool       `json:"enabled"`
	E2EConfigured     bool       `json:"e2eConfigured"`
	E2EEnabled        bool       `json:"e2eEnabled"`
	E2EDeviceRevoked  bool       `json:"e2eDeviceRevoked"`
	E2EReady          bool       `json:"e2eReady"`
	TargetKind        string     `json:"targetKind,omitempty"`
	TargetUnsupported bool       `json:"targetUnsupported"`
	TargetMismatch    bool       `json:"targetMismatch"`
	DeviceID          string     `json:"deviceId,omitempty"`
	DeviceName        string     `json:"deviceName,omitempty"`
	Uploaded          int        `json:"uploaded"`
	RemoteCount       int        `json:"remoteCount"`
	LastSyncAt        *time.Time `json:"lastSyncAt,omitempty"`
	LastAttemptAt     *time.Time `json:"lastAttemptAt,omitempty"`
	LastErrorKey      string     `json:"lastErrorKey,omitempty"`
}

type RecordingSyncConfigureInput struct {
	Enabled bool `json:"enabled"`
}

type RecordingSyncResult struct {
	Uploaded    int `json:"uploaded"`
	Skipped     int `json:"skipped"`
	Failed      int `json:"failed"`
	Remaining   int `json:"remaining"`
	RemoteCount int `json:"remoteCount"`
	Tombstones  int `json:"tombstones"`
}

type RemoteRecordingInfo struct {
	OpaqueID      string    `json:"opaqueId"`
	OriginalBytes int64     `json:"originalBytes"`
	CreatedAt     time.Time `json:"createdAt"`
	StartedAt     time.Time `json:"startedAt"`
	EndedAt       time.Time `json:"endedAt"`
	HostName      string    `json:"hostName"`
	Address       string    `json:"address"`
	Note          string    `json:"note"`
}

type RecordingUploadResult struct {
	Recording RemoteRecordingInfo `json:"recording"`
	Created   bool                `json:"created"`
}

type RecordingDownloadResult struct {
	Recording model.TerminalRecording `json:"recording"`
	Created   bool                    `json:"created"`
}

type RecordingDeleteResult struct {
	OpaqueID         string `json:"opaqueId"`
	AlreadyDeleted   bool   `json:"alreadyDeleted"`
	TombstoneWritten bool   `json:"tombstoneWritten"`
	TombstoneReused  bool   `json:"tombstoneReused"`
	ManifestDeleted  bool   `json:"manifestDeleted"`
	ObjectsDeleted   int    `json:"objectsDeleted"`
	PendingCleanup   bool   `json:"pendingCleanup"`
}

type recordingSyncLocator struct {
	OpaqueID   string    `json:"opaqueId"`
	EpochID    string    `json:"epochId"`
	UploadedAt time.Time `json:"uploadedAt,omitempty"`
}

type recordingSyncState struct {
	Version           int                             `json:"version"`
	Enabled           bool                            `json:"enabled"`
	TargetFingerprint string                          `json:"targetFingerprint,omitempty"`
	Uploaded          map[string]recordingSyncLocator `json:"uploaded,omitempty"`
	Tombstoned        map[string]time.Time            `json:"tombstoned,omitempty"`
	Origins           map[string]string               `json:"origins,omitempty"`
	RemoteCount       int                             `json:"remoteCount,omitempty"`
	LastSyncAt        *time.Time                      `json:"lastSyncAt,omitempty"`
	LastAttemptAt     *time.Time                      `json:"lastAttemptAt,omitempty"`
	LastErrorKey      string                          `json:"lastErrorKey,omitempty"`
}

type recordingSyncCoordinator struct {
	opMu    sync.Mutex
	stateMu sync.Mutex
}

var recordingSyncCoordinators sync.Map

func recordingSyncCoordinatorFor(s *Service) *recordingSyncCoordinator {
	if existing, ok := recordingSyncCoordinators.Load(s); ok {
		if c, ok := existing.(*recordingSyncCoordinator); ok && c != nil {
			return c
		}
	}
	c := &recordingSyncCoordinator{}
	actual, _ := recordingSyncCoordinators.LoadOrStore(s, c)
	if existing, ok := actual.(*recordingSyncCoordinator); ok && existing != nil {
		return existing
	}
	return c
}

func newRecordingSyncState() recordingSyncState {
	return recordingSyncState{
		Version:    recordingSyncStateVer,
		Uploaded:   make(map[string]recordingSyncLocator),
		Tombstoned: make(map[string]time.Time),
		Origins:    make(map[string]string),
	}
}

func (st *recordingSyncState) ensureMaps() {
	if st.Version == 0 {
		st.Version = recordingSyncStateVer
	}
	if st.Uploaded == nil {
		st.Uploaded = make(map[string]recordingSyncLocator)
	}
	if st.Tombstoned == nil {
		st.Tombstoned = make(map[string]time.Time)
	}
	if st.Origins == nil {
		st.Origins = make(map[string]string)
	}
}

func recordingSyncRoot(s *Service) (string, error) {
	if s == nil || s.security == nil {
		return "", errno.New(errno.CodeInvalidArg, "recording.sync.not_configured", "")
	}
	root := strings.TrimSpace(s.security.Root())
	if root == "" {
		return "", errno.New(errno.CodeInvalidArg, "recording.sync.not_configured", "")
	}
	return root, nil
}

func recordingSyncServiceReady(s *Service) error {
	if s == nil || s.syncs == nil || s.hosts == nil {
		return errno.New(errno.CodeInvalidArg, "recording.sync.not_configured", "")
	}
	_, err := recordingSyncRoot(s)
	return err
}

func recordingSyncStatePath(s *Service) (string, error) {
	root, err := recordingSyncRoot(s)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, recordingSyncStateDir, recordingSyncStateFile), nil
}

func loadRecordingSyncState(ctx context.Context, s *Service) (recordingSyncState, error) {
	st := newRecordingSyncState()
	path, err := recordingSyncStatePath(s)
	if err != nil {
		return st, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if len(raw) == 0 || len(raw) > recordingSyncMaxStateLen {
		return st, errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	plain, err := recordingSyncOpenState(ctx, s, raw)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return st, err
		}
		return st, errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if err := json.Unmarshal(plain, &st); err != nil {
		return st, errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if err := validateRecordingSyncState(&st); err != nil {
		return st, errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	st.ensureMaps()
	return st, nil
}

func recordingSyncOpenState(ctx context.Context, s *Service, raw []byte) ([]byte, error) {
	if s == nil || s.security == nil {
		return nil, errno.New(errno.CodeInvalidArg, "recording.sync.not_configured", "")
	}
	keys, err := s.security.DerivedKeys(ctx)
	if err != nil {
		return nil, err
	}
	defer clear(keys.Vault)
	defer clear(keys.Qterm)
	defer clear(keys.Sync)
	cipher, err := security.NewPayloadCipher(keys.Sync)
	if err != nil {
		return nil, err
	}
	return cipher.Open(recordingSyncStateDomain, recordingSyncStateID, raw)
}

func validateRecordingSyncState(st *recordingSyncState) error {
	if st == nil || st.Version != recordingSyncStateVer {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if st.RemoteCount < 0 || len(st.LastErrorKey) > 160 {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	for id, loc := range st.Uploaded {
		if id == "" || !validRecordingSyncOpaqueID(loc.OpaqueID) || loc.EpochID == "" || len(loc.EpochID) > 256 {
			return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
		}
	}
	for id := range st.Tombstoned {
		if id == "" || len(id) > 256 {
			return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
		}
	}
	for localID, origin := range st.Origins {
		if localID == "" || origin == "" || len(localID) > 256 || len(origin) > 256 {
			return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
		}
	}
	return nil
}

func saveRecordingSyncState(ctx context.Context, s *Service, st *recordingSyncState) error {
	path, err := recordingSyncStatePath(s)
	if err != nil {
		return err
	}
	if st == nil {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	st.ensureMaps()
	st.Version = recordingSyncStateVer
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	keys, err := s.security.DerivedKeys(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	defer clear(keys.Vault)
	defer clear(keys.Qterm)
	defer clear(keys.Sync)
	cipher, err := security.NewPayloadCipher(keys.Sync)
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	plain, err := json.Marshal(st)
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	sealed, err := cipher.Seal(recordingSyncStateDomain, recordingSyncStateID, plain)
	clear(plain)
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	temp, err := os.CreateTemp(dir, ".recordings-*.tmp")
	if err != nil {
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	tempPath := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if err := temp.Chmod(0o600); err != nil {
		cleanup()
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if _, err := temp.Write(sealed); err != nil {
		cleanup()
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
	}
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func persistRecordingSyncState(s *Service, st *recordingSyncState) error {
	coord := recordingSyncCoordinatorFor(s)
	coord.stateMu.Lock()
	defer coord.stateMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return saveRecordingSyncState(ctx, s, st)
}

func resetRecordingSyncTargetState(st *recordingSyncState, fingerprint string) {
	if st == nil || st.TargetFingerprint == fingerprint {
		return
	}
	st.TargetFingerprint = fingerprint
	st.Uploaded = make(map[string]recordingSyncLocator)
	st.Tombstoned = make(map[string]time.Time)
	st.Origins = make(map[string]string)
	st.RemoteCount = 0
}

func recordingSyncTimeCopy(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func validRecordingSyncOpaqueID(id string) bool {
	if len(id) != 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validRecordingSyncLocalID(id string) bool {
	if len(id) == 0 || len(id) > 256 || !utf8.ValidString(id) {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x20 || id[i] == 0x7f {
			return false
		}
	}
	return true
}

func (s *Service) GetRecordingSyncStatus(ctx context.Context) (RecordingSyncStatus, error) {
	if err := contextReady(ctx); err != nil {
		return RecordingSyncStatus{}, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return RecordingSyncStatus{}, err
	}
	coord := recordingSyncCoordinatorFor(s)
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return RecordingSyncStatus{}, recordingSyncPublicError(err)
	}
	return s.recordingSyncStatus(ctx, st)
}

func (s *Service) recordingSyncStatus(ctx context.Context, st recordingSyncState) (RecordingSyncStatus, error) {
	status := RecordingSyncStatus{
		Version:       recordingSyncStateVer,
		Enabled:       st.Enabled,
		Uploaded:      len(st.Uploaded),
		RemoteCount:   st.RemoteCount,
		LastSyncAt:    recordingSyncTimeCopy(st.LastSyncAt),
		LastAttemptAt: recordingSyncTimeCopy(st.LastAttemptAt),
		LastErrorKey:  st.LastErrorKey,
	}
	es, err := s.syncs.Status(ctx)
	if err != nil {
		return RecordingSyncStatus{}, recordingSyncPublicError(err)
	}
	status.E2EConfigured = es.Configured
	status.E2EEnabled = es.Enabled
	status.E2EDeviceRevoked = es.DeviceRevoked
	status.TargetKind = es.TargetKind
	status.TargetUnsupported = es.TargetUnsupported
	status.TargetMismatch = es.TargetMismatch
	status.DeviceID = es.DeviceID
	status.DeviceName = es.DeviceName
	status.E2EReady = es.Configured && es.Enabled && !es.DeviceRevoked && es.TargetConfigured && !es.TargetUnsupported && !es.TargetMismatch
	return status, nil
}

func (s *Service) ConfigureRecordingSync(ctx context.Context, input RecordingSyncConfigureInput) (RecordingSyncStatus, error) {
	if err := contextReady(ctx); err != nil {
		return RecordingSyncStatus{}, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return RecordingSyncStatus{}, err
	}
	coord := recordingSyncCoordinatorFor(s)
	if !coord.opMu.TryLock() {
		return RecordingSyncStatus{}, errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	}
	defer coord.opMu.Unlock()
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return RecordingSyncStatus{}, recordingSyncPublicError(err)
	}
	if !input.Enabled {
		st.Enabled = false
		if err := persistRecordingSyncState(s, &st); err != nil {
			return RecordingSyncStatus{}, recordingSyncPublicError(err)
		}
		return s.recordingSyncStatus(ctx, st)
	}
	var fingerprint string
	err = s.syncs.WithRecordingBridge(ctx, func(ctx context.Context, bridge *e2esync.RecordingBridge) error {
		fingerprint = backup.TargetFingerprint(bridge.Target)
		return nil
	})
	if err != nil {
		return RecordingSyncStatus{}, recordingSyncPublicError(err)
	}
	resetRecordingSyncTargetState(&st, fingerprint)
	st.Enabled = true
	st.LastErrorKey = ""
	if err := persistRecordingSyncState(s, &st); err != nil {
		return RecordingSyncStatus{}, recordingSyncPublicError(err)
	}

	if input.Enabled {
		s.markAuxiliarySyncDirty()
	}
	return s.recordingSyncStatus(ctx, st)
}

func (s *Service) SyncRecordingsNow(ctx context.Context) (RecordingSyncResult, error) {
	result := RecordingSyncResult{}
	if err := contextReady(ctx); err != nil {
		return result, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return result, err
	}
	coord := recordingSyncCoordinatorFor(s)
	if !coord.opMu.TryLock() {
		return result, errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	}
	defer coord.opMu.Unlock()
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return result, recordingSyncPublicError(err)
	}
	if !st.Enabled {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.disabled", "")
	}
	now := time.Now().UTC()
	var firstErr error
	var fatalCtxErr error
	var persistErr error
	bridgeErr := s.syncs.WithRecordingBridge(ctx, func(ctx context.Context, bridge *e2esync.RecordingBridge) error {
		resetRecordingSyncTargetState(&st, backup.TargetFingerprint(bridge.Target))
		engine, err := bridge.NewRecordingEngine()
		if err != nil {
			return err
		}
		scan, err := engine.Scan(ctx, bridge.Store)
		if err != nil {
			return err
		}
		latest, byOpaque, _, skippedByOpaque := recordingSyncRemoteIndex(scan)
		_ = byOpaque
		_ = skippedByOpaque
		result.Tombstones = len(scan.Tombstones)
		mergeRecordingSyncRemoteTombstones(&st, scan, now)
		remoteCount := len(latest)

		local, err := s.hosts.ListTerminalRecordings()
		if err != nil {
			return err
		}
		pending := make([]model.TerminalRecording, 0, len(local))
		for _, rec := range local {

			if rec.Mode == "full" || rec.Status == "recording" || rec.Status == "paused" {
				continue
			}
			if recordingSyncIsTombstoned(&st, rec.ID) {
				result.Skipped++
				continue
			}
			origin := st.Origins[rec.ID]
			var actual *recordingsync.RecordingInfo
			if info, ok := latest[rec.ID]; ok {
				actual = &info
			} else if origin != "" {
				if info, ok := latest[origin]; ok {
					actual = &info
				}
			}
			if actual == nil {
				if loc, ok := st.Uploaded[rec.ID]; ok {
					if info, ok := byOpaque[loc.OpaqueID]; ok {
						actual = &info
					}
				}
			}
			if actual != nil {
				st.Uploaded[rec.ID] = recordingSyncLocator{OpaqueID: actual.OpaqueID, EpochID: actual.EpochID, UploadedAt: now}
				if st.Origins[rec.ID] == "" && actual.RecordingID != rec.ID {
					st.Origins[rec.ID] = actual.RecordingID
				}
				result.Skipped++
				continue
			}
			if _, hasLocator := st.Uploaded[rec.ID]; hasLocator {

				result.Skipped++
				continue
			}
			pending = append(pending, rec)
		}

		batch := pending
		if len(batch) > recordingSyncMaxBatch {
			batch = pending[:recordingSyncMaxBatch]
		}
		processed := 0
		for _, rec := range batch {
			if ctxErr := ctx.Err(); ctxErr != nil {
				fatalCtxErr = ctxErr
				break
			}
			rc, fullRec, openErr := s.hosts.OpenFinishedRecordingForCloud(ctx, rec.ID)
			if openErr != nil {
				if appErr := errno.Extract(openErr); appErr != nil && appErr.MessageKey == "host.recording_active" {
					result.Skipped++
					processed++
					continue
				}
				result.Failed++
				processed++
				if firstErr == nil {
					firstErr = openErr
				}
				continue
			}
			uploadRes, uploadErr := engine.Upload(ctx, bridge.Store, recordingsync.UploadRequest{
				RecordingID: fullRec.ID,
				Reader:      rc,
				Meta: recordingsync.RecordingMeta{
					HostName:  fullRec.HostName,
					Address:   fullRec.Address,
					Note:      fullRec.Note,
					StartedAt: fullRec.StartedAt,
					EndedAt:   fullRec.EndedAt,
				},
			})
			_ = rc.Close()
			if uploadErr != nil {
				if errors.Is(uploadErr, recordingsync.ErrDeleted) {
					st.Tombstoned[rec.ID] = now
					delete(st.Uploaded, rec.ID)
					result.Skipped++
					processed++
					continue
				}
				result.Failed++
				processed++
				if errors.Is(uploadErr, context.Canceled) || errors.Is(uploadErr, context.DeadlineExceeded) {
					fatalCtxErr = uploadErr
					break
				}
				if firstErr == nil {
					firstErr = uploadErr
				}
				if isFatalRecordingSyncTargetError(uploadErr) {
					break
				}
				continue
			}
			st.Uploaded[rec.ID] = recordingSyncLocator{OpaqueID: uploadRes.Info.OpaqueID, EpochID: uploadRes.Info.EpochID, UploadedAt: now}
			if st.Origins[rec.ID] == "" && uploadRes.Info.RecordingID != rec.ID {
				st.Origins[rec.ID] = uploadRes.Info.RecordingID
			}
			result.Uploaded++
			if _, existed := byOpaque[uploadRes.Info.OpaqueID]; !existed {
				remoteCount++
			}
			processed++
		}
		result.Remaining = len(pending) - processed
		result.RemoteCount = remoteCount
		st.RemoteCount = remoteCount
		st.LastAttemptAt = &now
		if firstErr == nil && fatalCtxErr == nil {
			st.LastSyncAt = &now
			st.LastErrorKey = ""
		} else {
			errForState := firstErr
			if errForState == nil {
				errForState = fatalCtxErr
			}
			st.LastErrorKey = recordingSyncErrorKey(errForState)
		}
		persistErr = persistRecordingSyncState(s, &st)
		return nil
	})
	if bridgeErr != nil {
		st.LastAttemptAt = &now
		st.LastErrorKey = recordingSyncErrorKey(bridgeErr)
		_ = persistRecordingSyncState(s, &st)
		if errors.Is(bridgeErr, context.Canceled) || errors.Is(bridgeErr, context.DeadlineExceeded) {
			return result, bridgeErr
		}
		return result, recordingSyncPublicError(bridgeErr)
	}
	if fatalCtxErr != nil {
		return result, fatalCtxErr
	}
	if firstErr != nil {
		return result, recordingSyncPublicError(firstErr)
	}
	if persistErr != nil {
		return result, recordingSyncPublicError(persistErr)
	}
	return result, nil
}

func (s *Service) UploadRecording(ctx context.Context, recordingID string) (RecordingUploadResult, error) {
	result := RecordingUploadResult{}
	if err := contextReady(ctx); err != nil {
		return result, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return result, err
	}
	recordingID = strings.TrimSpace(recordingID)
	if !validRecordingSyncLocalID(recordingID) {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.invalid_input", "")
	}
	coord := recordingSyncCoordinatorFor(s)
	if !coord.opMu.TryLock() {
		return result, errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	}
	defer coord.opMu.Unlock()
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return result, recordingSyncPublicError(err)
	}
	if !st.Enabled {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.disabled", "")
	}
	now := time.Now().UTC()
	var persistErr error
	err = s.syncs.WithRecordingBridge(ctx, func(ctx context.Context, bridge *e2esync.RecordingBridge) error {
		resetRecordingSyncTargetState(&st, backup.TargetFingerprint(bridge.Target))
		engine, err := bridge.NewRecordingEngine()
		if err != nil {
			return err
		}
		scan, err := engine.Scan(ctx, bridge.Store)
		if err != nil {
			return err
		}
		latest, byOpaque, tombByRecording, _ := recordingSyncRemoteIndex(scan)
		mergeRecordingSyncRemoteTombstones(&st, scan, now)
		if recordingSyncIsTombstoned(&st, recordingID) {
			persistErr = persistRecordingSyncState(s, &st)
			return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
		}
		if _, deleted := tombByRecording[recordingID]; deleted {
			st.Tombstoned[recordingID] = now
			delete(st.Uploaded, recordingID)
			persistErr = persistRecordingSyncState(s, &st)
			return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
		}
		var live recordingsync.RecordingInfo
		found := false
		if info, ok := latest[recordingID]; ok {
			live, found = info, true
		} else if origin := st.Origins[recordingID]; origin != "" {
			if info, ok := latest[origin]; ok {
				live, found = info, true
			}
		}
		if found {
			st.Uploaded[recordingID] = recordingSyncLocator{OpaqueID: live.OpaqueID, EpochID: live.EpochID, UploadedAt: now}
			if st.Origins[recordingID] == "" && live.RecordingID != recordingID {
				st.Origins[recordingID] = live.RecordingID
			}
			st.RemoteCount = len(latest)
			persistErr = persistRecordingSyncState(s, &st)
			result = RecordingUploadResult{Recording: remoteRecordingInfoFromEngine(live), Created: false}
			return nil
		}
		rc, fullRec, openErr := s.hosts.OpenFinishedRecordingForCloud(ctx, recordingID)
		if openErr != nil {
			return openErr
		}
		uploadRes, uploadErr := engine.Upload(ctx, bridge.Store, recordingsync.UploadRequest{
			RecordingID: recordingID,
			Reader:      rc,
			Meta: recordingsync.RecordingMeta{
				HostName:  fullRec.HostName,
				Address:   fullRec.Address,
				Note:      fullRec.Note,
				StartedAt: fullRec.StartedAt,
				EndedAt:   fullRec.EndedAt,
			},
		})
		_ = rc.Close()
		if uploadErr != nil {
			if errors.Is(uploadErr, recordingsync.ErrDeleted) {
				st.Tombstoned[recordingID] = now
				delete(st.Uploaded, recordingID)
				persistErr = persistRecordingSyncState(s, &st)
				return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
			}
			return uploadErr
		}
		st.Uploaded[recordingID] = recordingSyncLocator{OpaqueID: uploadRes.Info.OpaqueID, EpochID: uploadRes.Info.EpochID, UploadedAt: now}
		if uploadRes.Info.RecordingID != recordingID {
			st.Origins[recordingID] = uploadRes.Info.RecordingID
		} else {
			delete(st.Origins, recordingID)
		}
		delete(st.Tombstoned, recordingID)
		if _, existed := byOpaque[uploadRes.Info.OpaqueID]; !existed {
			st.RemoteCount = len(latest) + 1
		} else {
			st.RemoteCount = len(latest)
		}
		persistErr = persistRecordingSyncState(s, &st)
		result = RecordingUploadResult{Recording: remoteRecordingInfoFromEngine(uploadRes.Info), Created: uploadRes.Created}
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return result, err
		}
		return result, recordingSyncPublicError(err)
	}
	if persistErr != nil {
		return result, recordingSyncPublicError(persistErr)
	}
	return result, nil
}

func (s *Service) ListRemoteRecordings(ctx context.Context) ([]RemoteRecordingInfo, error) {
	infos := []RemoteRecordingInfo{}
	if err := contextReady(ctx); err != nil {
		return infos, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return infos, err
	}
	coord := recordingSyncCoordinatorFor(s)
	if !coord.opMu.TryLock() {
		return infos, errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	}
	defer coord.opMu.Unlock()
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return infos, recordingSyncPublicError(err)
	}
	if !st.Enabled {
		return infos, errno.New(errno.CodeInvalidArg, "recording.sync.disabled", "")
	}
	now := time.Now().UTC()
	var persistErr error
	err = s.syncs.WithRecordingBridge(ctx, func(ctx context.Context, bridge *e2esync.RecordingBridge) error {
		resetRecordingSyncTargetState(&st, backup.TargetFingerprint(bridge.Target))
		engine, err := bridge.NewRecordingEngine()
		if err != nil {
			return err
		}
		scan, err := engine.Scan(ctx, bridge.Store)
		if err != nil {
			return err
		}
		latest, _, _, _ := recordingSyncRemoteIndex(scan)
		mergeRecordingSyncRemoteTombstones(&st, scan, now)
		st.RemoteCount = len(latest)
		persistErr = persistRecordingSyncState(s, &st)
		for _, info := range scan.Recordings {
			infos = append(infos, remoteRecordingInfoFromEngine(info))
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return infos, err
		}
		return infos, recordingSyncPublicError(err)
	}
	if persistErr != nil {
		return infos, recordingSyncPublicError(persistErr)
	}
	return infos, nil
}

func (s *Service) DownloadRecording(ctx context.Context, opaqueID string) (RecordingDownloadResult, error) {
	result := RecordingDownloadResult{}
	if err := contextReady(ctx); err != nil {
		return result, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return result, err
	}
	opaqueID = strings.TrimSpace(opaqueID)
	if !validRecordingSyncOpaqueID(opaqueID) {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.invalid_input", "")
	}
	coord := recordingSyncCoordinatorFor(s)
	if !coord.opMu.TryLock() {
		return result, errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	}
	defer coord.opMu.Unlock()
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return result, recordingSyncPublicError(err)
	}
	if !st.Enabled {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.disabled", "")
	}
	now := time.Now().UTC()
	var persistErr error
	err = s.syncs.WithRecordingBridge(ctx, func(ctx context.Context, bridge *e2esync.RecordingBridge) error {
		resetRecordingSyncTargetState(&st, backup.TargetFingerprint(bridge.Target))
		engine, err := bridge.NewRecordingEngine()
		if err != nil {
			return err
		}
		scan, err := engine.Scan(ctx, bridge.Store)
		if err != nil {
			return err
		}
		latest, byOpaque, _, skippedByOpaque := recordingSyncRemoteIndex(scan)
		tombByOpaque := make(map[string]recordingsync.TombstoneInfo, len(scan.Tombstones))
		for _, tomb := range scan.Tombstones {
			tombByOpaque[tomb.OpaqueID] = tomb
		}
		mergeRecordingSyncRemoteTombstones(&st, scan, now)
		info, live := byOpaque[opaqueID]
		if !live {
			persistErr = persistRecordingSyncState(s, &st)
			if _, deleted := tombByOpaque[opaqueID]; deleted {
				return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
			}
			if skipped, bad := skippedByOpaque[opaqueID]; bad {
				if skipped.Kind == "tombstone" {
					return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
				}
				return recordingsync.ErrIntegrity
			}
			return errno.New(errno.CodeNotFound, "recording.sync.not_found", "")
		}
		imported, impErr := s.hosts.ImportDownloadedRecording(ctx, host.CloudRecordingImport{
			RecordingID: info.RecordingID,
			HostName:    info.HostName,
			Address:     info.Address,
			Note:        info.Note,
			EndedAt:     info.EndedAt,
		}, func(w io.Writer) error {
			got, downloadErr := engine.DownloadTo(ctx, bridge.Store, opaqueID, w)
			if downloadErr != nil {
				return downloadErr
			}
			if got.OpaqueID != opaqueID {
				return recordingsync.ErrIntegrity
			}
			return nil
		})
		if impErr != nil {
			if errors.Is(impErr, recordingsync.ErrDeleted) {
				st.Tombstoned[info.RecordingID] = now
				delete(st.Uploaded, info.RecordingID)
				_ = persistRecordingSyncState(s, &st)
				return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
			}
			_ = persistRecordingSyncState(s, &st)
			return impErr
		}
		localID := imported.Recording.ID
		st.Uploaded[localID] = recordingSyncLocator{OpaqueID: info.OpaqueID, EpochID: info.EpochID, UploadedAt: now}
		if localID != info.RecordingID {
			st.Origins[localID] = info.RecordingID
		} else {
			delete(st.Origins, localID)
		}

		delete(st.Tombstoned, localID)
		delete(st.Tombstoned, info.RecordingID)
		st.RemoteCount = len(latest)
		persistErr = persistRecordingSyncState(s, &st)
		result = RecordingDownloadResult{Recording: imported.Recording, Created: imported.Created}
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return result, err
		}
		return result, recordingSyncPublicError(err)
	}
	if persistErr != nil {
		return result, recordingSyncPublicError(persistErr)
	}
	return result, nil
}

func (s *Service) DeleteRemoteRecording(ctx context.Context, opaqueID string) (RecordingDeleteResult, error) {
	result := RecordingDeleteResult{}
	if err := contextReady(ctx); err != nil {
		return result, err
	}
	if err := recordingSyncServiceReady(s); err != nil {
		return result, err
	}
	opaqueID = strings.TrimSpace(opaqueID)
	if !validRecordingSyncOpaqueID(opaqueID) {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.invalid_input", "")
	}
	coord := recordingSyncCoordinatorFor(s)
	if !coord.opMu.TryLock() {
		return result, errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	}
	defer coord.opMu.Unlock()
	coord.stateMu.Lock()
	st, err := loadRecordingSyncState(ctx, s)
	coord.stateMu.Unlock()
	if err != nil {
		return result, recordingSyncPublicError(err)
	}
	if !st.Enabled {
		return result, errno.New(errno.CodeInvalidArg, "recording.sync.disabled", "")
	}
	now := time.Now().UTC()
	var persistErr error
	err = s.syncs.WithRecordingBridge(ctx, func(ctx context.Context, bridge *e2esync.RecordingBridge) error {
		resetRecordingSyncTargetState(&st, backup.TargetFingerprint(bridge.Target))
		engine, err := bridge.NewRecordingEngine()
		if err != nil {
			return err
		}
		scan, err := engine.Scan(ctx, bridge.Store)
		if err != nil {
			return err
		}
		latest, byOpaque, _, skippedByOpaque := recordingSyncRemoteIndex(scan)
		tombByOpaque := make(map[string]recordingsync.TombstoneInfo, len(scan.Tombstones))
		for _, tomb := range scan.Tombstones {
			tombByOpaque[tomb.OpaqueID] = tomb
		}
		mergeRecordingSyncRemoteTombstones(&st, scan, now)

		info, live := byOpaque[opaqueID]
		tomb, hasTomb := tombByOpaque[opaqueID]
		_, skipped := skippedByOpaque[opaqueID]
		recordingID := ""
		if live {
			recordingID = info.RecordingID
		} else if hasTomb {
			recordingID = tomb.RecordingID
		}
		if !live && !hasTomb && !skipped {

			markRecordingSyncDeleted(&st, opaqueID, "", now)
			st.RemoteCount = len(latest)
			result = RecordingDeleteResult{OpaqueID: opaqueID, AlreadyDeleted: true}
			persistErr = persistRecordingSyncState(s, &st)
			return nil
		}
		delRes, delErr := engine.Delete(ctx, bridge.Store, opaqueID)

		result = RecordingDeleteResult{
			OpaqueID:         opaqueID,
			AlreadyDeleted:   delRes.AlreadyDeleted || !live,
			TombstoneWritten: delRes.TombstoneWritten,
			TombstoneReused:  delRes.TombstoneReused,
			ManifestDeleted:  delRes.ManifestDeleted,
			ObjectsDeleted:   delRes.ObjectsDeleted,
			PendingCleanup:   delRes.PendingCleanup || errors.Is(delErr, recordingsync.ErrCleanupPending),
		}
		if delErr != nil {
			if errors.Is(delErr, recordingsync.ErrCleanupPending) {

				markRecordingSyncDeleted(&st, opaqueID, recordingID, now)
				remoteCount := len(latest)
				if live && remoteCount > 0 {
					remoteCount--
				}
				st.RemoteCount = remoteCount
				persistErr = persistRecordingSyncState(s, &st)
				return delErr
			}

			_ = persistRecordingSyncState(s, &st)
			return delErr
		}
		markRecordingSyncDeleted(&st, opaqueID, recordingID, now)
		remoteCount := len(latest)
		if live && remoteCount > 0 {
			remoteCount--
		}
		st.RemoteCount = remoteCount
		persistErr = persistRecordingSyncState(s, &st)
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return result, err
		}
		return result, recordingSyncPublicError(err)
	}
	if persistErr != nil {
		return result, recordingSyncPublicError(persistErr)
	}
	return result, nil
}

func recordingSyncRemoteIndex(scan recordingsync.ScanResult) (
	latest map[string]recordingsync.RecordingInfo,
	byOpaque map[string]recordingsync.RecordingInfo,
	tombByRecording map[string]recordingsync.TombstoneInfo,
	skippedByOpaque map[string]recordingsync.SkippedObject,
) {
	latest = make(map[string]recordingsync.RecordingInfo, len(scan.Recordings))
	byOpaque = make(map[string]recordingsync.RecordingInfo, len(scan.Recordings))
	tombByRecording = make(map[string]recordingsync.TombstoneInfo, len(scan.Tombstones))
	skippedByOpaque = make(map[string]recordingsync.SkippedObject, len(scan.Skipped))
	for _, info := range scan.Recordings {
		byOpaque[info.OpaqueID] = info
		cur, exists := latest[info.RecordingID]
		if !exists || info.CreatedAt.After(cur.CreatedAt) || (info.CreatedAt.Equal(cur.CreatedAt) && info.OpaqueID > cur.OpaqueID) {
			latest[info.RecordingID] = info
		}
	}
	for _, tomb := range scan.Tombstones {
		cur, exists := tombByRecording[tomb.RecordingID]
		if !exists || tomb.DeletedAt.After(cur.DeletedAt) || (tomb.DeletedAt.Equal(cur.DeletedAt) && tomb.OpaqueID > cur.OpaqueID) {
			tombByRecording[tomb.RecordingID] = tomb
		}
	}
	for _, skip := range scan.Skipped {
		if skip.OpaqueID != "" {
			if _, exists := skippedByOpaque[skip.OpaqueID]; !exists {
				skippedByOpaque[skip.OpaqueID] = skip
			}
		}
	}
	return latest, byOpaque, tombByRecording, skippedByOpaque
}

func mergeRecordingSyncRemoteTombstones(st *recordingSyncState, scan recordingsync.ScanResult, now time.Time) {
	if st == nil {
		return
	}
	st.ensureMaps()
	for _, tomb := range scan.Tombstones {
		if tomb.RecordingID == "" {
			continue
		}
		when := tomb.DeletedAt
		if when.IsZero() {
			when = now
		}
		if cur, ok := st.Tombstoned[tomb.RecordingID]; !ok || when.After(cur) {
			st.Tombstoned[tomb.RecordingID] = when
		}
		delete(st.Uploaded, tomb.RecordingID)
		for localID, origin := range st.Origins {
			if localID == tomb.RecordingID || origin == tomb.RecordingID {
				if cur, ok := st.Tombstoned[localID]; !ok || when.After(cur) {
					st.Tombstoned[localID] = when
				}
				delete(st.Uploaded, localID)
			}
		}
	}
}

func recordingSyncIsTombstoned(st *recordingSyncState, recordingID string) bool {
	if st == nil || recordingID == "" {
		return false
	}
	if _, ok := st.Tombstoned[recordingID]; ok {
		return true
	}
	if origin := st.Origins[recordingID]; origin != "" {
		if _, ok := st.Tombstoned[origin]; ok {
			return true
		}
	}
	return false
}

func markRecordingSyncDeleted(st *recordingSyncState, opaqueID, recordingID string, now time.Time) {
	if st == nil {
		return
	}
	st.ensureMaps()
	if recordingID != "" {
		st.Tombstoned[recordingID] = now
		delete(st.Uploaded, recordingID)
		for localID, origin := range st.Origins {
			if localID == recordingID || origin == recordingID {
				st.Tombstoned[localID] = now
				delete(st.Uploaded, localID)
			}
		}
	}
	for localID, loc := range st.Uploaded {
		if loc.OpaqueID == opaqueID {
			st.Tombstoned[localID] = now
			delete(st.Uploaded, localID)
		}
	}
}

func remoteRecordingInfoFromEngine(info recordingsync.RecordingInfo) RemoteRecordingInfo {
	return RemoteRecordingInfo{
		OpaqueID:      info.OpaqueID,
		OriginalBytes: info.OriginalBytes,
		CreatedAt:     info.CreatedAt,
		StartedAt:     info.StartedAt,
		EndedAt:       info.EndedAt,
		HostName:      info.HostName,
		Address:       info.Address,
		Note:          info.Note,
	}
}

func isFatalRecordingSyncTargetError(err error) bool {
	return errors.Is(err, backup.ErrTargetAuth) ||
		errors.Is(err, backup.ErrTargetTransport) ||
		errors.Is(err, backup.ErrTargetCapacity) ||
		errors.Is(err, backup.ErrTargetRejected)
}

func recordingSyncErrorKey(err error) string {
	if err == nil {
		return ""
	}
	pub := recordingSyncPublicError(err)
	if appErr := errno.Extract(pub); appErr != nil && appErr.MessageKey != "" {
		return appErr.MessageKey
	}
	return "recording.sync.failed"
}

func recordingSyncPublicError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if appErr := errno.Extract(err); appErr != nil {
		switch appErr.MessageKey {
		case "host.recording_active":
			return errno.New(errno.CodeInvalidArg, "recording.sync.active_recording", "")
		case "host.recording_not_found":
			return errno.New(errno.CodeNotFound, "recording.sync.not_found", "")
		case "host.recording_invalid":
			return errno.New(errno.CodeInvalidArg, "recording.sync.invalid_recording", "")
		}
		if strings.HasPrefix(appErr.MessageKey, "recording.sync.") {
			return errno.New(appErr.Code, appErr.MessageKey, "")
		}
		if strings.HasPrefix(appErr.MessageKey, "host.") {
			return errno.New(errno.CodeStoreFailed, "recording.sync.store_failed", "")
		}
		return errno.New(errno.CodeStoreFailed, "recording.sync.failed", "")
	}
	switch {
	case errors.Is(err, e2esync.ErrRecordingE2ENotConfigured),
		errors.Is(err, backup.ErrNotConfigured),
		errors.Is(err, backup.ErrURKMissing),
		errors.Is(err, backup.ErrRecoveryUnavailable):
		return errno.New(errno.CodeInvalidArg, "recording.sync.not_configured", "")
	case errors.Is(err, e2esync.ErrRecordingE2EDisabled):
		return errno.New(errno.CodeInvalidArg, "recording.sync.e2e_disabled", "")
	case errors.Is(err, e2esync.ErrRecordingTargetUnsupported),
		errors.Is(err, e2esync.ErrTargetUnsupported),
		errors.Is(err, backup.ErrSyncTargetUnsupported):
		return errno.New(errno.CodeUnsupported, "recording.sync.target_unsupported", "")
	case errors.Is(err, e2esync.ErrTargetChanged):
		return errno.New(errno.CodeInvalidArg, "recording.sync.target_changed", "")
	case errors.Is(err, e2esync.ErrRecordingDeviceRevoked), errors.Is(err, e2esync.ErrDeviceRevoked):
		return errno.New(errno.CodePermissionDenied, "recording.sync.device_revoked", "")
	case errors.Is(err, e2esync.ErrBusy), errors.Is(err, recordingsync.ErrBusy):
		return errno.New(errno.CodeUnknown, "recording.sync.busy", "")
	case errors.Is(err, recordingsync.ErrCleanupPending):
		return errno.New(errno.CodeStoreFailed, "recording.sync.cleanup_pending", "")
	case errors.Is(err, recordingsync.ErrInvalidInput):
		return errno.New(errno.CodeInvalidArg, "recording.sync.invalid_input", "")
	case errors.Is(err, recordingsync.ErrDeleted):
		return errno.New(errno.CodeNotFound, "recording.sync.deleted", "")
	case errors.Is(err, recordingsync.ErrNotFound), errors.Is(err, backup.ErrObjectNotFound):
		return errno.New(errno.CodeNotFound, "recording.sync.not_found", "")
	case errors.Is(err, recordingsync.ErrManifestConflict):
		return errno.New(errno.CodeInvalidArg, "recording.sync.manifest_conflict", "")
	case errors.Is(err, recordingsync.ErrCapacity):
		return errno.New(errno.CodeInvalidArg, "recording.sync.capacity", "")
	case errors.Is(err, recordingsync.ErrInvalidKey),
		errors.Is(err, recordingsync.ErrIntegrity),
		errors.Is(err, recordingsync.ErrUnsupportedVersion):
		return errno.New(errno.CodeStoreFailed, "recording.sync.integrity", "")
	case errors.Is(err, backup.ErrTargetCapacity):
		return errno.New(errno.CodeStoreFailed, "recording.sync.target_capacity", "")
	case errors.Is(err, backup.ErrTargetAuth):
		return errno.New(errno.CodePermissionDenied, "recording.sync.target_auth", "")
	case errors.Is(err, backup.ErrTargetTransport):
		return errno.New(errno.CodeConnFailed, "recording.sync.target_transport", "")
	case errors.Is(err, backup.ErrTargetRejected):
		return errno.New(errno.CodeStoreFailed, "recording.sync.target_rejected", "")
	case errors.Is(err, backup.ErrInvalidInput), errors.Is(err, backup.ErrPayloadTooLarge):
		return errno.New(errno.CodeInvalidArg, "recording.sync.invalid_input", "")
	default:
		return errno.New(errno.CodeStoreFailed, "recording.sync.failed", "")
	}
}
