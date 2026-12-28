package recordingsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"changeme/internal/backup"
)

func (e *Engine) Download(ctx context.Context, target backup.Store, opaqueID string) (DownloadResult, error) {
	if err := e.ready(ctx, target); err != nil {
		return DownloadResult{}, err
	}
	if !validOpaqueID(opaqueID) {
		return DownloadResult{}, fmt.Errorf("%w: invalid opaque id", ErrInvalidInput)
	}
	var buf bytes.Buffer
	info, err := e.downloadTo(ctx, target, opaqueID, &buf)
	if err != nil {
		if buf.Len() > 0 {
			clear(buf.Bytes())
		}
		return DownloadResult{}, err
	}
	return DownloadResult{Info: info, Plaintext: buf.Bytes()}, nil
}

func (e *Engine) DownloadTo(ctx context.Context, target backup.Store, opaqueID string, w io.Writer) (RecordingInfo, error) {
	if err := e.ready(ctx, target); err != nil {
		return RecordingInfo{}, err
	}
	if !validOpaqueID(opaqueID) {
		return RecordingInfo{}, fmt.Errorf("%w: invalid opaque id", ErrInvalidInput)
	}
	if w == nil {
		return RecordingInfo{}, fmt.Errorf("%w: destination writer is required", ErrInvalidInput)
	}
	return e.downloadTo(ctx, target, opaqueID, w)
}

func (e *Engine) downloadTo(ctx context.Context, target backup.Store, opaqueID string, w io.Writer) (RecordingInfo, error) {

	if _, found, err := e.fetchTombstone(ctx, target, opaqueID); err != nil {
		return RecordingInfo{}, err
	} else if found {
		return RecordingInfo{}, fmt.Errorf("%w: recording is deleted", ErrDeleted)
	}

	payload, epochKey, found, err := e.loadManifest(ctx, target, opaqueID, e.limits())
	if epochKey != nil {
		defer clear(epochKey)
	}
	if err != nil {
		return RecordingInfo{}, err
	}
	if !found {

		if _, tfound, terr := e.fetchTombstone(ctx, target, opaqueID); terr != nil {
			return RecordingInfo{}, terr
		} else if tfound {
			return RecordingInfo{}, fmt.Errorf("%w: recording is deleted", ErrDeleted)
		}
		return RecordingInfo{}, fmt.Errorf("%w: %w: manifest is missing", ErrNotFound, backup.ErrObjectNotFound)
	}

	derivedOpaque, chunkKey, err := deriveRecordingMaterial(epochKey, payload.RecordingID)
	if err != nil {
		return RecordingInfo{}, err
	}
	defer clear(chunkKey)
	if derivedOpaque != opaqueID {
		return RecordingInfo{}, fmt.Errorf("%w: opaque id does not match manifest", ErrIntegrity)
	}
	info := infoFromManifest(payload)

	plainHasher := sha256.New()
	var total int64
	for i, entry := range payload.Chunks {
		if err := ctx.Err(); err != nil {
			return RecordingInfo{}, err
		}
		raw, err := target.Get(ctx, chunkObjectKey(opaqueID, i))
		if err != nil {
			if errors.Is(err, backup.ErrObjectNotFound) {
				return RecordingInfo{}, fmt.Errorf("%w: chunk missing: %w", ErrIntegrity, wrapTarget("fetch chunk", err))
			}
			return RecordingInfo{}, wrapTarget("fetch chunk", err)
		}
		expectedLen := entry.PlainLen + ChunkOverhead
		if len(raw) != expectedLen {
			return RecordingInfo{}, fmt.Errorf("%w: chunk length mismatch", ErrIntegrity)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != entry.CipherSHA256 {
			return RecordingInfo{}, fmt.Errorf("%w: chunk digest mismatch", ErrIntegrity)
		}
		aad := chunkAAD(opaqueID, payload.RecordingID, payload.EpochID, i, entry.PlainLen)
		plain, err := openChunk(chunkKey, aad, raw, entry.PlainLen)
		if err != nil {
			return RecordingInfo{}, err
		}
		_, _ = plainHasher.Write(plain)
		total += int64(len(plain))
		if total > e.opts.MaxRecordingBytes {
			clear(plain)
			return RecordingInfo{}, fmt.Errorf("%w: plaintext exceeds limit", ErrIntegrity)
		}
		if w != nil {
			n, werr := w.Write(plain)
			if werr != nil {
				clear(plain)
				return RecordingInfo{}, fmt.Errorf("recordingsync: write plaintext: %w", werr)
			}
			if n != len(plain) {
				clear(plain)
				return RecordingInfo{}, fmt.Errorf("recordingsync: write plaintext: %w", io.ErrShortWrite)
			}
		}
		clear(plain)
	}
	if total != payload.OriginalBytes {
		return RecordingInfo{}, fmt.Errorf("%w: plaintext size mismatch", ErrIntegrity)
	}
	if hex.EncodeToString(plainHasher.Sum(nil)) != payload.PlainSHA256 {
		return RecordingInfo{}, fmt.Errorf("%w: plaintext digest mismatch", ErrIntegrity)
	}
	return info, nil
}

func (e *Engine) DownloadRecording(ctx context.Context, target backup.Store, recordingID string) (DownloadResult, error) {
	if err := e.ready(ctx, target); err != nil {
		return DownloadResult{}, err
	}
	if !validRecordingID(recordingID) {
		return DownloadResult{}, fmt.Errorf("%w: invalid recording id", ErrInvalidInput)
	}
	result, err := e.Scan(ctx, target)
	if err != nil {
		return DownloadResult{}, err
	}
	for _, rec := range result.Recordings {
		if rec.RecordingID == recordingID {
			return e.Download(ctx, target, rec.OpaqueID)
		}
	}
	for _, tomb := range result.Tombstones {
		if tomb.RecordingID == recordingID {
			return DownloadResult{}, fmt.Errorf("%w: recording is deleted", ErrDeleted)
		}
	}
	return DownloadResult{}, fmt.Errorf("%w: recording not found", ErrNotFound)
}
