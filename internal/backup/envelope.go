package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
)

type ObjectKind byte

const (
	KindManifest ObjectKind = 1

	KindPayload ObjectKind = 2
)

const (
	envelopeMagic           = "QTBK"
	envelopeVersion         = 1
	envelopeCipherAES256GCM = 1
	envelopeHeaderSize      = 20
	envelopeAuthTagSize     = 16
	envelopeNonceSize       = 12

	EnvelopeOverhead = envelopeHeaderSize + envelopeAuthTagSize
)

func validSnapshotID(id string) bool {
	if len(id) < 8 || len(id) > 96 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func objectKeyLabel(snapshotID string, kind ObjectKind) (string, error) {
	if !validSnapshotID(snapshotID) {
		return "", ErrEnvelopeAuth
	}
	switch kind {
	case KindManifest:
		return "qterm/backup/v1/object/" + snapshotID + "/manifest", nil
	case KindPayload:
		return "qterm/backup/v1/object/" + snapshotID + "/payload", nil
	default:
		return "", ErrEnvelopeAuth
	}
}

func deriveObjectKey(urk []byte, snapshotID string, kind ObjectKind) ([]byte, error) {
	if len(urk) != URKSize {
		return nil, errors.New("invalid backup root key")
	}
	label, err := objectKeyLabel(snapshotID, kind)
	if err != nil {
		return nil, err
	}
	return deriveBackupKey(urk, label)
}

func SealBackupEnvelope(kind ObjectKind, snapshotID string, urk, plaintext []byte) ([]byte, error) {
	key, err := deriveObjectKey(urk, snapshotID, kind)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	header := make([]byte, envelopeHeaderSize)
	copy(header[0:4], envelopeMagic)
	header[4] = envelopeVersion
	header[5] = envelopeCipherAES256GCM
	header[6] = byte(kind)
	header[7] = 0
	nonce := header[8:20]
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate backup nonce: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create backup cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create backup aead: %w", err)
	}
	aad := make([]byte, 0, len(header)+len(snapshotID))
	aad = append(aad, header...)
	aad = append(aad, snapshotID...)
	ciphertext := gcm.Seal(nil, nonce, plaintext, aad)
	out := make([]byte, 0, len(header)+len(ciphertext))
	out = append(out, header...)
	out = append(out, ciphertext...)
	return out, nil
}

func OpenBackupEnvelope(kind ObjectKind, snapshotID string, urk, data []byte) ([]byte, error) {
	if len(data) < envelopeHeaderSize+envelopeAuthTagSize {
		return nil, ErrEnvelopeAuth
	}
	if string(data[0:4]) != envelopeMagic {
		return nil, ErrEnvelopeAuth
	}
	if data[4] != envelopeVersion || data[5] != envelopeCipherAES256GCM {
		return nil, ErrUnsupportedVersion
	}
	if data[6] != byte(kind) || data[7] != 0 {
		return nil, ErrEnvelopeAuth
	}
	header := data[:envelopeHeaderSize]
	nonce := data[8:20]
	ciphertext := data[envelopeHeaderSize:]
	key, err := deriveObjectKey(urk, snapshotID, kind)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	aad := make([]byte, 0, len(header)+len(snapshotID))
	aad = append(aad, header...)
	aad = append(aad, snapshotID...)
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	return plaintext, nil
}

func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	const hexDigits = "0123456789abcdef"
	out := make([]byte, len(sum)*2)
	for i, b := range sum {
		out[i*2] = hexDigits[b>>4]
		out[i*2+1] = hexDigits[b&0x0f]
	}
	return string(out)
}
