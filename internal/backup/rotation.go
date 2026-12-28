package backup

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	keyRotationJournalFileName = "key-rotation.qbc"
	formatKeyringRotation      = "qterm-backup-key-rotation"
	labelKeyRotationLocal      = "qterm/backup/v1/key-rotation/local"
	aadKeyRotationLocal        = "qterm/backup/v1/aad/key-rotation/local"

	keyRotationModeRewrap = "rewrap"
	keyRotationModeURK    = "urk"

	keyRotationPhasePrepared = "prepared"

	keyRotationPhaseCleanup = "cleanup"

	keyringStateOld     = "old"
	keyringStateNew     = "new"
	keyringStateUnknown = "unknown"
)

type keyRotationCopy struct {
	OldID      string       `json:"oldId"`
	NewID      string       `json:"newId"`
	Generation uint64       `json:"generation,omitempty"`
	Kind       SnapshotKind `json:"kind,omitempty"`
}

type keyRotationJournal struct {
	Format             string            `json:"format"`
	Version            int               `json:"version"`
	Mode               string            `json:"mode"`
	Phase              string            `json:"phase"`
	StartedAt          time.Time         `json:"startedAt"`
	TargetFingerprint  string            `json:"targetFingerprint"`
	OldURKID           string            `json:"oldUrkId"`
	NewURKID           string            `json:"newUrkId"`
	NewURK             string            `json:"newUrk,omitempty"`
	NewRecoveryEntropy string            `json:"newRecoveryEntropy"`
	NewKeyring         string            `json:"newKeyring"`
	NewPasswordSet     bool              `json:"newPasswordSet"`
	OldKeyringSHA256   string            `json:"oldKeyringSha256"`
	NewKeyringSHA256   string            `json:"newKeyringSha256"`
	RemoteCopies       []keyRotationCopy `json:"remoteCopies,omitempty"`
	RollbackCopies     []keyRotationCopy `json:"rollbackCopies,omitempty"`
}

func (j *keyRotationJournal) validate() bool {
	if j == nil || j.Format != formatKeyringRotation || j.Version != 1 {
		return false
	}
	if j.Mode != keyRotationModeRewrap && j.Mode != keyRotationModeURK {
		return false
	}
	if j.TargetFingerprint == "" {
		return false
	}
	if j.Phase != keyRotationPhasePrepared && j.Phase != keyRotationPhaseCleanup {
		return false
	}
	if !validURKID(j.OldURKID) || !validURKID(j.NewURKID) || len(j.OldKeyringSHA256) != 64 || len(j.NewKeyringSHA256) != 64 {
		return false
	}
	if j.Mode == keyRotationModeRewrap && j.OldURKID != j.NewURKID {
		return false
	}
	if j.Mode == keyRotationModeURK && j.OldURKID == j.NewURKID {
		return false
	}
	if _, err := base64.RawStdEncoding.DecodeString(j.NewRecoveryEntropy); err != nil {
		return false
	}
	if _, err := base64.RawStdEncoding.DecodeString(j.NewKeyring); err != nil {
		return false
	}
	if j.Mode == keyRotationModeURK {
		if raw, err := base64.RawStdEncoding.DecodeString(j.NewURK); err != nil || len(raw) != URKSize {
			return false
		}
	}
	for _, list := range [][]keyRotationCopy{j.RemoteCopies, j.RollbackCopies} {
		for _, cp := range list {
			if !validSnapshotID(cp.OldID) || !validSnapshotID(cp.NewID) || cp.OldID == cp.NewID {
				return false
			}
		}
	}
	return true
}

func (m *Manager) keyRotationJournalPath() string {
	return filepath.Join(m.backupDir(), keyRotationJournalFileName)
}

func (m *Manager) readRotationJournal(dek []byte) (*keyRotationJournal, error) {
	data, err := readPrivateFile(m.keyRotationJournalPath(), maxLocalRecordBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, ErrKeyRotationPending
	}
	_, plain, err := openLocalRecord(dek, formatKeyringRotation, labelKeyRotationLocal, aadKeyRotationLocal, data, false)
	if err != nil {
		return nil, ErrKeyRotationPending
	}
	defer clear(plain)
	var j keyRotationJournal
	if err := json.Unmarshal(plain, &j); err != nil || !j.validate() {
		return nil, ErrKeyRotationPending
	}
	return &j, nil
}

