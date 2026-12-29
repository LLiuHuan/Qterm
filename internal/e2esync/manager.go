package e2esync

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"changeme/internal/backup"
	"changeme/internal/security"
)

const (
	defaultPollInterval = 30 * time.Second
	defaultAutoInterval = time.Minute
)

type StateProvider interface {
	CaptureState(ctx context.Context, includeCredentials bool, scope []string) (StateSnapshot, error)
	ApplyState(ctx context.Context, state StateSnapshot, includeCredentials bool, scope []string) error
}

type conditionalStateProvider interface {
	ApplyStateIfUnchanged(context.Context, StateSnapshot, bool, []string, func(StateSnapshot) (bool, error)) error
}

type TargetProvider interface {
	OpenSyncTarget(ctx context.Context) (backup.Store, backup.TargetConfig, error)
}

type Option func(*Manager)

func WithPollInterval(interval time.Duration) Option {
	return func(m *Manager) {
		if interval > 0 {
			m.poll = interval
		}
	}
}

func WithAutoSyncInterval(interval time.Duration) Option {
	return func(m *Manager) {
		if interval > 0 {
			m.autoEvery = interval
		}
	}
}

func WithNow(now func() time.Time) Option {
	return func(m *Manager) {
		if now != nil {
			m.now = now
		}
	}
}

func WithAutoSyncHook(hook func(context.Context)) Option {
	return func(m *Manager) {
		if hook != nil {
			m.autoSyncHook = hook
		}
	}
}

func WithSyncResultHook(hook func(SyncResult, error)) Option {
	return func(m *Manager) {
		m.syncResultHook = hook
	}
}

type Manager struct {
	root      string
	dataKey   func(context.Context) ([]byte, error)
	provider  StateProvider
	targets   TargetProvider
	now       func() time.Time
	poll      time.Duration
	autoEvery time.Duration

	autoSyncHook   func(context.Context)
	syncResultHook func(SyncResult, error)

	opMu sync.Mutex

	changeDebounce time.Duration
	changeMu       sync.Mutex
	changeSeq      uint64
	changePending  bool
	changeDue      time.Time
	autoFailures   int
	autoRetryAt    time.Time

	gcEnabled            bool
	gcTombstoneRetention time.Duration

	lifeMu  sync.Mutex
	started bool
	closed  bool
	cancel  context.CancelFunc
	done    chan struct{}
	wakeCh  chan struct{}
}

func NewManager(root string, dataKey func(context.Context) ([]byte, error), provider StateProvider, targets TargetProvider, opts ...Option) (*Manager, error) {
	if !filepath.IsAbs(root) || providersMissing(provider, targets) {
		return nil, ErrInvalidInput
	}
	m := &Manager{
		root:                 filepath.Clean(root),
		dataKey:              dataKey,
		provider:             provider,
		targets:              targets,
		now:                  time.Now,
		poll:                 defaultPollInterval,
		autoEvery:            defaultAutoInterval,
		changeDebounce:       defaultChangeDebounce,
		gcEnabled:            true,
		gcTombstoneRetention: defaultGCTombstoneRetention,
		wakeCh:               make(chan struct{}, 1),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m, nil
}

func providersMissing(provider StateProvider, targets TargetProvider) bool {
	if provider == nil || targets == nil {
		return true
	}
	return false
}

func (m *Manager) syncDir() string {
	return filepath.Join(m.root, "sync")
}

func (m *Manager) statePath() string {
	return filepath.Join(m.syncDir(), "state.db")
}

func (m *Manager) identityPath() string {
	return filepath.Join(m.syncDir(), "identity.qbc")
}

func (m *Manager) keyringPath() string {
	return filepath.Join(m.syncDir(), "keyring.qbc")
}

func (m *Manager) Start() {
	if m == nil {
		return
	}
	m.lifeMu.Lock()
	if m.closed || m.started {
		m.lifeMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.started = true
	m.cancel = cancel
	m.done = make(chan struct{})
	done := m.done
	m.lifeMu.Unlock()
	go func() {
		defer close(done)
		m.loop(ctx)
	}()
	m.wake()
}

func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.lifeMu.Lock()
	if m.closed {
		m.lifeMu.Unlock()
		return nil
	}
	m.closed = true
	cancel := m.cancel
	done := m.done
	m.lifeMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	m.opMu.Lock()
	m.opMu.Unlock()
	m.clearChangeState()
	return nil
}

func (m *Manager) wake() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *Manager) loop(ctx context.Context) {
	timer := time.NewTimer(time.Hour)
	stopAutoTimer(timer)
	var timerC <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			stopAutoTimer(timer)
			return
		case <-m.wakeCh:
		case <-timerC:
		}
		m.autoTick(ctx)
		stopAutoTimer(timer)
		timerC = nil
		if ctx.Err() != nil {
			return
		}
		due, ok := m.nextAutoDue(ctx, m.now().UTC())
		if !ok {
			continue
		}
		delay := due.Sub(m.now().UTC())
		if delay < 0 {
			delay = 0
		}
		timer.Reset(delay)
		timerC = timer.C
	}
}

