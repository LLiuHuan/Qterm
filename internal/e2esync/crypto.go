package e2esync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	deviceRecordFormat      = "qterm-sync-device/v1"
	deviceDisplayNameFormat = "qterm-sync-device-display-name/v1"
	revocationRecordFormat  = "qterm-sync-revoke/v1"
	keyWrapFormat           = "qterm-sync-key/v1"
	inviteFormat            = "qterm-sync-invite/v1"
	invitePayloadFormat     = "qterm-sync-invite-payload/v1"
	opFormat                = "qterm-sync-op/v1"
	recordEnvelopeVersion   = "qterm-sync-record/v1"

	inviteCodePrefix = "QTSYNC-"
	inviteSecretSize = 16
	maxEpochs        = 1024
	maxKeyWraps      = 4096
	maxInviteBytes   = 64 << 20
	maxOpFieldBytes  = 512
)

type deviceIdentity struct {
	Version     int    `json:"version"`
	DeviceID    string `json:"deviceId"`
	SigningKey  []byte `json:"signingKey"`
	WrappingKey []byte `json:"wrappingKey"`
}

type deviceRecord struct {
	Format      string `json:"format"`
	DeviceID    string `json:"deviceId"`
	Name        string `json:"name"`
	SigningKey  string `json:"signingKey"`
	WrappingKey string `json:"wrappingKey"`
	CreatedAt   string `json:"createdAt"`
	ApprovedBy  string `json:"approvedBy"`
	Signature   string `json:"signature"`

	DisplayName          string `json:"displayName,omitempty"`
	DisplayNameSignature string `json:"displayNameSignature,omitempty"`
}

type revocationRecord struct {
	Format    string `json:"format"`
	DeviceID  string `json:"deviceId"`
	RevokedBy string `json:"revokedBy"`
	RevokedAt string `json:"revokedAt"`
	Signature string `json:"signature"`
}

type keyWrapRecord struct {
	Format            string `json:"format"`
	EpochID           string `json:"epochId"`
	RecipientDeviceID string `json:"recipientDeviceId"`
	SenderDeviceID    string `json:"senderDeviceId"`
	EphemeralPublic   string `json:"ephemeralPublicKey"`
	Nonce             []byte `json:"nonce"`
	Ciphertext        []byte `json:"ciphertext"`
	Signature         string `json:"signature"`
}

