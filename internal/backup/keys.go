package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	URKSize = 32

	RecoveryEntropySize = 20

	recoveryChecksumSize = 2

	RecoveryKeyPrefix = "QTRK"
)

const (
	labelURKLocal       = "qterm/backup/v1/urk/local"
	labelRecoveryLocal  = "qterm/backup/v1/recovery/local"
	labelKeyringWrapped = "qterm/backup/v1/recovery/urk"
	labelConfig         = "qterm/backup/v1/local/config"

	aadURKLocal       = "qterm/backup/v1/aad/urk/local"
	aadRecoveryLocal  = "qterm/backup/v1/aad/recovery/local"
	aadKeyringWrapped = "qterm/backup/v1/aad/keyring/recovery"
	aadConfig         = "qterm/backup/v1/aad/config"
	aadManifest       = "qterm/backup/v1/aad/manifest"
	aadPayload        = "qterm/backup/v1/aad/payload"
)

const (
	formatKeyring        = "qterm-backup-keyring"
	formatURKRecord      = "qterm-backup-urk"
	formatRecoveryRecord = "qterm-backup-recovery"
	formatConfigRecord   = "qterm-backup-config"
)

var (
	ErrInvalidRecoveryKey = errors.New("invalid backup recovery key")

	ErrKeyringMismatch = errors.New("backup keyring mismatch")

	ErrRecoveryRequired = errors.New("backup recovery key required")

	ErrEnvelopeAuth = errors.New("backup envelope authentication failed")

	ErrUnsupportedVersion = errors.New("unsupported backup format version")
)

var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

func GenerateURK() ([]byte, error) {
	urk := make([]byte, URKSize)
	if _, err := io.ReadFull(rand.Reader, urk); err != nil {
		clear(urk)
		return nil, fmt.Errorf("generate backup root key: %w", err)
	}
	return urk, nil
}

