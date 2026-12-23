package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"changeme/internal/assetdata"
	"changeme/internal/errno"
)

const (
	backupDirName        = "backup"
	configFileName       = "config.qbc"
	urkFileName          = "urk.qbc"
	recoveryFileName     = "recovery.qbc"
	keyringObject        = "keyring.json"
	snapshotsPrefix      = "snapshots/"
	maxRollbackSnapshots = 5
	defaultPollInterval  = 30 * time.Second
	maxLocalRecordBytes  = 1 << 20
)

type DataProvider interface {
	CaptureBackup(ctx context.Context, includeCredentials bool) (assetdata.Snapshot, map[string]string, error)

	RestoreBackup(ctx context.Context, assets assetdata.Snapshot, preferences map[string]string, includeCredentials bool) error

	AppVersion() string
}

type Option func(*Manager)

func WithPollInterval(d time.Duration) Option {
	return func(m *Manager) {
		if d > 0 {
			m.pollInterval = d
		}
	}
}

func WithNow(fn func() time.Time) Option {
	return func(m *Manager) {
		if fn != nil {
			m.now = fn
		}
	}
}

type Manager struct {
	root         string
	dataKey      func(ctx context.Context) ([]byte, error)
	provider     DataProvider
	now          func() time.Time
	pollInterval time.Duration

	failureNotifier FailureNotifier

	guardMu sync.Mutex

	opMu sync.Mutex

	lifeMu sync.Mutex
	closed bool
	cancel context.CancelFunc
	done   chan struct{}
	wakeCh chan struct{}
}

func NewManager(dataRoot string, dataKey func(context.Context) ([]byte, error), provider DataProvider, opts ...Option) (*Manager, error) {
	if dataRoot == "" || !filepath.IsAbs(dataRoot) || dataKey == nil || provider == nil {
		return nil, ErrInvalidInput
	}
	m := &Manager{
		root:         dataRoot,
		dataKey:      dataKey,
		provider:     provider,
		now:          time.Now,
		pollInterval: defaultPollInterval,
		wakeCh:       make(chan struct{}, 1),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m, nil
}

func (m *Manager) backupDir() string    { return filepath.Join(m.root, backupDirName) }
func (m *Manager) configPath() string   { return filepath.Join(m.backupDir(), configFileName) }
func (m *Manager) urkPath() string      { return filepath.Join(m.backupDir(), urkFileName) }
func (m *Manager) recoveryPath() string { return filepath.Join(m.backupDir(), recoveryFileName) }
func (m *Manager) rollbackRoot() string { return filepath.Join(m.backupDir(), "rollback") }

func (m *Manager) Start() {
	m.lifeMu.Lock()
	defer m.lifeMu.Unlock()
	if m.closed || m.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	go m.loop(ctx)
}

func (m *Manager) Close() {
	m.lifeMu.Lock()
	m.closed = true
	if m.cancel != nil {
		m.cancel()
	}
	done := m.done
	m.lifeMu.Unlock()
	if done != nil {
		<-done
	}

	m.opMu.Lock()
	m.opMu.Unlock()
}

func (m *Manager) wake() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *Manager) loop(ctx context.Context) {
	defer close(m.done)
	timer := time.NewTimer(m.pollInterval)
	defer timer.Stop()
	m.scheduledTick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wakeCh:
		case <-timer.C:
		}
		m.scheduledTick(ctx)
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(m.pollInterval)
	}
}

func (m *Manager) scheduledDue(cfg Config, now time.Time) bool {
	if !cfg.AutoBackup {
		return false
	}
	if cfg.LastAttemptAt == nil {
		return true
	}
	if cfg.ConsecutiveFailures > 0 {
		return !now.Before(cfg.LastAttemptAt.Add(backoffDuration(cfg.ConsecutiveFailures)))
	}
	base := cfg.LastSuccessAt
	if base == nil {
		base = cfg.LastAttemptAt
	}
	return !now.Before(base.Add(time.Duration(cfg.IntervalMinutes) * time.Minute))
}

func (m *Manager) scheduledTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return
	}
	cfg, err := m.loadConfigWithDEK(dek)
	clear(dek)
	if err != nil || !m.scheduledDue(cfg, m.now()) {
		return
	}
	if !m.opMu.TryLock() {
		return
	}
	defer m.opMu.Unlock()

	dek, err = m.dataKey(ctx)
	if err != nil {
		return
	}
	defer clear(dek)
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil || !m.scheduledDue(cfg, m.now()) {
		return
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return
	}
	defer clear(urk)
	_, _ = m.runWithState(ctx, dek, cfg, urk, SnapshotScheduled)
}

