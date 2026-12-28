package e2esync

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"changeme/internal/assetdata"
	"changeme/internal/backup"
)

const (
	Version = 1

	MaxRecordBytes = 32 << 20

	MaxDeviceNameBytes = 64

	InviteTTL = 15 * time.Minute
)

const (
	collectionHost       = "host"
	collectionGroup      = "group"
	collectionSnippet    = "snippet"
	collectionSnippetGrp = "snippetGroup"
	collectionCredential = "credential"
	collectionProxy      = "proxy"
	collectionPromptRule = "promptRule"
	collectionPreference = "preference"
	collectionAIContext  = "aiContext"
	collectionAIRules    = "aiRules"
	collectionKnownHost  = "knownHost"
)

const (
	SyncScopeHosts = "hosts"

	SyncScopeGroups = "groups"

	SyncScopeSnippets = "snippets"

	SyncScopeProxies = "proxies"

	SyncScopePromptRules = "promptRules"

	SyncScopePreferences = "preferences"

	SyncScopeAI = "ai"

	SyncScopeKnownHosts = "knownHosts"
)

var allSyncScopeKeys = []string{
	SyncScopeHosts,
	SyncScopeGroups,
	SyncScopeSnippets,
	SyncScopeProxies,
	SyncScopePromptRules,
	SyncScopePreferences,
	SyncScopeAI,
	SyncScopeKnownHosts,
}

func AllSyncScope() []string {
	return append([]string(nil), allSyncScopeKeys...)
}

func validSyncScopeKey(key string) bool {
	for _, candidate := range allSyncScopeKeys {
		if key == candidate {
			return true
		}
	}
	return false
}

