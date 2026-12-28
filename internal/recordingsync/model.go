package recordingsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"changeme/internal/backup"
)

const (
	ProtocolVersion = 1

	KeySize = 32

	NonceSize = 12

	GCMTagSize = 16

	ChunkOverhead = NonceSize + GCMTagSize

	DefaultChunkSize = 4 << 20

	MaxChunkSize = 4 << 20

	DefaultMaxRecordingBytes int64 = 2 << 30

	MaxRecordingBytesLimit int64 = 1 << 40

	DefaultMaxChunkCount = 4096

	MaxChunkCountLimit = 1 << 20

	DefaultMaxManifestBytes = 2 << 20

	MaxManifestBytesLimit = 64 << 20

	MaxTombstoneBytes = 64 << 10
)

const (
	maxRecordingIDBytes = 256
	maxEpochIDBytes     = 128
	maxHostNameBytes    = 512
	maxAddressBytes     = 512
	maxNoteBytes        = 4096
	maxJournalBytes     = 4 << 20
)

type KeyProvider interface {
	RecordingKey(ctx context.Context, recordingID string) (epochID string, key []byte, err error)
	KeyForEpoch(ctx context.Context, epochID string) (key []byte, err error)
}

type Options struct {
	ChunkSize int

	MaxRecordingBytes int64

	MaxChunkCount int

	MaxManifestBytes int

	StateDir string

	Now func() time.Time
}

func DefaultOptions() Options {
	return Options{
		ChunkSize:         DefaultChunkSize,
		MaxRecordingBytes: DefaultMaxRecordingBytes,
		MaxChunkCount:     DefaultMaxChunkCount,
		MaxManifestBytes:  DefaultMaxManifestBytes,
	}
}

func normalizeOptions(in Options) (Options, error) {
	out := in
	if out.ChunkSize == 0 {
		out.ChunkSize = DefaultChunkSize
	}
	if out.ChunkSize < 0 || out.ChunkSize > MaxChunkSize {
		return Options{}, fmt.Errorf("%w: chunk size out of range", ErrInvalidInput)
	}
	if out.MaxRecordingBytes == 0 {
		out.MaxRecordingBytes = DefaultMaxRecordingBytes
	}
	if out.MaxRecordingBytes < 0 || out.MaxRecordingBytes > MaxRecordingBytesLimit {
		return Options{}, fmt.Errorf("%w: max recording bytes out of range", ErrInvalidInput)
	}
	if out.MaxChunkCount == 0 {
		out.MaxChunkCount = DefaultMaxChunkCount
	}
	if out.MaxChunkCount < 0 || out.MaxChunkCount > MaxChunkCountLimit {
		return Options{}, fmt.Errorf("%w: max chunk count out of range", ErrInvalidInput)
	}
	if out.MaxManifestBytes == 0 {
		out.MaxManifestBytes = DefaultMaxManifestBytes
	}
	if out.MaxManifestBytes < 0 || out.MaxManifestBytes > MaxManifestBytesLimit {
		return Options{}, fmt.Errorf("%w: max manifest bytes out of range", ErrInvalidInput)
	}
	if out.StateDir != "" {
		if strings.ContainsRune(out.StateDir, 0) || !filepath.IsAbs(out.StateDir) || filepath.Clean(out.StateDir) != out.StateDir {
			return Options{}, fmt.Errorf("%w: state dir must be an absolute clean path", ErrInvalidInput)
		}
	}

	return out, nil
}

type RecordingMeta struct {
	HostName  string
	Address   string
	Note      string
	StartedAt time.Time
	EndedAt   time.Time
}

type UploadRequest struct {
	RecordingID string
	Reader      io.Reader
	LocalPath   string
	SizeHint    int64
	Meta        RecordingMeta
}

type RecordingInfo struct {
	OpaqueID        string
	RecordingID     string
	EpochID         string
	ChunkSize       int
	ChunkCount      int
	OriginalBytes   int64
	CiphertextBytes int64
	PlainSHA256     string
	CreatedAt       time.Time
	HostName        string
	Address         string
	Note            string
	StartedAt       time.Time
	EndedAt         time.Time
}

type TombstoneInfo struct {
	OpaqueID    string
	RecordingID string
	EpochID     string
	DeletedAt   time.Time
}

type UploadResult struct {
	Info          RecordingInfo
	Created       bool
	ResumedChunks int
}

type SkippedObject struct {
	Kind     string
	OpaqueID string
	Reason   error
}

type ScanResult struct {
	Recordings []RecordingInfo
	Tombstones []TombstoneInfo
	Skipped    []SkippedObject
}

type DownloadResult struct {
	Info      RecordingInfo
	Plaintext []byte
}

