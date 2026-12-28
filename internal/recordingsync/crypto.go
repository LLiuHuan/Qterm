package recordingsync

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

const (
	aadChunkPrefix     = "qterm-recording/v1/chunk\x00"
	aadManifestPrefix  = "qterm-recording/v1/manifest\x00"
	aadTombstonePrefix = "qterm-recording/v1/tombstone\x00"
)

func chunkAAD(opaqueID, recordingID, epochID string, index, plainLen int) []byte {
	return []byte(aadChunkPrefix + opaqueID + "\x00" + recordingID + "\x00" + epochID + "\x00" + strconv.Itoa(index) + "\x00" + strconv.Itoa(plainLen))
}

func manifestAAD(opaqueID, epochID string) []byte {
	return []byte(aadManifestPrefix + strconv.Itoa(ProtocolVersion) + "\x00" + opaqueID + "\x00" + epochID)
}

func tombstoneAAD(opaqueID, epochID string) []byte {
	return []byte(aadTombstonePrefix + strconv.Itoa(ProtocolVersion) + "\x00" + opaqueID + "\x00" + epochID)
}

type manifestChunk struct {
	Index        int    `json:"index"`
	PlainLen     int    `json:"plainLen"`
	CipherSHA256 string `json:"cipherSha256"`
}

type manifestPayload struct {
	Version         int             `json:"version"`
	OpaqueID        string          `json:"opaqueId"`
	RecordingID     string          `json:"recordingId"`
	EpochID         string          `json:"epochId"`
	ChunkSize       int             `json:"chunkSize"`
	ChunkCount      int             `json:"chunkCount"`
	OriginalBytes   int64           `json:"originalBytes"`
	CiphertextBytes int64           `json:"ciphertextBytes"`
	PlainSHA256     string          `json:"plainSha256"`
	Chunks          []manifestChunk `json:"chunks"`
	CreatedAt       time.Time       `json:"createdAt"`
	HostName        string          `json:"hostName,omitempty"`
	Address         string          `json:"address,omitempty"`
	Note            string          `json:"note,omitempty"`
	StartedAt       time.Time       `json:"startedAt"`
	EndedAt         time.Time       `json:"endedAt"`
}

type tombstonePayload struct {
	Version     int       `json:"version"`
	OpaqueID    string    `json:"opaqueId"`
	EpochID     string    `json:"epochId"`
	RecordingID string    `json:"recordingId"`
	DeletedAt   time.Time `json:"deletedAt"`
}

