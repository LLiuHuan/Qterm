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
	"net/http"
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

	tokenMu sync.Mutex

	oneDriveAuthMu sync.Mutex
	oneDriveAuths  map[string]*oneDrivePendingAuth

	oneDriveAuthBase        string
	oneDriveGraphBase       string
	oneDriveUploadThreshold int64
	oneDriveChunkSize       int64
	oneDriveAuthClient      *http.Client

	gistBaseURL  string
	giteeBaseURL string

	googleDriveFilesBase  string
	googleDriveUploadBase string
	googleDriveTokenURL   string
	aliyunDriveBase       string
	dropboxAPIBase        string
	dropboxContentBase    string
	dropboxTokenURL       string
	pan123Base            string
	yandexDiskAPIBase     string
	yandexDiskTokenURL    string
	driveUploadThreshold  int64
	driveChunkSize        int64

	changeDebounce    time.Duration
	changeMinInterval time.Duration

	changeMu            sync.Mutex
	changeSeq           uint64
	changePending       bool
	changeDue           time.Time
	changeRetryAt       time.Time
	lastChangeAttemptAt time.Time

	upgradeResolvedVersion string
	upgradeRetryAt         time.Time
}

func NewManager(dataRoot string, dataKey func(context.Context) ([]byte, error), provider DataProvider, opts ...Option) (*Manager, error) {
	if dataRoot == "" || !filepath.IsAbs(dataRoot) || dataKey == nil || provider == nil {
		return nil, ErrInvalidInput
	}
	m := &Manager{
		root:                    dataRoot,
		dataKey:                 dataKey,
		provider:                provider,
		now:                     time.Now,
		pollInterval:            defaultPollInterval,
		wakeCh:                  make(chan struct{}, 1),
		changeDebounce:          defaultChangeDebounce,
		changeMinInterval:       defaultChangeMinInterval,
		oneDriveAuthBase:        oneDriveDefaultAuthBase,
		oneDriveGraphBase:       oneDriveDefaultGraphBase,
		oneDriveUploadThreshold: oneDriveDefaultUploadThreshold,
		oneDriveChunkSize:       oneDriveDefaultChunkSize,
		googleDriveFilesBase:    googleDriveDefaultFilesBaseURL,
		googleDriveUploadBase:   googleDriveDefaultUploadBaseURL,
		googleDriveTokenURL:     googleDriveDefaultTokenURL,
		aliyunDriveBase:         aliyunDriveDefaultBase,
		dropboxAPIBase:          dropboxDefaultAPIBase,
		dropboxContentBase:      dropboxDefaultContentBase,
		dropboxTokenURL:         dropboxDefaultTokenURL,
		pan123Base:              pan123DefaultBase,
		yandexDiskAPIBase:       yandexDiskDefaultAPIBase,
		yandexDiskTokenURL:      yandexDiskDefaultTokenURL,
		driveUploadThreshold:    driveDefaultUploadThreshold,
		driveChunkSize:          driveDefaultChunkSize,
		oneDriveAuths:           make(map[string]*oneDrivePendingAuth),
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
	m.runDue(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wakeCh:
		case <-timer.C:
		}
		m.runDue(ctx)
		if ctx.Err() != nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(m.nextWake())
	}
}

func (m *Manager) runDue(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	m.preUpgradeTick(ctx)
	m.scheduledTick(ctx)
	m.changeTick(ctx)
	m.autoDrillTick(ctx)
}

func (m *Manager) nextWake() time.Duration {
	wait := m.pollInterval
	now := m.now()
	if due, ok := m.changeWakeDeadline(); ok && due.After(now) {
		if d := due.Sub(now); d < wait {
			wait = d
		}
	}
	return wait
}

