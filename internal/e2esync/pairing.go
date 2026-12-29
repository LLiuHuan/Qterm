package e2esync

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"changeme/internal/backup"
)

const (
	pendingJoinVersion = 1
	pendingJoinAAD     = "qterm/sync/v1/pending-join"
)

type pendingJoinRecord struct {
	Version               int    `json:"version"`
	PairID                string `json:"pairId"`
	InviterDeviceID       string `json:"inviterDeviceId"`
	InviteeDeviceID       string `json:"inviteeDeviceId"`
	InviteeKeyFingerprint string `json:"inviteeKeyFingerprint"`
	TargetFingerprint     string `json:"targetFingerprint"`
	CreatedAt             string `json:"createdAt"`
	DisplayName           string `json:"displayName,omitempty"`
}

func (m *Manager) pendingJoinPath() string {
	return filepath.Join(m.syncDir(), "pending-join.qbc")
}

func pendingJoinKeyFingerprint(identity deviceIdentity) string {
	signingPub, wrappingPub := identity.publicKeys()
	sum := sha256.Sum256([]byte(base64Encode(signingPub) + "\x00" + base64Encode(wrappingPub)))
	return fmt.Sprintf("%x", sum)
}

func newPendingJoinRecord(pairID, inviterDeviceID string, invitee deviceIdentity, targetFingerprint string, now time.Time) (pendingJoinRecord, error) {
	if !validPairID(pairID) || !isValidDeviceID(inviterDeviceID) || !isValidDeviceID(invitee.DeviceID) || targetFingerprint == "" {
		return pendingJoinRecord{}, ErrInvalidInput
	}
	if err := validateIdentity(invitee); err != nil {
		return pendingJoinRecord{}, ErrInvalidInput
	}
	return pendingJoinRecord{
		Version:               pendingJoinVersion,
		PairID:                pairID,
		InviterDeviceID:       inviterDeviceID,
		InviteeDeviceID:       invitee.DeviceID,
		InviteeKeyFingerprint: pendingJoinKeyFingerprint(invitee),
		TargetFingerprint:     targetFingerprint,
		CreatedAt:             now.UTC().Format(time.RFC3339Nano),
	}, nil
}

func (rec pendingJoinRecord) validShape() bool {
	if rec.Version != pendingJoinVersion || !validPairID(rec.PairID) || !isValidDeviceID(rec.InviterDeviceID) || !isValidDeviceID(rec.InviteeDeviceID) || rec.InviteeKeyFingerprint == "" || rec.TargetFingerprint == "" ||
		(rec.DisplayName != "" && !validDeviceName(rec.DisplayName)) {
		return false
	}
	_, err := time.Parse(time.RFC3339Nano, rec.CreatedAt)
	return err == nil
}

func (rec pendingJoinRecord) matches(pairID, inviterDeviceID string, invitee deviceIdentity, targetFingerprint string) bool {
	if !rec.validShape() {
		return false
	}
	if rec.PairID != pairID || rec.InviterDeviceID != inviterDeviceID || rec.InviteeDeviceID != invitee.DeviceID || rec.TargetFingerprint != targetFingerprint {
		return false
	}
	return rec.InviteeKeyFingerprint == pendingJoinKeyFingerprint(invitee)
}

func (m *Manager) savePendingJoin(localKey []byte, rec pendingJoinRecord) error {
	if !rec.validShape() {
		return ErrInvalidInput
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode pending sync join: %w", err)
	}
	defer clear(raw)
	sealed, err := sealLocal(localKey, []byte(pendingJoinAAD), raw)
	if err != nil {
		return err
	}
	return writeSealedFile(m.pendingJoinPath(), sealed)
}