func stopAutoTimer(timer *time.Timer) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
}

func (m *Manager) waitForOperation(ctx context.Context) error {
	if m.opMu.TryLock() {
		return nil
	}
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timeout.C:
			return ErrBusy
		case <-tick.C:
			if m.opMu.TryLock() {
				return nil
			}
		}
	}
}

func (m *Manager) autoTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	if !m.autoTickCore(ctx) {
		return
	}
	if hook := m.autoSyncHook; hook != nil && ctx.Err() == nil {
		hook(ctx)
	}
}

func (m *Manager) autoTickCore(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	now := m.now().UTC()
	if !m.opMu.TryLock() {

		m.setAutoRetryAt(now.Add(m.busyRetryDelay()))
		return false
	}
	defer m.opMu.Unlock()
	statePath := m.statePath()
	if _, err := os.Stat(statePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			seq := m.changeSeqSnapshot()
			m.clearChangePending(seq)
			m.resetAutoBackoff()
		} else {
			m.setAutoRetryAt(now.Add(m.poll))
		}
		return false
	}
	ss, err := openState(ctx, statePath)
	if err != nil {
		m.setAutoRetryAt(now.Add(m.poll))
		return false
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		m.setAutoRetryAt(now.Add(m.poll))
		return false
	}
	if !configured || !cfg.Enabled || !cfg.AutoSync {

		seq := m.changeSeqSnapshot()
		m.clearChangePending(seq)
		m.resetAutoBackoff()
		return false
	}
	now = m.now().UTC()

	if changeDue, ok := m.changeWakeDeadline(); ok && now.Before(changeDue) {
		return false
	}
	if cfg.LastAttemptAt != nil && now.Before(cfg.LastAttemptAt.UTC().Add(m.autoEvery)) {
		return false
	}
	if retry := m.autoRetryDeadline(); !retry.IsZero() && now.Before(retry) {
		return false
	}
	seq := m.changeSeqSnapshot()
	if _, err := m.runSyncWithConcurrentRetry(ctx, ss, cfg); err != nil {

		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			m.recordAutoFailure(m.now().UTC())
		}
		return false
	}
	m.recordAutoSuccess(seq)
	return true
}

func (m *Manager) openStateIfExists(ctx context.Context) (*stateStore, bool, error) {
	if _, err := os.Stat(m.statePath()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("inspect sync state: %w", err)
	}
	ss, err := openState(ctx, m.statePath())
	if err != nil {
		return nil, false, err
	}
	return ss, true, nil
}