func (m *Manager) loadConfigWithDEK(dek []byte) (Config, error) {
	data, err := readPrivateFile(m.configPath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, ErrNotConfigured
		}
		return Config{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	cfg, err := openConfigWithDEK(dek, data)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (m *Manager) saveConfigWithDEK(dek []byte, cfg Config) error {
	data, err := sealConfigWithDEK(dek, cfg)
	if err != nil {
		return err
	}
	defer clear(data)
	if err := writePrivateFile(m.configPath(), data); err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	return nil
}

func (m *Manager) loadURKWithDEK(dek []byte) (string, []byte, error) {
	data, err := readPrivateFile(m.urkPath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, ErrURKMissing
		}
		return "", nil, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	urkID, urk, err := unwrapURKWithDEK(dek, data)
	if err != nil {
		return "", nil, err
	}
	return urkID, urk, nil
}

func (m *Manager) loadRecoveryWithDEK(dek []byte) (string, []byte, error) {
	data, err := readPrivateFile(m.recoveryPath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, ErrRecoveryUnavailable
		}
		return "", nil, fmt.Errorf("%w: %v", ErrRecoveryUnavailable, err)
	}
	urkID, entropy, err := unwrapRecoveryWithDEK(dek, data)
	if err != nil {
		return "", nil, ErrRecoveryUnavailable
	}
	return urkID, entropy, nil
}

func (m *Manager) openStore(target TargetConfig) (Store, error) {
	switch target.Kind {
	case TargetLocal:
		return NewLocalStore(filepath.Join(target.LocalPath, "qterm-backup", "v1"))
	case TargetWebDAV:
		return NewWebDAVStore(target.WebDAVURL, target.WebDAVUsername, target.WebDAVPassword)
	case TargetS3:
		return NewS3Store(target.S3Endpoint, target.S3Region, target.S3Bucket, target.S3Prefix, target.S3AccessKeyID, target.S3SecretAccessKey)
	default:
		return nil, ErrInvalidInput
	}
}

func (m *Manager) openRollbackStore() (Store, error) {
	return NewLocalStore(m.rollbackRoot())
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	status, err := m.status(ctx)
	if err != nil {
		return Status{}, classifyError(err)
	}
	return status, nil
}

func (m *Manager) status(ctx context.Context) (Status, error) {
	dek, err := m.dataKey(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(dek)
	base := Status{Version: ConfigVersion, HasURK: fileExists(m.urkPath()), HasRecoveryKey: fileExists(m.recoveryPath()), NotifyOnFailure: true}
	cfg, err := m.loadConfigWithDEK(dek)
	if errors.Is(err, ErrNotConfigured) {
		return base, nil
	}
	if err != nil {
		return Status{}, err
	}
	st := statusFromConfig(cfg)
	st.HasURK = base.HasURK
	st.HasRecoveryKey = base.HasRecoveryKey
	return st, nil
}

func statusFromConfig(cfg Config) Status {
	st := Status{
		Version:             ConfigVersion,
		Configured:          true,
		TargetKind:          cfg.Target.Kind,
		Mode:                normalizeBackupMode(cfg.Mode),
		LocalPath:           cfg.Target.LocalPath,
		WebDAVURL:           cfg.Target.WebDAVURL,
		WebDAVUsername:      cfg.Target.WebDAVUsername,
		S3Endpoint:          cfg.Target.S3Endpoint,
		S3Region:            cfg.Target.S3Region,
		S3Bucket:            cfg.Target.S3Bucket,
		S3Prefix:            cfg.Target.S3Prefix,
		S3AccessKeyID:       cfg.Target.S3AccessKeyID,
		IncludeCredentials:  cfg.IncludeCredentials,
		AutoBackup:          cfg.AutoBackup,
		IntervalMinutes:     cfg.IntervalMinutes,
		Retention:           cfg.Retention,
		LastSuccessAt:       cfg.LastSuccessAt,
		LastAttemptAt:       cfg.LastAttemptAt,
		LastErrorCode:       cfg.LastErrorCode,
		LastErrorKey:        cfg.LastErrorKey,
		ConsecutiveFailures: cfg.ConsecutiveFailures,
		NotifyOnFailure:     cfg.NotifyOnFailure,
		NextRetryAt:         nextRetryAtForConfig(cfg),
		LastDrillAt:         cfg.LastDrillAt,
		LastDrillErrorCode:  cfg.LastDrillErrorCode,
		LastDrillErrorKey:   cfg.LastDrillErrorKey,
	}
	switch cfg.Target.Kind {
	case TargetLocal:
		st.WebDAVPasswordConfigured = false
		st.SecureTransport = true
	case TargetWebDAV:
		st.WebDAVPasswordConfigured = cfg.Target.WebDAVPassword != ""
		st.SecureTransport = strings.HasPrefix(strings.ToLower(cfg.Target.WebDAVURL), "https://")
	case TargetS3:
		st.S3SecretConfigured = cfg.Target.S3SecretAccessKey != ""
		st.SecureTransport = strings.HasPrefix(strings.ToLower(cfg.Target.S3Endpoint), "https://")
	}
	return st
}

func (m *Manager) RevealRecoveryKey(ctx context.Context) (string, error) {
	encoded, err := m.revealRecoveryKey(ctx)
	if err != nil {
		return "", classifyError(err)
	}
	return encoded, nil
}

func (m *Manager) revealRecoveryKey(ctx context.Context) (string, error) {
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	urkID, _, err := m.loadURKWithDEK(dek)
	if err != nil {
		return "", err
	}
	recID, entropy, err := m.loadRecoveryWithDEK(dek)
	if err != nil {
		return "", err
	}
	if recID != urkID {
		clear(entropy)
		return "", ErrKeyringMismatch
	}
	defer clear(entropy)
	return EncodeRecoveryKey(entropy)
}

func (m *Manager) Configure(ctx context.Context, in ConfigureInput) (ConfigureResult, error) {
	result, err := m.configure(ctx, in)
	if err != nil {
		return ConfigureResult{}, classifyError(err)
	}
	return result, nil
}

func (m *Manager) configure(ctx context.Context, in ConfigureInput) (ConfigureResult, error) {
	if ctx.Err() != nil {
		return ConfigureResult{}, ctx.Err()
	}

	if err := validateConfigureFields(in); err != nil {
		return ConfigureResult{}, err
	}
	if !m.opMu.TryLock() {
		return ConfigureResult{}, ErrBusy
	}
	defer m.opMu.Unlock()

	dek, err := m.dataKey(ctx)
	if err != nil {
		return ConfigureResult{}, err
	}
	defer clear(dek)

	existing, err := m.loadConfigWithDEK(dek)
	hasExisting := err == nil
	if err != nil && !errors.Is(err, ErrNotConfigured) {
		return ConfigureResult{}, err
	}
	input := normalizeTargetInput(in.Target)
	if input.Kind == TargetWebDAV && input.WebDAVPassword == "" && hasExisting &&
		existing.Target.Kind == TargetWebDAV && existing.Target.WebDAVURL == input.WebDAVURL &&
		existing.Target.WebDAVUsername == input.WebDAVUsername {
		input.WebDAVPassword = existing.Target.WebDAVPassword
	}
	if input.Kind == TargetS3 && input.S3SecretAccessKey == "" && hasExisting &&
		existing.Target.Kind == TargetS3 && sameS3TargetIdentity(existing.Target, input) {
		input.S3SecretAccessKey = existing.Target.S3SecretAccessKey
	}
	targetCfg := TargetConfig{
		Kind:              input.Kind,
		LocalPath:         input.LocalPath,
		WebDAVURL:         input.WebDAVURL,
		WebDAVUsername:    input.WebDAVUsername,
		WebDAVPassword:    input.WebDAVPassword,
		S3Endpoint:        input.S3Endpoint,
		S3Region:          input.S3Region,
		S3Bucket:          input.S3Bucket,
		S3Prefix:          input.S3Prefix,
		S3AccessKeyID:     input.S3AccessKeyID,
		S3SecretAccessKey: input.S3SecretAccessKey,
	}
	if err := validateTarget(targetCfg); err != nil {
		return ConfigureResult{}, err
	}

	var urk []byte
	var urkID string
	hasLocalURK := false
	loadedID, loadedURK, loadErr := m.loadURKWithDEK(dek)
	if loadErr == nil {
		hasLocalURK = true
		urkID = loadedID
		urk = loadedURK
	} else if !errors.Is(loadErr, ErrURKMissing) {
		return ConfigureResult{}, loadErr
	}
	defer func() { clear(urk) }()

	var localRecovery []byte
	recoveryUsable := false
	if hasLocalURK {
		if id, entropy, recErr := m.loadRecoveryWithDEK(dek); recErr == nil && id == urkID {
			localRecovery = entropy
			recoveryUsable = true
			defer clear(localRecovery)
		}
	}

	var providedEntropy []byte
	if strings.TrimSpace(in.RecoveryKey) != "" {
		providedEntropy, err = ParseRecoveryKey(in.RecoveryKey)
		if err != nil {
			return ConfigureResult{}, err
		}
		defer clear(providedEntropy)
	}

	store, err := m.openStore(targetCfg)
	if err != nil {
		return ConfigureResult{}, err
	}
	if err := store.Test(ctx); err != nil {
		return ConfigureResult{}, err
	}

	keyringData, keyringErr := store.Get(ctx, keyringObject)
	remoteExists := keyringErr == nil
	if keyringErr != nil && !errors.Is(keyringErr, ErrObjectNotFound) {
		return ConfigureResult{}, keyringErr
	}
	var keyring *Keyring
	if remoteExists {
		keyring, err = ParseKeyring(keyringData)
		if err != nil {
			if errors.Is(err, ErrUnsupportedVersion) {
				return ConfigureResult{}, err
			}
			return ConfigureResult{}, ErrKeyringMismatch
		}
	}

	var recoveryEntropy []byte
	defer func() { clear(recoveryEntropy) }()
	newRecoveryKey := ""
	recovered := false
	writeLocalKeys := false
	uploadKeyring := false

	if remoteExists {
		switch {
		case providedEntropy != nil:
			opened, openErr := OpenKeyring(providedEntropy, keyring)
			if openErr != nil {
				return ConfigureResult{}, openErr
			}
			if hasLocalURK {
				same := urkID == keyring.URKID && len(opened) == len(urk) && subtle.ConstantTimeCompare(opened, urk) == 1
				clear(opened)
				if !same {
					return ConfigureResult{}, ErrKeyringMismatch
				}
			} else {
				urk = opened
				urkID = keyring.URKID
				hasLocalURK = true
			}
			recoveryEntropy = append([]byte(nil), providedEntropy...)
			writeLocalKeys = true
			recovered = true
		case hasLocalURK:
			if urkID != keyring.URKID {
				return ConfigureResult{}, ErrKeyringMismatch
			}
			if !recoveryUsable {
				return ConfigureResult{}, ErrRecoveryUnavailable
			}
			opened, openErr := OpenKeyring(localRecovery, keyring)
			if openErr != nil || len(opened) != len(urk) || subtle.ConstantTimeCompare(opened, urk) != 1 {
				clear(opened)
				return ConfigureResult{}, ErrKeyringMismatch
			}
			clear(opened)
			recoveryEntropy = append([]byte(nil), localRecovery...)
		default:
			return ConfigureResult{}, ErrRecoveryRequired
		}
	} else {
		if providedEntropy != nil {
			return ConfigureResult{}, ErrKeyringMismatch
		}
		if hasLocalURK {
			if !recoveryUsable {
				return ConfigureResult{}, ErrRecoveryUnavailable
			}
			recoveryEntropy = append([]byte(nil), localRecovery...)
		} else {
			urk, err = GenerateURK()
			if err != nil {
				return ConfigureResult{}, err
			}
			urkID, err = GenerateURKID()
			if err != nil {
				return ConfigureResult{}, err
			}
			entropy, encoded, genErr := GenerateRecoveryKey()
			if genErr != nil {
				return ConfigureResult{}, genErr
			}
			recoveryEntropy = entropy
			newRecoveryKey = encoded
			hasLocalURK = true
			writeLocalKeys = true
		}
		uploadKeyring = true
	}

	if writeLocalKeys {
		recoveryWrapped, wrapErr := wrapRecoveryWithDEK(dek, urkID, recoveryEntropy)
		if wrapErr != nil {
			return ConfigureResult{}, wrapErr
		}
		if err := writePrivateFile(m.recoveryPath(), recoveryWrapped); err != nil {

			return ConfigureResult{}, fmt.Errorf("write backup recovery record: %w", err)
		}
		urkWrapped, wrapErr := wrapURKWithDEK(dek, urkID, urk)
		if wrapErr != nil {
			return ConfigureResult{}, wrapErr
		}
		if err := writePrivateFile(m.urkPath(), urkWrapped); err != nil {
			return ConfigureResult{}, fmt.Errorf("write backup root key record: %w", err)
		}
	}
	if uploadKeyring {
		keyringBytes, buildErr := BuildKeyring(recoveryEntropy, urkID, urk)
		if buildErr != nil {
			return ConfigureResult{}, buildErr
		}
		if err := store.Put(ctx, keyringObject, keyringBytes); err != nil {
			return ConfigureResult{}, err
		}
	}

	cfg := Config{
		Version:            ConfigVersion,
		Target:             targetCfg,
		IncludeCredentials: in.IncludeCredentials,
		AutoBackup:         in.AutoBackup,
		IntervalMinutes:    in.IntervalMinutes,
		Retention:          DefaultRetention(),
		NotifyOnFailure:    true,
	}
	mode := in.Mode
	if mode == "" && hasExisting {

		mode = existing.Mode
	}
	cfg.Mode = normalizeBackupMode(mode)
	if hasExisting {
		cfg.Retention = existing.Retention
		if existing.Target == targetCfg {
			cfg.LastSuccessAt = existing.LastSuccessAt
			cfg.LastAttemptAt = existing.LastAttemptAt
			cfg.LastErrorCode = existing.LastErrorCode
			cfg.LastErrorKey = existing.LastErrorKey
			cfg.ConsecutiveFailures = existing.ConsecutiveFailures
			cfg.NotifyOnFailure = existing.NotifyOnFailure
			cfg.LastDrillAt = existing.LastDrillAt
			cfg.LastDrillErrorCode = existing.LastDrillErrorCode
			cfg.LastDrillErrorKey = existing.LastDrillErrorKey
		}
	}
	if in.Retention != nil {
		cfg.Retention = *in.Retention
	}
	if in.NotifyOnFailure != nil {
		cfg.NotifyOnFailure = *in.NotifyOnFailure
	}
	if err := cfg.Validate(); err != nil {
		return ConfigureResult{}, err
	}
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return ConfigureResult{}, err
	}
	if uploadKeyring {

		if err := m.resetTargetGeneration(cfg.Target); err != nil {
			return ConfigureResult{}, err
		}
	}

	if cfg.Retention.Keep == 0 && normalizeBackupMode(cfg.Mode) == BackupModeVersioned {
		if _, err := m.pruneRemote(ctx, store, urk, "", cfg.Retention, cfg.Mode); err != nil {
			return ConfigureResult{}, fmt.Errorf("prune remote snapshots: %w", err)
		}
		if err := m.resetTargetGeneration(cfg.Target); err != nil {
			return ConfigureResult{}, err
		}
	}

	st := statusFromConfig(cfg)
	st.HasURK = true
	st.HasRecoveryKey = true
	m.wake()
	return ConfigureResult{Status: st, RecoveryKey: newRecoveryKey, Recovered: recovered}, nil
}

func (m *Manager) RunNow(ctx context.Context) (RunResult, error) {
	result, err := m.runNow(ctx)
	if err != nil {
		return RunResult{}, classifyError(err)
	}
	return result, nil
}

func (m *Manager) runNow(ctx context.Context) (RunResult, error) {
	if ctx.Err() != nil {
		return RunResult{}, ctx.Err()
	}
	if !m.opMu.TryLock() {
		return RunResult{}, ErrBusy
	}
	defer m.opMu.Unlock()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return RunResult{}, err
	}
	defer clear(dek)
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return RunResult{}, err
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return RunResult{}, err
	}
	defer clear(urk)
	return m.runWithState(ctx, dek, cfg, urk, SnapshotManual)
}