func (m *Manager) scheduledDue(cfg Config, now time.Time) bool {
	if cfg.BackupDisabled || !cfg.AutoBackup {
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
	if err != nil || !m.scheduledDue(cfg, m.now()) {
		return
	}
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {

		return
	}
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
		if target.S3VirtualHost {
			return NewS3StoreWithVirtualHost(target.S3Endpoint, target.S3Region, target.S3Bucket, target.S3Prefix, target.S3AccessKeyID, target.S3SecretAccessKey, true)
		}
		return NewS3Store(target.S3Endpoint, target.S3Region, target.S3Bucket, target.S3Prefix, target.S3AccessKeyID, target.S3SecretAccessKey)
	case TargetOneDrive:
		return NewOneDriveStore(OneDriveStoreOptions{
			BaseURL:         m.oneDriveGraphBase,
			Namespace:       target.OneDriveNamespace,
			UploadThreshold: m.oneDriveUploadThreshold,
			ChunkSize:       m.oneDriveChunkSize,
			AccessToken: func(ctx context.Context, force bool) (string, error) {
				return m.oneDriveAccessToken(ctx, target.OneDriveClientID, target.OneDriveRefreshToken, force)
			},
		})
	case TargetGitHubGist:
		return NewGistStore(GistStoreOptions{Token: target.GitHubToken, GistID: target.GitHubGistID, BaseURL: m.gistBaseURL})
	case TargetGiteeSnippet:
		return NewGiteeStore(GiteeStoreOptions{Token: target.GiteeToken, SnippetID: target.GiteeSnippetID, BaseURL: m.giteeBaseURL})
	case TargetGoogleDrive:
		return NewGoogleDriveStore(GoogleDriveStoreOptions{
			FilesBaseURL:    m.googleDriveFilesBase,
			UploadBaseURL:   m.googleDriveUploadBase,
			Root:            target.GoogleDriveRoot,
			UploadThreshold: m.driveUploadThreshold,
			ChunkSize:       m.driveChunkSize,
			AccessToken: func(ctx context.Context, force bool) (string, error) {
				return m.googleDriveAccessToken(ctx, target.GoogleDriveClientID, target.GoogleDriveClientSecret, target.GoogleDriveRefreshToken, force)
			},
		})
	case TargetAliyunDrive:
		return NewAliyunDriveStore(AliyunDriveStoreOptions{
			BaseURL:         m.aliyunDriveBase,
			Root:            target.AliyunDriveRoot,
			DriveType:       target.AliyunDriveDriveType,
			UploadThreshold: m.driveUploadThreshold,
			ChunkSize:       m.driveChunkSize,
			AccessToken: func(ctx context.Context, force bool) (string, error) {
				return m.aliyunDriveAccessToken(ctx, target.AliyunDriveClientID, target.AliyunDriveClientSecret, target.AliyunDriveRefreshToken, force)
			},
		})
	case TargetDropbox:
		return NewDropboxStore(DropboxStoreOptions{
			APIBaseURL:      m.dropboxAPIBase,
			ContentBaseURL:  m.dropboxContentBase,
			Root:            target.DropboxRoot,
			UploadThreshold: m.driveUploadThreshold,
			ChunkSize:       m.driveChunkSize,
			AccessToken: func(ctx context.Context, force bool) (string, error) {
				return m.dropboxAccessToken(ctx, target.DropboxClientID, target.DropboxClientSecret, target.DropboxRefreshToken, force)
			},
		})
	case TargetPan123:
		return NewPan123Store(Pan123StoreOptions{
			BaseURL: m.pan123Base,
			Root:    target.Pan123Root,
			AccessToken: func(ctx context.Context, force bool) (string, error) {
				return m.pan123AccessToken(ctx, target.Pan123ClientID, target.Pan123ClientSecret, force)
			},
		})
	case TargetYandexDisk:
		return NewYandexDiskStore(YandexDiskStoreOptions{
			APIBaseURL: m.yandexDiskAPIBase,
			Root:       target.YandexDiskRoot,
			AppFolder:  target.YandexDiskAppFolder,
			AccessToken: func(ctx context.Context, force bool) (string, error) {
				return m.yandexDiskAccessToken(ctx, target.YandexDiskClientID, target.YandexDiskClientSecret, target.YandexDiskRefreshToken, force)
			},
		})
	case TargetGitRepo:
		return NewGitRepoStore(GitRepoStoreOptions{
			RepoURL:  target.GitRepoURL,
			Branch:   target.GitRepoBranch,
			Username: target.GitRepoUsername,
			Token:    target.GitRepoToken,
			Root:     target.GitRepoRoot,
		})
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
	base := Status{
		Version:           ConfigVersion,
		HasURK:            fileExists(m.urkPath()),
		HasRecoveryKey:    fileExists(m.recoveryPath()),
		NotifyOnFailure:   true,
		DrillIntervalDays: DefaultDrillIntervalDays,
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if errors.Is(err, ErrNotConfigured) {
		pending, cleanup := m.rotationStatus(dek)
		base.KeyRotationPending = pending
		base.KeyRotationCleanupPending = cleanup
		return base, nil
	}
	if err != nil {
		return Status{}, err
	}
	return m.statusFromConfigWithLocalFlags(dek, cfg), nil
}

func statusFromConfig(cfg Config) Status {
	st := Status{
		Version:              ConfigVersion,
		Configured:           true,
		TargetKind:           cfg.Target.Kind,
		Mode:                 normalizeBackupMode(cfg.Mode),
		DeviceName:           cfg.DeviceName,
		LocalPath:            cfg.Target.LocalPath,
		WebDAVURL:            cfg.Target.WebDAVURL,
		WebDAVUsername:       cfg.Target.WebDAVUsername,
		S3Endpoint:           cfg.Target.S3Endpoint,
		S3Region:             cfg.Target.S3Region,
		S3Bucket:             cfg.Target.S3Bucket,
		S3Prefix:             cfg.Target.S3Prefix,
		S3AccessKeyID:        cfg.Target.S3AccessKeyID,
		OneDriveClientID:     cfg.Target.OneDriveClientID,
		OneDriveNamespace:    cfg.Target.OneDriveNamespace,
		GitHubGistID:         cfg.Target.GitHubGistID,
		GiteeSnippetID:       cfg.Target.GiteeSnippetID,
		GoogleDriveClientID:  cfg.Target.GoogleDriveClientID,
		GoogleDriveRoot:      cfg.Target.GoogleDriveRoot,
		AliyunDriveClientID:  cfg.Target.AliyunDriveClientID,
		AliyunDriveRoot:      cfg.Target.AliyunDriveRoot,
		AliyunDriveDriveType: cfg.Target.AliyunDriveDriveType,
		DropboxClientID:      cfg.Target.DropboxClientID,
		DropboxRoot:          cfg.Target.DropboxRoot,
		Pan123ClientID:       cfg.Target.Pan123ClientID,
		Pan123Root:           cfg.Target.Pan123Root,
		YandexDiskClientID:   cfg.Target.YandexDiskClientID,
		YandexDiskRoot:       cfg.Target.YandexDiskRoot,
		YandexDiskAppFolder:  cfg.Target.YandexDiskAppFolder,
		GitRepoURL:           cfg.Target.GitRepoURL,
		GitRepoBranch:        cfg.Target.GitRepoBranch,
		GitRepoUsername:      cfg.Target.GitRepoUsername,
		GitRepoRoot:          cfg.Target.GitRepoRoot,
		IncludeCredentials:   cfg.IncludeCredentials,
		AutoBackup:           cfg.AutoBackup,
		BackupDisabled:       cfg.BackupDisabled,
		IntervalMinutes:      cfg.IntervalMinutes,
		Retention:            cfg.Retention,
		LastSuccessAt:        cfg.LastSuccessAt,
		LastAttemptAt:        cfg.LastAttemptAt,
		LastErrorCode:        cfg.LastErrorCode,
		LastErrorKey:         cfg.LastErrorKey,
		ConsecutiveFailures:  cfg.ConsecutiveFailures,
		NotifyOnFailure:      cfg.NotifyOnFailure,
		NextRetryAt:          nextRetryAtForConfig(cfg),
		AutoDrill:            cfg.AutoDrill,
		DrillIntervalDays:    effectiveDrillIntervalDays(cfg),
		DrillFailures:        cfg.DrillFailures,
		NextDrillAt:          nextDrillAtForConfig(cfg),
		LastDrillAt:          cfg.LastDrillAt,
		LastDrillErrorCode:   cfg.LastDrillErrorCode,
		LastDrillErrorKey:    cfg.LastDrillErrorKey,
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
	case TargetOneDrive:
		st.OneDriveTokenConfigured = cfg.Target.OneDriveRefreshToken != ""
		st.SecureTransport = true
	case TargetGitHubGist:
		st.GitHubTokenConfigured = cfg.Target.GitHubToken != ""
		st.SecureTransport = true
	case TargetGiteeSnippet:
		st.GiteeTokenConfigured = cfg.Target.GiteeToken != ""
		st.SecureTransport = true
	case TargetGoogleDrive:
		st.GoogleDriveTokenConfigured = cfg.Target.GoogleDriveRefreshToken != ""
		st.SecureTransport = true
	case TargetAliyunDrive:
		st.AliyunDriveTokenConfigured = cfg.Target.AliyunDriveRefreshToken != ""
		st.SecureTransport = true
	case TargetDropbox:
		st.DropboxTokenConfigured = cfg.Target.DropboxRefreshToken != ""
		st.SecureTransport = true
	case TargetPan123:
		st.Pan123TokenConfigured = cfg.Target.Pan123ClientID != "" && cfg.Target.Pan123ClientSecret != ""
		st.SecureTransport = true
	case TargetYandexDisk:
		st.YandexDiskTokenConfigured = cfg.Target.YandexDiskRefreshToken != ""
		st.SecureTransport = true
	case TargetGitRepo:
		st.GitRepoTokenConfigured = cfg.Target.GitRepoToken != ""
		st.SecureTransport = true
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
	if err := ctx.Err(); err != nil {
		return "", err
	}

	if !m.opMu.TryLock() {
		return "", ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return "", err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return "", err
	}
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

func (m *Manager) SetBackupEnabled(ctx context.Context, enabled bool) (Status, error) {
	status, err := m.setBackupEnabled(ctx, enabled)
	if err != nil {
		return Status{}, classifyError(err)
	}
	return status, nil
}

func (m *Manager) setBackupEnabled(ctx context.Context, enabled bool) (Status, error) {
	if ctx.Err() != nil {
		return Status{}, ctx.Err()
	}
	if !m.opMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer m.opMu.Unlock()

	dek, err := m.dataKey(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(dek)
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return Status{}, err
	}
	if !enabled {
		cfg.BackupDisabled = true
	} else {

		if !fileExists(m.urkPath()) {
			return Status{}, ErrURKMissing
		}
		journal, journalErr := m.readRotationJournal(dek)
		if journalErr != nil {
			return Status{}, journalErr
		}
		if journal != nil {
			return Status{}, ErrKeyRotationPending
		}
		cfg.BackupDisabled = false
	}
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return Status{}, err
	}
	status := m.statusFromConfigWithLocalFlags(dek, cfg)

	m.wake()
	return status, nil
}

func (m *Manager) configure(ctx context.Context, in ConfigureInput) (result ConfigureResult, err error) {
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

	var tokenBackup oneDriveTokenFileBackup
	tokenTouched := false
	tokenCommitted := false
	var driveTokenBackup driveTokenFileBackup
	var driveTokenSpec *driveTokenFileSpec
	driveTokenTouched := false
	defer func() {
		if err == nil || tokenCommitted {
			return
		}
		if tokenTouched {
			if restoreErr := tokenBackup.restore(); restoreErr != nil {
				err = errors.Join(err, restoreErr)
			}
		}
		if driveTokenTouched && driveTokenSpec != nil {
			if restoreErr := driveTokenBackup.restore(); restoreErr != nil {
				err = errors.Join(err, restoreErr)
			}
		}
	}()

	existing, err := m.loadConfigWithDEK(dek)
	hasExisting := err == nil
	if err != nil && !errors.Is(err, ErrNotConfigured) {
		return ConfigureResult{}, err
	}
	backupDisabled := false
	if hasExisting {
		backupDisabled = existing.BackupDisabled
	}
	if in.BackupDisabled != nil {
		backupDisabled = *in.BackupDisabled
	}
	previousBackupDisabled := hasExisting && existing.BackupDisabled
	passwordProvided := in.Password != ""
	recoveryProvided := strings.TrimSpace(in.RecoveryKey) != ""
	if passwordProvided && recoveryProvided {
		return ConfigureResult{}, ErrInvalidInput
	}

	storageOnly := backupDisabled && !passwordProvided && !recoveryProvided
	if storageOnly {

		if journal, journalErr := m.readRotationJournal(dek); journalErr != nil || journal != nil {
			return ConfigureResult{}, ErrKeyRotationPending
		}
	}
	if !storageOnly {

		if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
			return ConfigureResult{}, err
		}
		existing, err = m.loadConfigWithDEK(dek)
		hasExisting = err == nil
		if err != nil && !errors.Is(err, ErrNotConfigured) {
			return ConfigureResult{}, err
		}
		previousBackupDisabled = hasExisting && existing.BackupDisabled
		if in.BackupDisabled != nil {
			backupDisabled = *in.BackupDisabled
		} else if hasExisting {
			backupDisabled = existing.BackupDisabled
		} else {
			backupDisabled = false
		}
	}
	input := normalizeTargetInput(in.Target)
	if input.Kind != TargetOneDrive && strings.TrimSpace(input.OneDriveAuthID) != "" {

		return ConfigureResult{}, ErrInvalidInput
	}
	if input.Kind == TargetWebDAV && input.WebDAVPassword == "" && hasExisting &&
		existing.Target.Kind == TargetWebDAV && existing.Target.WebDAVURL == input.WebDAVURL &&
		existing.Target.WebDAVUsername == input.WebDAVUsername {
		input.WebDAVPassword = existing.Target.WebDAVPassword
	}
	if input.Kind == TargetS3 && input.S3SecretAccessKey == "" && hasExisting &&
		existing.Target.Kind == TargetS3 && sameS3TargetIdentity(existing.Target, input) {
		input.S3SecretAccessKey = existing.Target.S3SecretAccessKey
	}
	authID := strings.TrimSpace(input.OneDriveAuthID)
	switch input.Kind {
	case TargetOneDrive:
		if authID != "" && input.OneDriveRefreshToken != "" {

			return ConfigureResult{}, ErrInvalidInput
		}
		if authID != "" {
			token, tokenErr := m.oneDriveCompletedAuthToken(authID, input.OneDriveClientID)
			if tokenErr != nil {
				return ConfigureResult{}, tokenErr
			}
			input.OneDriveRefreshToken = token
		} else if input.OneDriveRefreshToken == "" && hasExisting &&
			existing.Target.Kind == TargetOneDrive && existing.Target.OneDriveClientID == input.OneDriveClientID {

			if rec, found, tokenErr := m.readOneDriveTokenFile(dek); tokenErr != nil {
				return ConfigureResult{}, tokenErr
			} else if found && rec.ClientID == input.OneDriveClientID {
				input.OneDriveRefreshToken = rec.RefreshToken
			} else {
				input.OneDriveRefreshToken = existing.Target.OneDriveRefreshToken
			}
		}
	case TargetGitHubGist:
		if input.GitHubToken == "" && hasExisting && existing.Target.Kind == TargetGitHubGist {
			input.GitHubToken = existing.Target.GitHubToken
		}
	case TargetGiteeSnippet:
		if input.GiteeToken == "" && hasExisting && existing.Target.Kind == TargetGiteeSnippet {
			input.GiteeToken = existing.Target.GiteeToken
		}
	case TargetGoogleDrive:
		if hasExisting && existing.Target.Kind == TargetGoogleDrive {
			if input.GoogleDriveClientID == "" {
				input.GoogleDriveClientID = existing.Target.GoogleDriveClientID
			}
			if input.GoogleDriveClientID == existing.Target.GoogleDriveClientID {
				if input.GoogleDriveClientSecret == "" {
					input.GoogleDriveClientSecret = existing.Target.GoogleDriveClientSecret
				}
				if input.GoogleDriveRefreshToken == "" {
					if rec, found, tokenErr := m.readDriveTokenFile(dek, googleDriveTokenSpec); tokenErr != nil {
						return ConfigureResult{}, tokenErr
					} else if found && rec.ClientID == input.GoogleDriveClientID {
						input.GoogleDriveRefreshToken = rec.RefreshToken
					} else {
						input.GoogleDriveRefreshToken = existing.Target.GoogleDriveRefreshToken
					}
				}
			}
		}
	case TargetAliyunDrive:
		if hasExisting && existing.Target.Kind == TargetAliyunDrive {
			if input.AliyunDriveClientID == "" {
				input.AliyunDriveClientID = existing.Target.AliyunDriveClientID
			}
			if input.AliyunDriveClientID == existing.Target.AliyunDriveClientID {
				if input.AliyunDriveClientSecret == "" {
					input.AliyunDriveClientSecret = existing.Target.AliyunDriveClientSecret
				}
				if input.AliyunDriveRefreshToken == "" {
					if rec, found, tokenErr := m.readDriveTokenFile(dek, aliyunDriveTokenSpec); tokenErr != nil {
						return ConfigureResult{}, tokenErr
					} else if found && rec.ClientID == input.AliyunDriveClientID {
						input.AliyunDriveRefreshToken = rec.RefreshToken
					} else {
						input.AliyunDriveRefreshToken = existing.Target.AliyunDriveRefreshToken
					}
				}
			}
		}
	case TargetDropbox:
		if hasExisting && existing.Target.Kind == TargetDropbox {
			if input.DropboxClientID == "" {
				input.DropboxClientID = existing.Target.DropboxClientID
			}
			if input.DropboxClientID == existing.Target.DropboxClientID {
				if input.DropboxClientSecret == "" {
					input.DropboxClientSecret = existing.Target.DropboxClientSecret
				}
				if input.DropboxRefreshToken == "" {
					if rec, found, tokenErr := m.readDriveTokenFile(dek, dropboxTokenSpec); tokenErr != nil {
						return ConfigureResult{}, tokenErr
					} else if found && rec.ClientID == input.DropboxClientID {
						input.DropboxRefreshToken = rec.RefreshToken
					} else {
						input.DropboxRefreshToken = existing.Target.DropboxRefreshToken
					}
				}
			}
		}
	case TargetPan123:
		if hasExisting && existing.Target.Kind == TargetPan123 {
			if input.Pan123ClientID == "" {
				input.Pan123ClientID = existing.Target.Pan123ClientID
			}
			if input.Pan123ClientID == existing.Target.Pan123ClientID && input.Pan123ClientSecret == "" {
				input.Pan123ClientSecret = existing.Target.Pan123ClientSecret
			}
		}
	case TargetYandexDisk:
		if hasExisting && existing.Target.Kind == TargetYandexDisk {
			if input.YandexDiskClientID == "" {
				input.YandexDiskClientID = existing.Target.YandexDiskClientID
			}
			if input.YandexDiskClientID == existing.Target.YandexDiskClientID {
				if input.YandexDiskClientSecret == "" {
					input.YandexDiskClientSecret = existing.Target.YandexDiskClientSecret
				}
				if input.YandexDiskRefreshToken == "" {
					if rec, found, tokenErr := m.readDriveTokenFile(dek, yandexDiskTokenSpec); tokenErr != nil {
						return ConfigureResult{}, tokenErr
					} else if found && rec.ClientID == input.YandexDiskClientID {
						input.YandexDiskRefreshToken = rec.RefreshToken
					} else {
						input.YandexDiskRefreshToken = existing.Target.YandexDiskRefreshToken
					}
				}
			}
		}
	case TargetGitRepo:
		if hasExisting && existing.Target.Kind == TargetGitRepo {
			if input.GitRepoURL == "" {
				input.GitRepoURL = existing.Target.GitRepoURL
			}
			if input.GitRepoBranch == "" {
				input.GitRepoBranch = existing.Target.GitRepoBranch
			}
			if input.GitRepoUsername == "" {
				input.GitRepoUsername = existing.Target.GitRepoUsername
			}
			if input.GitRepoToken == "" && input.GitRepoURL == existing.Target.GitRepoURL &&
				input.GitRepoBranch == existing.Target.GitRepoBranch && input.GitRepoUsername == existing.Target.GitRepoUsername {
				input.GitRepoToken = existing.Target.GitRepoToken
			}
		}
	}
	targetCfg := TargetConfig{
		Kind:                    input.Kind,
		LocalPath:               input.LocalPath,
		WebDAVURL:               input.WebDAVURL,
		WebDAVUsername:          input.WebDAVUsername,
		WebDAVPassword:          input.WebDAVPassword,
		S3Endpoint:              input.S3Endpoint,
		S3Region:                input.S3Region,
		S3Bucket:                input.S3Bucket,
		S3Prefix:                input.S3Prefix,
		S3AccessKeyID:           input.S3AccessKeyID,
		S3SecretAccessKey:       input.S3SecretAccessKey,
		S3VirtualHost:           input.S3VirtualHost,
		OneDriveClientID:        input.OneDriveClientID,
		OneDriveNamespace:       input.OneDriveNamespace,
		OneDriveRefreshToken:    input.OneDriveRefreshToken,
		GitHubGistID:            input.GitHubGistID,
		GitHubToken:             input.GitHubToken,
		GiteeSnippetID:          input.GiteeSnippetID,
		GiteeToken:              input.GiteeToken,
		GoogleDriveClientID:     input.GoogleDriveClientID,
		GoogleDriveClientSecret: input.GoogleDriveClientSecret,
		GoogleDriveRefreshToken: input.GoogleDriveRefreshToken,
		GoogleDriveRoot:         input.GoogleDriveRoot,
		AliyunDriveClientID:     input.AliyunDriveClientID,
		AliyunDriveClientSecret: input.AliyunDriveClientSecret,
		AliyunDriveRefreshToken: input.AliyunDriveRefreshToken,
		AliyunDriveRoot:         input.AliyunDriveRoot,
		AliyunDriveDriveType:    input.AliyunDriveDriveType,
		DropboxClientID:         input.DropboxClientID,
		DropboxClientSecret:     input.DropboxClientSecret,
		DropboxRefreshToken:     input.DropboxRefreshToken,
		DropboxRoot:             input.DropboxRoot,
		Pan123ClientID:          input.Pan123ClientID,
		Pan123ClientSecret:      input.Pan123ClientSecret,
		Pan123Root:              input.Pan123Root,
		YandexDiskClientID:      input.YandexDiskClientID,
		YandexDiskClientSecret:  input.YandexDiskClientSecret,
		YandexDiskRefreshToken:  input.YandexDiskRefreshToken,
		YandexDiskRoot:          input.YandexDiskRoot,
		GitRepoURL:              input.GitRepoURL,
		GitRepoBranch:           input.GitRepoBranch,
		GitRepoUsername:         input.GitRepoUsername,
		GitRepoToken:            input.GitRepoToken,
		GitRepoRoot:             input.GitRepoRoot,
	}
	if err := validateTarget(targetCfg); err != nil {
		return ConfigureResult{}, err
	}

	earlyMode := in.Mode
	if earlyMode == "" && hasExisting {
		earlyMode = existing.Mode
	}
	earlyMode = normalizeBackupMode(earlyMode)
	earlyRetention := DefaultRetention()
	if hasExisting {
		earlyRetention = existing.Retention
	}
	if in.Retention != nil {
		earlyRetention = *in.Retention
	}
	if err := validateRetentionForTarget(targetCfg.Kind, earlyMode, earlyRetention); err != nil {
		return ConfigureResult{}, err
	}

	var urk []byte
	var urkID string
	hasLocalURK := false
	if !storageOnly {
		loadedID, loadedURK, loadErr := m.loadURKWithDEK(dek)
		if loadErr == nil {
			hasLocalURK = true
			urkID = loadedID
			urk = loadedURK
		} else if !errors.Is(loadErr, ErrURKMissing) {
			return ConfigureResult{}, loadErr
		}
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

	if passwordProvided && hasLocalURK {

		return ConfigureResult{}, ErrInvalidInput
	}

	var providedEntropy []byte
	if recoveryProvided {
		providedEntropy, err = ParseRecoveryKey(in.RecoveryKey)
		if err != nil {
			return ConfigureResult{}, err
		}
		defer clear(providedEntropy)
	}

	if targetCfg.Kind == TargetOneDrive {

		tokenBackup, err = m.backupOneDriveTokenFile()
		if err != nil {
			return ConfigureResult{}, err
		}
		tokenTouched = true
		if err := m.storeOneDriveRefreshToken(dek, targetCfg.OneDriveClientID, targetCfg.OneDriveRefreshToken); err != nil {
			return ConfigureResult{}, err
		}
	}
	if targetCfg.Kind == TargetGoogleDrive || targetCfg.Kind == TargetAliyunDrive || targetCfg.Kind == TargetDropbox ||
		targetCfg.Kind == TargetPan123 || targetCfg.Kind == TargetYandexDisk {

		spec := googleDriveTokenSpec
		clientID, refreshToken, accessToken := targetCfg.GoogleDriveClientID, targetCfg.GoogleDriveRefreshToken, input.GoogleDriveAccessToken
		if targetCfg.Kind == TargetAliyunDrive {
			spec = aliyunDriveTokenSpec
			clientID, refreshToken, accessToken = targetCfg.AliyunDriveClientID, targetCfg.AliyunDriveRefreshToken, input.AliyunDriveAccessToken
		}
		if targetCfg.Kind == TargetDropbox {
			spec = dropboxTokenSpec
			clientID, refreshToken, accessToken = targetCfg.DropboxClientID, targetCfg.DropboxRefreshToken, input.DropboxAccessToken
		}
		if targetCfg.Kind == TargetPan123 {
			spec = pan123TokenSpec
			clientID, refreshToken, accessToken = targetCfg.Pan123ClientID, "", ""
		}
		if targetCfg.Kind == TargetYandexDisk {
			spec = yandexDiskTokenSpec
			clientID, refreshToken, accessToken = targetCfg.YandexDiskClientID, targetCfg.YandexDiskRefreshToken, input.YandexDiskAccessToken
		}
		driveTokenBackup, err = m.backupDriveTokenFile(spec)
		if err != nil {
			return ConfigureResult{}, err
		}
		driveTokenSpec = &spec
		driveTokenTouched = true
		if err := m.storeDriveRefreshToken(dek, spec, clientID, refreshToken, accessToken); err != nil {
			return ConfigureResult{}, err
		}

		if targetCfg.Kind == TargetGoogleDrive {
			input.GoogleDriveAccessToken = ""
		} else if targetCfg.Kind == TargetAliyunDrive {
			input.AliyunDriveAccessToken = ""
		} else if targetCfg.Kind == TargetYandexDisk {
			input.YandexDiskAccessToken = ""
		} else {
			if targetCfg.Kind == TargetDropbox {
				input.DropboxAccessToken = ""
			}
		}
	}
	store, err := m.openStore(targetCfg)
	if err != nil {
		return ConfigureResult{}, err
	}
	if err := store.Test(ctx); err != nil {
		return ConfigureResult{}, err
	}

	var keyringData []byte
	remoteExists := false
	var keyring *Keyring
	if !storageOnly {
		var keyringErr error
		keyringData, keyringErr = store.Get(ctx, keyringObject)
		remoteExists = keyringErr == nil
		if keyringErr != nil && !errors.Is(keyringErr, ErrObjectNotFound) {
			return ConfigureResult{}, keyringErr
		}
		if remoteExists {
			keyring, err = ParseKeyring(keyringData)
			if err != nil {
				if errors.Is(err, ErrUnsupportedVersion) {
					return ConfigureResult{}, err
				}
				return ConfigureResult{}, ErrKeyringMismatch
			}
		}
	}

	var recoveryEntropy []byte
	defer func() { clear(recoveryEntropy) }()
	newRecoveryKey := ""
	recovered := false
	writeLocalKeys := false
	writeLocalURKOnly := false
	removeStaleRecovery := false
	uploadKeyring := false
	passwordSet := false

	if storageOnly {

		if hasExisting && existing.Target == targetCfg {
			passwordSet = existing.PasswordSet
		}
	} else if remoteExists {

		passwordSet = keyring.Version == KeyringVersionPassword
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

				if recoveryUsable {
					recoveryEntropy = append([]byte(nil), localRecovery...)
				} else {
					recoveryEntropy = append([]byte(nil), providedEntropy...)
				}
			} else {
				urk = opened
				urkID = keyring.URKID
				hasLocalURK = true
				recoveryEntropy = append([]byte(nil), providedEntropy...)
			}
			writeLocalKeys = true
			recovered = true
		case passwordProvided:
			opened, openErr := OpenKeyringWithPassword(in.Password, keyring)
			if openErr != nil {
				return ConfigureResult{}, openErr
			}
			urk = opened
			urkID = keyring.URKID
			hasLocalURK = true
			writeLocalURKOnly = true
			removeStaleRecovery = true
			recovered = true
		case hasLocalURK:
			if keyring.URKID != urkID {
				return ConfigureResult{}, ErrKeyringMismatch
			}

			if keyring.Version == KeyringVersionLegacy && !recoveryUsable {
				return ConfigureResult{}, ErrRecoveryUnavailable
			}
			recovery, verifyErr := m.verifyKeyringForLocalURK(dek, keyring, urkID, urk)
			clear(recovery)
			if verifyErr != nil {
				return ConfigureResult{}, verifyErr
			}
			if recoveryUsable {
				recoveryEntropy = append([]byte(nil), localRecovery...)
			}
		default:
			if keyring.Version == KeyringVersionPassword && keyring.Password != nil {
				return ConfigureResult{}, ErrPasswordRequired
			}
			return ConfigureResult{}, ErrRecoveryRequired
		}
	} else {
		if providedEntropy != nil {
			return ConfigureResult{}, ErrKeyringMismatch
		}
		if passwordProvided {

			return ConfigureResult{}, ErrPasswordNotConfigured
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
	if writeLocalURKOnly {

		if removeStaleRecovery {
			if err := os.Remove(m.recoveryPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
				return ConfigureResult{}, fmt.Errorf("remove stale backup recovery record: %w", err)
			}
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
		DeviceName:         normalizeDeviceName(in.DeviceName),
		IncludeCredentials: in.IncludeCredentials,
		AutoBackup:         in.AutoBackup,
		BackupDisabled:     backupDisabled,
		IntervalMinutes:    in.IntervalMinutes,
		Retention:          DefaultRetention(),
		NotifyOnFailure:    true,
		PasswordSet:        passwordSet,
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

	effectiveAutoDrill := false
	effectiveDays := DefaultDrillIntervalDays
	if hasExisting {
		effectiveAutoDrill = existing.AutoDrill
		effectiveDays = effectiveDrillIntervalDays(existing)
	}
	if in.AutoDrill != nil {
		effectiveAutoDrill = *in.AutoDrill
	}
	if in.DrillIntervalDays != nil {
		effectiveDays = *in.DrillIntervalDays
	}
	cfg.AutoDrill = effectiveAutoDrill
	cfg.DrillIntervalDays = effectiveDays
	if effectiveAutoDrill {
		sameTargetExisting := hasExisting && existing.Target == targetCfg
		if sameTargetExisting && existing.AutoDrill && existing.AutoDrillSince != nil {

			cfg.AutoDrillSince = existing.AutoDrillSince
			cfg.DrillFailures = existing.DrillFailures
		} else {

			now := m.now().UTC().Truncate(time.Second)
			cfg.AutoDrillSince = &now
			cfg.DrillFailures = 0
		}
	}
	if err := cfg.Validate(); err != nil {
		return ConfigureResult{}, err
	}
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return ConfigureResult{}, err
	}

	tokenCommitted = true
	if authID != "" {

		m.removeOneDriveAuth(authID)
	}
	if uploadKeyring {

		if err := m.resetTargetGeneration(cfg.Target); err != nil {
			return ConfigureResult{}, err
		}
	}

	if !previousBackupDisabled && !cfg.BackupDisabled && cfg.Retention.Keep == 0 && normalizeBackupMode(cfg.Mode) == BackupModeVersioned {
		if _, err := m.pruneRemote(ctx, store, urk, "", cfg.Retention, cfg.Mode); err != nil {
			return ConfigureResult{}, fmt.Errorf("prune remote snapshots: %w", err)
		}
		if err := m.resetTargetGeneration(cfg.Target); err != nil {
			return ConfigureResult{}, err
		}
	}

	st := m.statusFromConfigWithLocalFlags(dek, cfg)
	st.HasURK = fileExists(m.urkPath())
	st.HasRecoveryKey = fileExists(m.recoveryPath())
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

	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return RunResult{}, err
	}
	defer clear(dek)

	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return RunResult{}, err
	}
	if cfg.BackupDisabled {
		return RunResult{}, ErrBackupDisabled
	}
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return RunResult{}, err
	}
	cfg, err = m.loadConfigWithDEK(dek)
	if err != nil {
		return RunResult{}, err
	}
	if cfg.BackupDisabled {
		return RunResult{}, ErrBackupDisabled
	}
	_, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return RunResult{}, err
	}
	defer clear(urk)
	return m.runWithState(ctx, dek, cfg, urk, SnapshotManual)
}