func (m *Manager) loadPendingJoin(localKey []byte) (pendingJoinRecord, bool, error) {
	sealed, ok, err := readSealedFile(m.pendingJoinPath())
	if err != nil || !ok {
		return pendingJoinRecord{}, false, err
	}
	defer clear(sealed)
	plain, err := openLocal(localKey, []byte(pendingJoinAAD), sealed)
	if err != nil {
		return pendingJoinRecord{}, false, ErrIntegrity
	}
	defer clear(plain)
	var rec pendingJoinRecord
	if err := json.Unmarshal(plain, &rec); err != nil || !rec.validShape() {
		return pendingJoinRecord{}, false, ErrIntegrity
	}
	return rec, true, nil
}

func (m *Manager) clearPendingJoin() error {
	err := os.Remove(m.pendingJoinPath())
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (m *Manager) CreateSyncInvite(ctx context.Context, deviceName string) (Invite, error) {
	var invite Invite
	if ctx == nil {
		return invite, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return invite, err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return invite, ErrInvalidInput
	}
	name := strings.TrimSpace(deviceName)
	if deviceName != "" && !validDeviceName(name) {
		return invite, ErrInvalidInput
	}
	if !m.opMu.TryLock() {
		return invite, ErrBusy
	}
	defer m.opMu.Unlock()
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return invite, err
	}
	if !exists {
		return invite, ErrNotEnabled
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return invite, err
	}
	if !configured || !cfg.Enabled {
		return invite, ErrNotEnabled
	}
	remote, _, err := m.enrolledRemote(ctx, cfg)
	if err != nil {
		return invite, err
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return invite, err
	}
	defer clear(localKey)
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil || !ok {
		if err == nil {
			err = ErrIntegrity
		}
		return invite, err
	}
	keyring, err := m.loadKeyring(localKey)
	if err != nil {
		return invite, err
	}
	defer clearKeyringCopy(keyring)
	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return invite, err
	}
	if selfRevoked {
		return invite, ErrDeviceRevoked
	}
	rows, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return invite, err
	}
	inviterRow, ok := rows[identity.DeviceID]
	if !ok || inviterRow.Revoked {
		return invite, ErrDeviceRevoked
	}
	listing, err := remote.List(ctx)
	if err != nil {
		return invite, err
	}
	inviterRecord, found, err := remoteDeviceRecord(ctx, remote, listing, identity.DeviceID)
	if err != nil {
		return invite, err
	}
	if !found || inviterRecord.SigningKey != inviterRow.SigningKey || inviterRecord.WrappingKey != inviterRow.WrappingKey {
		return invite, ErrIntegrity
	}

	inviteeIdentity, err := newDeviceIdentity()
	if err != nil {
		return invite, err
	}

	if name == "" {
		name = "Device " + inviteeIdentity.DeviceID[:8]
	}
	now := m.now().UTC()
	inviteeRecord, err := newDeviceRecord(inviteeIdentity, name, now, identity.DeviceID, ed25519.PrivateKey(identity.SigningKey))
	if err != nil {
		return invite, err
	}
	expiresAt := now.Add(InviteTTL)
	pairID, err := randomHex(4)
	if err != nil {
		return invite, err
	}
	secret, err := randomBytes(inviteSecretSize)
	if err != nil {
		return invite, err
	}
	defer clear(secret)
	payload := invitePayload{
		Format:                   invitePayloadFormat,
		PairID:                   pairID,
		InviterRecord:            inviterRecord,
		DeviceRecord:             inviteeRecord,
		DevicePrivateSigningKey:  append([]byte(nil), inviteeIdentity.SigningKey...),
		DevicePrivateWrappingKey: append([]byte(nil), inviteeIdentity.WrappingKey...),
		Keyring:                  cloneKeyring(keyring),
		IncludeCredentials:       cfg.IncludeCredentials,
		TargetFingerprint:        cfg.TargetFingerprint,
	}
	defer func() { clear(invitePayloadSecrets(&payload)) }()
	plain, err := json.Marshal(payload)
	if err != nil {
		return invite, fmt.Errorf("encode sync invite payload: %w", err)
	}
	defer clear(plain)
	inviteKeyMaterial, err := inviteKey(secret, pairID)
	if err != nil {
		return invite, err
	}
	defer clear(inviteKeyMaterial)
	createdText := now.Format(time.RFC3339Nano)
	expiresText := expiresAt.Format(time.RFC3339Nano)
	nonce, ciphertext, err := sealAEAD(inviteKeyMaterial, inviteAAD(pairID, createdText, expiresText), plain)
	if err != nil {
		return invite, err
	}
	object := inviteObject{
		Format:     inviteFormat,
		PairID:     pairID,
		CreatedAt:  createdText,
		ExpiresAt:  expiresText,
		Nonce:      nonce,
		Ciphertext: ciphertext,
	}
	rawInvite, err := json.Marshal(object)
	if err != nil {
		return invite, fmt.Errorf("encode sync invite object: %w", err)
	}
	pruneKeys := pruneableInviteKeys(ctx, listing, rows, identity.DeviceID, now)
	result, err := remote.Publish(ctx, publishRequest{
		Identity:    identity,
		Objects:     []publishObject{{Key: inviteObjectKey(pairID), Raw: rawInvite}},
		AllowCreate: false,
		PruneKeys:   pruneKeys,
		Now:         now,
	})
	if err != nil {
		return invite, err
	}
	if remote.BranchMode() && result.Changed {
		if err := saveObservedBranches(ctx, ss, filterObservedForRows(result.Observed, rows)); err != nil {
			return invite, err
		}
	}
	return Invite{Code: encodeInviteCode(pairID, secret), ExpiresAt: expiresAt}, nil
}