func (m *Manager) runWithState(ctx context.Context, dek []byte, cfg Config, urk []byte, trigger SnapshotKind) (RunResult, error) {
	result, err := m.executeRun(ctx, cfg, urk, trigger)
	now := m.now().UTC().Truncate(time.Second)
	if err != nil {
		cfg.LastAttemptAt = &now
		if cfg.ConsecutiveFailures < 1000 {
			cfg.ConsecutiveFailures++
		}
		if appErr := errno.Extract(classifyError(err)); appErr != nil {
			cfg.LastErrorCode = string(appErr.Code)
			cfg.LastErrorKey = appErr.MessageKey
		} else {
			cfg.LastErrorCode = string(errno.CodeUnknown)
			cfg.LastErrorKey = "backup.error.failed"
		}
		_ = m.saveConfigWithDEK(dek, cfg)
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			m.notifyFailure(cfg, trigger, now)
		}
		return RunResult{}, err
	}
	cfg.LastSuccessAt = &now
	cfg.LastAttemptAt = &now
	cfg.LastErrorCode = ""
	cfg.LastErrorKey = ""
	cfg.ConsecutiveFailures = 0
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return RunResult{}, err
	}
	return result, nil
}

func (m *Manager) executeRun(ctx context.Context, cfg Config, urk []byte, trigger SnapshotKind) (RunResult, error) {
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return RunResult{}, err
	}

	if err := m.ensureKeyring(ctx, store, urk); err != nil {
		return RunResult{}, err
	}

	remoteInfos, err := m.listStoreSnapshots(ctx, store, urk, "remote")
	if err != nil {
		return RunResult{}, err
	}
	baseGeneration, err := m.observeTargetGeneration(cfg.Target, maxSnapshotGeneration(remoteInfos))
	if err != nil {
		return RunResult{}, err
	}
	generation := baseGeneration + 1

	assets, prefs, err := m.provider.CaptureBackup(ctx, cfg.IncludeCredentials)
	if err != nil {
		return RunResult{}, err
	}
	defer assets.Clear()

	now := m.now().UTC().Truncate(time.Second)
	snapshotID, err := newSnapshotID("snap-", now)
	if err != nil {
		return RunResult{}, err
	}
	payload := &Payload{
		Format:             "qterm-backup-payload",
		Version:            PayloadVersion,
		CreatedAt:          now,
		AppVersion:         m.provider.AppVersion(),
		IncludeCredentials: cfg.IncludeCredentials,
		Assets:             assets,
		Preferences:        prefs,
	}
	sealedPayload, sealedManifest, manifest, err := buildSealedSnapshot(urk, payload, trigger, snapshotID, generation)
	if err != nil {
		return RunResult{}, err
	}
	defer clear(sealedPayload)
	defer clear(sealedManifest)
	payloadRef := "snapshots/" + snapshotID + ".data"
	manifestRef := "snapshots/" + snapshotID + ".manifest"

	if err := store.Put(ctx, payloadRef, sealedPayload); err != nil {
		return RunResult{}, err
	}
	if err := store.Put(ctx, manifestRef, sealedManifest); err != nil {

		_ = store.Delete(ctx, payloadRef)
		return RunResult{}, err
	}

	if err := m.recordTargetGeneration(cfg.Target, generation); err != nil {
		return RunResult{}, err
	}

	pruned, pruneErr := m.pruneRemote(ctx, store, urk, snapshotID, cfg.Retention, cfg.Mode)
	if pruneErr == nil && cfg.Retention.Keep == 0 && normalizeBackupMode(cfg.Mode) == BackupModeVersioned {

		if err := m.resetTargetGeneration(cfg.Target); err != nil {
			return RunResult{}, err
		}
	}
	return RunResult{
		SnapshotID:         snapshotID,
		CreatedAt:          manifest.CreatedAt,
		SizeBytes:          manifest.Payload.Size,
		Pruned:             pruned,
		Counts:             manifest.Counts,
		IncludeCredentials: manifest.IncludeCredentials,
		Trigger:            manifest.Kind,
	}, nil
}

