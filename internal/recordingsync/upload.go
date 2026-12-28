package recordingsync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"changeme/internal/backup"
)

const (
	sourceKindFile   = "file"
	sourceKindReader = "reader"
)

type preparedSource struct {
	reader             io.Reader
	file               *os.File
	recordingID        string
	meta               RecordingMeta
	kind               string
	hint               int64
	exactSize          bool
	fingerprintSize    int64
	fingerprintModTime int64
}

func (s *preparedSource) Close() {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (cr *contextReader) Read(p []byte) (int, error) {
	if err := cr.ctx.Err(); err != nil {
		return 0, err
	}
	return cr.r.Read(p)
}

func (e *Engine) prepareUploadSource(req UploadRequest) (*preparedSource, error) {
	if !validRecordingID(req.RecordingID) {
		return nil, fmt.Errorf("%w: invalid recording id", ErrInvalidInput)
	}
	meta, err := validateMeta(req.Meta)
	if err != nil {
		return nil, err
	}
	hasReader := req.Reader != nil
	hasPath := req.LocalPath != ""
	if hasReader == hasPath {
		return nil, fmt.Errorf("%w: exactly one of reader or local path is required", ErrInvalidInput)
	}
	if req.SizeHint < 0 {
		return nil, fmt.Errorf("%w: size hint must not be negative", ErrInvalidInput)
	}
	src := &preparedSource{
		recordingID: req.RecordingID,
		meta:        meta,
	}
	if hasPath {
		if strings.ContainsRune(req.LocalPath, 0) {
			return nil, fmt.Errorf("%w: invalid local path", ErrInvalidInput)
		}
		info, err := os.Lstat(req.LocalPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("%w: source file does not exist", ErrInvalidInput)
			}
			return nil, journalError("inspect source file", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: source must be a regular non-symlink file", ErrInvalidInput)
		}
		size := info.Size()
		if req.SizeHint > 0 && req.SizeHint != size {
			return nil, fmt.Errorf("%w: size hint does not match source file", ErrInvalidInput)
		}
		if size > e.opts.MaxRecordingBytes {
			return nil, fmt.Errorf("%w: recording exceeds %d bytes", ErrCapacity, e.opts.MaxRecordingBytes)
		}
		f, err := os.Open(req.LocalPath)
		if err != nil {
			return nil, journalError("open source file", err)
		}
		opened, statErr := f.Stat()
		if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			_ = f.Close()
			return nil, fmt.Errorf("%w: source file changed while opening", ErrInvalidInput)
		}
		src.file = f
		src.reader = f
		src.kind = sourceKindFile
		src.exactSize = true
		src.hint = size
		src.fingerprintSize = size
		src.fingerprintModTime = info.ModTime().UnixNano()
		return src, nil
	}
	if req.SizeHint > e.opts.MaxRecordingBytes {
		return nil, fmt.Errorf("%w: recording exceeds %d bytes", ErrCapacity, e.opts.MaxRecordingBytes)
	}
	src.reader = req.Reader
	src.kind = sourceKindReader
	src.exactSize = req.SizeHint > 0
	src.hint = req.SizeHint
	src.fingerprintSize = req.SizeHint
	src.fingerprintModTime = 0
	return src, nil
}

func (e *Engine) hashUploadSource(ctx context.Context, src *preparedSource) (int64, string, error) {
	buf := make([]byte, 64<<10)
	defer clear(buf)
	reader := &contextReader{ctx: ctx, r: src.reader}
	hasher := sha256.New()
	var total int64
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > e.opts.MaxRecordingBytes {
				return 0, "", fmt.Errorf("%w: recording exceeds %d bytes", ErrCapacity, e.opts.MaxRecordingBytes)
			}
			if src.exactSize && total > src.hint {
				return 0, "", fmt.Errorf("%w: source exceeds declared size", ErrInvalidInput)
			}
			_, _ = hasher.Write(buf[:n])
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return 0, "", fmt.Errorf("recordingsync: read recording source: %w", readErr)
		}
	}
	if src.exactSize && total != src.hint {
		return 0, "", fmt.Errorf("%w: source size does not match declared size", ErrInvalidInput)
	}
	return total, hex.EncodeToString(hasher.Sum(nil)), nil
}

func (e *Engine) checkNotTombstoned(ctx context.Context, target backup.Store, opaqueID string, epochKey []byte) error {
	raw, found, err := getRaw(ctx, target, tombstoneObjectKey(opaqueID))
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if len(raw) > MaxTombstoneBytes {
		return fmt.Errorf("%w: existing tombstone failed validation", ErrIntegrity)
	}
	env, err := parseSealedEnvelope(raw, MaxTombstoneBytes)
	if err != nil {
		return fmt.Errorf("%w: existing tombstone failed validation: %w", ErrIntegrity, err)
	}
	if _, err := openTombstoneWithKey(epochKey, opaqueID, env); err != nil {
		return fmt.Errorf("%w: existing tombstone failed validation: %w", ErrIntegrity, err)
	}
	return fmt.Errorf("%w: recording is deleted", ErrDeleted)
}