func invitePayloadSecrets(payload *invitePayload) []byte {

	for _, key := range payload.Keyring {
		clear(key)
	}
	payload.Keyring = nil
	clear(payload.DevicePrivateSigningKey)
	clear(payload.DevicePrivateWrappingKey)
	return nil
}

func clearKeyringCopy(keyring map[string][]byte) {
	for _, key := range keyring {
		clear(key)
	}
}

func decodeInviteCandidate(candidate remoteCandidate, pairID string, secret []byte, target backup.TargetConfig, branchMode bool, now time.Time) (invitePayload, error) {
	var payload invitePayload
	var object inviteObject
	if len(candidate.Raw) == 0 || len(candidate.Raw) > storeObjectSizeLimit() || json.Unmarshal(candidate.Raw, &object) != nil {
		return payload, ErrInvalidInvite
	}
	if object.Format != inviteFormat || object.PairID != pairID {
		return payload, ErrInvalidInvite
	}
	createdAt, createdErr := time.Parse(time.RFC3339Nano, object.CreatedAt)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, object.ExpiresAt)
	if createdErr != nil || expiresErr != nil || expiresAt.Before(createdAt) {
		return payload, ErrInvalidInvite
	}
	if !now.Before(expiresAt) {
		return payload, ErrInviteExpired
	}
	inviteKeyMaterial, err := inviteKey(secret, pairID)
	if err != nil {
		return payload, err
	}
	plain, err := openAEAD(inviteKeyMaterial, inviteAAD(pairID, object.CreatedAt, object.ExpiresAt), object.Nonce, object.Ciphertext)
	clear(inviteKeyMaterial)
	if err != nil {
		return payload, ErrInvalidInvite
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		clear(plain)
		return invitePayload{}, ErrInvalidInvite
	}
	clear(plain)
	fail := func(err error) (invitePayload, error) {
		clear(invitePayloadSecrets(&payload))
		return invitePayload{}, err
	}
	if payload.Format != invitePayloadFormat || payload.PairID != pairID {
		return fail(ErrInvalidInvite)
	}
	if payload.TargetFingerprint != targetFingerprint(target) {
		return fail(ErrTargetMismatch)
	}
	if err := validateKeyring(payload.Keyring); err != nil {
		return fail(ErrInvalidInvite)
	}
	if err := validateDeviceRecordShape(payload.InviterRecord); err != nil {
		return fail(ErrInvalidInvite)
	}
	if payload.InviterRecord.ApprovedBy == payload.InviterRecord.DeviceID {
		if err := verifyDeviceRecord(payload.InviterRecord, payload.InviterRecord.SigningKey); err != nil {
			return fail(ErrInvalidInvite)
		}
	}
	if err := validateDeviceRecordShape(payload.DeviceRecord); err != nil {
		return fail(ErrInvalidInvite)
	}
	if payload.DeviceRecord.ApprovedBy != payload.InviterRecord.DeviceID {
		return fail(ErrInvalidInvite)
	}
	if err := verifyDeviceRecord(payload.DeviceRecord, payload.InviterRecord.SigningKey); err != nil {
		return fail(ErrInvalidInvite)
	}
	inviteeIdentity := deviceIdentity{
		Version:     Version,
		DeviceID:    payload.DeviceRecord.DeviceID,
		SigningKey:  append([]byte(nil), payload.DevicePrivateSigningKey...),
		WrappingKey: append([]byte(nil), payload.DevicePrivateWrappingKey...),
	}
	identityErr := validateIdentity(inviteeIdentity)
	if identityErr == nil {
		signing, wrapping := inviteeIdentity.publicKeys()
		if base64Encode(signing) != payload.DeviceRecord.SigningKey || base64Encode(wrapping) != payload.DeviceRecord.WrappingKey {
			identityErr = ErrInvalidInvite
		}
		if inviteeIdentity.DeviceID == payload.InviterRecord.DeviceID {
			identityErr = ErrInvalidInvite
		}
	}
	clear(inviteeIdentity.SigningKey)
	clear(inviteeIdentity.WrappingKey)
	if identityErr != nil {
		return fail(ErrInvalidInvite)
	}
	if branchMode && candidate.Source != payload.InviterRecord.DeviceID {
		return fail(ErrInvalidInvite)
	}
	return payload, nil
}