func (m *Manager) ensureKeyring(ctx context.Context, store Store, urk []byte) error {
	dek, err := m.dataKey(ctx)
	if err != nil {
		return err
	}
	defer clear(dek)
	urkID, _, err := m.loadURKWithDEK(dek)
	if err != nil {
		return err
	}
	recID, recovery, err := m.loadRecoveryWithDEK(dek)
	if err != nil {
		return err
	}
	defer clear(recovery)
	if recID != urkID {
		return ErrKeyringMismatch
	}
	data, err := store.Get(ctx, keyringObject)
	if errors.Is(err, ErrObjectNotFound) {
		keyringBytes, buildErr := BuildKeyring(recovery, urkID, urk)
		if buildErr != nil {
			return buildErr
		}
		return store.Put(ctx, keyringObject, keyringBytes)
	}
	if err != nil {
		return err
	}
	kr, err := ParseKeyring(data)
	if err != nil {
		return ErrKeyringMismatch
	}
	if kr.URKID != urkID {
		return ErrKeyringMismatch
	}
	opened, err := OpenKeyring(recovery, kr)
	if err != nil {
		return ErrKeyringMismatch
	}
	defer clear(opened)
	if len(opened) != len(urk) || subtle.ConstantTimeCompare(opened, urk) != 1 {
		return ErrKeyringMismatch
	}
	return nil
}