func GenerateURKID() (string, error) {
	raw := make([]byte, 8)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return "", fmt.Errorf("generate backup key id: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

func validURKID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func GenerateRecoveryKey() (entropy []byte, encoded string, err error) {
	entropy = make([]byte, RecoveryEntropySize)
	if _, err := io.ReadFull(rand.Reader, entropy); err != nil {
		clear(entropy)
		return nil, "", fmt.Errorf("generate backup recovery key: %w", err)
	}
	encoded, err = EncodeRecoveryKey(entropy)
	if err != nil {
		clear(entropy)
		return nil, "", err
	}
	return entropy, encoded, nil
}

func recoveryChecksum(entropy []byte) []byte {
	sum := sha256.Sum256(append([]byte("qterm/backup/v1/recovery-checksum\x00"), entropy...))
	return sum[:recoveryChecksumSize]
}

func EncodeRecoveryKey(entropy []byte) (string, error) {
	if len(entropy) != RecoveryEntropySize {
		return "", ErrInvalidRecoveryKey
	}
	raw := make([]byte, 0, RecoveryEntropySize+recoveryChecksumSize)
	raw = append(raw, entropy...)
	raw = append(raw, recoveryChecksum(entropy)...)
	text := crockford.EncodeToString(raw)
	if len(text) != 36 {
		return "", ErrInvalidRecoveryKey
	}
	groups := make([]string, 0, 9)
	for i := 0; i < len(text); i += 4 {
		groups = append(groups, text[i:i+4])
	}
	return RecoveryKeyPrefix + "-" + strings.Join(groups, "-"), nil
}

func ParseRecoveryKey(input string) ([]byte, error) {
	normalized := strings.ToUpper(strings.TrimSpace(input))
	var b strings.Builder
	for _, r := range normalized {
		switch {
		case r == '-' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u00a0':
			continue
		case r == 'O':
			b.WriteByte('0')
		case r == 'I' || r == 'L':
			b.WriteByte('1')
		default:
			b.WriteRune(r)
		}
	}
	compact := b.String()
	compact = strings.TrimPrefix(compact, RecoveryKeyPrefix)
	if len(compact) != 36 {
		return nil, ErrInvalidRecoveryKey
	}
	raw, err := crockford.DecodeString(compact)
	if err != nil || len(raw) != RecoveryEntropySize+recoveryChecksumSize {
		return nil, ErrInvalidRecoveryKey
	}
	entropy := append([]byte(nil), raw[:RecoveryEntropySize]...)
	want := recoveryChecksum(entropy)
	if subtle.ConstantTimeCompare(raw[RecoveryEntropySize:], want) != 1 {
		clear(entropy)
		return nil, ErrInvalidRecoveryKey
	}
	return entropy, nil
}

type Keyring struct {
	Format     string                  `json:"format"`
	Version    int                     `json:"version"`
	URKID      string                  `json:"urkId"`
	Nonce      string                  `json:"nonce"`
	WrappedURK string                  `json:"wrappedUrk"`
	URKCheck   string                  `json:"urkCheck,omitempty"`
	Password   *PasswordKeyringWrapper `json:"password,omitempty"`
}

func deriveBackupKey(secret []byte, label string) ([]byte, error) {
	if len(secret) == 0 {
		return nil, errors.New("backup key derivation requires secret")
	}
	key, err := hkdf.Key(sha256.New, secret, nil, label, 32)
	if err != nil {
		return nil, fmt.Errorf("derive backup key: %w", err)
	}
	return key, nil
}

func sealGCM(key, plaintext, aad []byte) (nonce, ciphertext []byte, err error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, fmt.Errorf("create backup cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, fmt.Errorf("create backup aead: %w", err)
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("generate backup nonce: %w", err)
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, aad)
	return nonce, ciphertext, nil
}

func openGCM(key, nonce, ciphertext, aad []byte) ([]byte, error) {
	if len(nonce) != 12 || len(ciphertext) < 16 {
		return nil, ErrEnvelopeAuth
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	return plaintext, nil
}

func localAAD(prefix, urkID string) []byte {
	if urkID == "" {
		return []byte(prefix)
	}
	return []byte(prefix + "\x00" + urkID)
}

type sealedLocalRecord struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	URKID      string `json:"urkId,omitempty"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func sealLocalRecord(dek []byte, format, keyPurpose, aadPrefix, urkID string, plaintext []byte) ([]byte, error) {
	if len(dek) != 32 {
		return nil, errors.New("invalid data encryption key")
	}
	if urkID != "" && !validURKID(urkID) {
		return nil, errors.New("invalid backup key id")
	}
	key, err := deriveBackupKey(dek, keyPurpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	nonce, ciphertext, err := sealGCM(key, plaintext, localAAD(aadPrefix, urkID))
	if err != nil {
		return nil, err
	}
	record := sealedLocalRecord{
		Format:     format,
		Version:    1,
		URKID:      urkID,
		Nonce:      base64.RawStdEncoding.EncodeToString(nonce),
		Ciphertext: base64.RawStdEncoding.EncodeToString(ciphertext),
	}
	return json.Marshal(record)
}

func openLocalRecord(dek []byte, format, keyPurpose, aadPrefix string, data []byte, wantURKID bool) (string, []byte, error) {
	if len(dek) != 32 {
		return "", nil, errors.New("invalid data encryption key")
	}
	var record sealedLocalRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return "", nil, ErrEnvelopeAuth
	}
	if record.Format != format || record.Version != 1 {
		return "", nil, ErrUnsupportedVersion
	}
	if wantURKID && !validURKID(record.URKID) {
		return "", nil, ErrEnvelopeAuth
	}
	if !wantURKID && record.URKID != "" {
		return "", nil, ErrEnvelopeAuth
	}
	nonce, err := base64.RawStdEncoding.DecodeString(record.Nonce)
	if err != nil {
		return "", nil, ErrEnvelopeAuth
	}
	ciphertext, err := base64.RawStdEncoding.DecodeString(record.Ciphertext)
	if err != nil {
		return "", nil, ErrEnvelopeAuth
	}
	key, err := deriveBackupKey(dek, keyPurpose)
	if err != nil {
		return "", nil, err
	}
	defer clear(key)
	plaintext, err := openGCM(key, nonce, ciphertext, localAAD(aadPrefix, record.URKID))
	if err != nil {
		return "", nil, err
	}
	return record.URKID, plaintext, nil
}

func wrapURKWithDEK(dek []byte, urkID string, urk []byte) ([]byte, error) {
	if len(urk) != URKSize {
		return nil, errors.New("invalid backup root key")
	}
	return sealLocalRecord(dek, formatURKRecord, labelURKLocal, aadURKLocal, urkID, urk)
}

func unwrapURKWithDEK(dek, data []byte) (string, []byte, error) {
	urkID, urk, err := openLocalRecord(dek, formatURKRecord, labelURKLocal, aadURKLocal, data, true)
	if err != nil {
		return "", nil, err
	}
	if len(urk) != URKSize {
		clear(urk)
		return "", nil, ErrEnvelopeAuth
	}
	return urkID, urk, nil
}

func wrapRecoveryWithDEK(dek []byte, urkID string, entropy []byte) ([]byte, error) {
	if len(entropy) != RecoveryEntropySize {
		return nil, ErrInvalidRecoveryKey
	}
	return sealLocalRecord(dek, formatRecoveryRecord, labelRecoveryLocal, aadRecoveryLocal, urkID, entropy)
}

func unwrapRecoveryWithDEK(dek, data []byte) (string, []byte, error) {
	urkID, entropy, err := openLocalRecord(dek, formatRecoveryRecord, labelRecoveryLocal, aadRecoveryLocal, data, true)
	if err != nil {
		return "", nil, err
	}
	if len(entropy) != RecoveryEntropySize {
		clear(entropy)
		return "", nil, ErrEnvelopeAuth
	}
	return urkID, entropy, nil
}

func sealConfigWithDEK(dek []byte, cfg Config) ([]byte, error) {
	plaintext, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("encode backup config: %w", err)
	}
	defer clear(plaintext)
	return sealLocalRecord(dek, formatConfigRecord, labelConfig, aadConfig, "", plaintext)
}

func openConfigWithDEK(dek, data []byte) (Config, error) {
	_, plaintext, err := openLocalRecord(dek, formatConfigRecord, labelConfig, aadConfig, data, false)
	if err != nil {
		return Config{}, err
	}
	defer clear(plaintext)

	cfg, err := decodeStoredConfig(plaintext)
	if err != nil {
		return Config{}, err
	}
	normalizeConfig(&cfg)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func BuildKeyring(recoveryEntropy []byte, urkID string, urk []byte) ([]byte, error) {
	if len(urk) != URKSize || len(recoveryEntropy) != RecoveryEntropySize || !validURKID(urkID) {
		return nil, errors.New("invalid backup keyring input")
	}
	key, err := deriveBackupKey(recoveryEntropy, labelKeyringWrapped)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	nonce, ciphertext, err := sealGCM(key, urk, localAAD(aadKeyringWrapped, urkID))
	if err != nil {
		return nil, err
	}
	kr := Keyring{
		Format:     formatKeyring,
		Version:    1,
		URKID:      urkID,
		Nonce:      base64.RawStdEncoding.EncodeToString(nonce),
		WrappedURK: base64.RawStdEncoding.EncodeToString(ciphertext),
	}
	return json.Marshal(kr)
}

func ParseKeyring(data []byte) (*Keyring, error) {
	if len(data) == 0 || len(data) > 64*1024 {
		return nil, ErrEnvelopeAuth
	}
	var kr Keyring
	if err := json.Unmarshal(data, &kr); err != nil {
		return nil, ErrEnvelopeAuth
	}
	if kr.Format != formatKeyring {
		return nil, ErrUnsupportedVersion
	}
	if !validURKID(kr.URKID) {
		return nil, ErrEnvelopeAuth
	}
	if _, err := base64.RawStdEncoding.DecodeString(kr.Nonce); err != nil {
		return nil, ErrEnvelopeAuth
	}
	if _, err := base64.RawStdEncoding.DecodeString(kr.WrappedURK); err != nil {
		return nil, ErrEnvelopeAuth
	}
	switch kr.Version {
	case 1:

		if kr.URKCheck != "" || kr.Password != nil {
			return nil, ErrEnvelopeAuth
		}
	case 2:
		if err := validateKeyringV2(&kr); err != nil {
			return nil, err
		}
	default:
		return nil, ErrUnsupportedVersion
	}
	return &kr, nil
}

func OpenKeyring(recoveryEntropy []byte, kr *Keyring) ([]byte, error) {
	if kr == nil || kr.Format != formatKeyring || !validURKID(kr.URKID) || len(recoveryEntropy) != RecoveryEntropySize {
		return nil, ErrInvalidRecoveryKey
	}
	if kr.Version != 1 && kr.Version != 2 {
		return nil, ErrInvalidRecoveryKey
	}
	if kr.Version == 2 {

		if err := validateKeyringV2(kr); err != nil {
			return nil, ErrInvalidRecoveryKey
		}
	}
	nonce, err := base64.RawStdEncoding.DecodeString(kr.Nonce)
	if err != nil {
		return nil, ErrInvalidRecoveryKey
	}
	ciphertext, err := base64.RawStdEncoding.DecodeString(kr.WrappedURK)
	if err != nil {
		return nil, ErrInvalidRecoveryKey
	}
	key, err := deriveBackupKey(recoveryEntropy, labelKeyringWrapped)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	urk, err := openGCM(key, nonce, ciphertext, localAAD(aadKeyringWrapped, kr.URKID))
	if err != nil || len(urk) != URKSize {
		clear(urk)
		return nil, ErrKeyringMismatch
	}
	if kr.Version == 2 {
		if err := verifyKeyringURKCheck(kr, kr.URKID, urk); err != nil {
			clear(urk)
			return nil, err
		}
	}
	return urk, nil
}