func (m *Manager) JoinSync(ctx context.Context, code string) (Status, error) {
	return m.JoinSyncWithDeviceName(ctx, code, "")
}

func (m *Manager) JoinSyncWithDeviceName(ctx context.Context, code, deviceName string) (Status, error) {
	name := strings.TrimSpace(deviceName)
	if name != "" && !validDeviceName(name) {
		return Status{}, ErrInvalidInput
	}
	if ctx == nil {
		return Status{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return Status{}, ErrInvalidInput
	}
	pairID, secret, err := parseInviteCode(code)
	if err != nil {
		return Status{}, err
	}
	defer clear(secret)
	if !m.opMu.TryLock() {
		return Status{}, ErrBusy
	}
	defer m.opMu.Unlock()
	if ss, exists, err := m.openStateIfExists(ctx); err != nil {
		return Status{}, err
	} else if exists {
		_, configured, cfgErr := ss.loadConfig(ctx)
		ss.close()
		if cfgErr != nil {
			return Status{}, cfgErr
		}
		if configured {
			return Status{}, ErrAlreadyConfigured
		}
	}
	store, target, err := m.targets.OpenSyncTarget(ctx)
	if err != nil {
		if errors.Is(err, backup.ErrNotConfigured) || errors.Is(err, backup.ErrURKMissing) {
			return Status{}, ErrTargetNotConfigured
		}
		return Status{}, err
	}
	remote := newSyncRemote(store, target)
	listing, err := remote.List(ctx)
	if err != nil {
		return Status{}, err
	}
	candidates, err := remote.Fetch(ctx, listing, inviteObjectKey(pairID))
	if err != nil {
		return Status{}, err
	}
	if len(candidates) == 0 {
		return Status{}, ErrInviteUnavailable
	}
	now := m.now().UTC()
	var payload invitePayload
	payloadReady := false
	var lastErr error
	for _, candidate := range candidates {
		parsed, parseErr := decodeInviteCandidate(candidate, pairID, secret, target, remote.BranchMode(), now)
		if parseErr != nil {

			if lastErr == nil || parseErr == ErrInviteExpired || parseErr == ErrTargetMismatch {
				lastErr = parseErr
			}
			continue
		}
		payload = parsed
		payloadReady = true
		break
	}
	if !payloadReady {
		if lastErr == nil {
			lastErr = ErrInviteUnavailable
		}
		return Status{}, lastErr
	}
	defer func() { clear(invitePayloadSecrets(&payload)) }()

	freshListing, err := remote.List(ctx)
	if err != nil {
		return Status{}, err
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return Status{}, err
	}
	defer clear(localKey)
	keyring := cloneKeyring(payload.Keyring)
	defer clearKeyringCopy(keyring)
	inviteeIdentity := deviceIdentity{
		Version:     Version,
		DeviceID:    payload.DeviceRecord.DeviceID,
		SigningKey:  append([]byte(nil), payload.DevicePrivateSigningKey...),
		WrappingKey: append([]byte(nil), payload.DevicePrivateWrappingKey...),
	}

	pendingMatched := false
	if remote.BranchMode() {
		pending, hasPending, pendingErr := m.loadPendingJoin(localKey)
		if pendingErr != nil {
			return Status{}, pendingErr
		}
		pendingMatched = hasPending && pending.matches(pairID, payload.InviterRecord.DeviceID, inviteeIdentity, payload.TargetFingerprint)
		if pendingMatched {

			name = pending.DisplayName
		}
	}

	if err := checkInviteFreshness(ctx, remote, freshListing, payload.InviterRecord, payload.DeviceRecord, payload.Keyring, pairID, pendingMatched); err != nil {
		return Status{}, err
	}

	inviteeRecord, err := withDeviceDisplayName(payload.DeviceRecord, inviteeIdentity, name)
	if err != nil {
		return Status{}, err
	}

	if !remote.BranchMode() {
		existing, found, lookupErr := remoteDeviceRecord(ctx, remote, freshListing, inviteeIdentity.DeviceID)
		if lookupErr != nil {
			return Status{}, lookupErr
		}
		if found {
			if !sameDeviceApproval(existing, payload.DeviceRecord) || verifyDeviceRecord(existing, payload.InviterRecord.SigningKey) != nil {
				return Status{}, ErrIntegrity
			}
			inviteeRecord = existing
		}
	}

	if remote.BranchMode() && !pendingMatched {
		pendingRec, recErr := newPendingJoinRecord(pairID, payload.InviterRecord.DeviceID, inviteeIdentity, payload.TargetFingerprint, now)
		if recErr != nil {
			return Status{}, recErr
		}
		pendingRec.DisplayName = name
		if saveErr := m.savePendingJoin(localKey, pendingRec); saveErr != nil {
			return Status{}, saveErr
		}
	}
	deviceRaw, err := json.Marshal(inviteeRecord)
	if err != nil {
		return Status{}, fmt.Errorf("encode sync device record: %w", err)
	}
	usedRecord, err := newInviteUsedRecord(pairID, payload.InviterRecord.DeviceID, inviteeIdentity, now)
	if err != nil {
		return Status{}, err
	}
	usedRaw, err := json.Marshal(usedRecord)
	if err != nil {
		return Status{}, fmt.Errorf("encode invite used record: %w", err)
	}
	result, err := remote.ConsumeInvite(ctx, consumeInviteRequest{
		Identity:        inviteeIdentity,
		PairID:          pairID,
		InviterDeviceID: payload.InviterRecord.DeviceID,
		DeviceRecord:    deviceRaw,
		UsedKey:         inviteUsedObjectKey(pairID),
		UsedRaw:         usedRaw,
		InviteKey:       inviteObjectKey(pairID),
		Now:             now,
		AllowResume:     pendingMatched,
	})
	if err != nil {
		return Status{}, err
	}

	createdOwnBranch := remote.BranchMode() && result.Created
	fail := func(err error) (Status, error) {
		if createdOwnBranch {
			cleanupCtx := context.WithoutCancel(ctx)
			_ = remote.CleanupOwnBranch(cleanupCtx, inviteeIdentity.DeviceID)
		}
		return Status{}, err
	}
	if err := m.saveIdentity(localKey, inviteeIdentity); err != nil {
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
		IncludeCredentials: payload.IncludeCredentials,
		AutoSync:           true,
		DeviceName:         inviteeRecord.effectiveName(),
		TargetFingerprint:  payload.TargetFingerprint,
		TargetKind:         string(target.Kind),
	}
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fail(fmt.Errorf("begin sync join: %w", err))
	}
	defer func() { _ = tx.Rollback() }()
	for _, statement := range []string{`DELETE FROM devices`, `DELETE FROM records`, `DELETE FROM outbox`, `DELETE FROM cursors`, `DELETE FROM conflicts`} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fail(fmt.Errorf("reset unconfigured sync state: %w", err))
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM meta WHERE key <> 'schema_version'`); err != nil {
		return fail(fmt.Errorf("reset unconfigured sync meta: %w", err))
	}

	if err := gcSetBootstrapStateTx(ctx, tx); err != nil {
		return fail(err)
	}
	inviterRow := deviceRow{
		DeviceID:    payload.InviterRecord.DeviceID,
		Name:        payload.InviterRecord.Name,
		DisplayName: payload.InviterRecord.DisplayName,
		SigningKey:  payload.InviterRecord.SigningKey,
		WrappingKey: payload.InviterRecord.WrappingKey,
		ApprovedBy:  payload.InviterRecord.ApprovedBy,
		CreatedAt:   payload.InviterRecord.CreatedAt,
	}
	inviteeRow := deviceRow{
		DeviceID:    payload.DeviceRecord.DeviceID,
		Name:        inviteeRecord.Name,
		DisplayName: inviteeRecord.DisplayName,
		SigningKey:  payload.DeviceRecord.SigningKey,
		WrappingKey: payload.DeviceRecord.WrappingKey,
		ApprovedBy:  payload.DeviceRecord.ApprovedBy,
		CreatedAt:   payload.DeviceRecord.CreatedAt,
	}
	rows := []deviceRow{inviterRow, inviteeRow}
	sort.Slice(rows, func(i, j int) bool { return rows[i].DeviceID < rows[j].DeviceID })
	if err := saveDeviceRows(ctx, tx, rows, true); err != nil {
		return fail(err)
	}
	if remote.BranchMode() {
		knownRows := map[string]deviceRow{inviterRow.DeviceID: inviterRow, inviteeRow.DeviceID: inviteeRow}
		observed := filterObservedForRows(result.Observed, knownRows)
		obs := make(map[string]branchObservation, len(observed))
		for owner, snap := range observed {
			obs[owner] = snap.observation()
		}
		if err := saveBranchObservationsTx(ctx, tx, obs); err != nil {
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
		return fail(fmt.Errorf("commit sync join: %w", err))
	}
	if remote.BranchMode() {

		_ = m.clearPendingJoin()
	}
	return m.Status(ctx)
}

func (m *Manager) RevokeDevice(ctx context.Context, deviceID string) error {
	if ctx == nil || !isValidDeviceID(deviceID) {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return ErrInvalidInput
	}
	if !m.opMu.TryLock() {
		return ErrBusy
	}
	defer m.opMu.Unlock()
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotEnabled
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return err
	}
	if !configured {
		return ErrNotEnabled
	}
	remote, _, err := m.enrolledRemote(ctx, cfg)
	if err != nil {
		return err
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return err
	}
	defer clear(localKey)
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil || !ok {
		if err == nil {
			err = ErrIntegrity
		}
		return err
	}
	if deviceID == identity.DeviceID {
		return ErrInvalidInput
	}
	keyring, err := m.loadKeyring(localKey)
	if err != nil {
		return err
	}
	defer clearKeyringCopy(keyring)
	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return err
	}
	if selfRevoked {
		return ErrDeviceRevoked
	}
	rows, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return err
	}
	targetRow, ok := rows[deviceID]
	if !ok {
		return ErrDeviceNotFound
	}
	if targetRow.Revoked {
		return nil
	}
	now := m.now().UTC()
	epochID, err := newEpochID(keyring, now)
	if err != nil {
		return err
	}
	epochKey, err := randomBytes(32)
	if err != nil {
		return err
	}
	recipients := make([]deviceRow, 0, len(rows))
	for id, row := range rows {
		if id == identity.DeviceID || id == deviceID || row.Revoked {
			continue
		}
		recipients = append(recipients, row)
	}
	sort.Slice(recipients, func(i, j int) bool { return recipients[i].DeviceID < recipients[j].DeviceID })

	wrapObjects := make([]publishObject, 0, len(recipients)+1)
	for _, recipient := range recipients {
		wrap, err := wrapEpochKey(epochID, epochKey, recipient.DeviceID, recipient.WrappingKey, identity, now)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(wrap)
		if err != nil {
			return ErrInvalidInput
		}
		wrapObjects = append(wrapObjects, publishObject{Key: keyWrapObjectKey(epochID, recipient.DeviceID), Raw: raw})
	}

	if len(recipients) == 0 || remote.BranchMode() {
		_, wrapping := identity.publicKeys()
		wrap, err := wrapEpochKey(epochID, epochKey, identity.DeviceID, base64Encode(wrapping), identity, now)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(wrap)
		if err != nil {
			return ErrInvalidInput
		}
		wrapObjects = append(wrapObjects, publishObject{Key: keyWrapObjectKey(epochID, identity.DeviceID), Raw: raw})
	}
	revocation := newRevocationRecord(deviceID, identity.DeviceID, now, ed25519.PrivateKey(identity.SigningKey))
	revocationRaw, err := json.Marshal(revocation)
	if err != nil {
		return ErrInvalidInput
	}
	if remote.BranchMode() {

		listing, err := remote.List(ctx)
		if err != nil {
			return err
		}
		objects := append(wrapObjects, publishObject{Key: revocationObjectKey(deviceID), Raw: revocationRaw})
		pruneKeys := pruneableInviteKeys(ctx, listing, rows, identity.DeviceID, now)
		result, err := remote.Publish(ctx, publishRequest{
			Identity:    identity,
			Objects:     objects,
			AllowCreate: false,
			PruneKeys:   pruneKeys,
			Now:         now,
		})
		if err != nil {
			return err
		}

		keyring[epochID] = epochKey
		if err := m.saveKeyring(localKey, keyring); err != nil {
			return err
		}
		targetRow.Revoked = true
		targetRow.RevokedAt = revocation.RevokedAt
		targetRow.RevokedBy = revocation.RevokedBy
		tx, err := ss.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin device revocation: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := saveDeviceRows(ctx, tx, []deviceRow{targetRow}, false); err != nil {
			return err
		}
		if err := mergeObservedTx(ctx, tx, filterObservedForRows(result.Observed, rows)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit device revocation: %w", err)
		}
		return nil
	}

	if _, err := remote.Publish(ctx, publishRequest{
		Identity:    identity,
		Objects:     wrapObjects,
		AllowCreate: false,
		Now:         now,
	}); err != nil {
		return err
	}
	keyring[epochID] = epochKey
	if err := m.saveKeyring(localKey, keyring); err != nil {
		return err
	}
	revocation = newRevocationRecord(deviceID, identity.DeviceID, now, ed25519.PrivateKey(identity.SigningKey))
	revocationRaw, err = json.Marshal(revocation)
	if err != nil {
		return ErrInvalidInput
	}
	if _, err := remote.Publish(ctx, publishRequest{
		Identity:    identity,
		Objects:     []publishObject{{Key: revocationObjectKey(deviceID), Raw: revocationRaw}},
		AllowCreate: false,
		Now:         now,
	}); err != nil {
		return err
	}
	targetRow.Revoked = true
	targetRow.RevokedAt = revocation.RevokedAt
	targetRow.RevokedBy = revocation.RevokedBy
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin device revocation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := saveDeviceRows(ctx, tx, []deviceRow{targetRow}, false); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit device revocation: %w", err)
	}
	return nil
}