type inviteObject struct {
	Format     string `json:"format"`
	PairID     string `json:"pairId"`
	CreatedAt  string `json:"createdAt"`
	ExpiresAt  string `json:"expiresAt"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

type invitePayload struct {
	Format                   string            `json:"format"`
	PairID                   string            `json:"pairId"`
	InviterRecord            deviceRecord      `json:"inviterRecord"`
	DeviceRecord             deviceRecord      `json:"deviceRecord"`
	DevicePrivateSigningKey  []byte            `json:"devicePrivateSigningKey"`
	DevicePrivateWrappingKey []byte            `json:"devicePrivateWrappingKey"`
	Keyring                  map[string][]byte `json:"keyring"`
	IncludeCredentials       bool              `json:"includeCredentials"`
	TargetFingerprint        string            `json:"targetFingerprint"`
}

type opRecord struct {
	Format     string            `json:"format"`
	Epoch      string            `json:"epoch"`
	Origin     string            `json:"origin"`
	Seq        uint64            `json:"seq"`
	Record     string            `json:"record"`
	HLC        uint64            `json:"hlc"`
	Version    map[string]uint64 `json:"version"`
	Deleted    bool              `json:"deleted"`
	Nonce      []byte            `json:"nonce"`
	Ciphertext []byte            `json:"ciphertext"`
}

type opPlaintext struct {
	Version    int             `json:"version"`
	Collection string          `json:"collection"`
	RecordID   string          `json:"recordId"`
	Data       json.RawMessage `json:"data,omitempty"`
}

func randomBytes(n int) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return nil, fmt.Errorf("read random bytes: %w", err)
	}
	return buf, nil
}

func randomHex(n int) (string, error) {
	buf, err := randomBytes(n)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func newDeviceIdentity() (deviceIdentity, error) {
	id := deviceIdentity{Version: Version}
	deviceID, err := randomHex(8)
	if err != nil {
		return id, err
	}
	_, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return id, fmt.Errorf("generate device signing key: %w", err)
	}
	wrappingKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		clear(signingKey)
		return id, fmt.Errorf("generate device wrapping key: %w", err)
	}
	id.DeviceID = deviceID
	id.SigningKey = append([]byte(nil), signingKey...)
	id.WrappingKey = append([]byte(nil), wrappingKey.Bytes()...)
	return id, nil
}

func validateIdentity(id deviceIdentity) error {
	if id.Version != Version || !isValidDeviceID(id.DeviceID) || len(id.SigningKey) != ed25519.PrivateKeySize || len(id.WrappingKey) != 32 {
		return ErrIntegrity
	}
	if _, err := ecdh.X25519().NewPrivateKey(id.WrappingKey); err != nil {
		return ErrIntegrity
	}
	return nil
}

func (id deviceIdentity) publicKeys() ([]byte, []byte) {
	signing := ed25519.PrivateKey(id.SigningKey).Public().(ed25519.PublicKey)
	private, err := ecdh.X25519().NewPrivateKey(id.WrappingKey)
	if err != nil {
		return signing, nil
	}
	wrapping := private.PublicKey().Bytes()
	return signing, wrapping
}

func signingPublicKey(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, ErrIntegrity
	}
	return raw, nil
}

func wrappingPublicKey(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != 32 {
		return nil, ErrIntegrity
	}
	if _, err := ecdh.X25519().NewPublicKey(raw); err != nil {
		return nil, ErrIntegrity
	}
	return raw, nil
}

func canonicalDeviceFields(rec deviceRecord) string {
	return strings.Join([]string{deviceRecordFormat, rec.DeviceID, rec.Name, rec.SigningKey, rec.WrappingKey, rec.CreatedAt, rec.ApprovedBy}, "\x1f")
}

func newDeviceRecord(identity deviceIdentity, name string, createdAt time.Time, approvedBy string, signer ed25519.PrivateKey) (deviceRecord, error) {
	signing, wrapping := identity.publicKeys()
	rec := deviceRecord{
		Format:      deviceRecordFormat,
		DeviceID:    identity.DeviceID,
		Name:        name,
		SigningKey:  base64.StdEncoding.EncodeToString(signing),
		WrappingKey: base64.StdEncoding.EncodeToString(wrapping),
		CreatedAt:   createdAt.UTC().Format(time.RFC3339Nano),
		ApprovedBy:  approvedBy,
	}
	rec.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(signer, []byte(canonicalDeviceFields(rec))))
	return rec, nil
}

func sameDeviceApproval(left, right deviceRecord) bool {
	left.DisplayName, left.DisplayNameSignature = "", ""
	right.DisplayName, right.DisplayNameSignature = "", ""
	return left == right
}

func (rec deviceRecord) effectiveName() string {
	if rec.DisplayName != "" {
		return rec.DisplayName
	}
	return rec.Name
}

func canonicalDisplayNameFields(rec deviceRecord) string {

	return strings.Join([]string{deviceDisplayNameFormat, rec.DeviceID, rec.Signature, rec.DisplayName}, "\x1f")
}

func withDeviceDisplayName(rec deviceRecord, identity deviceIdentity, name string) (deviceRecord, error) {
	if identity.DeviceID != rec.DeviceID || validateIdentity(identity) != nil {
		return deviceRecord{}, ErrIntegrity
	}
	signing, _ := identity.publicKeys()
	if base64Encode(signing) != rec.SigningKey {
		return deviceRecord{}, ErrIntegrity
	}
	if name == "" {
		return rec, nil
	}
	if !validDeviceName(name) {
		return deviceRecord{}, ErrInvalidInput
	}
	rec.DisplayName = name
	rec.DisplayNameSignature = base64Encode(ed25519.Sign(ed25519.PrivateKey(identity.SigningKey), []byte(canonicalDisplayNameFields(rec))))
	return rec, nil
}

func verifyDeviceDisplayName(rec deviceRecord) error {
	if rec.DisplayName == "" && rec.DisplayNameSignature == "" {
		return nil
	}
	if !validDeviceName(rec.DisplayName) || rec.DisplayNameSignature == "" {
		return ErrIntegrity
	}
	pub, err := signingPublicKey(rec.SigningKey)
	if err != nil {
		return ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(rec.DisplayNameSignature)
	if err != nil || len(sig) != ed25519.SignatureSize ||
		!ed25519.Verify(pub, []byte(canonicalDisplayNameFields(rec)), sig) {
		return ErrIntegrity
	}
	return nil
}

func validateDeviceRecordShape(rec deviceRecord) error {
	if rec.Format != deviceRecordFormat || !isValidDeviceID(rec.DeviceID) || !validDeviceName(rec.Name) || !isValidDeviceID(rec.ApprovedBy) {
		return ErrIntegrity
	}
	if _, err := signingPublicKey(rec.SigningKey); err != nil {
		return ErrIntegrity
	}
	if _, err := wrappingPublicKey(rec.WrappingKey); err != nil {
		return ErrIntegrity
	}
	created, err := time.Parse(time.RFC3339Nano, rec.CreatedAt)
	if err != nil || created.IsZero() {
		return ErrIntegrity
	}
	if _, err := base64.StdEncoding.DecodeString(rec.Signature); err != nil {
		return ErrIntegrity
	}
	return nil
}

func verifyDeviceRecord(rec deviceRecord, approverSigningPublic string) error {
	if err := validateDeviceRecordShape(rec); err != nil {
		return err
	}
	pubEncoded, err := base64.StdEncoding.DecodeString(approverSigningPublic)
	if err != nil || len(pubEncoded) != ed25519.PublicKeySize {
		return ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(rec.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrIntegrity
	}
	if !ed25519.Verify(pubEncoded, []byte(canonicalDeviceFields(rec)), sig) {
		return ErrIntegrity
	}
	return verifyDeviceDisplayName(rec)
}

func canonicalRevocationFields(rec revocationRecord) string {
	return strings.Join([]string{revocationRecordFormat, rec.DeviceID, rec.RevokedBy, rec.RevokedAt}, "\x1f")
}

func newRevocationRecord(deviceID, revokedBy string, revokedAt time.Time, signer ed25519.PrivateKey) revocationRecord {
	rec := revocationRecord{
		Format:    revocationRecordFormat,
		DeviceID:  deviceID,
		RevokedBy: revokedBy,
		RevokedAt: revokedAt.UTC().Format(time.RFC3339Nano),
	}
	rec.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(signer, []byte(canonicalRevocationFields(rec))))
	return rec
}

func validateRevocationRecord(rec revocationRecord, revokerSigningPublic string) error {
	if rec.Format != revocationRecordFormat || !isValidDeviceID(rec.DeviceID) || !isValidDeviceID(rec.RevokedBy) || rec.DeviceID == rec.RevokedBy {
		return ErrIntegrity
	}
	if _, err := time.Parse(time.RFC3339Nano, rec.RevokedAt); err != nil {
		return ErrIntegrity
	}
	pub, err := base64.StdEncoding.DecodeString(revokerSigningPublic)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(rec.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrIntegrity
	}
	if !ed25519.Verify(pub, []byte(canonicalRevocationFields(rec)), sig) {
		return ErrIntegrity
	}
	return nil
}

func sealAEAD(key, aad, plaintext []byte) ([]byte, []byte, error) {
	if len(key) != 32 {
		return nil, nil, ErrIntegrity
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, ErrIntegrity
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, ErrIntegrity
	}
	nonce, err := randomBytes(gcm.NonceSize())
	if err != nil {
		return nil, nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, aad)
	return nonce, ciphertext, nil
}

func openAEAD(key, aad, nonce, ciphertext []byte) ([]byte, error) {
	if len(key) != 32 || len(nonce) != 12 || len(ciphertext) < 16 {
		return nil, ErrIntegrity
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrIntegrity
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrIntegrity
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrIntegrity
	}
	return plaintext, nil
}

func deriveLocalStateKey(syncKey []byte) ([]byte, error) {
	if len(syncKey) != 32 {
		return nil, ErrIntegrity
	}
	key, err := hkdf.Key(sha256.New, syncKey, nil, "qterm/sync/v1/local-state", 32)
	if err != nil {
		return nil, fmt.Errorf("derive local sync state key: %w", err)
	}
	return key, nil
}

func sealLocal(localKey, aad, plaintext []byte) ([]byte, error) {
	nonce, ciphertext, err := sealAEAD(localKey, aad, plaintext)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(nonce)+len(ciphertext))
	out = append(out, nonce...)
	out = append(out, ciphertext...)
	return out, nil
}

func openLocal(localKey, aad, sealed []byte) ([]byte, error) {
	if len(sealed) < 12+16 {
		return nil, ErrIntegrity
	}
	return openAEAD(localKey, aad, sealed[:12], sealed[12:])
}

func localRecordAAD(key string) []byte {
	return []byte("record:" + key)
}

func encodeInviteCode(pairID string, secret []byte) string {
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	return inviteCodePrefix + pairID + "-" + encoded
}

func parseInviteCode(code string) (string, []byte, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if !strings.HasPrefix(normalized, inviteCodePrefix) {
		return "", nil, ErrInvalidInvite
	}
	rest := strings.TrimPrefix(normalized, inviteCodePrefix)
	parts := strings.Split(rest, "-")
	if len(parts) != 2 || !isLowerHex(strings.ToLower(parts[0]), 8) {
		return "", nil, ErrInvalidInvite
	}
	pairID := strings.ToLower(parts[0])
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(parts[1])
	if err != nil || len(secret) != inviteSecretSize {
		return "", nil, ErrInvalidInvite
	}
	return pairID, secret, nil
}

func inviteKey(secret []byte, pairID string) ([]byte, error) {
	if len(secret) != inviteSecretSize {
		return nil, ErrInvalidInvite
	}
	key, err := hkdf.Key(sha256.New, secret, nil, "qterm/sync/v1/invite/"+pairID, 32)
	if err != nil {
		return nil, fmt.Errorf("derive invite key: %w", err)
	}
	return key, nil
}

func inviteAAD(pairID, createdAt, expiresAt string) []byte {
	return []byte(inviteFormat + "\x00" + pairID + "\x00" + createdAt + "\x00" + expiresAt)
}

func epochKeyForOp(epochKey []byte, epochID, record string) ([]byte, error) {
	if len(epochKey) != 32 || !validEpochID(epochID) || !isLowerHex(record, 64) {
		return nil, ErrIntegrity
	}
	key, err := hkdf.Key(sha256.New, epochKey, []byte(epochID), "qterm/sync/v1/record/"+record, 32)
	if err != nil {
		return nil, fmt.Errorf("derive record key: %w", err)
	}
	return key, nil
}

func opVersionAAD(version map[string]uint64) string {
	if len(version) == 0 {
		return ""
	}
	ids := make([]string, 0, len(version))
	for id := range version {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(';')
		}
		b.WriteString(id)
		b.WriteByte('=')
		b.WriteString(strconv.FormatUint(version[id], 10))
	}
	return b.String()
}

func opAAD(op opRecord) []byte {

	return []byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s\x00%d\x00%t\x00%s", opFormat, op.Epoch, op.Origin, op.Seq, op.Record, op.HLC, op.Deleted, opVersionAAD(op.Version)))
}

func validEpochID(value string) bool {
	if len(value) != 22 || !strings.HasPrefix(value, "e-") || value[15] != '-' {
		return false
	}
	for i := 2; i < 15; i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return isLowerHex(value[16:], 6)
}

func validPairID(value string) bool {
	return isLowerHex(value, 8)
}

func newEpochID(keyring map[string][]byte, now time.Time) (string, error) {
	millis := now.UTC().UnixMilli()
	for _, existing := range keyring {
		_ = existing
	}

	for id := range keyring {
		if len(id) == 22 {
			if ms, err := parseInt64(id[2:15]); err == nil && ms >= millis {
				millis = ms + 1
			}
		}
	}
	suffix, err := randomHex(3)
	if err != nil {
		return "", err
	}
	if millis <= 0 || millis > 9999999999999 {
		return "", ErrInvalidInput
	}
	return fmt.Sprintf("e-%013d-%s", millis, suffix), nil
}

func parseInt64(value string) (int64, error) {
	var result int64
	if value == "" {
		return 0, ErrInvalidInput
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, ErrInvalidInput
		}
		result = result*10 + int64(value[i]-'0')
	}
	return result, nil
}

func currentEpochID(keyring map[string][]byte) string {
	best := ""
	for id := range keyring {
		if id > best {
			best = id
		}
	}
	return best
}

func cloneKeyring(src map[string][]byte) map[string][]byte {
	dst := make(map[string][]byte, len(src))
	for id, key := range src {
		dst[id] = append([]byte(nil), key...)
	}
	return dst
}

func validateKeyring(keyring map[string][]byte) error {
	if len(keyring) == 0 || len(keyring) > maxEpochs {
		return ErrIntegrity
	}
	for id, key := range keyring {
		if !validEpochID(id) || len(key) != 32 {
			return ErrIntegrity
		}
	}
	return nil
}

func wrapEpochKey(epochID string, epochKey []byte, recipientID, recipientWrappingPublic string, sender deviceIdentity, now time.Time) (keyWrapRecord, error) {
	recipientPubRaw, err := wrappingPublicKey(recipientWrappingPublic)
	if err != nil {
		return keyWrapRecord{}, err
	}
	recipientPub, err := ecdh.X25519().NewPublicKey(recipientPubRaw)
	if err != nil {
		return keyWrapRecord{}, ErrIntegrity
	}
	ephemeral, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return keyWrapRecord{}, fmt.Errorf("generate ephemeral wrapping key: %w", err)
	}
	shared, err := ephemeral.ECDH(recipientPub)
	if err != nil {
		return keyWrapRecord{}, ErrIntegrity
	}
	epk := ephemeral.PublicKey().Bytes()
	nonce, ciphertext, err := sealAEADForWrap(shared, epochID, recipientID, sender.DeviceID, epk, epochKey)
	if err != nil {
		return keyWrapRecord{}, err
	}
	rec := keyWrapRecord{
		Format:            keyWrapFormat,
		EpochID:           epochID,
		RecipientDeviceID: recipientID,
		SenderDeviceID:    sender.DeviceID,
		EphemeralPublic:   base64.StdEncoding.EncodeToString(epk),
		Nonce:             nonce,
		Ciphertext:        ciphertext,
	}
	rec.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(sender.SigningKey), []byte(canonicalKeyWrapFields(rec))))
	return rec, nil
}

func sealAEADForWrap(shared []byte, epochID, recipientID, senderID string, epk, epochKey []byte) ([]byte, []byte, error) {
	key, err := hkdf.Key(sha256.New, shared, nil, "qterm/sync/v1/key-wrap/"+epochID+"/"+recipientID+"/"+senderID, 32)
	if err != nil {
		return nil, nil, fmt.Errorf("derive key wrap key: %w", err)
	}
	aad := []byte(keyWrapFormat + "\x00" + epochID + "\x00" + recipientID + "\x00" + senderID + "\x00" + base64.StdEncoding.EncodeToString(epk))
	return sealAEAD(key, aad, epochKey)
}

func canonicalKeyWrapFields(rec keyWrapRecord) string {
	return strings.Join([]string{keyWrapFormat, rec.EpochID, rec.RecipientDeviceID, rec.SenderDeviceID, rec.EphemeralPublic, base64.StdEncoding.EncodeToString(rec.Nonce), base64.StdEncoding.EncodeToString(rec.Ciphertext)}, "\x1f")
}

func validateKeyWrapShape(rec keyWrapRecord) error {
	if rec.Format != keyWrapFormat || !validEpochID(rec.EpochID) || !isValidDeviceID(rec.RecipientDeviceID) || !isValidDeviceID(rec.SenderDeviceID) {
		return ErrIntegrity
	}
	if _, err := base64.StdEncoding.DecodeString(rec.EphemeralPublic); err != nil {
		return ErrIntegrity
	}
	if len(rec.EphemeralPublic) != 44 {
		return ErrIntegrity
	}
	if len(rec.Nonce) != 12 || len(rec.Ciphertext) < 16 || len(rec.Ciphertext) > 1024 {
		return ErrIntegrity
	}
	if _, err := base64.StdEncoding.DecodeString(rec.Signature); err != nil {
		return ErrIntegrity
	}
	return nil
}

func unwrapEpochKey(rec keyWrapRecord, senderSigningPublic string, recipient deviceIdentity) ([]byte, error) {
	if err := validateKeyWrapShape(rec); err != nil {
		return nil, err
	}
	if rec.RecipientDeviceID != recipient.DeviceID {
		return nil, ErrIntegrity
	}
	pub, err := base64.StdEncoding.DecodeString(senderSigningPublic)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, ErrIntegrity
	}
	sig, err := base64.StdEncoding.DecodeString(rec.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, ErrIntegrity
	}
	if !ed25519.Verify(pub, []byte(canonicalKeyWrapFields(rec)), sig) {
		return nil, ErrIntegrity
	}
	epkRaw, err := base64.StdEncoding.DecodeString(rec.EphemeralPublic)
	if err != nil || len(epkRaw) != 32 {
		return nil, ErrIntegrity
	}
	epk, err := ecdh.X25519().NewPublicKey(epkRaw)
	if err != nil {
		return nil, ErrIntegrity
	}
	private, err := ecdh.X25519().NewPrivateKey(recipient.WrappingKey)
	if err != nil {
		return nil, ErrIntegrity
	}
	shared, err := private.ECDH(epk)
	if err != nil {
		return nil, ErrIntegrity
	}
	key, err := hkdf.Key(sha256.New, shared, nil, "qterm/sync/v1/key-wrap/"+rec.EpochID+"/"+rec.RecipientDeviceID+"/"+rec.SenderDeviceID, 32)
	if err != nil {
		return nil, ErrIntegrity
	}
	aad := []byte(keyWrapFormat + "\x00" + rec.EpochID + "\x00" + rec.RecipientDeviceID + "\x00" + rec.SenderDeviceID + "\x00" + rec.EphemeralPublic)
	plaintext, err := openAEAD(key, aad, rec.Nonce, rec.Ciphertext)
	if err != nil || len(plaintext) != 32 {
		return nil, ErrIntegrity
	}
	return plaintext, nil
}

func validateOpShape(op opRecord, expectedOrigin string, expectedSeq uint64) error {
	if op.Format != opFormat || !validEpochID(op.Epoch) || !isValidDeviceID(op.Origin) || op.Seq == 0 || op.Seq >= 1_000_000_000_000 {
		return ErrIntegrity
	}
	if expectedOrigin != "" && op.Origin != expectedOrigin {
		return ErrIntegrity
	}
	if expectedSeq != 0 && op.Seq != expectedSeq {
		return ErrIntegrity
	}
	if !isLowerHex(op.Record, 64) || op.HLC == 0 || op.HLC > uint64(1)<<62 {
		return ErrIntegrity
	}
	if len(op.Version) == 0 || len(op.Version) > maxEpochs {
		return ErrIntegrity
	}
	for deviceID, counter := range op.Version {
		if !isValidDeviceID(deviceID) || counter == 0 || counter > uint64(1)<<60 {
			return ErrIntegrity
		}
	}
	if len(op.Nonce) != 12 || len(op.Ciphertext) < 16 || len(op.Ciphertext) > MaxRecordBytes+1024 {
		return ErrIntegrity
	}
	return nil
}

func sealOp(op opRecord, epochKey []byte, plaintext opPlaintext) (opRecord, error) {
	raw, err := json.Marshal(plaintext)
	if err != nil {
		return opRecord{}, fmt.Errorf("encode sync record: %w", err)
	}
	key, err := epochKeyForOp(epochKey, op.Epoch, op.Record)
	if err != nil {
		return opRecord{}, err
	}
	nonce, ciphertext, err := sealAEAD(key, opAAD(op), raw)
	if err != nil {
		return opRecord{}, err
	}
	op.Format = opFormat
	op.Nonce = nonce
	op.Ciphertext = ciphertext
	clear(raw)
	return op, nil
}

func decryptOp(op opRecord, keyring map[string][]byte) (opPlaintext, error) {
	epochKey, ok := keyring[op.Epoch]
	if !ok {
		return opPlaintext{}, ErrIntegrity
	}
	key, err := epochKeyForOp(epochKey, op.Epoch, op.Record)
	if err != nil {
		return opPlaintext{}, ErrIntegrity
	}
	raw, err := openAEAD(key, opAAD(op), op.Nonce, op.Ciphertext)
	if err != nil {
		return opPlaintext{}, ErrIntegrity
	}
	defer clear(raw)
	var plaintext opPlaintext
	if err := json.Unmarshal(raw, &plaintext); err != nil {
		return opPlaintext{}, ErrIntegrity
	}
	if plaintext.Version != 1 || !validCollection(plaintext.Collection) || !validRecordID(plaintext.RecordID) {
		return opPlaintext{}, ErrIntegrity
	}
	if recordHash(plaintext.Collection, plaintext.RecordID) != op.Record {
		return opPlaintext{}, ErrIntegrity
	}
	if op.Deleted {
		if len(plaintext.Data) != 0 {
			return opPlaintext{}, ErrIntegrity
		}
	} else {
		if len(plaintext.Data) == 0 || len(plaintext.Data) > MaxRecordBytes {
			return opPlaintext{}, ErrIntegrity
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(plaintext.Data, &obj); err != nil || obj == nil {
			return opPlaintext{}, ErrIntegrity
		}
	}
	return plaintext, nil
}

func base64Encode(raw []byte) string {
	return base64.StdEncoding.EncodeToString(raw)
}

func hexLower(raw []byte) string {
	return hex.EncodeToString(raw)
}

var _ = errors.Is