type DeleteResult struct {
	OpaqueID         string
	AlreadyDeleted   bool
	TombstoneWritten bool
	TombstoneReused  bool
	ManifestDeleted  bool
	ObjectsDeleted   int
	PendingCleanup   bool
}

type GCItemResult struct {
	OpaqueID       string
	ObjectsDeleted int
	Err            error
}

type GCResult struct {
	Cleaned        []string
	ObjectsDeleted int
	Failed         []GCItemResult
}

type limits struct {
	MaxRecordingBytes int64
	MaxChunkCount     int
	MaxManifestBytes  int
}

type Engine struct {
	provider KeyProvider
	opts     Options
	now      func() time.Time
	mu       sync.Mutex
	busy     map[string]struct{}
}

func NewEngine(provider KeyProvider, opts Options) (*Engine, error) {
	if provider == nil {
		return nil, fmt.Errorf("%w: key provider is not configured", ErrInvalidKey)
	}
	normalized, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	now := normalized.Now
	if now == nil {
		now = time.Now
	}
	normalized.Now = nil
	return &Engine{
		provider: provider,
		opts:     normalized,
		now:      now,
		busy:     make(map[string]struct{}),
	}, nil
}

func (e *Engine) limits() limits {
	return limits{
		MaxRecordingBytes: e.opts.MaxRecordingBytes,
		MaxChunkCount:     e.opts.MaxChunkCount,
		MaxManifestBytes:  e.opts.MaxManifestBytes,
	}
}

func (e *Engine) nowTime() time.Time {
	t := e.now()
	if t.IsZero() {
		t = time.Now()
	}
	return t.UTC()
}

func (e *Engine) ready(ctx context.Context, target backup.Store) error {
	if e == nil || e.provider == nil || e.opts.ChunkSize <= 0 || e.busy == nil || ctx == nil || target == nil {
		return fmt.Errorf("%w: engine, context or target is not configured", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func (e *Engine) acquire(opaqueID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.busy[opaqueID]; exists {
		return false
	}
	e.busy[opaqueID] = struct{}{}
	return true
}

func (e *Engine) release(opaqueID string) {
	e.mu.Lock()
	delete(e.busy, opaqueID)
	e.mu.Unlock()
}

type targetOpError struct {
	op  string
	err error
}

func (x *targetOpError) Error() string { return "recordingsync: " + x.op + ": " + x.err.Error() }
func (x *targetOpError) Unwrap() error { return x.err }

func wrapTarget(op string, err error) error {
	if err == nil {
		return nil
	}
	return &targetOpError{op: op, err: err}
}

func isTargetError(err error) bool {
	var te *targetOpError
	return errors.As(err, &te)
}

func isCtxError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func getRaw(ctx context.Context, target backup.Store, key string) (raw []byte, found bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	data, err := target.Get(ctx, key)
	if err != nil {
		if errors.Is(err, backup.ErrObjectNotFound) {
			return nil, false, nil
		}
		return nil, false, wrapTarget("read remote object", err)
	}
	return data, true, nil
}

func validRecordingID(id string) bool {
	if len(id) == 0 || len(id) > maxRecordingIDBytes || !utf8.ValidString(id) {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func validEpochID(id string) bool {
	if len(id) == 0 || len(id) > maxEpochIDBytes {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' || c == ':'
		if !ok {
			return false
		}
	}
	return true
}

func validSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validOpaqueID(id string) bool { return validSHA256Hex(id) }

func validateMeta(m RecordingMeta) (RecordingMeta, error) {
	if err := validateText("host name", m.HostName, maxHostNameBytes); err != nil {
		return RecordingMeta{}, err
	}
	if err := validateText("address", m.Address, maxAddressBytes); err != nil {
		return RecordingMeta{}, err
	}
	if err := validateText("note", m.Note, maxNoteBytes); err != nil {
		return RecordingMeta{}, err
	}
	if !m.StartedAt.IsZero() {
		m.StartedAt = m.StartedAt.UTC()
	}
	if !m.EndedAt.IsZero() {
		m.EndedAt = m.EndedAt.UTC()
	}
	if !m.StartedAt.IsZero() && !m.EndedAt.IsZero() && m.EndedAt.Before(m.StartedAt) {
		return RecordingMeta{}, fmt.Errorf("%w: endedAt is before startedAt", ErrInvalidInput)
	}
	return m, nil
}

func validateText(field, value string, max int) error {
	if len(value) > max || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%w: invalid %s", ErrInvalidInput, field)
	}
	return nil
}

func sameTime(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() && b.IsZero()
	}
	return a.Equal(b)
}

func computeChunkCount(size int64, chunkSize int) int {
	if size <= 0 || chunkSize <= 0 {
		return 0
	}
	n := size / int64(chunkSize)
	if size%int64(chunkSize) != 0 {
		n++
	}
	return int(n)
}