func (e *Engine) listExistingChunks(ctx context.Context, target backup.Store, opaqueID string) (map[int]struct{}, error) {
	existing := make(map[int]struct{})
	objects, err := target.List(ctx, RemoteRootPrefix)
	if err != nil {
		return nil, wrapTarget("list remote recordings", err)
	}
	for _, obj := range objects {
		idx, ok := parseChunkObjectKey(opaqueID, obj.Key)
		if !ok || idx >= e.opts.MaxChunkCount {
			continue
		}
		if len(existing) >= e.opts.MaxChunkCount {
			continue
		}
		existing[idx] = struct{}{}
	}
	return existing, nil
}

func manifestMatches(p manifestPayload, recordingID string, meta RecordingMeta, size int64, plainSHA string, chunkSize int, epochID, opaqueID string) bool {
	if p.RecordingID != recordingID || p.EpochID != epochID || p.OpaqueID != opaqueID {
		return false
	}
	if p.OriginalBytes != size || p.PlainSHA256 != plainSHA {
		return false
	}
	if p.ChunkSize != chunkSize || p.ChunkCount != computeChunkCount(size, chunkSize) {
		return false
	}
	if p.HostName != meta.HostName || p.Address != meta.Address || p.Note != meta.Note {
		return false
	}
	if !sameTime(p.StartedAt, meta.StartedAt) || !sameTime(p.EndedAt, meta.EndedAt) {
		return false
	}
	return true
}