func (m *Manager) writeRotationJournal(dek []byte, j *keyRotationJournal) error {
	plain, err := json.Marshal(j)
	if err != nil {
		return ErrKeyRotationPending
	}
	defer clear(plain)
	sealed, err := sealLocalRecord(dek, formatKeyringRotation, labelKeyRotationLocal, aadKeyRotationLocal, "", plain)
	if err != nil {
		return ErrKeyRotationPending
	}
	defer clear(sealed)
	return writePrivateFile(m.keyRotationJournalPath(), sealed)
}

func (m *Manager) removeRotationJournal() error {
	if err := os.Remove(m.keyRotationJournalPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (m *Manager) rotationStatus(dek []byte) (pending, cleanup bool) {
	j, err := m.readRotationJournal(dek)
	if err != nil {

		return true, false
	}
	if j == nil {
		return false, false
	}
	if j.Phase == keyRotationPhaseCleanup {
		return false, true
	}
	return true, false
}

func statusFromConfigWithPending(j *keyRotationJournal, cfg Status) Status {
	if j == nil {
		return cfg
	}
	if j.Phase == keyRotationPhaseCleanup {
		cfg.KeyRotationCleanupPending = true
	} else {
		cfg.KeyRotationPending = true
	}
	return cfg
}

func (m *Manager) statusFromConfigWithLocalFlags(dek []byte, cfg Config) Status {
	st := statusFromConfig(cfg)
	st.HasURK = fileExists(m.urkPath())
	st.HasRecoveryKey = fileExists(m.recoveryPath())
	st.HasPassword = cfg.PasswordSet
	pending, cleanup := m.rotationStatus(dek)
	st.KeyRotationPending = pending
	st.KeyRotationCleanupPending = cleanup
	return st
}

func keyringJournalState(j *keyRotationJournal, data []byte) string {
	if j == nil || len(data) == 0 {
		return keyringStateUnknown
	}
	h := SHA256Hex(data)
	if h == j.NewKeyringSHA256 {
		return keyringStateNew
	}
	if h == j.OldKeyringSHA256 {
		return keyringStateOld
	}
	newEntropy, err := base64.RawStdEncoding.DecodeString(j.NewRecoveryEntropy)
	if err != nil {
		return keyringStateUnknown
	}
	defer clear(newEntropy)
	kr, err := ParseKeyring(data)
	if err != nil {
		return keyringStateUnknown
	}
	if urk, openErr := OpenKeyring(newEntropy, kr); openErr == nil {
		clear(urk)
		return keyringStateNew
	}
	return keyringStateUnknown
}

func (m *Manager) verifyKeyringForLocalURK(dek []byte, kr *Keyring, urkID string, urk []byte) ([]byte, error) {
	if kr == nil || kr.URKID != urkID || len(urk) != URKSize {
		return nil, ErrKeyringMismatch
	}
	var recovery []byte
	fail := func(err error) ([]byte, error) {
		clear(recovery)
		return nil, err
	}
	recData, err := readPrivateFile(m.recoveryPath(), maxLocalRecordBytes)
	recoveryPresent := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(ErrRecoveryUnavailable)
	}
	if recoveryPresent {
		id, entropy, uerr := unwrapRecoveryWithDEK(dek, recData)
		if uerr != nil {
			clear(entropy)
			return fail(ErrRecoveryUnavailable)
		}
		if id == urkID {
			recovery = entropy
		} else {
			clear(entropy)
		}
	}
	recoveryUsable := len(recovery) == RecoveryEntropySize
	switch kr.Version {
	case KeyringVersionLegacy:

		if recoveryUsable {
			opened, openErr := OpenKeyring(recovery, kr)
			if openErr != nil || !bytes.Equal(opened, urk) {
				clear(opened)
				return fail(ErrKeyringMismatch)
			}
			clear(opened)
		}
	case KeyringVersionPassword:
		if err := validateKeyringV2(kr); err != nil {
			return fail(ErrKeyringMismatch)
		}
		if err := verifyKeyringURKCheck(kr, urkID, urk); err != nil {
			return fail(ErrKeyringMismatch)
		}
		if recoveryUsable {
			opened, openErr := OpenKeyring(recovery, kr)
			if openErr != nil || !bytes.Equal(opened, urk) {
				clear(opened)
				return fail(ErrKeyringMismatch)
			}
			clear(opened)
		}
	default:
		return fail(ErrUnsupportedVersion)
	}
	return recovery, nil
}

func rotationReadbackContext(ctx context.Context) (context.Context, context.CancelFunc) {
	base := ctx
	if base == nil || base.Err() != nil {

		base = context.Background()
	}
	return context.WithTimeout(base, 30*time.Second)
}

func putKeyringReadback(ctx context.Context, store Store, newData []byte, oldHash, newHash string) (state string, putErr, readErr error) {
	putErr = store.Put(ctx, keyringObject, newData)
	readCtx, cancel := rotationReadbackContext(ctx)
	defer cancel()
	data, readErr := store.Get(readCtx, keyringObject)
	if readErr != nil {
		return keyringStateUnknown, putErr, readErr
	}
	h := SHA256Hex(data)
	switch h {
	case newHash:
		return keyringStateNew, putErr, nil
	case oldHash:
		return keyringStateOld, putErr, nil
	default:
		return keyringStateUnknown, putErr, nil
	}
}

func rotationCleanupCtx() context.Context {
	return context.Background()
}

func deletionSuccess(err error) bool {
	return err == nil || errors.Is(err, ErrObjectNotFound)
}

func deleteSnapshotRefs(ctx context.Context, store Store, id string) error {
	if !validSnapshotID(id) {
		return ErrInvalidInput
	}
	manifestErr := store.Delete(ctx, "snapshots/"+id+".manifest")
	dataErr := store.Delete(ctx, "snapshots/"+id+".data")
	if !deletionSuccess(manifestErr) || !deletionSuccess(dataErr) {
		return errors.Join(manifestErr, dataErr)
	}
	return nil
}

func ensureAllManifestsReadable(ctx context.Context, store Store, infos []SnapshotInfo) error {
	entries, err := store.List(ctx, snapshotsPrefix)
	if err != nil {
		return err
	}
	readable := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		readable[info.SnapshotID] = struct{}{}
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Key, ".manifest") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(entry.Key, snapshotsPrefix), ".manifest")
		if !validSnapshotID(id) {
			continue
		}
		if _, ok := readable[id]; !ok {
			return ErrEnvelopeAuth
		}
	}
	return nil
}