func normalizeSyncScope(scope []string, allowEmpty bool) ([]string, error) {
	if scope == nil {
		return AllSyncScope(), nil
	}
	seen := make(map[string]struct{}, len(scope))
	for _, key := range scope {
		if !validSyncScopeKey(key) {
			return nil, ErrInvalidInput
		}
		seen[key] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for _, key := range allSyncScopeKeys {
		if _, ok := seen[key]; ok {
			out = append(out, key)
		}
	}
	if len(out) == 0 && !allowEmpty {
		return nil, ErrInvalidInput
	}
	return out, nil
}

type syncScopeSelection struct {
	collections map[string]struct{}
	hosts       bool
	groups      bool
	snippets    bool
	proxies     bool
	promptRules bool
	preferences bool
	ai          bool
	knownHosts  bool
	credentials bool
	allAssets   bool
}

func resolveSyncScope(scope []string, includeCredentials bool) (syncScopeSelection, error) {
	normalized, err := normalizeSyncScope(scope, includeCredentials)
	if err != nil {
		return syncScopeSelection{}, err
	}
	selection := syncScopeSelection{
		collections: make(map[string]struct{}),
		credentials: includeCredentials,
	}
	for _, key := range normalized {
		switch key {
		case SyncScopeHosts:
			selection.hosts = true
			selection.collections[collectionHost] = struct{}{}
		case SyncScopeGroups:
			selection.groups = true
			selection.collections[collectionGroup] = struct{}{}
		case SyncScopeSnippets:
			selection.snippets = true
			selection.collections[collectionSnippet] = struct{}{}
			selection.collections[collectionSnippetGrp] = struct{}{}
		case SyncScopeProxies:
			selection.proxies = true
			selection.collections[collectionProxy] = struct{}{}
		case SyncScopePromptRules:
			selection.promptRules = true
			selection.collections[collectionPromptRule] = struct{}{}
		case SyncScopePreferences:
			selection.preferences = true
			selection.collections[collectionPreference] = struct{}{}
		case SyncScopeAI:
			selection.ai = true
			selection.collections[collectionAIContext] = struct{}{}
			selection.collections[collectionAIRules] = struct{}{}
		case SyncScopeKnownHosts:
			selection.knownHosts = true
			selection.collections[collectionKnownHost] = struct{}{}
		}
	}
	if includeCredentials {
		selection.collections[collectionCredential] = struct{}{}
	}
	selection.allAssets = selection.hosts && selection.groups && selection.snippets &&
		selection.proxies && selection.promptRules
	return selection, nil
}

func (s syncScopeSelection) hasCollection(collection string) bool {
	_, ok := s.collections[collection]
	return ok
}

func (s syncScopeSelection) anyAssetCategory() bool {
	return s.hosts || s.groups || s.snippets || s.proxies || s.promptRules
}

func (s syncScopeSelection) preferenceKeys() []string {
	keys := make([]string, 0, 3)
	if s.preferences {
		keys = append(keys, backup.SyncableSettingsPreferenceKey)
	}
	if s.ai {
		keys = append(keys, backup.SyncableAIContextPreferenceKey, backup.SyncableAIRulesPreferenceKey)
	}
	return keys
}

var validCollections = map[string]struct{}{
	collectionHost:       {},
	collectionGroup:      {},
	collectionSnippet:    {},
	collectionSnippetGrp: {},
	collectionCredential: {},
	collectionProxy:      {},
	collectionPromptRule: {},
	collectionPreference: {},
	collectionAIContext:  {},
	collectionAIRules:    {},
	collectionKnownHost:  {},
}

type StateSnapshot struct {
	Assets      assetdata.Snapshot
	Preferences map[string]string
	KnownHosts  []string
}

type Config struct {
	Version            int        `json:"version"`
	Enabled            bool       `json:"enabled"`
	IncludeCredentials bool       `json:"includeCredentials"`
	AutoSync           bool       `json:"autoSync"`
	Scope              []string   `json:"scope"`
	DeviceName         string     `json:"deviceName"`
	TargetFingerprint  string     `json:"targetFingerprint"`
	TargetKind         string     `json:"targetKind"`
	LastSyncAt         *time.Time `json:"lastSyncAt,omitempty"`
	LastAttemptAt      *time.Time `json:"lastAttemptAt,omitempty"`
	LastErrorCode      string     `json:"lastErrorCode,omitempty"`
	LastErrorKey       string     `json:"lastErrorKey,omitempty"`
}

type ConfigureInput struct {
	Enabled            bool     `json:"enabled"`
	IncludeCredentials bool     `json:"includeCredentials"`
	AutoSync           bool     `json:"autoSync"`
	Scope              []string `json:"scope,omitempty"`
	DeviceName         string   `json:"deviceName"`
}

type DeviceInfo struct {
	DeviceID   string `json:"deviceId"`
	Name       string `json:"name"`
	Self       bool   `json:"self"`
	Revoked    bool   `json:"revoked"`
	ApprovedBy string `json:"approvedBy"`
	CreatedAt  string `json:"createdAt"`
	RevokedAt  string `json:"revokedAt,omitempty"`
	RevokedBy  string `json:"revokedBy,omitempty"`
}

type Status struct {
	Version            int          `json:"version"`
	Configured         bool         `json:"configured"`
	Enabled            bool         `json:"enabled"`
	TargetConfigured   bool         `json:"targetConfigured"`
	TargetKind         string       `json:"targetKind,omitempty"`
	TargetMismatch     bool         `json:"targetMismatch"`
	TargetUnsupported  bool         `json:"targetUnsupported"`
	DeviceID           string       `json:"deviceId,omitempty"`
	DeviceName         string       `json:"deviceName,omitempty"`
	IncludeCredentials bool         `json:"includeCredentials"`
	AutoSync           bool         `json:"autoSync"`
	Scope              []string     `json:"scope"`
	DeviceRevoked      bool         `json:"deviceRevoked"`
	Devices            []DeviceInfo `json:"devices"`
	LastSyncAt         *time.Time   `json:"lastSyncAt,omitempty"`
	LastAttemptAt      *time.Time   `json:"lastAttemptAt,omitempty"`
	LastErrorCode      string       `json:"lastErrorCode,omitempty"`
	LastErrorKey       string       `json:"lastErrorKey,omitempty"`
	PendingOutbox      int          `json:"pendingOutbox"`
	ConflictCount      int          `json:"conflictCount"`
}

type SyncResult struct {
	SyncedAt  time.Time `json:"syncedAt"`
	Pushed    int       `json:"pushed"`
	Pulled    int       `json:"pulled"`
	Applied   bool      `json:"applied"`
	Pending   int       `json:"pending"`
	Conflicts int       `json:"conflicts"`
}

type ConflictInfo struct {
	ID         string    `json:"id"`
	Collection string    `json:"collection"`
	Label      string    `json:"label"`
	DeviceID   string    `json:"deviceId"`
	DeviceName string    `json:"deviceName"`
	At         time.Time `json:"at"`
}

type Invite struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func validCollection(collection string) bool {
	_, ok := validCollections[collection]
	return ok
}

func recordHash(collection, recordID string) string {
	digest := sha256.Sum256([]byte(recordEnvelopeVersion + "\x00" + collection + "\x00" + recordID))
	return hex.EncodeToString(digest[:])
}

func recordKey(collection, recordID string) string {
	return fmt.Sprintf("%s:%d:%s", collection, len(recordID), recordID)
}

func validRecordID(id string) bool {
	if id == "" || len(id) > 1024 || !utf8.ValidString(id) || strings.ContainsRune(id, '\x00') {
		return false
	}
	return true
}

func validDeviceName(name string) bool {
	if name == "" || len(name) > MaxDeviceNameBytes || !utf8.ValidString(name) || strings.TrimSpace(name) != name {
		return false
	}
	for _, r := range name {
		if r == '\x00' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func normalizeDeviceName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		trimmed = "Device"
	}
	if !validDeviceName(trimmed) {
		return "", ErrInvalidInput
	}
	return trimmed, nil
}

func validateTargetKind(kind string) error {
	switch kind {
	case string(backup.TargetLocal), string(backup.TargetWebDAV), string(backup.TargetS3),
		string(backup.TargetOneDrive), string(backup.TargetGitHubGist), string(backup.TargetGiteeSnippet),
		string(backup.TargetGoogleDrive), string(backup.TargetAliyunDrive), string(backup.TargetDropbox),
		string(backup.TargetPan123), string(backup.TargetYandexDisk), string(backup.TargetGitRepo):
		return nil
	default:
		return ErrInvalidInput
	}
}

func validateConfig(cfg *Config) error {
	if cfg.Version == 0 {
		cfg.Version = Version
	}
	if cfg.Version != Version {
		return ErrIntegrity
	}
	if !validDeviceName(cfg.DeviceName) || !isLowerHex(cfg.TargetFingerprint, 64) {
		return ErrIntegrity
	}
	if err := validateTargetKind(cfg.TargetKind); err != nil {
		return ErrIntegrity
	}
	if cfg.Scope == nil {

		cfg.Scope = AllSyncScope()
	} else {
		normalized, err := normalizeSyncScope(cfg.Scope, cfg.IncludeCredentials)
		if err != nil {
			return ErrIntegrity
		}
		cfg.Scope = normalized
	}
	if len(cfg.LastErrorCode) > 64 || len(cfg.LastErrorKey) > 160 {
		return ErrIntegrity
	}
	return nil
}

func targetFingerprint(target backup.TargetConfig) string {
	return backup.TargetFingerprint(target)
}

func isLowerHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func isValidDeviceID(id string) bool {
	return isLowerHex(id, 16)
}
