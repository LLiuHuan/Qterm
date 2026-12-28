package recordingsync

import (
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

const (
	deriveRecordPrefix    = "qterm-recording/v1/record/"
	deriveChunkLabel      = "qterm-recording/v1/chunk"
	deriveManifestPrefix  = "qterm-recording/v1/manifest/"
	deriveTombstonePrefix = "qterm-recording/v1/tombstone/"
	opaqueIDLabel         = "qterm-recording/v1/opaque-id\x00"
)

func copyKeyMaterial(key []byte) ([]byte, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("%w: key length must be %d bytes", ErrInvalidKey, KeySize)
	}
	out := make([]byte, KeySize)
	copy(out, key)
	return out, nil
}

func fetchCurrentRecordingKey(ctx context.Context, provider KeyProvider, recordingID string) (epochID string, epochKey []byte, err error) {
	if provider == nil {
		return "", nil, fmt.Errorf("%w: key provider is not configured", ErrInvalidKey)
	}
	epochID, key, err := provider.RecordingKey(ctx, recordingID)
	if err != nil {
		return "", nil, fmt.Errorf("recordingsync: obtain recording key: %w", err)
	}
	if !validEpochID(epochID) {
		return "", nil, fmt.Errorf("%w: key provider returned invalid epoch id", ErrInvalidKey)
	}
	epochKey, err = copyKeyMaterial(key)
	if err != nil {
		return "", nil, err
	}
	return epochID, epochKey, nil
}

func fetchEpochKey(ctx context.Context, provider KeyProvider, epochID string) ([]byte, error) {
	if provider == nil {
		return nil, fmt.Errorf("%w: key provider is not configured", ErrInvalidKey)
	}
	if !validEpochID(epochID) {
		return nil, fmt.Errorf("%w: invalid epoch id", ErrInvalidKey)
	}
	key, err := provider.KeyForEpoch(ctx, epochID)
	if err != nil {
		return nil, fmt.Errorf("recordingsync: obtain epoch key: %w", err)
	}
	copied, err := copyKeyMaterial(key)
	if err != nil {
		return nil, err
	}
	return copied, nil
}

func deriveRecordingMaterial(epochKey []byte, recordingID string) (opaqueID string, chunkKey []byte, err error) {
	if len(epochKey) != KeySize {
		return "", nil, fmt.Errorf("%w: invalid epoch key length", ErrInvalidKey)
	}
	if !validRecordingID(recordingID) {
		return "", nil, fmt.Errorf("%w: invalid recording id", ErrInvalidInput)
	}
	rootKey, err := hkdf.Key(sha256.New, epochKey, nil, deriveRecordPrefix+recordingID, KeySize)
	if err != nil {
		return "", nil, fmt.Errorf("%w: recording root key derivation failed", ErrInvalidKey)
	}
	defer clear(rootKey)
	mac := hmac.New(sha256.New, rootKey)
	mac.Write([]byte(opaqueIDLabel))
	mac.Write([]byte(recordingID))
	opaqueID = hex.EncodeToString(mac.Sum(nil))
	chunkKey, err = hkdf.Key(sha256.New, rootKey, nil, deriveChunkLabel, KeySize)
	if err != nil {
		return "", nil, fmt.Errorf("%w: chunk key derivation failed", ErrInvalidKey)
	}
	return opaqueID, chunkKey, nil
}

func deriveManifestKey(epochKey []byte, opaqueID string) ([]byte, error) {
	if len(epochKey) != KeySize {
		return nil, fmt.Errorf("%w: invalid epoch key length", ErrInvalidKey)
	}
	key, err := hkdf.Key(sha256.New, epochKey, nil, deriveManifestPrefix+opaqueID, KeySize)
	if err != nil {
		return nil, fmt.Errorf("%w: manifest key derivation failed", ErrInvalidKey)
	}
	return key, nil
}

func deriveTombstoneKey(epochKey []byte, opaqueID string) ([]byte, error) {
	if len(epochKey) != KeySize {
		return nil, fmt.Errorf("%w: invalid epoch key length", ErrInvalidKey)
	}
	key, err := hkdf.Key(sha256.New, epochKey, nil, deriveTombstonePrefix+opaqueID, KeySize)
	if err != nil {
		return nil, fmt.Errorf("%w: tombstone key derivation failed", ErrInvalidKey)
	}
	return key, nil
}