func (m *Manager) cleanupRotatedOldObjects(cfg Config, store Store, j *keyRotationJournal) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	clean := true
	for _, cp := range j.RemoteCopies {
		if err := deleteSnapshotRefs(ctx, store, cp.OldID); err != nil {
			clean = false
		}
	}
	if len(j.RollbackCopies) > 0 {
		rbStore, err := m.openRollbackStore()
		if err != nil {
			return false
		}
		for _, cp := range j.RollbackCopies {
			if err := deleteSnapshotRefs(ctx, rbStore, cp.OldID); err != nil {
				clean = false
			}
		}
	}
	return clean
}

func (m *Manager) cleanupNewRotationObjects(store Store, j *keyRotationJournal) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	clean := true
	for _, cp := range j.RemoteCopies {
		if err := deleteSnapshotRefs(ctx, store, cp.NewID); err != nil {
			clean = false
		}
	}
	if len(j.RollbackCopies) > 0 {
		rbStore, err := m.openRollbackStore()
		if err != nil {
			return false
		}
		for _, cp := range j.RollbackCopies {
			if err := deleteSnapshotRefs(ctx, rbStore, cp.NewID); err != nil {
				clean = false
			}
		}
	}
	return clean
}

func (m *Manager) abortRotationLocked(dek []byte, store Store, j *keyRotationJournal) error {
	if j.Mode == keyRotationModeURK {
		if !m.cleanupNewRotationObjects(store, j) {
			return ErrKeyRotationPending
		}
	}
	if err := m.removeRotationJournal(); err != nil {
		return ErrKeyRotationPending
	}
	_ = dek
	return nil
}

func (m *Manager) finishRewrapJournalLocked(dek []byte, cfg Config, j *keyRotationJournal) error {
	entropy, err := base64.RawStdEncoding.DecodeString(j.NewRecoveryEntropy)
	if err != nil || len(entropy) != RecoveryEntropySize {
		clear(entropy)
		return ErrKeyRotationPending
	}
	defer clear(entropy)
	record, err := wrapRecoveryWithDEK(dek, j.NewURKID, entropy)
	if err != nil {
		return ErrKeyRotationPending
	}
	defer clear(record)
	if err := writePrivateFile(m.recoveryPath(), record); err != nil {
		return ErrKeyRotationPending
	}
	cfg.PasswordSet = j.NewPasswordSet
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return ErrKeyRotationPending
	}
	if err := m.removeRotationJournal(); err != nil {
		return ErrKeyRotationPending
	}
	return nil
}

