package recordingsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type journalChunk struct {
	Index        int    `json:"index"`
	PlainLen     int    `json:"plainLen"`
	PlainSHA256  string `json:"plainSha256"`
	CipherLen    int    `json:"cipherLen"`
	CipherSHA256 string `json:"cipherSha256"`
}

type uploadJournal struct {
	Format                string         `json:"format"`
	Version               int            `json:"version"`
	OpaqueID              string         `json:"opaqueId"`
	RecordingID           string         `json:"recordingId"`
	EpochID               string         `json:"epochId"`
	ChunkSize             int            `json:"chunkSize"`
	SourceKind            string         `json:"sourceKind"`
	SourceSize            int64          `json:"sourceSize"`
	SourceModTimeUnixNano int64          `json:"sourceModTimeUnixNano,omitempty"`
	Chunks                []journalChunk `json:"chunks"`
}

func journalError(op string, err error) error {
	if err == nil {
		return nil
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("recordingsync: %s: %w", op, pe.Err)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return fmt.Errorf("recordingsync: %s: %w", op, le.Err)
	}
	return fmt.Errorf("recordingsync: %s: %w", op, err)
}

func (e *Engine) journalPath(opaqueID string) string {
	return filepath.Join(e.opts.StateDir, opaqueID+".journal.json")
}

func newUploadJournal(opaqueID, recordingID, epochID string, chunkSize int, sourceKind string, sourceSize, sourceModTime int64) *uploadJournal {
	return &uploadJournal{
		Format:                JournalFormat,
		Version:               ProtocolVersion,
		OpaqueID:              opaqueID,
		RecordingID:           recordingID,
		EpochID:               epochID,
		ChunkSize:             chunkSize,
		SourceKind:            sourceKind,
		SourceSize:            sourceSize,
		SourceModTimeUnixNano: sourceModTime,
		Chunks:                make([]journalChunk, 0, 8),
	}
}

func (e *Engine) loadUploadJournal(opaqueID, recordingID, epochID string, chunkSize int, sourceKind string, sourceSize, sourceModTime int64) (*uploadJournal, error) {
	if e.opts.StateDir == "" {
		return nil, nil
	}
	data, err := os.ReadFile(e.journalPath(opaqueID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, journalError("read upload journal", err)
	}
	if len(data) > maxJournalBytes {
		return nil, nil
	}
	var j uploadJournal
	if err := unmarshalStrict(data, &j); err != nil {
		return nil, nil
	}
	if j.Format != JournalFormat || j.Version != ProtocolVersion ||
		j.OpaqueID != opaqueID || j.RecordingID != recordingID || j.EpochID != epochID ||
		j.ChunkSize != chunkSize || j.SourceKind != sourceKind ||
		j.SourceSize != sourceSize || j.SourceModTimeUnixNano != sourceModTime {
		return nil, nil
	}
	if len(j.Chunks) > e.opts.MaxChunkCount {
		return nil, nil
	}
	seen := make(map[int]struct{}, len(j.Chunks))
	var total int64
	for _, c := range j.Chunks {
		if c.Index < 0 || c.Index >= e.opts.MaxChunkCount {
			return nil, nil
		}
		if _, dup := seen[c.Index]; dup {
			return nil, nil
		}
		seen[c.Index] = struct{}{}
		if c.PlainLen <= 0 || c.PlainLen > chunkSize || c.CipherLen != c.PlainLen+ChunkOverhead {
			return nil, nil
		}
		if !validSHA256Hex(c.PlainSHA256) || !validSHA256Hex(c.CipherSHA256) {
			return nil, nil
		}
		total += int64(c.PlainLen)
		if total > e.opts.MaxRecordingBytes {
			return nil, nil
		}
	}
	if j.Chunks == nil {
		j.Chunks = make([]journalChunk, 0)
	}
	return &j, nil
}

func recordJournalChunk(j *uploadJournal, c journalChunk) {
	for i := range j.Chunks {
		if j.Chunks[i].Index == c.Index {
			j.Chunks[i] = c
			return
		}
	}
	j.Chunks = append(j.Chunks, c)
}

func (e *Engine) saveUploadJournal(j *uploadJournal) error {
	if e.opts.StateDir == "" || j == nil {
		return nil
	}
	sort.Slice(j.Chunks, func(i, k int) bool { return j.Chunks[i].Index < j.Chunks[k].Index })
	data, err := json.Marshal(j)
	if err != nil {
		return fmt.Errorf("recordingsync: encode upload journal: %w", err)
	}
	if len(data) > maxJournalBytes {
		return nil
	}
	dir := e.opts.StateDir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return journalError("create state directory", err)
	}
	tmp, err := os.CreateTemp(dir, ".journal-*.tmp")
	if err != nil {
		return journalError("create journal temp file", err)
	}
	tmpName := tmp.Name()
	discard := func() {
		_ = tmp.Close()
		if tmpName != "" {
			_ = os.Remove(tmpName)
			tmpName = ""
		}
	}
	if err := tmp.Chmod(0o600); err != nil {
		discard()
		return journalError("set journal permissions", err)
	}
	if _, err := tmp.Write(data); err != nil {
		discard()
		return journalError("write journal", err)
	}
	if err := tmp.Sync(); err != nil {
		discard()
		return journalError("sync journal", err)
	}
	if err := tmp.Close(); err != nil {
		discard()
		return journalError("close journal", err)
	}
	if err := os.Rename(tmpName, e.journalPath(j.OpaqueID)); err != nil {
		discard()
		return journalError("replace journal", err)
	}
	tmpName = ""
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func (e *Engine) removeUploadJournal(opaqueID string) error {
	if e.opts.StateDir == "" {
		return nil
	}
	err := os.Remove(e.journalPath(opaqueID))
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return journalError("remove upload journal", err)
}
