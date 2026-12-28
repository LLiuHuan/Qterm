package backup

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"changeme/internal/assetdata"
)

const (
	ConfigVersion = 2

	ManifestVersion = 1

	PayloadVersion = 1

	DefaultIntervalMinutes = 24 * 60

	MinIntervalMinutes = 1

	MaxIntervalMinutes = 7 * 24 * 60

	DefaultRetentionCount = 10

	MaxRetentionCount = 365

	MaxGistRetentionCount = 100

	DefaultDrillIntervalDays = 7

	MinDrillIntervalDays = 1

	MaxDrillIntervalDays = 30

	DefaultOneDriveNamespace = "default"

	DefaultAliyunDriveType = "resource"

	MaxManifestBytes = 1 << 20

	MaxSnapshotBytes = 256 << 20

	MaxPreferenceValueBytes = 16 << 20
)

type TargetKind string

const (
	TargetLocal TargetKind = "local"

	TargetWebDAV TargetKind = "webdav"

	TargetS3 TargetKind = "s3"

	TargetOneDrive TargetKind = "onedrive"

	TargetGitHubGist TargetKind = "github_gist"

	TargetGiteeSnippet TargetKind = "gitee_snippet"

	TargetGoogleDrive TargetKind = "google_drive"

	TargetAliyunDrive TargetKind = "aliyun_drive"

	TargetDropbox TargetKind = "dropbox"

	TargetPan123 TargetKind = "123pan"

	TargetYandexDisk TargetKind = "yandex_disk"

	TargetGitRepo TargetKind = "git_repo"
)

type BackupMode string

const (
	BackupModeVersioned BackupMode = "versioned"

	BackupModeLatest BackupMode = "latest"
)

func normalizeBackupMode(mode BackupMode) BackupMode {
	if mode == "" {
		return BackupModeVersioned
	}
	return mode
}

func validateBackupMode(mode BackupMode) error {
	if mode == "" || mode == BackupModeVersioned || mode == BackupModeLatest {
		return nil
	}
	return ErrInvalidInput
}

type SnapshotKind string

const (
	SnapshotManual    SnapshotKind = "manual"
	SnapshotScheduled SnapshotKind = "scheduled"

	SnapshotChange SnapshotKind = "change"

	SnapshotPreUpgrade SnapshotKind = "pre-upgrade"
	SnapshotPreRestore SnapshotKind = "pre-restore"

	SnapshotRestoreDrill SnapshotKind = "restore-drill"
)

type Retention struct {
	Keep int `json:"keep"`
}

func DefaultRetention() Retention {
	return Retention{Keep: DefaultRetentionCount}
}

func (r Retention) Validate() error {
	if r.Keep < 0 || r.Keep > MaxRetentionCount {
		return ErrInvalidInput
	}
	return nil
}

type TargetConfig struct {
	Kind              TargetKind `json:"kind"`
	LocalPath         string     `json:"localPath,omitempty"`
	WebDAVURL         string     `json:"webdavUrl,omitempty"`
	WebDAVUsername    string     `json:"webdavUsername,omitempty"`
	WebDAVPassword    string     `json:"webdavPassword,omitempty"`
	S3Endpoint        string     `json:"s3Endpoint,omitempty"`
	S3Region          string     `json:"s3Region,omitempty"`
	S3Bucket          string     `json:"s3Bucket,omitempty"`
	S3Prefix          string     `json:"s3Prefix,omitempty"`
	S3AccessKeyID     string     `json:"s3AccessKeyId,omitempty"`
	S3SecretAccessKey string     `json:"s3SecretAccessKey,omitempty"`

	S3VirtualHost bool `json:"s3VirtualHost,omitempty"`

	OneDriveClientID     string `json:"oneDriveClientId,omitempty"`
	OneDriveNamespace    string `json:"oneDriveNamespace,omitempty"`
	OneDriveRefreshToken string `json:"oneDriveRefreshToken,omitempty"`

	GitHubGistID string `json:"gitHubGistId,omitempty"`
	GitHubToken  string `json:"gitHubToken,omitempty"`

	GiteeSnippetID string `json:"giteeSnippetId,omitempty"`
	GiteeToken     string `json:"giteeToken,omitempty"`

	GoogleDriveClientID     string `json:"googleDriveClientId,omitempty"`
	GoogleDriveClientSecret string `json:"googleDriveClientSecret,omitempty"`
	GoogleDriveRefreshToken string `json:"googleDriveRefreshToken,omitempty"`
	GoogleDriveRoot         string `json:"googleDriveRoot,omitempty"`

	AliyunDriveClientID     string `json:"aliyunDriveClientId,omitempty"`
	AliyunDriveClientSecret string `json:"aliyunDriveClientSecret,omitempty"`
	AliyunDriveRefreshToken string `json:"aliyunDriveRefreshToken,omitempty"`
	AliyunDriveRoot         string `json:"aliyunDriveRoot,omitempty"`
	AliyunDriveDriveType    string `json:"aliyunDriveDriveType,omitempty"`

	DropboxClientID     string `json:"dropboxClientId,omitempty"`
	DropboxClientSecret string `json:"dropboxClientSecret,omitempty"`
	DropboxRefreshToken string `json:"dropboxRefreshToken,omitempty"`
	DropboxRoot         string `json:"dropboxRoot,omitempty"`

	Pan123ClientID     string `json:"pan123ClientId,omitempty"`
	Pan123ClientSecret string `json:"pan123ClientSecret,omitempty"`
	Pan123Root         string `json:"pan123Root,omitempty"`

	YandexDiskClientID     string `json:"yandexDiskClientId,omitempty"`
	YandexDiskClientSecret string `json:"yandexDiskClientSecret,omitempty"`
	YandexDiskRefreshToken string `json:"yandexDiskRefreshToken,omitempty"`
	YandexDiskRoot         string `json:"yandexDiskRoot,omitempty"`

	GitRepoURL      string `json:"gitRepoUrl,omitempty"`
	GitRepoBranch   string `json:"gitRepoBranch,omitempty"`
	GitRepoUsername string `json:"gitRepoUsername,omitempty"`
	GitRepoToken    string `json:"gitRepoToken,omitempty"`
	GitRepoRoot     string `json:"gitRepoRoot,omitempty"`

	YandexDiskAppFolder bool `json:"yandexDiskAppFolder,omitempty"`
}