type sealedEnvelope struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	OpaqueID   string `json:"opaqueId"`
	EpochID    string `json:"epochId"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type parsedEnvelope struct {
	format     string
	version    int
	opaqueID   string
	epochID    string
	nonce      []byte
	ciphertext []byte
}

func unmarshalStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

func sealAEAD(key, aad, plaintext []byte) (nonce, ciphertext []byte, err error) {
	if len(key) != KeySize {
		return nil, nil, fmt.Errorf("%w: invalid key length", ErrInvalidKey)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: cipher setup failed", ErrInvalidKey)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: cipher setup failed", ErrInvalidKey)
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, fmt.Errorf("recordingsync: generate nonce: %w", err)
	}
	ciphertext = gcm.Seal(nil, nonce, plaintext, aad)
	return nonce, ciphertext, nil
}

func openAEAD(key, aad, nonce, ciphertext []byte) ([]byte, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("%w: invalid key length", ErrInvalidKey)
	}
	if len(nonce) != NonceSize || len(ciphertext) < GCMTagSize {
		return nil, fmt.Errorf("%w: malformed sealed payload", ErrIntegrity)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher setup failed", ErrInvalidKey)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher setup failed", ErrInvalidKey)
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("%w: authentication failed", ErrIntegrity)
	}
	return plain, nil
}

func sealChunk(key, aad, plaintext []byte) (object []byte, cipherSHA256 string, err error) {
	nonce, ciphertext, err := sealAEAD(key, aad, plaintext)
	if err != nil {
		return nil, "", err
	}
	object = make([]byte, 0, len(nonce)+len(ciphertext))
	object = append(object, nonce...)
	object = append(object, ciphertext...)
	sum := sha256.Sum256(object)
	return object, hex.EncodeToString(sum[:]), nil
}

func openChunk(key, aad, object []byte, plainLen int) ([]byte, error) {
	if plainLen < 0 || plainLen > MaxChunkSize {
		return nil, fmt.Errorf("%w: invalid chunk plaintext length", ErrIntegrity)
	}
	if len(object) != plainLen+ChunkOverhead {
		return nil, fmt.Errorf("%w: chunk length mismatch", ErrIntegrity)
	}
	nonce := object[:NonceSize]
	ciphertext := object[NonceSize:]
	plain, err := openAEAD(key, aad, nonce, ciphertext)
	if err != nil {
		return nil, err
	}
	if len(plain) != plainLen {
		clear(plain)
		return nil, fmt.Errorf("%w: chunk plaintext length mismatch", ErrIntegrity)
	}
	return plain, nil
}

func parseSealedEnvelope(raw []byte, maxBytes int) (*parsedEnvelope, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxManifestBytes
	}
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("%w: sealed object exceeds size limit", ErrIntegrity)
	}
	var env sealedEnvelope
	if err := unmarshalStrict(raw, &env); err != nil {
		return nil, fmt.Errorf("%w: malformed sealed envelope", ErrIntegrity)
	}
	if env.Version != ProtocolVersion {
		return nil, fmt.Errorf("%w: %w: unsupported envelope version", ErrIntegrity, ErrUnsupportedVersion)
	}
	if env.Format != ManifestFormat && env.Format != TombstoneFormat {
		return nil, fmt.Errorf("%w: unsupported envelope format", ErrIntegrity)
	}
	if !validOpaqueID(env.OpaqueID) || !validEpochID(env.EpochID) {
		return nil, fmt.Errorf("%w: invalid envelope header", ErrIntegrity)
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil || len(nonce) != NonceSize {
		return nil, fmt.Errorf("%w: invalid envelope nonce", ErrIntegrity)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil || len(ciphertext) < GCMTagSize {
		return nil, fmt.Errorf("%w: invalid envelope ciphertext", ErrIntegrity)
	}
	return &parsedEnvelope{
		format:     env.Format,
		version:    env.Version,
		opaqueID:   env.OpaqueID,
		epochID:    env.EpochID,
		nonce:      nonce,
		ciphertext: ciphertext,
	}, nil
}

func encodeSealedEnvelope(format, opaqueID, epochID string, nonce, ciphertext []byte) ([]byte, error) {
	env := sealedEnvelope{
		Format:     format,
		Version:    ProtocolVersion,
		OpaqueID:   opaqueID,
		EpochID:    epochID,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	out, err := json.Marshal(env)
	if err != nil {
		return nil, fmt.Errorf("recordingsync: encode sealed envelope: %w", err)
	}
	return out, nil
}

func validateManifestPayload(wantOpaqueID, headerEpochID string, p manifestPayload, lim limits) error {
	if p.Version != ProtocolVersion {
		return fmt.Errorf("%w: %w: unsupported manifest version", ErrIntegrity, ErrUnsupportedVersion)
	}
	if !validOpaqueID(wantOpaqueID) || p.OpaqueID != wantOpaqueID {
		return fmt.Errorf("%w: manifest opaque id mismatch", ErrIntegrity)
	}
	if !validEpochID(p.EpochID) || p.EpochID != headerEpochID {
		return fmt.Errorf("%w: manifest epoch id mismatch", ErrIntegrity)
	}
	if !validRecordingID(p.RecordingID) {
		return fmt.Errorf("%w: manifest recording id invalid", ErrIntegrity)
	}
	if p.ChunkSize <= 0 || p.ChunkSize > MaxChunkSize {
		return fmt.Errorf("%w: manifest chunk size invalid", ErrIntegrity)
	}
	if p.ChunkCount < 0 || p.ChunkCount > lim.MaxChunkCount {
		return fmt.Errorf("%w: manifest chunk count out of range", ErrIntegrity)
	}
	if p.OriginalBytes < 0 || p.OriginalBytes > lim.MaxRecordingBytes {
		return fmt.Errorf("%w: manifest recording size out of range", ErrIntegrity)
	}
	expectedCount := computeChunkCount(p.OriginalBytes, p.ChunkSize)
	if p.ChunkCount != expectedCount {
		return fmt.Errorf("%w: manifest chunk count mismatch", ErrIntegrity)
	}
	if len(p.Chunks) != p.ChunkCount {
		return fmt.Errorf("%w: manifest chunk table length mismatch", ErrIntegrity)
	}
	var total int64
	for i := range p.Chunks {
		c := p.Chunks[i]
		if c.Index != i {
			return fmt.Errorf("%w: manifest chunk index mismatch", ErrIntegrity)
		}
		if c.PlainLen <= 0 || c.PlainLen > p.ChunkSize {
			return fmt.Errorf("%w: manifest chunk length invalid", ErrIntegrity)
		}
		if i < p.ChunkCount-1 && c.PlainLen != p.ChunkSize {
			return fmt.Errorf("%w: non-final chunk has unexpected length", ErrIntegrity)
		}
		if !validSHA256Hex(c.CipherSHA256) {
			return fmt.Errorf("%w: manifest chunk digest invalid", ErrIntegrity)
		}
		total += int64(c.PlainLen)
		if total > lim.MaxRecordingBytes {
			return fmt.Errorf("%w: manifest chunk lengths exceed limit", ErrIntegrity)
		}
	}
	if total != p.OriginalBytes {
		return fmt.Errorf("%w: manifest chunk lengths do not sum to recording size", ErrIntegrity)
	}
	expectedCiphertext := p.OriginalBytes + int64(p.ChunkCount)*int64(ChunkOverhead)
	if p.CiphertextBytes != expectedCiphertext {
		return fmt.Errorf("%w: manifest ciphertext size mismatch", ErrIntegrity)
	}
	if !validSHA256Hex(p.PlainSHA256) {
		return fmt.Errorf("%w: manifest plaintext digest invalid", ErrIntegrity)
	}
	if p.CreatedAt.IsZero() {
		return fmt.Errorf("%w: manifest creation time missing", ErrIntegrity)
	}
	if err := validateText("host name", p.HostName, maxHostNameBytes); err != nil {
		return fmt.Errorf("%w: manifest metadata invalid", ErrIntegrity)
	}
	if err := validateText("address", p.Address, maxAddressBytes); err != nil {
		return fmt.Errorf("%w: manifest metadata invalid", ErrIntegrity)
	}
	if err := validateText("note", p.Note, maxNoteBytes); err != nil {
		return fmt.Errorf("%w: manifest metadata invalid", ErrIntegrity)
	}
	if !p.StartedAt.IsZero() && !p.EndedAt.IsZero() && p.EndedAt.Before(p.StartedAt) {
		return fmt.Errorf("%w: manifest time range invalid", ErrIntegrity)
	}
	return nil
}

func validateTombstonePayload(wantOpaqueID, headerEpochID string, p tombstonePayload) error {
	if p.Version != ProtocolVersion {
		return fmt.Errorf("%w: %w: unsupported tombstone version", ErrIntegrity, ErrUnsupportedVersion)
	}
	if !validOpaqueID(wantOpaqueID) || p.OpaqueID != wantOpaqueID {
		return fmt.Errorf("%w: tombstone opaque id mismatch", ErrIntegrity)
	}
	if !validEpochID(p.EpochID) || p.EpochID != headerEpochID {
		return fmt.Errorf("%w: tombstone epoch id mismatch", ErrIntegrity)
	}
	if !validRecordingID(p.RecordingID) {
		return fmt.Errorf("%w: tombstone recording id invalid", ErrIntegrity)
	}
	if p.DeletedAt.IsZero() {
		return fmt.Errorf("%w: tombstone deletion time missing", ErrIntegrity)
	}
	return nil
}

func sealManifestObject(epochKey []byte, opaqueID string, payload manifestPayload, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxManifestBytes
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("recordingsync: encode manifest payload: %w", err)
	}
	defer clear(raw)
	if len(raw) > maxBytes {
		return nil, fmt.Errorf("%w: manifest exceeds %d bytes", ErrCapacity, maxBytes)
	}
	key, err := deriveManifestKey(epochKey, opaqueID)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	nonce, ciphertext, err := sealAEAD(key, manifestAAD(opaqueID, payload.EpochID), raw)
	if err != nil {
		return nil, err
	}
	out, err := encodeSealedEnvelope(ManifestFormat, opaqueID, payload.EpochID, nonce, ciphertext)
	if err != nil {
		return nil, err
	}
	if len(out) > maxBytes {
		return nil, fmt.Errorf("%w: manifest exceeds %d bytes", ErrCapacity, maxBytes)
	}
	return out, nil
}

func openManifestWithKey(epochKey []byte, expectedEpochID, wantOpaqueID string, env *parsedEnvelope, lim limits) (manifestPayload, error) {
	if env == nil {
		return manifestPayload{}, fmt.Errorf("%w: missing manifest envelope", ErrIntegrity)
	}
	if env.format != ManifestFormat {
		return manifestPayload{}, fmt.Errorf("%w: unexpected manifest envelope format", ErrIntegrity)
	}
	if env.version != ProtocolVersion {
		return manifestPayload{}, fmt.Errorf("%w: %w: unsupported manifest version", ErrIntegrity, ErrUnsupportedVersion)
	}
	if env.opaqueID != wantOpaqueID {
		return manifestPayload{}, fmt.Errorf("%w: manifest opaque id mismatch", ErrIntegrity)
	}
	if expectedEpochID != "" && env.epochID != expectedEpochID {
		return manifestPayload{}, fmt.Errorf("%w: manifest epoch id mismatch", ErrIntegrity)
	}
	key, err := deriveManifestKey(epochKey, wantOpaqueID)
	if err != nil {
		return manifestPayload{}, err
	}
	defer clear(key)
	plain, err := openAEAD(key, manifestAAD(wantOpaqueID, env.epochID), env.nonce, env.ciphertext)
	if err != nil {
		return manifestPayload{}, err
	}
	defer clear(plain)
	var payload manifestPayload
	if err := unmarshalStrict(plain, &payload); err != nil {
		return manifestPayload{}, fmt.Errorf("%w: malformed manifest payload", ErrIntegrity)
	}
	if err := validateManifestPayload(wantOpaqueID, env.epochID, payload, lim); err != nil {
		return manifestPayload{}, err
	}
	return payload, nil
}

func openManifestObject(epochKey []byte, expectedEpochID, wantOpaqueID string, raw []byte, lim limits) (manifestPayload, error) {
	env, err := parseSealedEnvelope(raw, lim.MaxManifestBytes)
	if err != nil {
		return manifestPayload{}, err
	}
	return openManifestWithKey(epochKey, expectedEpochID, wantOpaqueID, env, lim)
}

func sealTombstoneObject(epochKey []byte, opaqueID string, payload tombstonePayload) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("recordingsync: encode tombstone payload: %w", err)
	}
	defer clear(raw)
	key, err := deriveTombstoneKey(epochKey, opaqueID)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	nonce, ciphertext, err := sealAEAD(key, tombstoneAAD(opaqueID, payload.EpochID), raw)
	if err != nil {
		return nil, err
	}
	out, err := encodeSealedEnvelope(TombstoneFormat, opaqueID, payload.EpochID, nonce, ciphertext)
	if err != nil {
		return nil, err
	}
	if len(out) > MaxTombstoneBytes {
		return nil, fmt.Errorf("%w: tombstone exceeds %d bytes", ErrCapacity, MaxTombstoneBytes)
	}
	return out, nil
}

func openTombstoneWithKey(epochKey []byte, wantOpaqueID string, env *parsedEnvelope) (tombstonePayload, error) {
	if env == nil {
		return tombstonePayload{}, fmt.Errorf("%w: missing tombstone envelope", ErrIntegrity)
	}
	if env.format != TombstoneFormat {
		return tombstonePayload{}, fmt.Errorf("%w: unexpected tombstone envelope format", ErrIntegrity)
	}
	if env.version != ProtocolVersion {
		return tombstonePayload{}, fmt.Errorf("%w: %w: unsupported tombstone version", ErrIntegrity, ErrUnsupportedVersion)
	}
	if env.opaqueID != wantOpaqueID {
		return tombstonePayload{}, fmt.Errorf("%w: tombstone opaque id mismatch", ErrIntegrity)
	}
	key, err := deriveTombstoneKey(epochKey, wantOpaqueID)
	if err != nil {
		return tombstonePayload{}, err
	}
	defer clear(key)
	plain, err := openAEAD(key, tombstoneAAD(wantOpaqueID, env.epochID), env.nonce, env.ciphertext)
	if err != nil {
		return tombstonePayload{}, err
	}
	defer clear(plain)
	var payload tombstonePayload
	if err := unmarshalStrict(plain, &payload); err != nil {
		return tombstonePayload{}, fmt.Errorf("%w: malformed tombstone payload", ErrIntegrity)
	}
	if err := validateTombstonePayload(wantOpaqueID, env.epochID, payload); err != nil {
		return tombstonePayload{}, err
	}
	return payload, nil
}

func openTombstoneObject(epochKey []byte, wantOpaqueID string, raw []byte) (tombstonePayload, error) {
	env, err := parseSealedEnvelope(raw, MaxTombstoneBytes)
	if err != nil {
		return tombstonePayload{}, err
	}
	return openTombstoneWithKey(epochKey, wantOpaqueID, env)
}

func infoFromManifest(p manifestPayload) RecordingInfo {
	return RecordingInfo{
		OpaqueID:        p.OpaqueID,
		RecordingID:     p.RecordingID,
		EpochID:         p.EpochID,
		ChunkSize:       p.ChunkSize,
		ChunkCount:      p.ChunkCount,
		OriginalBytes:   p.OriginalBytes,
		CiphertextBytes: p.CiphertextBytes,
		PlainSHA256:     p.PlainSHA256,
		CreatedAt:       p.CreatedAt,
		HostName:        p.HostName,
		Address:         p.Address,
		Note:            p.Note,
		StartedAt:       p.StartedAt,
		EndedAt:         p.EndedAt,
	}
}

func tombstoneInfoFromPayload(p tombstonePayload) TombstoneInfo {
	return TombstoneInfo{
		OpaqueID:    p.OpaqueID,
		RecordingID: p.RecordingID,
		EpochID:     p.EpochID,
		DeletedAt:   p.DeletedAt,
	}
}