func (m *Manager) runWithState(ctx context.Context, dek []byte, cfg Config, urk []byte, trigger SnapshotKind) (RunResult, error) {

	changeSeq := m.changeSeqSnapshot()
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

		m.recordRunFailure(cfg, now)
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			m.notifyFailure(cfg, trigger, now)
		}
		return RunResult{}, err
	}

	m.recordRunSuccess(changeSeq)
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

	batchStore, batching := store.(BatchStore)
	batchOpen := false
	if batching {
		if err := batchStore.BeginBatch(ctx); err != nil {
			return RunResult{}, err
		}
		batchOpen = true
		defer func() {
			if batchOpen {
				batchStore.AbortBatch()
			}
		}()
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
	sealedPayload, sealedManifest, manifest, err := buildSealedSnapshot(urk, payload, trigger, snapshotID, generation, cfg.DeviceName)
	if err != nil {
		return RunResult{}, err
	}
	defer clear(sealedPayload)
	defer clear(sealedManifest)
	payloadRef := "snapshots/" + snapshotID + ".data"
	manifestRef := "snapshots/" + snapshotID + ".manifest"

	reclaimed := 0
	payloadWritten := false
	reclaimRounds := 0
	var writeErr error
	for {
		if !payloadWritten {
			writeErr = store.Put(ctx, payloadRef, sealedPayload)
			if writeErr == nil {
				payloadWritten = true
				continue
			}
		} else {
			writeErr = store.Put(ctx, manifestRef, sealedManifest)
			if writeErr == nil {
				break
			}
		}
		if !isTargetSlotCapacityError(writeErr) || reclaimRounds >= 2 {
			break
		}
		needed := 2
		if payloadWritten {
			needed = 1
		}
		reclaimRounds++
		reclaimResult, _ := m.reclaimRemoteSnapshotSlots(ctx, store, urk, snapshotID, cfg.Retention, cfg.Mode, needed)
		reclaimed += reclaimResult.Pruned
		if reclaimResult.Freed < needed {
			break
		}
		if ctx.Err() != nil {
			writeErr = ctx.Err()
			break
		}
	}
	if writeErr != nil {
		if payloadWritten {

			_ = store.Delete(ctx, payloadRef)
		}
		return RunResult{}, writeErr
	}

	if !batching {
		if err := m.recordTargetGeneration(cfg.Target, generation); err != nil {
			return RunResult{}, err
		}
	}

	pruned, pruneErr := m.pruneRemote(ctx, store, urk, snapshotID, cfg.Retention, cfg.Mode)
	clearAll := pruneErr == nil && cfg.Retention.Keep == 0 && normalizeBackupMode(cfg.Mode) == BackupModeVersioned
	if batching {

		if err := batchStore.CommitBatch(ctx, "qterm backup: "+snapshotID); err != nil {
			return RunResult{}, err
		}
		batchOpen = false
		if clearAll {

			if err := m.resetTargetGeneration(cfg.Target); err != nil {
				return RunResult{}, err
			}
		} else if err := m.recordTargetGeneration(cfg.Target, generation); err != nil {
			return RunResult{}, err
		}
	} else if clearAll {

		if err := m.resetTargetGeneration(cfg.Target); err != nil {
			return RunResult{}, err
		}
	}
	return RunResult{
		SnapshotID:         snapshotID,
		CreatedAt:          manifest.CreatedAt,
		SizeBytes:          manifest.Payload.Size,
		Pruned:             pruned + reclaimed,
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
	data, err := store.Get(ctx, keyringObject)
	if errors.Is(err, ErrObjectNotFound) {

		recID, recovery, recErr := m.loadRecoveryWithDEK(dek)
		if recErr != nil || recID != urkID {
			return ErrRecoveryUnavailable
		}
		defer clear(recovery)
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
	if kr.Version == KeyringVersionPassword {
		recovery, verifyErr := m.verifyKeyringForLocalURK(dek, kr, urkID, urk)
		clear(recovery)
		if verifyErr != nil {
			return verifyErr
		}
		return nil
	}

	if !fileExists(m.recoveryPath()) {
		return nil
	}
	recID, recovery, recErr := m.loadRecoveryWithDEK(dek)
	if recErr != nil {
		return recErr
	}
	defer clear(recovery)
	if recID != urkID {
		return ErrKeyringMismatch
	}
	opened, openErr := OpenKeyring(recovery, kr)
	if openErr != nil {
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
	if j, journalErr := m.readRotationJournal(dek); journalErr != nil {
		return SnapshotList{}, ErrKeyRotationPending
	} else if j != nil && j.Phase != keyRotationPhaseCleanup {

		return SnapshotList{}, ErrKeyRotationPending
	}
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
			DeviceName:         manifest.DeviceName,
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

	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()

	dek, err := m.dataKey(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return RestoreResult{}, err
	}

	rollbackSource := strings.HasPrefix(snapshotID, "rollback-")
	var cfg Config
	if rollbackSource {

		if loaded, loadErr := m.loadConfigWithDEK(dek); loadErr == nil {
			cfg = loaded
		}
	} else {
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
	rbData, rbManifest, _, err := buildSealedSnapshot(urk, rollbackPayload, SnapshotPreRestore, rollbackID, 0, cfg.DeviceName)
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
	m.pruneRollbacks(ctx, rbStore, urk, maxRollbackSnapshotsFor(cfg.Target.Kind))
	return RestoreResult{
		SnapshotID:         snapshotID,
		RestoredAt:         now,
		RollbackSnapshotID: rollbackID,
		IncludeCredentials: payload.IncludeCredentials,
	}, nil
}

func maxRollbackSnapshotsFor(kind TargetKind) int {
	if kind == TargetGiteeSnippet {
		return 2
	}
	return maxRollbackSnapshots
}

func (m *Manager) pruneRollbacks(ctx context.Context, store Store, urk []byte, limit int) {
	infos, err := m.listStoreSnapshots(ctx, store, urk, "rollback")
	if err != nil {
		return
	}
	for _, snap := range pruneRollbackInfos(infos, limit) {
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

func buildSealedSnapshot(urk []byte, payload *Payload, kind SnapshotKind, snapshotID string, generation uint64, deviceName ...string) (sealedPayload, sealedManifest []byte, manifest Manifest, err error) {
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
	if len(deviceName) > 0 {
		manifest.DeviceName = normalizeDeviceName(deviceName[0])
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