func (m *Manager) pruneRemote(ctx context.Context, store Store, urk []byte, currentID string, retention Retention, mode BackupMode) (int, error) {
	infos, err := m.listStoreSnapshots(ctx, store, urk, "remote")
	if err != nil {
		return 0, err
	}
	toPrune := snapshotsToPrune(infos, currentID, retention, mode)
	pruned := 0
	var pruneErr error
	for _, snap := range toPrune {
		manifestRef := "snapshots/" + snap.SnapshotID + ".manifest"
		dataRef := "snapshots/" + snap.SnapshotID + ".data"

		manifestErr := store.Delete(ctx, manifestRef)
		dataErr := store.Delete(ctx, dataRef)
		if manifestErr == nil && dataErr == nil {
			pruned++
		}
		if manifestErr != nil || dataErr != nil {
			pruneErr = errors.Join(pruneErr, manifestErr, dataErr)
		}
	}
	return pruned, pruneErr
}

func (m *Manager) ListSnapshots(ctx context.Context) (SnapshotList, error) {
	result, err := m.listSnapshots(ctx)
	if err != nil {
		return SnapshotList{}, classifyError(err)
	}
	return result, nil
}

func (m *Manager) listSnapshots(ctx context.Context) (SnapshotList, error) {
	empty := SnapshotList{Remote: []SnapshotInfo{}, Rollback: []SnapshotInfo{}}
	dek, err := m.dataKey(ctx)
	if err != nil {
		return SnapshotList{}, err
	}
	defer clear(dek)
	cfg, err := m.loadConfigWithDEK(dek)
	if errors.Is(err, ErrNotConfigured) {
		return empty, nil
	}
	if err != nil {
		return SnapshotList{}, err
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if errors.Is(err, ErrURKMissing) {
		return empty, nil
	}
	if err != nil {
		return SnapshotList{}, err
	}
	defer clear(urk)

	remoteStore, err := m.openStore(cfg.Target)
	if err != nil {
		return SnapshotList{}, err
	}
	remote, err := m.listStoreSnapshots(ctx, remoteStore, urk, "remote")
	if err != nil {
		return SnapshotList{}, err
	}
	if _, err := m.observeTargetGeneration(cfg.Target, maxSnapshotGeneration(remote)); err != nil {
		return SnapshotList{}, err
	}
	rollbackStore, err := m.openRollbackStore()
	if err != nil {
		return SnapshotList{}, err
	}
	rollback, err := m.listStoreSnapshots(ctx, rollbackStore, urk, "rollback")
	if err != nil {
		return SnapshotList{}, err
	}
	sortSnapshotInfos(remote)
	sortSnapshotInfos(rollback)
	return SnapshotList{Remote: remote, Rollback: rollback}, nil
}

func sortSnapshotInfos(infos []SnapshotInfo) {
	sort.SliceStable(infos, func(i, j int) bool {
		if infos[i].CreatedAt.Equal(infos[j].CreatedAt) {
			return infos[i].SnapshotID > infos[j].SnapshotID
		}
		return infos[i].CreatedAt.After(infos[j].CreatedAt)
	})
}

func (m *Manager) listStoreSnapshots(ctx context.Context, store Store, urk []byte, source string) ([]SnapshotInfo, error) {
	objects, err := store.List(ctx, snapshotsPrefix)
	if err != nil {
		return nil, err
	}
	out := make([]SnapshotInfo, 0, len(objects))
	for _, obj := range objects {
		name := strings.TrimPrefix(obj.Key, snapshotsPrefix)
		if !strings.HasSuffix(name, ".manifest") {
			continue
		}
		id := strings.TrimSuffix(name, ".manifest")
		if !validSnapshotID(id) {
			continue
		}
		raw, err := store.Get(ctx, obj.Key)
		if err != nil {
			if errors.Is(err, ErrObjectNotFound) {
				continue
			}
			return nil, err
		}
		if len(raw) > MaxManifestBytes {
			continue
		}
		plain, err := OpenBackupEnvelope(KindManifest, id, urk, raw)
		if err != nil {

			continue
		}
		var manifest Manifest
		if err := json.Unmarshal(plain, &manifest); err != nil || validateManifest(&manifest, id) != nil {
			continue
		}
		out = append(out, SnapshotInfo{
			SnapshotID:         manifest.SnapshotID,
			CreatedAt:          manifest.CreatedAt,
			Generation:         manifest.Generation,
			Kind:               manifest.Kind,
			AppVersion:         manifest.AppVersion,
			IncludeCredentials: manifest.IncludeCredentials,
			Counts:             manifest.Counts,
			SizeBytes:          manifest.Payload.Size,
			Source:             source,
		})
	}
	return out, nil
}

func (m *Manager) Restore(ctx context.Context, snapshotID string) (RestoreResult, error) {
	result, err := m.restore(ctx, snapshotID)
	if err != nil {
		return RestoreResult{}, classifyError(err)
	}
	return result, nil
}

func (m *Manager) restore(ctx context.Context, snapshotID string) (RestoreResult, error) {
	if ctx.Err() != nil {
		return RestoreResult{}, ctx.Err()
	}
	if !validSnapshotID(snapshotID) {
		return RestoreResult{}, ErrInvalidInput
	}
	if !m.opMu.TryLock() {
		return RestoreResult{}, ErrBusy
	}
	defer m.opMu.Unlock()

	dek, err := m.dataKey(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	defer clear(dek)

	rollbackSource := strings.HasPrefix(snapshotID, "rollback-")
	var cfg Config
	if !rollbackSource {
		cfg, err = m.loadConfigWithDEK(dek)
		if err != nil {
			return RestoreResult{}, err
		}
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return RestoreResult{}, err
	}
	defer clear(urk)

	var store Store
	if rollbackSource {
		store, err = m.openRollbackStore()
	} else {
		store, err = m.openStore(cfg.Target)
	}
	if err != nil {
		return RestoreResult{}, err
	}
	if !rollbackSource {

		remoteInfos, listErr := m.listStoreSnapshots(ctx, store, urk, "remote")
		if listErr != nil {
			return RestoreResult{}, listErr
		}
		if _, guardErr := m.observeTargetGeneration(cfg.Target, maxSnapshotGeneration(remoteInfos)); guardErr != nil {
			return RestoreResult{}, guardErr
		}
	}
	payload, _, err := m.loadSealedForRestore(ctx, store, snapshotID, urk, rollbackSource)
	if err != nil {
		return RestoreResult{}, err
	}
	defer payload.Assets.Clear()

	prevAssets, prevPrefs, err := m.provider.CaptureBackup(ctx, true)
	if err != nil {
		return RestoreResult{}, err
	}
	defer prevAssets.Clear()
	now := m.now().UTC().Truncate(time.Second)
	rollbackID, err := newSnapshotID("rollback-", now)
	if err != nil {
		return RestoreResult{}, err
	}
	rollbackPayload := &Payload{
		Format:             "qterm-backup-payload",
		Version:            PayloadVersion,
		CreatedAt:          now,
		AppVersion:         m.provider.AppVersion(),
		IncludeCredentials: true,
		Assets:             prevAssets,
		Preferences:        prevPrefs,
	}
	rbData, rbManifest, _, err := buildSealedSnapshot(urk, rollbackPayload, SnapshotPreRestore, rollbackID, 0)
	if err != nil {
		return RestoreResult{}, err
	}
	defer clear(rbData)
	defer clear(rbManifest)
	rbStore, err := m.openRollbackStore()
	if err != nil {
		return RestoreResult{}, err
	}
	rbDataRef := "snapshots/" + rollbackID + ".data"
	rbManifestRef := "snapshots/" + rollbackID + ".manifest"
	if err := rbStore.Put(ctx, rbDataRef, rbData); err != nil {
		return RestoreResult{}, err
	}
	if err := rbStore.Put(ctx, rbManifestRef, rbManifest); err != nil {
		_ = rbStore.Delete(ctx, rbDataRef)
		return RestoreResult{}, err
	}

	if err := m.provider.RestoreBackup(ctx, payload.Assets, payload.Preferences, payload.IncludeCredentials); err != nil {
		return RestoreResult{}, err
	}
	m.pruneRollbacks(ctx, rbStore, urk)
	return RestoreResult{
		SnapshotID:         snapshotID,
		RestoredAt:         now,
		RollbackSnapshotID: rollbackID,
		IncludeCredentials: payload.IncludeCredentials,
	}, nil
}

func (m *Manager) pruneRollbacks(ctx context.Context, store Store, urk []byte) {
	infos, err := m.listStoreSnapshots(ctx, store, urk, "rollback")
	if err != nil {
		return
	}
	for _, snap := range pruneRollbackInfos(infos, maxRollbackSnapshots) {
		_ = store.Delete(ctx, "snapshots/"+snap.SnapshotID+".manifest")
		_ = store.Delete(ctx, "snapshots/"+snap.SnapshotID+".data")
	}
}

func (m *Manager) loadSealedForRestore(ctx context.Context, store Store, snapshotID string, urk []byte, allowPreRestore bool) (*Payload, *Manifest, error) {
	manifestRef := "snapshots/" + snapshotID + ".manifest"
	dataRef := "snapshots/" + snapshotID + ".data"
	sealedManifest, err := store.Get(ctx, manifestRef)
	if errors.Is(err, ErrObjectNotFound) {
		return nil, nil, ErrSnapshotNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if len(sealedManifest) > MaxManifestBytes {
		return nil, nil, ErrEnvelopeAuth
	}
	manifestPlain, err := OpenBackupEnvelope(KindManifest, snapshotID, urk, sealedManifest)
	if err != nil {
		return nil, nil, err
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestPlain, &manifest); err != nil {
		return nil, nil, ErrEnvelopeAuth
	}
	if err := validateManifest(&manifest, snapshotID); err != nil {
		if errors.Is(err, ErrUnsupportedVersion) {
			return nil, nil, err
		}
		return nil, nil, ErrEnvelopeAuth
	}

	if allowPreRestore {
		if manifest.Kind != SnapshotPreRestore {
			return nil, nil, ErrInvalidInput
		}
	} else if manifest.Kind == SnapshotPreRestore {
		return nil, nil, ErrInvalidInput
	}
	sealedPayload, err := store.Get(ctx, dataRef)
	if errors.Is(err, ErrObjectNotFound) {
		return nil, nil, ErrEnvelopeAuth
	}
	if err != nil {
		return nil, nil, err
	}
	if int64(len(sealedPayload)) != manifest.Payload.Size || SHA256Hex(sealedPayload) != manifest.Payload.SHA256 {
		return nil, nil, ErrEnvelopeAuth
	}
	compressed, err := OpenBackupEnvelope(KindPayload, snapshotID, urk, sealedPayload)
	if err != nil {
		return nil, nil, err
	}
	defer clear(compressed)
	plain, err := gunzipLimited(compressed, MaxSnapshotBytes)
	if err != nil {
		return nil, nil, err
	}
	defer clear(plain)
	var payload Payload
	if err := json.Unmarshal(plain, &payload); err != nil {
		payload.Assets.Clear()
		return nil, nil, ErrEnvelopeAuth
	}
	if err := validatePayload(&payload, snapshotID, manifest.IncludeCredentials); err != nil {
		payload.Assets.Clear()
		if errors.Is(err, ErrUnsupportedVersion) {
			return nil, nil, err
		}
		return nil, nil, ErrEnvelopeAuth
	}

	if !payload.CreatedAt.Equal(manifest.CreatedAt) || payload.AppVersion != manifest.AppVersion ||
		payload.IncludeCredentials != manifest.IncludeCredentials ||
		countsFromAssets(payload.Assets) != manifest.Counts ||
		!sameStringSet(preferenceKeys(payload.Preferences), manifest.Preferences) {
		payload.Assets.Clear()
		return nil, nil, ErrEnvelopeAuth
	}
	return &payload, &manifest, nil
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]struct{}, len(a))
	for _, s := range a {
		seen[s] = struct{}{}
	}
	if len(seen) != len(a) {
		return false
	}
	for _, s := range b {
		if _, ok := seen[s]; !ok {
			return false
		}
	}
	return true
}

func preferenceKeys(prefs map[string]string) []string {
	keys := make([]string, 0, len(prefs))
	for k := range prefs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func newSnapshotID(prefix string, now time.Time) (string, error) {
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate backup snapshot id: %w", err)
	}
	return prefix + now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(raw), nil
}

func buildSealedSnapshot(urk []byte, payload *Payload, kind SnapshotKind, snapshotID string, generation uint64) (sealedPayload, sealedManifest []byte, manifest Manifest, err error) {
	if err := validatePayload(payload, snapshotID, payload.IncludeCredentials); err != nil {
		return nil, nil, Manifest{}, err
	}
	plain, err := encodePayloadLimited(payload, MaxSnapshotBytes)
	if err != nil {
		return nil, nil, Manifest{}, err
	}
	defer clear(plain)
	compressed, err := gzipCompressLimited(plain, MaxSnapshotBytes-EnvelopeOverhead)
	if err != nil {
		return nil, nil, Manifest{}, err
	}
	sealedPayload, err = SealBackupEnvelope(KindPayload, snapshotID, urk, compressed)
	clear(compressed)
	if err != nil {
		return nil, nil, Manifest{}, err
	}
	if len(sealedPayload) > MaxSnapshotBytes {
		clear(sealedPayload)
		return nil, nil, Manifest{}, ErrPayloadTooLarge
	}
	manifest = Manifest{
		Format:             "qterm-backup-manifest",
		Version:            ManifestVersion,
		SnapshotID:         snapshotID,
		CreatedAt:          payload.CreatedAt,
		Generation:         generation,
		Kind:               kind,
		AppVersion:         payload.AppVersion,
		PayloadSchema:      PayloadVersion,
		IncludeCredentials: payload.IncludeCredentials,
		Counts:             countsFromAssets(payload.Assets),
		Preferences:        preferenceKeys(payload.Preferences),
		Payload: PayloadRef{
			Object: "snapshots/" + snapshotID + ".data",
			Size:   int64(len(sealedPayload)),
			SHA256: SHA256Hex(sealedPayload),
		},
	}
	if err := validateManifest(&manifest, snapshotID); err != nil {
		clear(sealedPayload)
		return nil, nil, Manifest{}, err
	}
	manifestPlain, err := json.Marshal(manifest)
	if err != nil {
		clear(sealedPayload)
		return nil, nil, Manifest{}, fmt.Errorf("encode backup manifest: %w", err)
	}
	sealedManifest, err = SealBackupEnvelope(KindManifest, snapshotID, urk, manifestPlain)
	clear(manifestPlain)
	if err != nil {
		clear(sealedPayload)
		return nil, nil, Manifest{}, err
	}
	if len(sealedManifest) > MaxManifestBytes {
		clear(sealedPayload)
		clear(sealedManifest)
		return nil, nil, Manifest{}, ErrInvalidInput
	}
	return sealedPayload, sealedManifest, manifest, nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		w.over = true
		return 0, ErrPayloadTooLarge
	}
	return w.buf.Write(p)
}

