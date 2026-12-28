package backup

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	KeyringVersionLegacy = 1

	KeyringVersionPassword = 2

	PasswordMinRunes = 12
	PasswordMaxRunes = 128
	PasswordMaxBytes = 512

	passwordMinDistinctRunes = 5

	passwordMaxOpenBytes = 1024

	passwordSaltSize    = 16
	passwordNonceSize   = 12
	passwordKeySize     = 32
	passwordWrappedSize = passwordKeySize + 16
	keyringCheckSize    = 16

	passwordKDFName = "argon2id"

	aadKeyringPassword = "qterm-backup-keyring\x00v2\x00password"

	aadKeyringURKCheck = "qterm-backup-keyring\x00v2\x00urkCheck\x00"

	labelKeyringCheck = "qterm/backup/v2/keyring/check"
)

const (
	passwordArgonTime    uint32 = 3
	passwordArgonMemory  uint32 = 64 * 1024
	passwordArgonThreads uint8  = 4
)

type PasswordKeyringWrapper struct {
	KDF        string `json:"kdf"`
	KDFVersion int    `json:"kdfVersion"`
	Time       uint32 `json:"time"`
	Memory     uint32 `json:"memory"`
	Threads    uint8  `json:"threads"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	WrappedURK string `json:"wrappedUrk"`
}

func validateBackupPassword(password string) error {
	if len(password) > PasswordMaxBytes || !utf8.ValidString(password) {
		return ErrWeakPassword
	}
	runes := []rune(password)
	if len(runes) < PasswordMinRunes || len(runes) > PasswordMaxRunes {
		return ErrWeakPassword
	}
	distinct := make(map[rune]struct{}, passwordMinDistinctRunes)
	for i, r := range runes {

		if unicode.IsControl(r) {
			return ErrWeakPassword
		}
		if (i == 0 || i == len(runes)-1) && unicode.IsSpace(r) {
			return ErrWeakPassword
		}
		distinct[r] = struct{}{}
	}
	if len(distinct) < passwordMinDistinctRunes {
		return ErrWeakPassword
	}
	return nil
}

func validatePasswordWrapper(w *PasswordKeyringWrapper) error {
	if w == nil {
		return ErrUnsupportedVersion
	}
	if w.KDF != passwordKDFName ||
		w.KDFVersion != argon2.Version ||
		w.Time != passwordArgonTime ||
		w.Memory != passwordArgonMemory ||
		w.Threads != passwordArgonThreads {
		return ErrUnsupportedVersion
	}
	salt, err := base64.RawStdEncoding.DecodeString(w.Salt)
	if err != nil {
		return ErrEnvelopeAuth
	}
	nonce, err := base64.RawStdEncoding.DecodeString(w.Nonce)
	if err != nil {
		return ErrEnvelopeAuth
	}
	wrapped, err := base64.RawStdEncoding.DecodeString(w.WrappedURK)
	if err != nil {
		return ErrEnvelopeAuth
	}
	if len(salt) != passwordSaltSize || len(nonce) != passwordNonceSize || len(wrapped) != passwordWrappedSize {
		return ErrUnsupportedVersion
	}
	return nil
}

func validateKeyringV2(kr *Keyring) error {
	if kr == nil || kr.Version != KeyringVersionPassword {
		return ErrUnsupportedVersion
	}
	if kr.Password == nil || kr.URKCheck == "" {
		return ErrUnsupportedVersion
	}
	check, err := base64.RawStdEncoding.DecodeString(kr.URKCheck)
	if err != nil {
		return ErrEnvelopeAuth
	}
	if len(check) != keyringCheckSize {
		return ErrUnsupportedVersion
	}
	nonce, err := base64.RawStdEncoding.DecodeString(kr.Nonce)
	if err != nil {
		return ErrEnvelopeAuth
	}
	wrapped, err := base64.RawStdEncoding.DecodeString(kr.WrappedURK)
	if err != nil {
		return ErrEnvelopeAuth
	}
	if len(nonce) != passwordNonceSize || len(wrapped) != passwordWrappedSize {
		return ErrUnsupportedVersion
	}
	if err := validatePasswordWrapper(kr.Password); err != nil {
		return err
	}
	return nil
}

func computeKeyringURKCheck(urkID string, urk []byte) ([]byte, error) {
	if !validURKID(urkID) || len(urk) != URKSize {
		return nil, errors.New("invalid backup keyring input")
	}
	key, err := deriveBackupKey(urk, labelKeyringCheck)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(aadKeyringURKCheck))
	_, _ = mac.Write([]byte(urkID))
	return mac.Sum(nil)[:keyringCheckSize], nil
}

func verifyKeyringURKCheck(kr *Keyring, urkID string, urk []byte) error {
	if kr == nil || kr.URKCheck == "" {
		return ErrUnsupportedVersion
	}
	got, err := base64.RawStdEncoding.DecodeString(kr.URKCheck)
	if err != nil {
		return ErrEnvelopeAuth
	}
	if len(got) != keyringCheckSize {
		return ErrUnsupportedVersion
	}
	want, err := computeKeyringURKCheck(urkID, urk)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return ErrKeyringMismatch
	}
	return nil
}

func WrapURKWithPassword(password, urkID string, urk []byte) (*PasswordKeyringWrapper, error) {
	if len(urk) != URKSize || !validURKID(urkID) {
		return nil, errors.New("invalid backup keyring input")
	}
	if err := validateBackupPassword(password); err != nil {
		return nil, err
	}
	salt := make([]byte, passwordSaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, errors.New("backup password salt generation failed")
	}
	defer clear(salt)

	key := argon2.IDKey([]byte(password), salt, passwordArgonTime, passwordArgonMemory, passwordArgonThreads, passwordKeySize)
	defer clear(key)
	nonce, ciphertext, err := sealGCM(key, urk, localAAD(aadKeyringPassword, urkID))
	if err != nil {
		return nil, err
	}
	if len(nonce) != passwordNonceSize || len(ciphertext) != passwordWrappedSize {
		return nil, ErrEnvelopeAuth
	}
	return &PasswordKeyringWrapper{
		KDF:        passwordKDFName,
		KDFVersion: argon2.Version,
		Time:       passwordArgonTime,
		Memory:     passwordArgonMemory,
		Threads:    passwordArgonThreads,
		Salt:       base64.RawStdEncoding.EncodeToString(salt),
		Nonce:      base64.RawStdEncoding.EncodeToString(nonce),
		WrappedURK: base64.RawStdEncoding.EncodeToString(ciphertext),
	}, nil
}

func OpenKeyringWithPassword(password string, kr *Keyring) ([]byte, error) {
	if kr == nil || kr.Format != formatKeyring || !validURKID(kr.URKID) {
		return nil, ErrEnvelopeAuth
	}
	if kr.Version == KeyringVersionLegacy {
		return nil, ErrPasswordNotConfigured
	}
	if kr.Version != KeyringVersionPassword {
		return nil, ErrUnsupportedVersion
	}
	if kr.Password == nil {
		return nil, ErrPasswordNotConfigured
	}

	if err := validateKeyringV2(kr); err != nil {
		return nil, err
	}
	if password == "" || len(password) > passwordMaxOpenBytes {
		return nil, ErrInvalidPassword
	}
	w := kr.Password
	salt, err := base64.RawStdEncoding.DecodeString(w.Salt)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	nonce, err := base64.RawStdEncoding.DecodeString(w.Nonce)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	ciphertext, err := base64.RawStdEncoding.DecodeString(w.WrappedURK)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	key := argon2.IDKey([]byte(password), salt, w.Time, w.Memory, w.Threads, passwordKeySize)
	defer clear(key)
	urk, err := openGCM(key, nonce, ciphertext, localAAD(aadKeyringPassword, kr.URKID))
	if err != nil || len(urk) != URKSize {
		clear(urk)
		return nil, ErrInvalidPassword
	}
	if err := verifyKeyringURKCheck(kr, kr.URKID, urk); err != nil {
		clear(urk)
		return nil, err
	}
	return urk, nil
}

func sealKeyringRecovery(recoveryEntropy []byte, urkID string, urk []byte) (nonce, ciphertext []byte, err error) {
	if len(urk) != URKSize || len(recoveryEntropy) != RecoveryEntropySize || !validURKID(urkID) {
		return nil, nil, errors.New("invalid backup keyring input")
	}
	key, err := deriveBackupKey(recoveryEntropy, labelKeyringWrapped)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	nonce, ciphertext, err = sealGCM(key, urk, localAAD(aadKeyringWrapped, urkID))
	if err != nil {
		return nil, nil, err
	}
	if len(ciphertext) != passwordWrappedSize {
		return nil, nil, ErrEnvelopeAuth
	}
	return nonce, ciphertext, nil
}

func buildKeyringFromFields(urkID, recoveryNonce, recoveryWrapped, urkCheck string, password *PasswordKeyringWrapper) ([]byte, error) {
	if !validURKID(urkID) {
		return nil, errors.New("invalid backup keyring input")
	}
	if _, err := base64.RawStdEncoding.DecodeString(recoveryNonce); err != nil {
		return nil, ErrEnvelopeAuth
	}
	if _, err := base64.RawStdEncoding.DecodeString(recoveryWrapped); err != nil {
		return nil, ErrEnvelopeAuth
	}
	kr := Keyring{
		Format:     formatKeyring,
		Version:    KeyringVersionLegacy,
		URKID:      urkID,
		Nonce:      recoveryNonce,
		WrappedURK: recoveryWrapped,
	}
	if password != nil {
		if err := validatePasswordWrapper(password); err != nil {
			return nil, err
		}
		if urkCheck == "" {
			return nil, ErrUnsupportedVersion
		}
		kr.Version = KeyringVersionPassword
		kr.URKCheck = urkCheck
		kr.Password = password
	}
	return jsonMarshalKeyring(kr)
}

func BuildKeyringV2(recoveryEntropy []byte, urkID string, urk []byte, password string) ([]byte, error) {
	if len(urk) != URKSize || len(recoveryEntropy) != RecoveryEntropySize || !validURKID(urkID) {
		return nil, errors.New("invalid backup keyring input")
	}
	if err := validateBackupPassword(password); err != nil {
		return nil, err
	}
	pw, err := WrapURKWithPassword(password, urkID, urk)
	if err != nil {
		return nil, err
	}
	nonce, wrapped, err := sealKeyringRecovery(recoveryEntropy, urkID, urk)
	if err != nil {
		return nil, err
	}
	check, err := computeKeyringURKCheck(urkID, urk)
	if err != nil {
		return nil, err
	}
	return buildKeyringFromFields(
		urkID,
		base64.RawStdEncoding.EncodeToString(nonce),
		base64.RawStdEncoding.EncodeToString(wrapped),
		base64.RawStdEncoding.EncodeToString(check),
		pw,
	)
}

func jsonMarshalKeyring(kr Keyring) ([]byte, error) {
	data, err := json.Marshal(kr)
	if err != nil {
		return nil, ErrEnvelopeAuth
	}
	return data, nil
}
