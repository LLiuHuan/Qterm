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

	MaxManifestBytes = 1 << 20

	MaxSnapshotBytes = 256 << 20

	MaxPreferenceValueBytes = 16 << 20
)

type TargetKind string

const (
	TargetLocal TargetKind = "local"

	TargetWebDAV TargetKind = "webdav"

	TargetS3 TargetKind = "s3"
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
	SnapshotManual     SnapshotKind = "manual"
	SnapshotScheduled  SnapshotKind = "scheduled"
	SnapshotPreRestore SnapshotKind = "pre-restore"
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
}

type Config struct {
	Version             int          `json:"version"`
	Target              TargetConfig `json:"target"`
	Mode                BackupMode   `json:"mode,omitempty"`
	IncludeCredentials  bool         `json:"includeCredentials"`
	AutoBackup          bool         `json:"autoBackup"`
	IntervalMinutes     int          `json:"intervalMinutes"`
	Retention           Retention    `json:"retention"`
	LastSuccessAt       *time.Time   `json:"lastSuccessAt,omitempty"`
	LastAttemptAt       *time.Time   `json:"lastAttemptAt,omitempty"`
	LastErrorCode       string       `json:"lastErrorCode,omitempty"`
	LastErrorKey        string       `json:"lastErrorKey,omitempty"`
	ConsecutiveFailures int          `json:"consecutiveFailures"`
	NotifyOnFailure     bool         `json:"notifyOnFailure"`
	LastDrillAt         *time.Time   `json:"lastDrillAt,omitempty"`
	LastDrillErrorCode  string       `json:"lastDrillErrorCode,omitempty"`
	LastDrillErrorKey   string       `json:"lastDrillErrorKey,omitempty"`
}

func normalizeConfig(cfg *Config) {
	if cfg.Version == 0 {
		cfg.Version = ConfigVersion
	}
	cfg.Mode = normalizeBackupMode(cfg.Mode)
	if cfg.IntervalMinutes == 0 {
		cfg.IntervalMinutes = DefaultIntervalMinutes
	}
	if cfg.ConsecutiveFailures < 0 {
		cfg.ConsecutiveFailures = 0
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
	if len(c.LastErrorCode) > 64 || len(c.LastErrorKey) > 160 {
		return ErrInvalidInput
	}
	if len(c.LastDrillErrorCode) > 64 || len(c.LastDrillErrorKey) > 160 {
		return ErrInvalidInput
	}
	return validateTarget(c.Target)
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
	if t.LocalPath != "" || t.WebDAVURL != "" || t.WebDAVUsername != "" || t.WebDAVPassword != "" {
		return ErrInvalidInput
	}
	return nil
}

func validateTarget(t TargetConfig) error {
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
}

type ConfigureInput struct {
	Target             TargetInput `json:"target"`
	Mode               BackupMode  `json:"mode,omitempty"`
	IncludeCredentials bool        `json:"includeCredentials"`
	AutoBackup         bool        `json:"autoBackup"`
	IntervalMinutes    int         `json:"intervalMinutes"`
	Retention          *Retention  `json:"retention,omitempty"`
	NotifyOnFailure    *bool       `json:"notifyOnFailure,omitempty"`
	RecoveryKey        string      `json:"recoveryKey"`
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
	default:
		return in
	}
}

func validateConfigureFields(in ConfigureInput) error {
	if len(in.RecoveryKey) > 512 {
		return ErrInvalidInput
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
	return nil
}

func validateConfigureInput(in ConfigureInput) error {
	if err := validateConfigureFields(in); err != nil {
		return err
	}
	input := normalizeTargetInput(in.Target)
	return validateTarget(TargetConfig{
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

	Generation         uint64         `json:"generation,omitempty"`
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
	case SnapshotManual, SnapshotScheduled, SnapshotPreRestore:
	default:
		return ErrInvalidInput
	}
	if m.PayloadSchema != PayloadVersion {
		return ErrUnsupportedVersion
	}
	if len(m.AppVersion) > 128 || len(m.Preferences) > 32 {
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
	Version                  int        `json:"version"`
	Configured               bool       `json:"configured"`
	HasURK                   bool       `json:"hasUrk"`
	HasRecoveryKey           bool       `json:"hasRecoveryKey"`
	TargetKind               TargetKind `json:"targetKind"`
	Mode                     BackupMode `json:"mode,omitempty"`
	LocalPath                string     `json:"localPath"`
	WebDAVURL                string     `json:"webdavUrl"`
	WebDAVUsername           string     `json:"webdavUsername"`
	WebDAVPasswordConfigured bool       `json:"webdavPasswordConfigured"`
	S3Endpoint               string     `json:"s3Endpoint"`
	S3Region                 string     `json:"s3Region"`
	S3Bucket                 string     `json:"s3Bucket"`
	S3Prefix                 string     `json:"s3Prefix"`
	S3AccessKeyID            string     `json:"s3AccessKeyId"`
	S3SecretConfigured       bool       `json:"s3SecretConfigured"`
	SecureTransport          bool       `json:"secureTransport"`
	IncludeCredentials       bool       `json:"includeCredentials"`
	AutoBackup               bool       `json:"autoBackup"`
	IntervalMinutes          int        `json:"intervalMinutes"`
	Retention                Retention  `json:"retention"`
	LastSuccessAt            *time.Time `json:"lastSuccessAt,omitempty"`
	LastAttemptAt            *time.Time `json:"lastAttemptAt,omitempty"`
	LastErrorCode            string     `json:"lastErrorCode,omitempty"`
	LastErrorKey             string     `json:"lastErrorKey,omitempty"`
	ConsecutiveFailures      int        `json:"consecutiveFailures"`
	NotifyOnFailure          bool       `json:"notifyOnFailure"`
	NextRetryAt              *time.Time `json:"nextRetryAt,omitempty"`
	LastDrillAt              *time.Time `json:"lastDrillAt,omitempty"`
	LastDrillErrorCode       string     `json:"lastDrillErrorCode,omitempty"`
	LastDrillErrorKey        string     `json:"lastDrillErrorKey,omitempty"`
}

type ConfigureResult struct {
	Status      Status `json:"status"`
	RecoveryKey string `json:"recoveryKey,omitempty"`
	Recovered   bool   `json:"recovered"`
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
)