func encodePayloadLimited(payload *Payload, limit int) ([]byte, error) {
	var buf limitedBuffer
	buf.limit = limit
	enc := json.NewEncoder(&buf)
	if err := enc.Encode(payload); err != nil {
		if buf.over || errors.Is(err, ErrPayloadTooLarge) {
			return nil, ErrPayloadTooLarge
		}
		return nil, fmt.Errorf("encode backup payload: %w", err)
	}
	return buf.buf.Bytes(), nil
}

func gzipCompressLimited(data []byte, limit int) ([]byte, error) {
	var buf limitedBuffer
	buf.limit = limit
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		if buf.over || errors.Is(err, ErrPayloadTooLarge) {
			return nil, ErrPayloadTooLarge
		}
		return nil, err
	}
	if err := zw.Close(); err != nil {
		if buf.over || errors.Is(err, ErrPayloadTooLarge) {
			return nil, ErrPayloadTooLarge
		}
		return nil, err
	}
	return buf.buf.Bytes(), nil
}

func gunzipLimited(data []byte, limit int) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	defer zr.Close()
	var buf limitedBuffer
	buf.limit = limit
	if _, err := io.Copy(&buf, zr); err != nil {
		clear(buf.buf.Bytes())
		if buf.over || errors.Is(err, ErrPayloadTooLarge) {
			return nil, ErrPayloadTooLarge
		}
		return nil, ErrEnvelopeAuth
	}
	return buf.buf.Bytes(), nil
}

func writePrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".qterm-backup-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readPrivateFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("backup file is not regular")
	}
	if info.Size() > maxBytes {
		return nil, errors.New("backup file too large")
	}
	return os.ReadFile(path)
}

func fileExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}