func (m *Manager) finishURKJournalLocked(dek []byte, cfg Config, store Store, j *keyRotationJournal) (cleanupPending bool, err error) {
	newURK, err := base64.RawStdEncoding.DecodeString(j.NewURK)
	if err != nil || len(newURK) != URKSize {
		clear(newURK)
		return false, ErrKeyRotationPending
	}
	defer clear(newURK)
	newEntropy, err := base64.RawStdEncoding.DecodeString(j.NewRecoveryEntropy)
	if err != nil || len(newEntropy) != RecoveryEntropySize {
		clear(newEntropy)
		return false, ErrKeyRotationPending
	}
	defer clear(newEntropy)

	urkRecord, err := wrapURKWithDEK(dek, j.NewURKID, newURK)
	if err != nil {
		return false, ErrKeyRotationPending
	}
	defer clear(urkRecord)
	recRecord, err := wrapRecoveryWithDEK(dek, j.NewURKID, newEntropy)
	if err != nil {
		return false, ErrKeyRotationPending
	}
	defer clear(recRecord)

	if err := writePrivateFile(m.urkPath(), urkRecord); err != nil {
		return false, ErrKeyRotationPending
	}
	if err := writePrivateFile(m.recoveryPath(), recRecord); err != nil {
		return false, ErrKeyRotationPending
	}
	cfg.PasswordSet = j.NewPasswordSet
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return false, ErrKeyRotationPending
	}

	j.Phase = keyRotationPhaseCleanup

	_ = m.writeRotationJournal(dek, j)

	clean := m.cleanupRotatedOldObjects(cfg, store, j)
	if clean {
		if err := m.removeRotationJournal(); err == nil {
			return false, nil
		}
	}
	return true, nil
}

func (m *Manager) resolvePendingKeyOperationLocked(ctx context.Context, dek []byte) error {
	j, err := m.readRotationJournal(dek)
	if err != nil {
		return ErrKeyRotationPending
	}
	if j == nil {
		return nil
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return ErrKeyRotationPending
	}

	if TargetFingerprint(cfg.Target) != j.TargetFingerprint {
		return ErrKeyRotationPending
	}
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return ErrKeyRotationPending
	}
	readCtx, cancel := rotationReadbackContext(ctx)
	defer cancel()
	data, err := store.Get(readCtx, keyringObject)
	if err != nil {
		return ErrKeyRotationPending
	}
	state := keyringJournalState(j, data)
	if j.Phase == keyRotationPhaseCleanup && state != keyringStateNew {

		return ErrKeyRotationPending
	}
	switch j.Mode {
	case keyRotationModeRewrap:
		switch state {
		case keyringStateOld:
			if err := m.removeRotationJournal(); err != nil {
				return ErrKeyRotationPending
			}
			return nil
		case keyringStateNew:
			if err := m.finishRewrapJournalLocked(dek, cfg, j); err != nil {
				return ErrKeyRotationPending
			}
			return nil
		default:
			return ErrKeyRotationPending
		}
	case keyRotationModeURK:
		switch state {
		case keyringStateOld:
			if err := m.abortRotationLocked(dek, store, j); err != nil {
				return ErrKeyRotationPending
			}
			return nil
		case keyringStateNew:
			if _, err := m.finishURKJournalLocked(dek, cfg, store, j); err != nil {
				return ErrKeyRotationPending
			}
			return nil
		default:
			return ErrKeyRotationPending
		}
	default:
		return ErrKeyRotationPending
	}
}

func (m *Manager) ResumePendingKeyOperation(ctx context.Context) (Status, error) {
	st, err := m.resumePendingKeyOperation(ctx)
	if err != nil {
		return Status{}, classifyError(err)
	}
	return st, nil
}

func (m *Manager) resumePendingKeyOperation(ctx context.Context) (Status, error) {
	if ctx.Err() != nil {
		return Status{}, ctx.Err()
	}
	if !m.opMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return Status{}, err
	}
	return m.status(ctx)
}

func (m *Manager) SetPassword(ctx context.Context, password string) (Status, error) {
	st, err := m.setPassword(ctx, password)
	if err != nil {
		return Status{}, classifyError(err)
	}
	return st, nil
}