func (m *Manager) keyMaterial(ctx context.Context) (syncKey, localKey []byte, err error) {
	if m.dataKey == nil {
		return nil, nil, backup.ErrURKMissing
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer clear(dek)
	syncKey, err = security.DeriveKey(dek, security.KeyPurposeSync)
	if err != nil {
		return nil, nil, fmt.Errorf("derive sync domain key: %w", err)
	}
	localKey, err = deriveLocalStateKey(syncKey)
	if err != nil {
		clear(syncKey)
		return nil, nil, err
	}
	return syncKey, localKey, nil
}

func writeSealedFile(path string, sealed []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create sync directory: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".qterm-sync-*")
	if err != nil {
		return fmt.Errorf("create sync temp file: %w", err)
	}
	tempName := file.Name()
	defer func() {
		_ = os.Remove(tempName)
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("restrict sync temp file: %w", err)
	}
	if _, err := file.Write(sealed); err != nil {
		_ = file.Close()
		return fmt.Errorf("write sync file: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync sync file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close sync file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace sync file: %w", err)
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func readSealedFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("inspect sync file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > MaxRecordBytes+4<<20 {
		return nil, false, ErrIntegrity
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, fmt.Errorf("read sync file: %w", err)
	}
	return data, true, nil
}

func (m *Manager) saveIdentity(localKey []byte, identity deviceIdentity) error {
	raw, err := json.Marshal(identity)
	if err != nil {
		return fmt.Errorf("encode sync identity: %w", err)
	}
	sealed, err := sealLocal(localKey, []byte("qterm/sync/v1/identity"), raw)
	if err != nil {
		return err
	}
	return writeSealedFile(m.identityPath(), sealed)
}

func (m *Manager) loadIdentity(localKey []byte) (deviceIdentity, bool, error) {
	sealed, ok, err := readSealedFile(m.identityPath())
	if err != nil || !ok {
		return deviceIdentity{}, ok, err
	}
	raw, err := openLocal(localKey, []byte("qterm/sync/v1/identity"), sealed)
	if err != nil {
		return deviceIdentity{}, false, ErrIntegrity
	}
	defer clear(raw)
	var identity deviceIdentity
	if err := json.Unmarshal(raw, &identity); err != nil {
		return deviceIdentity{}, false, ErrIntegrity
	}
	if err := validateIdentity(identity); err != nil {
		return deviceIdentity{}, false, ErrIntegrity
	}
	return identity, true, nil
}

func (m *Manager) saveKeyring(localKey []byte, keyring map[string][]byte) error {
	if err := validateKeyring(keyring); err != nil {
		return err
	}
	raw, err := json.Marshal(keyring)
	if err != nil {
		return fmt.Errorf("encode sync keyring: %w", err)
	}
	sealed, err := sealLocal(localKey, []byte("qterm/sync/v1/keyring"), raw)
	clear(raw)
	if err != nil {
		return err
	}
	return writeSealedFile(m.keyringPath(), sealed)
}

func (m *Manager) loadKeyring(localKey []byte) (map[string][]byte, error) {
	sealed, ok, err := readSealedFile(m.keyringPath())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrIntegrity
	}
	raw, err := openLocal(localKey, []byte("qterm/sync/v1/keyring"), sealed)
	if err != nil {
		return nil, ErrIntegrity
	}
	defer clear(raw)
	var keyring map[string][]byte
	if err := json.Unmarshal(raw, &keyring); err != nil {
		return nil, ErrIntegrity
	}
	if err := validateKeyring(keyring); err != nil {
		return nil, ErrIntegrity
	}
	return keyring, nil
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	status := Status{Version: Version, Devices: []DeviceInfo{}, Scope: AllSyncScope()}
	if ctx == nil {
		return status, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return status, err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return status, ErrInvalidInput
	}
	_, target, targetErr := m.targets.OpenSyncTarget(ctx)
	targetUnsupported := errors.Is(targetErr, backup.ErrSyncTargetUnsupported)
	targetReady := targetErr == nil || targetUnsupported
	if targetReady {
		status.TargetConfigured = true
		status.TargetKind = string(target.Kind)
		status.TargetUnsupported = targetUnsupported
	}
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil || !exists {
		return status, err
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return status, err
	}
	if !configured {
		return status, nil
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return status, err
	}
	defer clear(localKey)
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil || !ok {
		if err == nil {
			err = ErrIntegrity
		}
		return status, err
	}
	status.Configured = true
	status.Enabled = cfg.Enabled
	if targetReady {

		status.TargetKind = string(target.Kind)
	} else {
		status.TargetKind = cfg.TargetKind
	}
	status.TargetMismatch = targetReady && targetFingerprint(target) != cfg.TargetFingerprint
	status.DeviceID = identity.DeviceID
	status.DeviceName = cfg.DeviceName
	status.IncludeCredentials = cfg.IncludeCredentials
	status.AutoSync = cfg.AutoSync
	status.Scope = append([]string{}, cfg.Scope...)
	status.LastSyncAt = cfg.LastSyncAt
	status.LastAttemptAt = cfg.LastAttemptAt
	status.LastErrorCode = cfg.LastErrorCode
	status.LastErrorKey = cfg.LastErrorKey
	devices, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return status, err
	}
	names := make([]string, 0, len(devices))
	for id := range devices {
		names = append(names, id)
	}
	sort.Slice(names, func(i, j int) bool {
		left, right := devices[names[i]], devices[names[j]]
		if left.DeviceID == identity.DeviceID {
			return true
		}
		if right.DeviceID == identity.DeviceID {
			return false
		}
		if left.CreatedAt != right.CreatedAt {
			return left.CreatedAt < right.CreatedAt
		}
		return left.DeviceID < right.DeviceID
	})
	for _, id := range names {
		row := devices[id]
		info := row.info()
		info.Self = id == identity.DeviceID
		status.Devices = append(status.Devices, info)
	}
	self, ok := devices[identity.DeviceID]
	if ok && self.Revoked {
		status.DeviceRevoked = true
	}
	if err := ss.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&status.PendingOutbox); err != nil {
		return status, fmt.Errorf("count sync outbox: %w", err)
	}
	selection, err := resolveSyncScope(cfg.Scope, cfg.IncludeCredentials)
	if err != nil {
		return status, ErrIntegrity
	}
	status.ConflictCount, err = countVisibleConflicts(ctx, ss.db, selection)
	if err != nil {
		return status, fmt.Errorf("count sync conflicts: %w", err)
	}
	return status, nil
}