type Config struct {
	Version int          `json:"version"`
	Target  TargetConfig `json:"target"`

	DeviceName         string     `json:"deviceName,omitempty"`
	Mode               BackupMode `json:"mode,omitempty"`
	IncludeCredentials bool       `json:"includeCredentials"`
	AutoBackup         bool       `json:"autoBackup"`

	BackupDisabled      bool       `json:"backupDisabled,omitempty"`
	IntervalMinutes     int        `json:"intervalMinutes"`
	Retention           Retention  `json:"retention"`
	LastSuccessAt       *time.Time `json:"lastSuccessAt,omitempty"`
	LastAttemptAt       *time.Time `json:"lastAttemptAt,omitempty"`
	LastErrorCode       string     `json:"lastErrorCode,omitempty"`
	LastErrorKey        string     `json:"lastErrorKey,omitempty"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	NotifyOnFailure     bool       `json:"notifyOnFailure"`

	AutoDrill bool `json:"autoDrill,omitempty"`

	DrillIntervalDays int `json:"drillIntervalDays,omitempty"`

	DrillFailures int `json:"drillFailures,omitempty"`

	AutoDrillSince     *time.Time `json:"autoDrillSince,omitempty"`
	LastDrillAt        *time.Time `json:"lastDrillAt,omitempty"`
	LastDrillErrorCode string     `json:"lastDrillErrorCode,omitempty"`
	LastDrillErrorKey  string     `json:"lastDrillErrorKey,omitempty"`

	PasswordSet bool `json:"passwordSet,omitempty"`
}

func normalizeConfig(cfg *Config) {
	if cfg.Version == 0 {
		cfg.Version = ConfigVersion
	}
	cfg.DeviceName = normalizeDeviceName(cfg.DeviceName)
	if cfg.Target.Kind == TargetOneDrive {
		cfg.Target.OneDriveNamespace = normalizeOneDriveNamespace(cfg.Target.OneDriveNamespace)
	}
	if cfg.Target.Kind == TargetAliyunDrive {
		cfg.Target.AliyunDriveDriveType = normalizeAliyunDriveType(cfg.Target.AliyunDriveDriveType)
	}
	if cfg.Target.Kind == TargetDropbox {
		cfg.Target.DropboxRoot = normalizeS3Prefix(cfg.Target.DropboxRoot)
	}
	if cfg.Target.Kind == TargetPan123 {
		cfg.Target.Pan123Root = normalizeS3Prefix(cfg.Target.Pan123Root)
	}
	if cfg.Target.Kind == TargetYandexDisk {
		cfg.Target.YandexDiskRoot = normalizeS3Prefix(cfg.Target.YandexDiskRoot)
	}
	if cfg.Target.Kind == TargetGitRepo {
		cfg.Target.GitRepoURL = normalizeGitRepoURL(cfg.Target.GitRepoURL)
		cfg.Target.GitRepoBranch = normalizeGitRepoBranch(cfg.Target.GitRepoBranch)
		cfg.Target.GitRepoUsername = normalizeGitRepoUsername(cfg.Target.GitRepoUsername)
		cfg.Target.GitRepoRoot = normalizeS3Prefix(cfg.Target.GitRepoRoot)
	}
	cfg.Mode = normalizeBackupMode(cfg.Mode)
	if cfg.IntervalMinutes == 0 {
		cfg.IntervalMinutes = DefaultIntervalMinutes
	}
	if cfg.ConsecutiveFailures < 0 {
		cfg.ConsecutiveFailures = 0
	}
	if cfg.DrillFailures < 0 {
		cfg.DrillFailures = 0
	}
}

type legacyConfigFields struct {
	IntervalHours   int   `json:"intervalHours"`
	NotifyOnFailure *bool `json:"notifyOnFailure"`
	Retention       struct {
		Keep *int `json:"keep"`
	} `json:"retention"`
}

func decodeStoredConfig(data []byte) (Config, error) {
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, ErrEnvelopeAuth
	}
	var legacy legacyConfigFields
	if err := json.Unmarshal(data, &legacy); err != nil {
		return Config{}, ErrEnvelopeAuth
	}
	if cfg.Version < 0 {
		return Config{}, ErrUnsupportedVersion
	}

	if legacy.NotifyOnFailure == nil {
		cfg.NotifyOnFailure = true
	}
	if cfg.Version < ConfigVersion {
		cfg.Version = ConfigVersion
		if legacy.IntervalHours > 0 {
			cfg.IntervalMinutes = legacy.IntervalHours * 60
		} else {
			cfg.IntervalMinutes = DefaultIntervalMinutes
		}
		cfg.Retention = DefaultRetention()
		if cfg.ConsecutiveFailures < 0 {
			cfg.ConsecutiveFailures = 0
		}
		return cfg, nil
	}
	if legacy.Retention.Keep == nil {
		cfg.Retention = DefaultRetention()
	}
	return cfg, nil
}

func validateDuration(minutes int) error {
	if minutes < MinIntervalMinutes || minutes > MaxIntervalMinutes {
		return ErrInvalidInput
	}
	return nil
}

func (c Config) Validate() error {
	if c.Version != ConfigVersion {
		return ErrUnsupportedVersion
	}
	if err := validateBackupMode(c.Mode); err != nil {
		return err
	}
	if err := validateDuration(c.IntervalMinutes); err != nil {
		return err
	}
	if err := c.Retention.Validate(); err != nil {
		return err
	}
	if c.ConsecutiveFailures < 0 || c.ConsecutiveFailures > 1000 {
		return ErrInvalidInput
	}

	if c.DrillIntervalDays < 0 || c.DrillIntervalDays > MaxDrillIntervalDays {
		return ErrInvalidInput
	}
	if c.DrillFailures < 0 || c.DrillFailures > 1000 {
		return ErrInvalidInput
	}
	if len(c.LastErrorCode) > 64 || len(c.LastErrorKey) > 160 {
		return ErrInvalidInput
	}
	if len(c.LastDrillErrorCode) > 64 || len(c.LastDrillErrorKey) > 160 {
		return ErrInvalidInput
	}
	if err := validateDeviceName(c.DeviceName); err != nil {
		return err
	}
	if err := validateTarget(c.Target); err != nil {
		return err
	}
	return validateRetentionForTarget(c.Target.Kind, c.Mode, c.Retention)
}

func normalizeDeviceName(name string) string {
	return strings.TrimSpace(name)
}

func validateDeviceName(name string) error {
	if name == "" {
		return nil
	}
	if len(name) > 64 || !utf8.ValidString(name) {
		return ErrInvalidInput
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return ErrInvalidInput
		}
	}
	return nil
}

func normalizeOneDriveNamespace(namespace string) string {
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return DefaultOneDriveNamespace
	}
	return namespace
}

func normalizeAliyunDriveType(driveType string) string {
	driveType = strings.ToLower(strings.TrimSpace(driveType))
	if driveType == "" {
		return DefaultAliyunDriveType
	}
	return driveType
}

func validAliyunDriveType(driveType string) bool {
	switch normalizeAliyunDriveType(driveType) {
	case "default", "resource", "backup":
		return true
	default:
		return false
	}
}

func validOneDriveClientID(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '.' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func validOneDriveNamespace(namespace string) bool {
	if len(namespace) < 1 || len(namespace) > 64 {
		return false
	}
	for i := 0; i < len(namespace); i++ {
		c := namespace[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if alnum {
			continue
		}
		if i > 0 && (c == '.' || c == '_' || c == '-') {
			continue
		}
		return false
	}
	return true
}

func validCloudIdentifier(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func validCloudSecret(secret string, maxLen int) bool {
	if len(secret) < 1 || len(secret) > maxLen || !utf8.ValidString(secret) {
		return false
	}
	for _, r := range secret {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validateRetentionForTarget(kind TargetKind, mode BackupMode, retention Retention) error {
	switch kind {
	case TargetGitHubGist:
		if retention.Keep > MaxGistRetentionCount {
			return ErrInvalidInput
		}
	case TargetGiteeSnippet:
		if normalizeBackupMode(mode) != BackupModeLatest {
			return ErrInvalidInput
		}
	}
	return nil
}

func validS3Region(region string) bool {
	if len(region) < 1 || len(region) > 64 {
		return false
	}
	for i := 0; i < len(region); i++ {
		c := region[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	first, last := region[0], region[len(region)-1]
	isAlnum := func(c byte) bool {
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
	}
	if !isAlnum(first) || !isAlnum(last) {
		return false
	}
	return true
}

func validS3Bucket(bucket string) bool {
	if len(bucket) < 3 || len(bucket) > 63 {
		return false
	}
	first, last := bucket[0], bucket[len(bucket)-1]
	isAlnum := func(c byte) bool {
		return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
	}
	if !isAlnum(first) || !isAlnum(last) {
		return false
	}
	for i := 0; i < len(bucket); i++ {
		c := bucket[i]
		if isAlnum(c) || c == '.' || c == '-' {
			continue
		}
		return false
	}
	if strings.Contains(bucket, "..") {
		return false
	}

	parts := strings.Split(bucket, ".")
	if len(parts) == 4 {
		numeric := true
		for _, part := range parts {
			if part == "" || len(part) > 3 {
				numeric = false
				break
			}
			for i := 0; i < len(part); i++ {
				if part[i] < '0' || part[i] > '9' {
					numeric = false
					break
				}
			}
			if !numeric {
				break
			}
		}
		if numeric {
			return false
		}
	}
	return true
}

func validateS3Prefix(prefix string) bool {
	if len(prefix) > 512 {
		return false
	}
	if prefix == "" {
		return true
	}
	if strings.HasPrefix(prefix, "/") || strings.HasSuffix(prefix, "/") {
		return false
	}
	for _, segment := range strings.Split(prefix, "/") {
		if segment == "" || segment == "." || segment == ".." || len(segment) > 128 {
			return false
		}
		for i := 0; i < len(segment); i++ {
			c := segment[i]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

func validateS3Target(t TargetConfig) error {
	if len(t.S3Endpoint) > 2048 || len(t.S3Endpoint) == 0 {
		return ErrInvalidInput
	}
	u, err := url.Parse(t.S3Endpoint)
	if err != nil || u.Opaque != "" || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ErrInvalidInput
	}
	if strings.ContainsAny(t.S3Endpoint, "\r\n\x00") {
		return ErrInvalidInput
	}
	if !validS3Region(t.S3Region) || !validS3Bucket(t.S3Bucket) || !validateS3Prefix(t.S3Prefix) {
		return ErrInvalidInput
	}
	if len(t.S3AccessKeyID) < 1 || len(t.S3AccessKeyID) > 256 || strings.ContainsAny(t.S3AccessKeyID, "\r\n\x00") {
		return ErrInvalidInput
	}
	if len(t.S3SecretAccessKey) < 1 || len(t.S3SecretAccessKey) > 1024 || strings.ContainsAny(t.S3SecretAccessKey, "\r\n\x00") {
		return ErrInvalidInput
	}
	if t.S3VirtualHost && !s3VirtualHostEndpointValid(t.S3Endpoint) {
		return ErrInvalidInput
	}
	if t.LocalPath != "" || t.WebDAVURL != "" || t.WebDAVUsername != "" || t.WebDAVPassword != "" {
		return ErrInvalidInput
	}
	return nil
}

func hasLegacyTargetFields(t TargetConfig) bool {
	return t.LocalPath != "" || t.WebDAVURL != "" || t.WebDAVUsername != "" || t.WebDAVPassword != "" ||
		t.S3Endpoint != "" || t.S3Region != "" || t.S3Bucket != "" || t.S3Prefix != "" ||
		t.S3AccessKeyID != "" || t.S3SecretAccessKey != "" || t.S3VirtualHost
}

func validateTarget(t TargetConfig) error {

	if t.Kind != TargetS3 && t.S3VirtualHost {
		return ErrInvalidInput
	}
	if t.Kind != TargetOneDrive && (t.OneDriveClientID != "" || t.OneDriveNamespace != "" || t.OneDriveRefreshToken != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetGitHubGist && (t.GitHubGistID != "" || t.GitHubToken != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetGiteeSnippet && (t.GiteeSnippetID != "" || t.GiteeToken != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetGoogleDrive && (t.GoogleDriveClientID != "" || t.GoogleDriveClientSecret != "" ||
		t.GoogleDriveRefreshToken != "" || t.GoogleDriveRoot != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetAliyunDrive && (t.AliyunDriveClientID != "" || t.AliyunDriveClientSecret != "" ||
		t.AliyunDriveRefreshToken != "" || t.AliyunDriveRoot != "" || t.AliyunDriveDriveType != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetDropbox && (t.DropboxClientID != "" || t.DropboxClientSecret != "" ||
		t.DropboxRefreshToken != "" || t.DropboxRoot != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetPan123 && (t.Pan123ClientID != "" || t.Pan123ClientSecret != "" || t.Pan123Root != "") {
		return ErrInvalidInput
	}
	if t.Kind != TargetYandexDisk && (t.YandexDiskClientID != "" || t.YandexDiskClientSecret != "" ||
		t.YandexDiskRefreshToken != "" || t.YandexDiskRoot != "" || t.YandexDiskAppFolder) {
		return ErrInvalidInput
	}
	if t.Kind != TargetGitRepo && (t.GitRepoURL != "" || t.GitRepoBranch != "" || t.GitRepoUsername != "" ||
		t.GitRepoToken != "" || t.GitRepoRoot != "") {
		return ErrInvalidInput
	}
	switch t.Kind {
	case TargetLocal:
		if t.LocalPath == "" || len(t.LocalPath) > 4096 || !filepath.IsAbs(t.LocalPath) {
			return ErrInvalidInput
		}
		if strings.ContainsRune(t.LocalPath, 0) || filepath.Clean(t.LocalPath) != t.LocalPath {
			return ErrInvalidInput
		}
		if t.WebDAVURL != "" || t.WebDAVUsername != "" || t.WebDAVPassword != "" ||
			t.S3Endpoint != "" || t.S3Region != "" || t.S3Bucket != "" || t.S3Prefix != "" ||
			t.S3AccessKeyID != "" || t.S3SecretAccessKey != "" {
			return ErrInvalidInput
		}
		return nil
	case TargetWebDAV:
		u, err := url.Parse(t.WebDAVURL)
		if err != nil || u.Scheme == "" || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ErrInvalidInput
		}
		if len(t.WebDAVURL) > 2048 || len(t.WebDAVUsername) > 512 || len(t.WebDAVPassword) > 4096 {
			return ErrInvalidInput
		}
		if strings.TrimSpace(t.WebDAVUsername) == "" {
			return ErrInvalidInput
		}
		if strings.ContainsAny(t.WebDAVUsername, "\r\n") || strings.ContainsAny(t.WebDAVPassword, "\r\n") {
			return ErrInvalidInput
		}
		if t.LocalPath != "" || t.S3Endpoint != "" || t.S3Region != "" || t.S3Bucket != "" ||
			t.S3Prefix != "" || t.S3AccessKeyID != "" || t.S3SecretAccessKey != "" {
			return ErrInvalidInput
		}
		return nil
	case TargetS3:
		return validateS3Target(t)
	case TargetOneDrive:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validOneDriveClientID(t.OneDriveClientID) || !validOneDriveNamespace(t.OneDriveNamespace) ||
			!validCloudSecret(t.OneDriveRefreshToken, 16384) {
			return ErrInvalidInput
		}
		return nil
	case TargetGitHubGist:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validCloudIdentifier(t.GitHubGistID) || !validCloudSecret(t.GitHubToken, 4096) {
			return ErrInvalidInput
		}
		return nil
	case TargetGiteeSnippet:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validCloudIdentifier(t.GiteeSnippetID) || !validCloudSecret(t.GiteeToken, 4096) {
			return ErrInvalidInput
		}
		return nil
	case TargetGoogleDrive:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validOneDriveClientID(t.GoogleDriveClientID) || !validCloudSecret(t.GoogleDriveClientSecret, 4096) ||
			!validCloudSecret(t.GoogleDriveRefreshToken, 16384) || !validateS3Prefix(t.GoogleDriveRoot) {
			return ErrInvalidInput
		}
		return nil
	case TargetAliyunDrive:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validOneDriveClientID(t.AliyunDriveClientID) || !validCloudSecret(t.AliyunDriveClientSecret, 4096) ||
			!validCloudSecret(t.AliyunDriveRefreshToken, 16384) || !validateS3Prefix(t.AliyunDriveRoot) ||
			!validAliyunDriveType(t.AliyunDriveDriveType) {
			return ErrInvalidInput
		}
		return nil
	case TargetDropbox:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validCloudIdentifier(t.DropboxClientID) || !validCloudSecret(t.DropboxClientSecret, 4096) ||
			!validCloudSecret(t.DropboxRefreshToken, 16384) || !validateS3Prefix(t.DropboxRoot) {
			return ErrInvalidInput
		}
		return nil
	case TargetPan123:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validCloudIdentifier(t.Pan123ClientID) || !validCloudSecret(t.Pan123ClientSecret, 4096) ||
			!validateS3Prefix(t.Pan123Root) {
			return ErrInvalidInput
		}
		return nil
	case TargetYandexDisk:
		if hasLegacyTargetFields(t) {
			return ErrInvalidInput
		}
		if !validCloudIdentifier(t.YandexDiskClientID) || !validCloudSecret(t.YandexDiskClientSecret, 4096) ||
			!validCloudSecret(t.YandexDiskRefreshToken, 16384) || !validateS3Prefix(t.YandexDiskRoot) {
			return ErrInvalidInput
		}
		return nil
	case TargetGitRepo:
		if hasLegacyTargetFields(t) || !validGitRepoURL(t.GitRepoURL) || !validGitRepoBranch(t.GitRepoBranch) ||
			!validGitRepoUsername(t.GitRepoUsername) || !validCloudSecret(t.GitRepoToken, 4096) ||
			!validateS3Prefix(t.GitRepoRoot) {
			return ErrInvalidInput
		}
		return nil
	default:
		return ErrInvalidInput
	}
}

type TargetInput struct {
	Kind              TargetKind `json:"kind"`
	LocalPath         string     `json:"localPath"`
	WebDAVURL         string     `json:"webdavUrl"`
	WebDAVUsername    string     `json:"webdavUsername"`
	WebDAVPassword    string     `json:"webdavPassword"`
	S3Endpoint        string     `json:"s3Endpoint"`
	S3Region          string     `json:"s3Region"`
	S3Bucket          string     `json:"s3Bucket"`
	S3Prefix          string     `json:"s3Prefix"`
	S3AccessKeyID     string     `json:"s3AccessKeyId"`
	S3SecretAccessKey string     `json:"s3SecretAccessKey"`
	S3VirtualHost     bool       `json:"s3VirtualHost"`

	OneDriveClientID     string `json:"oneDriveClientId"`
	OneDriveNamespace    string `json:"oneDriveNamespace"`
	OneDriveRefreshToken string `json:"oneDriveRefreshToken"`

	OneDriveAuthID string `json:"oneDriveAuthId,omitempty"`
	GitHubGistID   string `json:"gitHubGistId"`
	GitHubToken    string `json:"gitHubToken"`
	GiteeSnippetID string `json:"giteeSnippetId"`
	GiteeToken     string `json:"giteeToken"`

	GoogleDriveClientID     string `json:"googleDriveClientId"`
	GoogleDriveClientSecret string `json:"googleDriveClientSecret"`
	GoogleDriveRefreshToken string `json:"googleDriveRefreshToken"`

	GoogleDriveAccessToken string `json:"googleDriveAccessToken"`
	GoogleDriveRoot        string `json:"googleDriveRoot"`

	AliyunDriveClientID     string `json:"aliyunDriveClientId"`
	AliyunDriveClientSecret string `json:"aliyunDriveClientSecret"`
	AliyunDriveRefreshToken string `json:"aliyunDriveRefreshToken"`
	AliyunDriveAccessToken  string `json:"aliyunDriveAccessToken"`
	AliyunDriveRoot         string `json:"aliyunDriveRoot"`
	AliyunDriveDriveType    string `json:"aliyunDriveDriveType"`

	DropboxClientID     string `json:"dropboxClientId"`
	DropboxClientSecret string `json:"dropboxClientSecret"`
	DropboxRefreshToken string `json:"dropboxRefreshToken"`
	DropboxAccessToken  string `json:"dropboxAccessToken"`
	DropboxRoot         string `json:"dropboxRoot"`

	Pan123ClientID     string `json:"pan123ClientId"`
	Pan123ClientSecret string `json:"pan123ClientSecret"`
	Pan123Root         string `json:"pan123Root"`

	YandexDiskClientID     string `json:"yandexDiskClientId"`
	YandexDiskClientSecret string `json:"yandexDiskClientSecret"`
	YandexDiskRefreshToken string `json:"yandexDiskRefreshToken"`
	YandexDiskAccessToken  string `json:"yandexDiskAccessToken"`
	YandexDiskRoot         string `json:"yandexDiskRoot"`

	GitRepoURL          string `json:"gitRepoUrl,omitempty"`
	GitRepoBranch       string `json:"gitRepoBranch,omitempty"`
	GitRepoUsername     string `json:"gitRepoUsername,omitempty"`
	GitRepoToken        string `json:"gitRepoToken,omitempty"`
	GitRepoRoot         string `json:"gitRepoRoot,omitempty"`
	YandexDiskAppFolder bool   `json:"yandexDiskAppFolder,omitempty"`
}

type ConfigureInput struct {
	DeviceName         string      `json:"deviceName,omitempty"`
	Target             TargetInput `json:"target"`
	Mode               BackupMode  `json:"mode,omitempty"`
	IncludeCredentials bool        `json:"includeCredentials"`
	AutoBackup         bool        `json:"autoBackup"`

	BackupDisabled    *bool      `json:"backupDisabled,omitempty"`
	IntervalMinutes   int        `json:"intervalMinutes"`
	Retention         *Retention `json:"retention,omitempty"`
	NotifyOnFailure   *bool      `json:"notifyOnFailure,omitempty"`
	AutoDrill         *bool      `json:"autoDrill,omitempty"`
	DrillIntervalDays *int       `json:"drillIntervalDays,omitempty"`
	RecoveryKey       string     `json:"recoveryKey"`

	Password string `json:"password,omitempty"`
}

func normalizeS3Prefix(prefix string) string {
	return strings.Trim(strings.TrimSpace(prefix), "/")
}

func normalizeTargetInput(in TargetInput) TargetInput {
	switch in.Kind {
	case TargetLocal:
		in.LocalPath = strings.TrimSpace(in.LocalPath)
		if in.LocalPath != "" {
			in.LocalPath = filepath.Clean(in.LocalPath)
		}
		return in
	case TargetWebDAV:
		in.WebDAVURL = strings.TrimRight(strings.TrimSpace(in.WebDAVURL), "/")
		in.WebDAVUsername = strings.TrimSpace(in.WebDAVUsername)
		return in
	case TargetS3:
		in.S3Endpoint = strings.TrimRight(strings.TrimSpace(in.S3Endpoint), "/")
		in.S3Region = strings.TrimSpace(in.S3Region)
		in.S3Bucket = strings.TrimSpace(in.S3Bucket)
		in.S3Prefix = normalizeS3Prefix(in.S3Prefix)
		in.S3AccessKeyID = strings.TrimSpace(in.S3AccessKeyID)
		return in
	case TargetOneDrive:
		in.OneDriveClientID = strings.TrimSpace(in.OneDriveClientID)
		in.OneDriveNamespace = normalizeOneDriveNamespace(in.OneDriveNamespace)
		in.OneDriveRefreshToken = strings.TrimSpace(in.OneDriveRefreshToken)
		in.OneDriveAuthID = strings.TrimSpace(in.OneDriveAuthID)
		return in
	case TargetGitHubGist:
		in.GitHubGistID = strings.TrimSpace(in.GitHubGistID)
		in.GitHubToken = strings.TrimSpace(in.GitHubToken)
		return in
	case TargetGiteeSnippet:
		in.GiteeSnippetID = strings.TrimSpace(in.GiteeSnippetID)
		in.GiteeToken = strings.TrimSpace(in.GiteeToken)
		return in
	case TargetGoogleDrive:
		in.GoogleDriveClientID = strings.TrimSpace(in.GoogleDriveClientID)
		in.GoogleDriveClientSecret = strings.TrimSpace(in.GoogleDriveClientSecret)
		in.GoogleDriveRefreshToken = strings.TrimSpace(in.GoogleDriveRefreshToken)
		in.GoogleDriveAccessToken = strings.TrimSpace(in.GoogleDriveAccessToken)
		in.GoogleDriveRoot = normalizeS3Prefix(in.GoogleDriveRoot)
		return in
	case TargetAliyunDrive:
		in.AliyunDriveClientID = strings.TrimSpace(in.AliyunDriveClientID)
		in.AliyunDriveClientSecret = strings.TrimSpace(in.AliyunDriveClientSecret)
		in.AliyunDriveRefreshToken = strings.TrimSpace(in.AliyunDriveRefreshToken)
		in.AliyunDriveAccessToken = strings.TrimSpace(in.AliyunDriveAccessToken)
		in.AliyunDriveRoot = normalizeS3Prefix(in.AliyunDriveRoot)
		in.AliyunDriveDriveType = normalizeAliyunDriveType(in.AliyunDriveDriveType)
		return in
	case TargetDropbox:
		in.DropboxClientID = strings.TrimSpace(in.DropboxClientID)
		in.DropboxClientSecret = strings.TrimSpace(in.DropboxClientSecret)
		in.DropboxRefreshToken = strings.TrimSpace(in.DropboxRefreshToken)
		in.DropboxAccessToken = strings.TrimSpace(in.DropboxAccessToken)
		in.DropboxRoot = normalizeS3Prefix(in.DropboxRoot)
		return in
	case TargetPan123:
		in.Pan123ClientID = strings.TrimSpace(in.Pan123ClientID)
		in.Pan123ClientSecret = strings.TrimSpace(in.Pan123ClientSecret)
		in.Pan123Root = normalizeS3Prefix(in.Pan123Root)
		return in
	case TargetYandexDisk:
		in.YandexDiskClientID = strings.TrimSpace(in.YandexDiskClientID)
		in.YandexDiskClientSecret = strings.TrimSpace(in.YandexDiskClientSecret)
		in.YandexDiskRefreshToken = strings.TrimSpace(in.YandexDiskRefreshToken)
		in.YandexDiskAccessToken = strings.TrimSpace(in.YandexDiskAccessToken)
		in.YandexDiskRoot = normalizeS3Prefix(in.YandexDiskRoot)
		return in
	case TargetGitRepo:
		in.GitRepoURL = normalizeGitRepoURL(in.GitRepoURL)
		in.GitRepoBranch = normalizeGitRepoBranch(in.GitRepoBranch)
		in.GitRepoUsername = normalizeGitRepoUsername(in.GitRepoUsername)
		in.GitRepoToken = strings.TrimSpace(in.GitRepoToken)
		in.GitRepoRoot = normalizeS3Prefix(in.GitRepoRoot)
		return in
	default:
		return in
	}
}

func validateConfigureFields(in ConfigureInput) error {
	if len(in.RecoveryKey) > 512 {
		return ErrInvalidInput
	}

	if len(in.Password) > passwordMaxOpenBytes {
		return ErrInvalidInput
	}
	if err := validateDeviceName(strings.TrimSpace(in.DeviceName)); err != nil {
		return err
	}
	if err := validateBackupMode(in.Mode); err != nil {
		return err
	}
	if err := validateDuration(in.IntervalMinutes); err != nil {
		return ErrInvalidInput
	}
	if in.Retention != nil {
		if err := in.Retention.Validate(); err != nil {
			return err
		}
	}
	if in.DrillIntervalDays != nil {
		if err := validateDrillIntervalDays(*in.DrillIntervalDays); err != nil {
			return err
		}
	}
	return nil
}

func validateDrillIntervalDays(days int) error {
	if days < MinDrillIntervalDays || days > MaxDrillIntervalDays {
		return ErrInvalidInput
	}
	return nil
}

func effectiveDrillIntervalDays(cfg Config) int {
	if cfg.DrillIntervalDays <= 0 {
		return DefaultDrillIntervalDays
	}
	return cfg.DrillIntervalDays
}

func validateConfigureInput(in ConfigureInput) error {
	if err := validateConfigureFields(in); err != nil {
		return err
	}
	input := normalizeTargetInput(in.Target)
	return validateTarget(TargetConfig{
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
		YandexDiskAppFolder:     input.YandexDiskAppFolder,
		GitRepoURL:              input.GitRepoURL,
		GitRepoBranch:           input.GitRepoBranch,
		GitRepoUsername:         input.GitRepoUsername,
		GitRepoToken:            input.GitRepoToken,
		GitRepoRoot:             input.GitRepoRoot,
	})
}

type SnapshotCounts struct {
	Hosts         int `json:"hosts"`
	Groups        int `json:"groups"`
	Credentials   int `json:"credentials"`
	Snippets      int `json:"snippets"`
	SnippetGroups int `json:"snippetGroups"`
	Proxies       int `json:"proxies"`
	PromptRules   int `json:"promptRules"`
}

func countsFromAssets(assets assetdata.Snapshot) SnapshotCounts {
	return SnapshotCounts{
		Hosts:         len(assets.Hosts),
		Groups:        len(assets.Groups),
		Credentials:   len(assets.Credentials),
		Snippets:      len(assets.Snippets),
		SnippetGroups: len(assets.SnippetGroups),
		Proxies:       len(assets.Proxies),
		PromptRules:   len(assets.CredentialPromptRules),
	}
}

type PayloadRef struct {
	Object string `json:"object"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Manifest struct {
	Format     string    `json:"format"`
	Version    int       `json:"version"`
	SnapshotID string    `json:"snapshotId"`
	CreatedAt  time.Time `json:"createdAt"`

	Generation uint64 `json:"generation,omitempty"`

	DeviceName         string         `json:"deviceName,omitempty"`
	Kind               SnapshotKind   `json:"kind"`
	AppVersion         string         `json:"appVersion"`
	PayloadSchema      int            `json:"payloadSchema"`
	IncludeCredentials bool           `json:"includeCredentials"`
	Counts             SnapshotCounts `json:"counts"`
	Preferences        []string       `json:"preferences"`
	Payload            PayloadRef     `json:"payload"`
}

type Payload struct {
	Format             string             `json:"format"`
	Version            int                `json:"version"`
	CreatedAt          time.Time          `json:"createdAt"`
	AppVersion         string             `json:"appVersion"`
	IncludeCredentials bool               `json:"includeCredentials"`
	Assets             assetdata.Snapshot `json:"assets"`
	Preferences        map[string]string  `json:"preferences,omitempty"`
}

func validPrefKey(key string) bool {
	if len(key) < len("qterm.") || len(key) > 128 || !strings.HasPrefix(key, "qterm.") {
		return false
	}
	return !strings.ContainsAny(key, "/\\\x00")
}

func validateManifest(m *Manifest, expectedID string) error {
	if m.Format != "qterm-backup-manifest" || m.Version != ManifestVersion {
		return ErrUnsupportedVersion
	}
	if expectedID != "" && m.SnapshotID != expectedID {
		return ErrEnvelopeAuth
	}
	if !validSnapshotID(m.SnapshotID) || m.CreatedAt.IsZero() {
		return ErrInvalidInput
	}
	switch m.Kind {
	case SnapshotManual, SnapshotScheduled, SnapshotChange, SnapshotPreUpgrade, SnapshotPreRestore:
	default:
		return ErrInvalidInput
	}
	if m.PayloadSchema != PayloadVersion {
		return ErrUnsupportedVersion
	}
	if len(m.AppVersion) > 128 || len(m.Preferences) > 32 {
		return ErrInvalidInput
	}
	if err := validateDeviceName(m.DeviceName); err != nil {
		return ErrInvalidInput
	}
	if m.Payload.Object != "snapshots/"+m.SnapshotID+".data" {
		return ErrInvalidInput
	}
	if m.Payload.Size <= 0 || m.Payload.Size > MaxSnapshotBytes || m.Payload.Size > int64(MaxSnapshotBytes) {
		return ErrInvalidInput
	}
	digest, err := hex.DecodeString(m.Payload.SHA256)
	if err != nil || len(digest) != 32 || strings.ToLower(m.Payload.SHA256) != m.Payload.SHA256 {
		return ErrInvalidInput
	}
	if m.Counts.Hosts < 0 || m.Counts.Groups < 0 || m.Counts.Credentials < 0 || m.Counts.Snippets < 0 ||
		m.Counts.SnippetGroups < 0 || m.Counts.Proxies < 0 || m.Counts.PromptRules < 0 {
		return ErrInvalidInput
	}
	seen := make(map[string]struct{}, len(m.Preferences))
	for _, key := range m.Preferences {
		if !validPrefKey(key) {
			return ErrInvalidInput
		}
		if _, ok := seen[key]; ok {
			return ErrInvalidInput
		}
		seen[key] = struct{}{}
	}
	if len(m.Preferences) > 0 && m.Preferences[0] == "" {
		return ErrInvalidInput
	}
	return nil
}

func validatePayload(p *Payload, expectedID string, expectCredentials bool) error {
	if p.Format != "qterm-backup-payload" || p.Version != PayloadVersion {
		return ErrUnsupportedVersion
	}
	if p.IncludeCredentials != expectCredentials {
		return ErrInvalidInput
	}
	if p.CreatedAt.IsZero() || len(p.AppVersion) > 128 {
		return ErrInvalidInput
	}
	if len(p.Preferences) > 32 {
		return ErrInvalidInput
	}
	for key, value := range p.Preferences {
		if !validPrefKey(key) || len(value) > MaxPreferenceValueBytes || !utf8.ValidString(value) || !json.Valid([]byte(value)) {
			return ErrInvalidInput
		}
	}
	if err := p.Assets.Validate(); err != nil {
		return fmt.Errorf("validate backup assets: %w", err)
	}
	if !expectCredentials && len(p.Assets.Credentials) != 0 {
		return ErrInvalidInput
	}
	return nil
}

type Status struct {
	Version                    int        `json:"version"`
	Configured                 bool       `json:"configured"`
	HasURK                     bool       `json:"hasUrk"`
	HasRecoveryKey             bool       `json:"hasRecoveryKey"`
	TargetKind                 TargetKind `json:"targetKind"`
	Mode                       BackupMode `json:"mode,omitempty"`
	DeviceName                 string     `json:"deviceName,omitempty"`
	LocalPath                  string     `json:"localPath"`
	WebDAVURL                  string     `json:"webdavUrl"`
	WebDAVUsername             string     `json:"webdavUsername"`
	WebDAVPasswordConfigured   bool       `json:"webdavPasswordConfigured"`
	S3Endpoint                 string     `json:"s3Endpoint"`
	S3Region                   string     `json:"s3Region"`
	S3Bucket                   string     `json:"s3Bucket"`
	S3Prefix                   string     `json:"s3Prefix"`
	S3AccessKeyID              string     `json:"s3AccessKeyId"`
	S3SecretConfigured         bool       `json:"s3SecretConfigured"`
	S3VirtualHost              bool       `json:"s3VirtualHost"`
	OneDriveClientID           string     `json:"oneDriveClientId,omitempty"`
	OneDriveNamespace          string     `json:"oneDriveNamespace,omitempty"`
	OneDriveTokenConfigured    bool       `json:"oneDriveTokenConfigured"`
	GitHubGistID               string     `json:"gitHubGistId,omitempty"`
	GitHubTokenConfigured      bool       `json:"gitHubTokenConfigured"`
	GiteeSnippetID             string     `json:"giteeSnippetId,omitempty"`
	GiteeTokenConfigured       bool       `json:"giteeTokenConfigured"`
	GoogleDriveClientID        string     `json:"googleDriveClientId,omitempty"`
	GoogleDriveRoot            string     `json:"googleDriveRoot,omitempty"`
	GoogleDriveTokenConfigured bool       `json:"googleDriveTokenConfigured"`
	AliyunDriveClientID        string     `json:"aliyunDriveClientId,omitempty"`
	AliyunDriveRoot            string     `json:"aliyunDriveRoot,omitempty"`
	AliyunDriveDriveType       string     `json:"aliyunDriveDriveType,omitempty"`
	AliyunDriveTokenConfigured bool       `json:"aliyunDriveTokenConfigured"`
	DropboxClientID            string     `json:"dropboxClientId,omitempty"`
	DropboxRoot                string     `json:"dropboxRoot,omitempty"`
	DropboxTokenConfigured     bool       `json:"dropboxTokenConfigured"`
	Pan123ClientID             string     `json:"pan123ClientId,omitempty"`
	Pan123Root                 string     `json:"pan123Root,omitempty"`
	Pan123TokenConfigured      bool       `json:"pan123TokenConfigured"`
	YandexDiskClientID         string     `json:"yandexDiskClientId,omitempty"`
	YandexDiskRoot             string     `json:"yandexDiskRoot,omitempty"`
	YandexDiskAppFolder        bool       `json:"yandexDiskAppFolder,omitempty"`
	YandexDiskTokenConfigured  bool       `json:"yandexDiskTokenConfigured"`
	GitRepoURL                 string     `json:"gitRepoUrl,omitempty"`
	GitRepoBranch              string     `json:"gitRepoBranch,omitempty"`
	GitRepoUsername            string     `json:"gitRepoUsername,omitempty"`
	GitRepoRoot                string     `json:"gitRepoRoot,omitempty"`
	GitRepoTokenConfigured     bool       `json:"gitRepoTokenConfigured,omitempty"`
	SecureTransport            bool       `json:"secureTransport"`
	IncludeCredentials         bool       `json:"includeCredentials"`
	AutoBackup                 bool       `json:"autoBackup"`
	BackupDisabled             bool       `json:"backupDisabled,omitempty"`
	IntervalMinutes            int        `json:"intervalMinutes"`
	Retention                  Retention  `json:"retention"`
	LastSuccessAt              *time.Time `json:"lastSuccessAt,omitempty"`
	LastAttemptAt              *time.Time `json:"lastAttemptAt,omitempty"`
	LastErrorCode              string     `json:"lastErrorCode,omitempty"`
	LastErrorKey               string     `json:"lastErrorKey,omitempty"`
	ConsecutiveFailures        int        `json:"consecutiveFailures"`
	NotifyOnFailure            bool       `json:"notifyOnFailure"`
	NextRetryAt                *time.Time `json:"nextRetryAt,omitempty"`
	AutoDrill                  bool       `json:"autoDrill"`
	DrillIntervalDays          int        `json:"drillIntervalDays"`
	DrillFailures              int        `json:"drillFailures"`
	NextDrillAt                *time.Time `json:"nextDrillAt,omitempty"`
	LastDrillAt                *time.Time `json:"lastDrillAt,omitempty"`
	LastDrillErrorCode         string     `json:"lastDrillErrorCode,omitempty"`
	LastDrillErrorKey          string     `json:"lastDrillErrorKey,omitempty"`
	HasPassword                bool       `json:"hasPassword"`
	KeyRotationPending         bool       `json:"keyRotationPending"`
	KeyRotationCleanupPending  bool       `json:"keyRotationCleanupPending"`
}

type ConfigureResult struct {
	Status      Status `json:"status"`
	RecoveryKey string `json:"recoveryKey,omitempty"`
	Recovered   bool   `json:"recovered"`
}

type RecoveryKeyResult struct {
	Status      Status `json:"status"`
	RecoveryKey string `json:"recoveryKey"`
}

type RotateURKInput struct {
	Password       string `json:"password,omitempty"`
	RemovePassword bool   `json:"removePassword,omitempty"`
}

type RotateURKResult struct {
	Status                   Status `json:"status"`
	RecoveryKey              string `json:"recoveryKey"`
	RotatedSnapshots         int    `json:"rotatedSnapshots"`
	RotatedRollbackSnapshots int    `json:"rotatedRollbackSnapshots"`
	CleanupPending           bool   `json:"cleanupPending"`
}

type RunResult struct {
	SnapshotID         string         `json:"snapshotId"`
	CreatedAt          time.Time      `json:"createdAt"`
	SizeBytes          int64          `json:"sizeBytes"`
	Pruned             int            `json:"pruned"`
	Counts             SnapshotCounts `json:"counts"`
	IncludeCredentials bool           `json:"includeCredentials"`
	Trigger            SnapshotKind   `json:"trigger"`
}

type SnapshotInfo struct {
	SnapshotID         string         `json:"snapshotId"`
	CreatedAt          time.Time      `json:"createdAt"`
	Generation         uint64         `json:"generation,omitempty"`
	DeviceName         string         `json:"deviceName,omitempty"`
	Kind               SnapshotKind   `json:"kind"`
	AppVersion         string         `json:"appVersion"`
	IncludeCredentials bool           `json:"includeCredentials"`
	Counts             SnapshotCounts `json:"counts"`
	SizeBytes          int64          `json:"sizeBytes"`
	Source             string         `json:"source"`
}

type SnapshotList struct {
	Remote   []SnapshotInfo `json:"remote"`
	Rollback []SnapshotInfo `json:"rollback"`
}

type RestoreResult struct {
	SnapshotID         string    `json:"snapshotId"`
	RestoredAt         time.Time `json:"restoredAt"`
	RollbackSnapshotID string    `json:"rollbackSnapshotId"`
	IncludeCredentials bool      `json:"includeCredentials"`
}

type RestoreDrillResult struct {
	VerifiedAt         time.Time      `json:"verifiedAt"`
	SnapshotID         string         `json:"snapshotId"`
	SnapshotCreatedAt  time.Time      `json:"snapshotCreatedAt"`
	SizeBytes          int64          `json:"sizeBytes"`
	Counts             SnapshotCounts `json:"counts"`
	IncludeCredentials bool           `json:"includeCredentials"`
	AppVersion         string         `json:"appVersion"`
	ObjectsVerified    int            `json:"objectsVerified"`
}

var (
	ErrInvalidInput = errors.New("invalid backup input")

	ErrNotConfigured = errors.New("backup not configured")

	ErrBackupDisabled = errors.New("backup disabled")

	ErrURKMissing = errors.New("backup root key missing")

	ErrRecoveryUnavailable = errors.New("backup recovery key unavailable")

	ErrBusy = errors.New("backup operation in progress")

	ErrObjectNotFound = errors.New("backup object not found")

	ErrSnapshotNotFound = errors.New("backup snapshot not found")

	ErrPayloadTooLarge = errors.New("backup payload too large")

	ErrRollbackDetected = errors.New("backup rollback detected")
)

var (
	ErrTargetAuth = errors.New("backup target authentication failed")

	ErrTargetRejected = errors.New("backup target rejected request")

	ErrTargetTransport = errors.New("backup target transport failed")

	ErrTargetCapacity = errors.New("backup target capacity exceeded")

	ErrTargetConcurrentUpdate = errors.New("backup target changed concurrently")

	ErrSyncTargetUnsupported = errors.New("backup target does not support sync")
)