func (m *Manager) setPassword(ctx context.Context, password string) (Status, error) {
	if ctx.Err() != nil {
		return Status{}, ctx.Err()
	}
	if err := validateBackupPassword(password); err != nil {
		return Status{}, err
	}
	if !m.opMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return Status{}, err
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return Status{}, err
	}
	urkID, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return Status{}, err
	}
	defer clear(urk)
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return Status{}, err
	}
	data, err := store.Get(ctx, keyringObject)
	if errors.Is(err, ErrObjectNotFound) {
		return Status{}, ErrKeyringMismatch
	}
	if err != nil {
		return Status{}, err
	}
	kr, err := ParseKeyring(data)
	if err != nil {
		return Status{}, ErrKeyringMismatch
	}
	recovery, err := m.verifyKeyringForLocalURK(dek, kr, urkID, urk)
	clear(recovery)
	if err != nil {
		return Status{}, err
	}
	check, err := computeKeyringURKCheck(urkID, urk)
	if err != nil {
		return Status{}, ErrKeyringMismatch
	}
	defer clear(check)
	pw, err := WrapURKWithPassword(password, urkID, urk)
	if err != nil {
		return Status{}, err
	}
	newData, err := buildKeyringFromFields(
		kr.URKID,
		kr.Nonce,
		kr.WrappedURK,
		base64.RawStdEncoding.EncodeToString(check),
		pw,
	)
	if err != nil {
		return Status{}, err
	}
	newHash := SHA256Hex(newData)
	oldHash := SHA256Hex(data)
	state, putErr, readErr := putKeyringReadback(ctx, store, newData, oldHash, newHash)
	if state != keyringStateNew {
		if putErr != nil {
			return Status{}, putErr
		}
		if readErr != nil {
			return Status{}, readErr
		}
		return Status{}, ErrKeyringMismatch
	}
	cfg.PasswordSet = true
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return Status{}, err
	}
	return m.statusFromConfigWithLocalFlags(dek, cfg), nil
}

func (m *Manager) RemovePassword(ctx context.Context) (Status, error) {
	st, err := m.removePassword(ctx)
	if err != nil {
		return Status{}, classifyError(err)
	}
	return st, nil
}

func (m *Manager) removePassword(ctx context.Context) (Status, error) {
	if ctx.Err() != nil {
		return Status{}, ctx.Err()
	}
	if !m.opMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return Status{}, err
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return Status{}, err
	}
	urkID, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return Status{}, err
	}
	defer clear(urk)
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return Status{}, err
	}
	data, err := store.Get(ctx, keyringObject)
	if errors.Is(err, ErrObjectNotFound) {
		return Status{}, ErrKeyringMismatch
	}
	if err != nil {
		return Status{}, err
	}
	kr, err := ParseKeyring(data)
	if err != nil {
		return Status{}, ErrKeyringMismatch
	}
	if kr.Version != KeyringVersionPassword || kr.Password == nil {
		return Status{}, ErrPasswordNotConfigured
	}
	recovery, err := m.verifyKeyringForLocalURK(dek, kr, urkID, urk)
	clear(recovery)
	if err != nil {
		return Status{}, err
	}
	newData, err := buildKeyringFromFields(kr.URKID, kr.Nonce, kr.WrappedURK, "", nil)
	if err != nil {
		return Status{}, err
	}
	state, putErr, readErr := putKeyringReadback(ctx, store, newData, SHA256Hex(data), SHA256Hex(newData))
	if state != keyringStateNew {
		if putErr != nil {
			return Status{}, putErr
		}
		if readErr != nil {
			return Status{}, readErr
		}
		return Status{}, ErrKeyringMismatch
	}
	cfg.PasswordSet = false
	if err := m.saveConfigWithDEK(dek, cfg); err != nil {
		return Status{}, err
	}
	return m.statusFromConfigWithLocalFlags(dek, cfg), nil
}

func (m *Manager) ReplaceRecoveryKey(ctx context.Context) (RecoveryKeyResult, error) {
	res, err := m.replaceRecoveryKey(ctx)
	if err != nil {
		return RecoveryKeyResult{}, classifyError(err)
	}
	return res, nil
}