func countVisibleConflicts(ctx context.Context, q dbtx, selection syncScopeSelection) (int, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.collection, c.vv, r.vv FROM conflicts c LEFT JOIN records r ON r.record_key = c.record_key`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var collection string
		var conflictVVText string
		var primaryVVText sql.NullString
		if err := rows.Scan(&collection, &conflictVVText, &primaryVVText); err != nil {
			return 0, err
		}
		if !selection.hasCollection(collection) {
			continue
		}
		conflictVV, err := unmarshalVV(conflictVVText)
		if err != nil {
			return 0, ErrIntegrity
		}
		if primaryVVText.Valid {
			primaryVV, err := unmarshalVV(primaryVVText.String)
			if err != nil {
				return 0, ErrIntegrity
			}

			if vvDominates(primaryVV, conflictVV) {
				continue
			}
		}
		total++
	}
	return total, rows.Err()
}

func (m *Manager) Configure(ctx context.Context, input ConfigureInput) (Status, error) {
	if ctx == nil {
		return Status{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return Status{}, ErrInvalidInput
	}
	trimmedName := strings.TrimSpace(input.DeviceName)
	if trimmedName != "" && !validDeviceName(trimmedName) {
		return Status{}, ErrInvalidInput
	}
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return Status{}, err
	}
	if !exists {
		if !input.Enabled {
			return Status{}, ErrInvalidInput
		}
		return m.configureFresh(ctx, input, trimmedName)
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return Status{}, err
	}
	if !configured {
		ss.close()
		if !input.Enabled {
			return Status{}, ErrInvalidInput
		}
		return m.configureFresh(ctx, input, trimmedName)
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(localKey)
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil || !ok {
		if err == nil {
			err = ErrIntegrity
		}
		return Status{}, err
	}
	_ = identity
	if input.IncludeCredentials != cfg.IncludeCredentials {
		return Status{}, ErrPolicyLocked
	}
	scope := cfg.Scope
	if input.Scope != nil {
		normalized, err := normalizeSyncScope(input.Scope, cfg.IncludeCredentials)
		if err != nil {
			return Status{}, err
		}
		scope = normalized
	}
	if trimmedName != "" && trimmedName != cfg.DeviceName {
		return Status{}, ErrInvalidInput
	}
	if input.Enabled {
		_, target, targetErr := m.targets.OpenSyncTarget(ctx)
		if targetErr != nil {
			return Status{}, targetErr
		}
		if targetFingerprint(target) != cfg.TargetFingerprint {
			return Status{}, ErrTargetChanged
		}
	}
	cfg.Enabled = input.Enabled
	cfg.AutoSync = input.AutoSync
	cfg.Scope = scope
	if err := ss.saveConfig(ctx, cfg); err != nil {
		return Status{}, err
	}
	if !cfg.Enabled || !cfg.AutoSync {
		m.clearChangeState()
	}
	m.wake()
	return m.Status(ctx)
}

func (m *Manager) configureFresh(ctx context.Context, input ConfigureInput, deviceName string) (Status, error) {
	name, err := normalizeDeviceName(deviceName)
	if err != nil {
		return Status{}, err
	}
	if !validDeviceName(name) {
		return Status{}, ErrInvalidInput
	}
	scope, err := normalizeSyncScope(input.Scope, input.IncludeCredentials)
	if err != nil {
		return Status{}, err
	}
	store, target, err := m.targets.OpenSyncTarget(ctx)
	if err != nil {
		return Status{}, err
	}
	if err := validateTargetKind(string(target.Kind)); err != nil {
		return Status{}, ErrIntegrity
	}
	remote := newSyncRemote(store, target)
	now := m.now().UTC()
	identity, err := newDeviceIdentity()
	if err != nil {
		return Status{}, err
	}
	keyring := make(map[string][]byte)
	epochID, err := newEpochID(keyring, now)
	if err != nil {
		return Status{}, err
	}
	epochKey, err := randomBytes(32)
	if err != nil {
		return Status{}, err
	}
	keyring[epochID] = epochKey
	selfRecord, err := newDeviceRecord(identity, name, now, identity.DeviceID, identity.SigningKey)
	if err != nil {
		return Status{}, err
	}
	selfRaw, err := json.Marshal(selfRecord)
	if err != nil {
		return Status{}, fmt.Errorf("encode sync device: %w", err)
	}

	result, err := remote.Publish(ctx, publishRequest{
		Identity:    identity,
		Objects:     []publishObject{{Key: deviceObjectKey(identity.DeviceID), Raw: selfRaw}},
		AllowCreate: true,
		Now:         now,
	})
	if err != nil {
		return Status{}, err
	}
	createdOwnBranch := remote.BranchMode() && result.Created
	fail := func(err error) (Status, error) {
		if createdOwnBranch {

			_ = remote.CleanupOwnBranch(context.WithoutCancel(ctx), identity.DeviceID)
		}
		return Status{}, err
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return fail(err)
	}
	defer clear(localKey)
	if err := m.saveIdentity(localKey, identity); err != nil {
		return fail(err)
	}
	if err := m.saveKeyring(localKey, keyring); err != nil {
		return fail(err)
	}
	ss, err := openState(ctx, m.statePath())
	if err != nil {
		return fail(err)
	}
	defer ss.close()
	cfg := Config{
		Version:            Version,
		Enabled:            true,
		IncludeCredentials: input.IncludeCredentials,
		AutoSync:           input.AutoSync,
		Scope:              scope,
		DeviceName:         name,
		TargetFingerprint:  targetFingerprint(target),
		TargetKind:         string(target.Kind),
	}
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(fmt.Errorf("begin sync setup: %w", err))
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertDeviceRow(ctx, tx, identity, name, selfRecord.CreatedAt, identity.DeviceID); err != nil {
		return fail(err)
	}
	if remote.BranchMode() {
		known := map[string]deviceRow{identity.DeviceID: {DeviceID: identity.DeviceID}}
		if err := mergeObservedTx(ctx, tx, filterObservedForRows(result.Observed, known)); err != nil {
			return fail(err)
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return fail(fmt.Errorf("encode sync config: %w", err))
	}
	if err := ss.setMetaTx(ctx, tx, configMetaKey, string(raw)); err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return fail(fmt.Errorf("commit sync setup: %w", err))
	}
	m.wake()
	return m.Status(ctx)
}

func insertDeviceRow(ctx context.Context, q dbtx, identity deviceIdentity, name, createdAt, approvedBy string) error {
	signing, wrapping := identity.publicKeys()
	_, err := q.ExecContext(ctx, `INSERT INTO devices(device_id, name, signing_key, wrapping_key, approved_by, created_at, revoked, revoked_at, revoked_by) VALUES(?,?,?,?,?,?,0,'','')`,
		identity.DeviceID, name, base64Std(signing), base64Std(wrapping), approvedBy, createdAt)
	if err != nil {
		return fmt.Errorf("insert sync device: %w", err)
	}
	return nil
}

func base64Std(raw []byte) string {
	return base64Encode(raw)
}

func randomInvitePairID() (string, error) {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate invite id: %w", err)
	}
	return hexLower(buf), nil
}