func (e *Engine) Upload(ctx context.Context, target backup.Store, req UploadRequest) (UploadResult, error) {
	if err := e.ready(ctx, target); err != nil {
		return UploadResult{}, err
	}
	src, err := e.prepareUploadSource(req)
	if err != nil {
		return UploadResult{}, err
	}
	defer src.Close()
	if src.exactSize {
		needed := computeChunkCount(src.hint, e.opts.ChunkSize)
		if needed > e.opts.MaxChunkCount {
			return UploadResult{}, fmt.Errorf("%w: recording needs %d chunks, limit is %d", ErrCapacity, needed, e.opts.MaxChunkCount)
		}
	}
	epochID, epochKey, err := fetchCurrentRecordingKey(ctx, e.provider, src.recordingID)
	if err != nil {
		return UploadResult{}, err
	}
	defer clear(epochKey)
	opaqueID, chunkKey, err := deriveRecordingMaterial(epochKey, src.recordingID)
	if err != nil {
		return UploadResult{}, err
	}
	defer clear(chunkKey)
	if !e.acquire(opaqueID) {
		return UploadResult{}, fmt.Errorf("%w: another upload or delete is running for this recording", ErrBusy)
	}
	defer e.release(opaqueID)

	if err := e.checkNotTombstoned(ctx, target, opaqueID, epochKey); err != nil {
		return UploadResult{}, err
	}

	manifestRaw, manifestFound, err := getRaw(ctx, target, manifestObjectKey(opaqueID))
	if err != nil {
		return UploadResult{}, err
	}
	if manifestFound {
		existing, err := openManifestObject(epochKey, epochID, opaqueID, manifestRaw, e.limits())
		if err != nil {
			return UploadResult{}, fmt.Errorf("%w: existing manifest failed validation: %w", ErrManifestConflict, err)
		}
		size, plainSHA, err := e.hashUploadSource(ctx, src)
		if err != nil {
			return UploadResult{}, err
		}

		if err := e.checkNotTombstoned(ctx, target, opaqueID, epochKey); err != nil {
			return UploadResult{}, err
		}
		if !manifestMatches(existing, src.recordingID, src.meta, size, plainSHA, e.opts.ChunkSize, epochID, opaqueID) {
			return UploadResult{}, fmt.Errorf("%w: existing manifest differs from upload source or metadata", ErrManifestConflict)
		}
		_ = e.removeUploadJournal(opaqueID)
		return UploadResult{Info: infoFromManifest(existing), Created: false, ResumedChunks: 0}, nil
	}

	journal, err := e.loadUploadJournal(opaqueID, src.recordingID, epochID, e.opts.ChunkSize, src.kind, src.fingerprintSize, src.fingerprintModTime)
	if err != nil {
		return UploadResult{}, err
	}
	if e.opts.StateDir != "" && journal == nil {
		journal = newUploadJournal(opaqueID, src.recordingID, epochID, e.opts.ChunkSize, src.kind, src.fingerprintSize, src.fingerprintModTime)
	}
	existingChunks, err := e.listExistingChunks(ctx, target, opaqueID)
	if err != nil {
		return UploadResult{}, err
	}

	plainBuf := make([]byte, e.opts.ChunkSize)
	defer clear(plainBuf)
	hasher := sha256.New()
	reader := &contextReader{ctx: ctx, r: src.reader}
	chunks := make([]manifestChunk, 0, 8)
	var total int64
	chunkIndex := 0
	resumed := 0

	for {
		n, readErr := io.ReadFull(reader, plainBuf)
		if n > 0 {
			if total+int64(n) > e.opts.MaxRecordingBytes {
				return UploadResult{}, fmt.Errorf("%w: recording exceeds %d bytes", ErrCapacity, e.opts.MaxRecordingBytes)
			}
			if src.exactSize && total+int64(n) > src.hint {
				return UploadResult{}, fmt.Errorf("%w: source exceeds declared size", ErrInvalidInput)
			}
			if chunkIndex >= e.opts.MaxChunkCount {
				return UploadResult{}, fmt.Errorf("%w: recording exceeds %d chunks", ErrCapacity, e.opts.MaxChunkCount)
			}
			plain := plainBuf[:n]
			_, _ = hasher.Write(plain)
			plainDigest := sha256.Sum256(plain)
			plainHash := hex.EncodeToString(plainDigest[:])
			aad := chunkAAD(opaqueID, src.recordingID, epochID, chunkIndex, n)

			reused := false
			var cipherSHA string
			var cipherLen int
			if _, exists := existingChunks[chunkIndex]; exists {
				rawChunk, found, gerr := getRaw(ctx, target, chunkObjectKey(opaqueID, chunkIndex))
				if gerr != nil {
					return UploadResult{}, gerr
				}
				if found {

					if decrypted, derr := openChunk(chunkKey, aad, rawChunk, n); derr == nil {
						same := bytes.Equal(decrypted, plain)
						clear(decrypted)
						if same {
							reused = true
							sum := sha256.Sum256(rawChunk)
							cipherSHA = hex.EncodeToString(sum[:])
							cipherLen = len(rawChunk)
						}
					}
				}
			}
			if reused {
				resumed++
			} else {
				object, sha, serr := sealChunk(chunkKey, aad, plain)
				if serr != nil {
					return UploadResult{}, serr
				}
				if perr := target.Put(ctx, chunkObjectKey(opaqueID, chunkIndex), object); perr != nil {
					return UploadResult{}, wrapTarget("upload chunk", perr)
				}
				cipherSHA = sha
				cipherLen = len(object)
			}
			if e.opts.StateDir != "" && journal != nil {
				recordJournalChunk(journal, journalChunk{
					Index:        chunkIndex,
					PlainLen:     n,
					PlainSHA256:  plainHash,
					CipherLen:    cipherLen,
					CipherSHA256: cipherSHA,
				})
				if jerr := e.saveUploadJournal(journal); jerr != nil {
					return UploadResult{}, jerr
				}
			}
			chunks = append(chunks, manifestChunk{Index: chunkIndex, PlainLen: n, CipherSHA256: cipherSHA})
			total += int64(n)
			chunkIndex++
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
				break
			}
			return UploadResult{}, fmt.Errorf("recordingsync: read recording source: %w", readErr)
		}
	}
	if src.exactSize && total != src.hint {
		return UploadResult{}, fmt.Errorf("%w: source size does not match declared size", ErrInvalidInput)
	}

	payload := manifestPayload{
		Version:         ProtocolVersion,
		OpaqueID:        opaqueID,
		RecordingID:     src.recordingID,
		EpochID:         epochID,
		ChunkSize:       e.opts.ChunkSize,
		ChunkCount:      len(chunks),
		OriginalBytes:   total,
		CiphertextBytes: total + int64(len(chunks))*int64(ChunkOverhead),
		PlainSHA256:     hex.EncodeToString(hasher.Sum(nil)),
		Chunks:          chunks,
		CreatedAt:       e.nowTime(),
		HostName:        src.meta.HostName,
		Address:         src.meta.Address,
		Note:            src.meta.Note,
		StartedAt:       src.meta.StartedAt,
		EndedAt:         src.meta.EndedAt,
	}
	if err := validateManifestPayload(opaqueID, epochID, payload, e.limits()); err != nil {
		return UploadResult{}, err
	}
	sealedManifest, err := sealManifestObject(epochKey, opaqueID, payload, e.opts.MaxManifestBytes)
	if err != nil {
		return UploadResult{}, err
	}

	if err := e.checkNotTombstoned(ctx, target, opaqueID, epochKey); err != nil {
		return UploadResult{}, err
	}
	_, appeared, err := getRaw(ctx, target, manifestObjectKey(opaqueID))
	if err != nil {
		return UploadResult{}, err
	}
	if appeared {
		return UploadResult{}, fmt.Errorf("%w: manifest appeared while upload was in progress", ErrManifestConflict)
	}
	if err := ctx.Err(); err != nil {
		return UploadResult{}, err
	}
	if err := target.Put(ctx, manifestObjectKey(opaqueID), sealedManifest); err != nil {
		return UploadResult{}, wrapTarget("commit manifest", err)
	}
	_ = e.removeUploadJournal(opaqueID)
	return UploadResult{Info: infoFromManifest(payload), Created: true, ResumedChunks: resumed}, nil
}