func (m *Manager) replaceRecoveryKey(ctx context.Context) (RecoveryKeyResult, error) {
	if ctx.Err() != nil {
		return RecoveryKeyResult{}, ctx.Err()
	}
	if !m.opMu.TryLock() {
		return RecoveryKeyResult{}, ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return RecoveryKeyResult{}, err
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	urkID, urk, err := m.loadURKWithDEK(dek)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	defer clear(urk)
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	data, err := store.Get(ctx, keyringObject)
	if errors.Is(err, ErrObjectNotFound) {
		return RecoveryKeyResult{}, ErrKeyringMismatch
	}
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	kr, err := ParseKeyring(data)
	if err != nil {
		return RecoveryKeyResult{}, ErrKeyringMismatch
	}
	recovery, err := m.verifyKeyringForLocalURK(dek, kr, urkID, urk)
	clear(recovery)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	newEntropy, newRecoveryKey, err := GenerateRecoveryKey()
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	defer clear(newEntropy)
	nonce, wrapped, err := sealKeyringRecovery(newEntropy, urkID, urk)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	var password *PasswordKeyringWrapper
	urkCheck := ""
	if kr.Version == KeyringVersionPassword {
		password = kr.Password
		urkCheck = kr.URKCheck
	}
	newData, err := buildKeyringFromFields(
		urkID,
		base64.RawStdEncoding.EncodeToString(nonce),
		base64.RawStdEncoding.EncodeToString(wrapped),
		urkCheck,
		password,
	)
	if err != nil {
		return RecoveryKeyResult{}, err
	}
	oldHash, newHash := SHA256Hex(data), SHA256Hex(newData)
	j := &keyRotationJournal{
		Format:             formatKeyringRotation,
		Version:            1,
		Mode:               keyRotationModeRewrap,
		Phase:              keyRotationPhasePrepared,
		StartedAt:          m.now().UTC(),
		TargetFingerprint:  TargetFingerprint(cfg.Target),
		OldURKID:           urkID,
		NewURKID:           urkID,
		NewRecoveryEntropy: base64.RawStdEncoding.EncodeToString(newEntropy),
		NewKeyring:         base64.RawStdEncoding.EncodeToString(newData),
		NewPasswordSet:     kr.Version == KeyringVersionPassword,
		OldKeyringSHA256:   oldHash,
		NewKeyringSHA256:   newHash,
	}
	if err := m.writeRotationJournal(dek, j); err != nil {
		return RecoveryKeyResult{}, err
	}
	state, putErr, readErr := putKeyringReadback(ctx, store, newData, oldHash, newHash)
	switch state {
	case keyringStateNew:
		if err := m.finishRewrapJournalLocked(dek, cfg, j); err != nil {
			return RecoveryKeyResult{}, err
		}
		cfg.PasswordSet = j.NewPasswordSet
		return RecoveryKeyResult{Status: m.statusFromConfigWithLocalFlags(dek, cfg), RecoveryKey: newRecoveryKey}, nil
	case keyringStateOld:

		_ = m.removeRotationJournal()
		if putErr != nil {
			return RecoveryKeyResult{}, putErr
		}
		if readErr != nil {
			return RecoveryKeyResult{}, readErr
		}
		return RecoveryKeyResult{}, ErrKeyringMismatch
	default:
		return RecoveryKeyResult{}, ErrKeyRotationPending
	}
}

func (m *Manager) RotateURK(ctx context.Context, in RotateURKInput) (RotateURKResult, error) {
	res, err := m.rotateURK(ctx, in)
	if err != nil {
		return RotateURKResult{}, classifyError(err)
	}
	return res, nil
}

func (m *Manager) rotateURK(ctx context.Context, in RotateURKInput) (RotateURKResult, error) {
	if ctx.Err() != nil {
		return RotateURKResult{}, ctx.Err()
	}
	if in.Password != "" && in.RemovePassword {
		return RotateURKResult{}, ErrInvalidInput
	}
	if in.Password != "" {
		if err := validateBackupPassword(in.Password); err != nil {
			return RotateURKResult{}, err
		}
	}
	if !m.opMu.TryLock() {
		return RotateURKResult{}, ErrBusy
	}
	defer func() {
		m.opMu.Unlock()
		m.wake()
	}()
	dek, err := m.dataKey(ctx)
	if err != nil {
		return RotateURKResult{}, err
	}
	defer clear(dek)
	if err := m.resolvePendingKeyOperationLocked(ctx, dek); err != nil {
		return RotateURKResult{}, err
	}
	cfg, err := m.loadConfigWithDEK(dek)
	if err != nil {
		return RotateURKResult{}, err
	}
	if cfg.Target.Kind == TargetGitHubGist || cfg.Target.Kind == TargetGiteeSnippet || cfg.Target.Kind == TargetGitRepo {

		return RotateURKResult{}, ErrKeyRotationUnsupported
	}
	oldURKID, oldURK, err := m.loadURKWithDEK(dek)
	if err != nil {
		return RotateURKResult{}, err
	}
	defer clear(oldURK)
	store, err := m.openStore(cfg.Target)
	if err != nil {
		return RotateURKResult{}, err
	}
	oldKeyringData, err := store.Get(ctx, keyringObject)
	if errors.Is(err, ErrObjectNotFound) {
		return RotateURKResult{}, ErrKeyringMismatch
	}
	if err != nil {
		return RotateURKResult{}, err
	}
	oldKR, err := ParseKeyring(oldKeyringData)
	if err != nil {
		return RotateURKResult{}, ErrKeyringMismatch
	}
	recovery, err := m.verifyKeyringForLocalURK(dek, oldKR, oldURKID, oldURK)
	clear(recovery)
	if err != nil {
		return RotateURKResult{}, err
	}

	hasOldPassword := oldKR.Version == KeyringVersionPassword && oldKR.Password != nil
	if hasOldPassword && in.Password == "" && !in.RemovePassword {

		return RotateURKResult{}, ErrPasswordRequired
	}
	if !hasOldPassword && in.RemovePassword {
		return RotateURKResult{}, ErrPasswordNotConfigured
	}
	newPassword := ""
	if in.Password != "" {
		newPassword = in.Password
	}
	newPasswordSet := newPassword != ""

	remoteInfos, err := m.listStoreSnapshots(ctx, store, oldURK, "remote")
	if err != nil {
		return RotateURKResult{}, err
	}
	rbStore, err := m.openRollbackStore()
	if err != nil {
		return RotateURKResult{}, err
	}
	rbInfos, err := m.listStoreSnapshots(ctx, rbStore, oldURK, "rollback")
	if err != nil {
		return RotateURKResult{}, err
	}

	if err := ensureAllManifestsReadable(ctx, store, remoteInfos); err != nil {
		return RotateURKResult{}, err
	}
	if err := ensureAllManifestsReadable(ctx, rbStore, rbInfos); err != nil {
		return RotateURKResult{}, err
	}
	sortSnapshotInfos(remoteInfos)
	sortSnapshotInfos(rbInfos)
	for _, info := range remoteInfos {
		payload, _, loadErr := m.loadSealedForRestore(ctx, store, info.SnapshotID, oldURK, false)
		if loadErr != nil {
			return RotateURKResult{}, loadErr
		}
		payload.Assets.Clear()
	}
	for _, info := range rbInfos {
		payload, _, loadErr := m.loadSealedForRestore(ctx, rbStore, info.SnapshotID, oldURK, true)
		if loadErr != nil {
			return RotateURKResult{}, loadErr
		}
		payload.Assets.Clear()
	}
	maxGen := maxSnapshotGeneration(remoteInfos)
	if rbMax := maxSnapshotGeneration(rbInfos); rbMax > maxGen {
		maxGen = rbMax
	}

	if _, err := m.observeTargetGeneration(cfg.Target, maxGen); err != nil {
		return RotateURKResult{}, err
	}

	newURK, err := GenerateURK()
	if err != nil {
		return RotateURKResult{}, err
	}
	defer clear(newURK)
	newURKID, err := GenerateURKID()
	if err != nil {
		return RotateURKResult{}, err
	}
	newEntropy, newRecoveryKey, err := GenerateRecoveryKey()
	if err != nil {
		return RotateURKResult{}, err
	}
	defer clear(newEntropy)
	var newKeyringData []byte
	if newPasswordSet {
		newKeyringData, err = BuildKeyringV2(newEntropy, newURKID, newURK, newPassword)
	} else {
		newKeyringData, err = BuildKeyring(newEntropy, newURKID, newURK)
	}
	if err != nil {
		return RotateURKResult{}, err
	}
	if len(newKeyringData) > 64*1024 {
		return RotateURKResult{}, ErrInvalidInput
	}

	now := m.now().UTC().Truncate(time.Second)
	usedIDs := make(map[string]struct{}, len(remoteInfos)+len(rbInfos))
	for _, info := range remoteInfos {
		usedIDs[info.SnapshotID] = struct{}{}
	}
	for _, info := range rbInfos {
		usedIDs[info.SnapshotID] = struct{}{}
	}
	allocID := func(prefix string) (string, error) {
		for i := 0; i < 16; i++ {
			id, idErr := newSnapshotID(prefix, now)
			if idErr != nil {
				return "", idErr
			}
			if _, exists := usedIDs[id]; exists {
				continue
			}
			usedIDs[id] = struct{}{}
			return id, nil
		}
		return "", ErrInvalidInput
	}
	remoteCopies := make([]keyRotationCopy, 0, len(remoteInfos))
	for _, info := range remoteInfos {
		newID, idErr := allocID("snap-")
		if idErr != nil {
			return RotateURKResult{}, idErr
		}
		remoteCopies = append(remoteCopies, keyRotationCopy{OldID: info.SnapshotID, NewID: newID, Generation: info.Generation, Kind: info.Kind})
	}
	rollbackCopies := make([]keyRotationCopy, 0, len(rbInfos))
	for _, info := range rbInfos {
		newID, idErr := allocID("rollback-")
		if idErr != nil {
			return RotateURKResult{}, idErr
		}
		rollbackCopies = append(rollbackCopies, keyRotationCopy{OldID: info.SnapshotID, NewID: newID, Generation: info.Generation, Kind: info.Kind})
	}

	j := &keyRotationJournal{
		Format:             formatKeyringRotation,
		Version:            1,
		Mode:               keyRotationModeURK,
		Phase:              keyRotationPhasePrepared,
		StartedAt:          m.now().UTC(),
		TargetFingerprint:  TargetFingerprint(cfg.Target),
		OldURKID:           oldURKID,
		NewURKID:           newURKID,
		NewURK:             base64.RawStdEncoding.EncodeToString(newURK),
		NewRecoveryEntropy: base64.RawStdEncoding.EncodeToString(newEntropy),
		NewKeyring:         base64.RawStdEncoding.EncodeToString(newKeyringData),
		NewPasswordSet:     newPasswordSet,
		OldKeyringSHA256:   SHA256Hex(oldKeyringData),
		NewKeyringSHA256:   SHA256Hex(newKeyringData),
		RemoteCopies:       remoteCopies,
		RollbackCopies:     rollbackCopies,
	}
	if err := m.writeRotationJournal(dek, j); err != nil {
		return RotateURKResult{}, err
	}
	abort := func(cause error) (RotateURKResult, error) {
		if abortErr := m.abortRotationLocked(dek, store, j); abortErr != nil {
			return RotateURKResult{}, abortErr
		}
		if cause != nil {
			return RotateURKResult{}, cause
		}
		return RotateURKResult{}, ErrKeyRotationPending
	}

	copyOne := func(cctx context.Context, src, dst Store, allowPre bool, cp keyRotationCopy) error {
		payload, manifest, loadErr := m.loadSealedForRestore(cctx, src, cp.OldID, oldURK, allowPre)
		if loadErr != nil {
			return loadErr
		}
		var sealedPayload, sealedManifest []byte
		var newManifest Manifest
		if manifest.DeviceName != "" {
			sealedPayload, sealedManifest, newManifest, loadErr = buildSealedSnapshot(newURK, payload, manifest.Kind, cp.NewID, manifest.Generation, manifest.DeviceName)
		} else {
			sealedPayload, sealedManifest, newManifest, loadErr = buildSealedSnapshot(newURK, payload, manifest.Kind, cp.NewID, manifest.Generation)
		}
		payload.Assets.Clear()
		if loadErr != nil {
			return loadErr
		}
		defer clear(sealedPayload)
		defer clear(sealedManifest)
		dataRef := "snapshots/" + cp.NewID + ".data"
		manifestRef := "snapshots/" + cp.NewID + ".manifest"
		if err := dst.Put(cctx, dataRef, sealedPayload); err != nil {
			return err
		}
		if err := dst.Put(cctx, manifestRef, sealedManifest); err != nil {
			_ = dst.Delete(rotationCleanupCtx(), dataRef)
			return err
		}

		verifyPayload, verifiedManifest, verifyErr := m.loadSealedForRestore(rotationCleanupCtx(), dst, cp.NewID, newURK, allowPre)
		if verifyErr != nil {
			return verifyErr
		}
		verifyPayload.Assets.Clear()
		if verifiedManifest.SnapshotID != cp.NewID || verifiedManifest.Generation != newManifest.Generation {
			return ErrEnvelopeAuth
		}
		return nil
	}
	for i := range j.RemoteCopies {
		if err := ctx.Err(); err != nil {
			return abort(err)
		}
		if err := copyOne(ctx, store, store, false, j.RemoteCopies[i]); err != nil {
			return abort(err)
		}
	}
	for i := range j.RollbackCopies {
		if err := ctx.Err(); err != nil {
			return abort(err)
		}
		if err := copyOne(ctx, rbStore, rbStore, true, j.RollbackCopies[i]); err != nil {
			return abort(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return abort(err)
	}

	state, putErr, readErr := putKeyringReadback(ctx, store, newKeyringData, j.OldKeyringSHA256, j.NewKeyringSHA256)
	switch state {
	case keyringStateOld:
		if putErr == nil && readErr != nil {
			return abort(readErr)
		}
		if putErr == nil {
			return abort(ErrKeyringMismatch)
		}
		return abort(putErr)
	case keyringStateUnknown:
		return RotateURKResult{}, ErrKeyRotationPending
	case keyringStateNew:

		cleanupPending, finishErr := m.finishURKJournalLocked(dek, cfg, store, j)
		if finishErr != nil {
			return RotateURKResult{}, finishErr
		}
		cfg.PasswordSet = newPasswordSet
		st := m.statusFromConfigWithLocalFlags(dek, cfg)
		return RotateURKResult{
			Status:                   st,
			RecoveryKey:              newRecoveryKey,
			RotatedSnapshots:         len(remoteCopies),
			RotatedRollbackSnapshots: len(rollbackCopies),
			CleanupPending:           cleanupPending,
		}, nil
	default:
		return RotateURKResult{}, ErrKeyRotationPending
	}
}
