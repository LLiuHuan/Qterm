package tunnel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"
)

type resumePauseIntentKey struct{}

func WithSFTPPauseIntent(ctx context.Context, intent func() bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, resumePauseIntentKey{}, intent)
}

func SFTPPauseIntent(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	if intent, ok := ctx.Value(resumePauseIntentKey{}).(func() bool); ok && intent != nil {
		return intent()
	}
	return errors.Is(ctx.Err(), context.Canceled)
}

const resumeFingerprintWindow = 1 << 20

type SFTPResumeManifest struct {
	mu sync.Mutex

	Local bool

	TempPath string

	Size int64

	ChunkSize int64

	Fingerprint string

	Completed map[int64]int64

	ChunkDigests map[int64]string
}

func NewSFTPResumeManifest(tempPath string, size, chunkSize int64, fingerprint string) *SFTPResumeManifest {
	return &SFTPResumeManifest{
		TempPath:     tempPath,
		Size:         size,
		ChunkSize:    chunkSize,
		Fingerprint:  fingerprint,
		Completed:    make(map[int64]int64),
		ChunkDigests: make(map[int64]string),
	}
}

func (m *SFTPResumeManifest) MarkChunkDone(index, written int64, digest string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Completed[index] = written
	if digest != "" {
		m.ChunkDigests[index] = digest
	}
}

func (m *SFTPResumeManifest) Skip() map[int64]struct{} {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.Completed) == 0 {
		return nil
	}
	skip := make(map[int64]struct{}, len(m.Completed))
	for index := range m.Completed {
		skip[index] = struct{}{}
	}
	return skip
}

func (m *SFTPResumeManifest) CompletedBytes() int64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var total int64
	for _, written := range m.Completed {
		total += written
	}
	return total
}

func (m *SFTPResumeManifest) Reset(size int64, chunkSize int64, fingerprint string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Size = size
	m.ChunkSize = chunkSize
	m.Fingerprint = fingerprint
	m.Completed = make(map[int64]int64)
	m.ChunkDigests = make(map[int64]string)
}

func (m *SFTPResumeManifest) EnsurePlan(chunkSize int64) bool {
	if m == nil || chunkSize <= 0 {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ChunkSize == 0 {
		m.ChunkSize = chunkSize
		return true
	}
	return m.ChunkSize == chunkSize
}

func (m *SFTPResumeManifest) MaxWrittenOffset() int64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var maxOffset int64
	for index, written := range m.Completed {
		end := index*m.ChunkSize + written
		if end > maxOffset {
			maxOffset = end
		}
	}
	return maxOffset
}

func (m *SFTPResumeManifest) LastChunk() (index, written int64, digest string, ok bool) {
	if m == nil {
		return 0, 0, "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for candidate, size := range m.Completed {
		if !ok || candidate > index {
			index, written, digest, ok = candidate, size, m.ChunkDigests[candidate], true
		}
	}
	return index, written, digest, ok
}

func resumeChunkDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func resumeSourceFingerprint(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open resume source: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("stat resume source: %w", err)
	}
	return resumeReaderFingerprint(file, info.Size(), info.ModTime())
}

func resumeReaderFingerprint(reader io.ReaderAt, size int64, modTime time.Time) (string, error) {
	hasher := fnv.New64a()
	window := int64(resumeFingerprintWindow)
	if size < window*2 {
		window = size / 2
	}
	if window > 0 {
		head := make([]byte, window)
		if _, err := reader.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read resume source head: %w", err)
		}
		_, _ = hasher.Write(head)
		tail := make([]byte, window)
		if _, err := reader.ReadAt(tail, size-window); err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read resume source tail: %w", err)
		}
		_, _ = hasher.Write(tail)
	}
	return fmt.Sprintf("%d:%d:%x", size, modTime.UnixNano(), hasher.Sum64()), nil
}

func verifyResumeTempFile(fs *FileSystem, tempPath string, minimumSize int64) error {
	if fs == nil {
		return ErrFileSystemNotReady
	}
	if tempPath == "" {
		return errors.New("resume temporary path is empty")
	}

	info, err := fs.client.Lstat(tempPath)
	if err != nil {
		return fmt.Errorf("stat resume temporary file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("resume temporary path is not a regular file")
	}
	if info.Size() < minimumSize {
		return fmt.Errorf("resume temporary file is too small: got %d, want at least %d", info.Size(), minimumSize)
	}
	return nil
}

func resumeTempSuffix(taskID string) string {
	const maxLen = 40
	out := make([]rune, 0, maxLen)
	for _, r := range taskID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
		if len(out) >= maxLen {
			break
		}
	}
	if len(out) == 0 {
		return "transfer"
	}
	return string(out)
}

func resumeRandomSuffix(fallback string) string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return hex.EncodeToString(raw[:])
	}

	if fallback != "" {
		return resumeTempSuffix(fallback)
	}
	return resumeTempSuffix(fmt.Sprintf("t%d", time.Now().UnixNano()))
}

func resumeTemporaryPath(remotePath, suffix string) string {
	directory := path.Dir(remotePath)
	return path.Join(directory, ".qterm-"+suffix+".part")
}

func resumeDownloadTemporaryPath(localPath, suffix string) string {
	return filepath.Join(filepath.Dir(localPath), ".qterm-download-"+suffix+".part")
}

var resumeManifests sync.Map

func resumeManifestFor(key, tempPath string, size int64) *SFTPResumeManifest {
	if value, ok := resumeManifests.Load(key); ok {
		if manifest, valid := value.(*SFTPResumeManifest); valid && manifest != nil {
			return manifest
		}
	}
	manifest := NewSFTPResumeManifest(tempPath, size, 0, "")
	actual, _ := resumeManifests.LoadOrStore(key, manifest)
	if existing, valid := actual.(*SFTPResumeManifest); valid && existing != nil {
		return existing
	}
	return manifest
}

func ResumeManifestFor(key, remotePath string, size int64) *SFTPResumeManifest {
	return resumeManifestFor(key, resumeTemporaryPath(remotePath, resumeRandomSuffix(key)), size)
}

func ResumeDownloadManifestFor(key, localPath string, size int64) *SFTPResumeManifest {
	manifest := resumeManifestFor(key, resumeDownloadTemporaryPath(localPath, resumeRandomSuffix(key)), size)
	manifest.mu.Lock()
	manifest.Local = true
	manifest.mu.Unlock()
	return manifest
}

func DropResumeManifest(key string) string {
	value, ok := resumeManifests.LoadAndDelete(key)
	if !ok {
		return ""
	}
	manifest, valid := value.(*SFTPResumeManifest)
	if !valid || manifest == nil {
		return ""
	}
	return manifest.tempPath()
}

func DropDownloadResumeState(key string) string {
	value, ok := resumeManifests.Load(key)
	if !ok {
		return ""
	}
	manifest, valid := value.(*SFTPResumeManifest)
	if !valid || manifest == nil {
		return ""
	}
	manifest.mu.Lock()
	local := manifest.Local
	tempPath := manifest.TempPath
	manifest.mu.Unlock()
	if !local {
		return ""
	}
	resumeManifests.Delete(key)
	return tempPath
}

func verifyResumeBeforeResume(f *FileSystem, manifest *SFTPResumeManifest, expectedSize int64) error {
	if manifest == nil {
		return nil
	}

	index, written, digest, ok := manifest.LastChunk()
	if !ok {
		return nil
	}
	tempPath := manifest.tempPath()
	if err := verifyResumeTempFile(f, tempPath, manifest.MaxWrittenOffset()); err != nil {
		return err
	}
	if digest == "" {
		return nil
	}
	offset := index * manifest.ChunkSize
	length := written
	if remaining := expectedSize - offset; remaining < length {
		length = remaining
	}
	actual, err := f.readRemoteChunkDigest(tempPath, offset, length)
	if err != nil {
		return err
	}
	if actual != digest {
		return errors.New("resume temporary chunk digest mismatch")
	}
	return nil
}

func verifyDownloadResumeBeforeResume(manifest *SFTPResumeManifest, expectedSize int64) error {
	if manifest == nil {
		return nil
	}
	if _, _, _, ok := manifest.LastChunk(); !ok {
		return nil
	}
	temporary, err := openExistingResumeTemp(manifest.tempPath())
	if err != nil {
		return fmt.Errorf("open local resume temporary file: %w", err)
	}
	defer temporary.Close()
	return verifyDownloadResumeFile(manifest, expectedSize, temporary)
}

func verifyDownloadResumeFile(manifest *SFTPResumeManifest, expectedSize int64, temporary *os.File) error {
	if manifest == nil {
		return nil
	}
	index, written, digest, ok := manifest.LastChunk()
	if !ok {
		return nil
	}
	if temporary == nil {
		return errors.New("local resume temporary file is not open")
	}
	info, err := temporary.Stat()
	if err != nil {
		return fmt.Errorf("stat local resume temporary file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() < manifest.MaxWrittenOffset() {
		return errors.New("local resume temporary file is too small")
	}
	if info.Size() < expectedSize && digest == "" {
		return nil
	}
	if digest == "" {
		return nil
	}
	offset := index * manifest.ChunkSize
	length := written
	if remaining := expectedSize - offset; remaining < length {
		length = remaining
	}
	if length < 0 {
		return errors.New("invalid resume chunk length")
	}
	buffer := make([]byte, length)
	read, err := temporary.ReadAt(buffer, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read local resume temporary chunk: %w", err)
	}
	if int64(read) != length {
		return errors.New("local resume temporary chunk is short")
	}
	if resumeChunkDigest(buffer) != digest {
		return errors.New("local resume temporary chunk digest mismatch")
	}
	return nil
}

type SFTPResumeSnapshot struct {
	Local        bool             `json:"local"`
	TempPath     string           `json:"tempPath"`
	Size         int64            `json:"size"`
	ChunkSize    int64            `json:"chunkSize"`
	Fingerprint  string           `json:"fingerprint"`
	Completed    map[int64]int64  `json:"completed,omitempty"`
	ChunkDigests map[int64]string `json:"chunkDigests,omitempty"`
}

func SnapshotSFTPResumeManifest(key string) (SFTPResumeSnapshot, bool) {
	value, ok := resumeManifests.Load(key)
	if !ok {
		return SFTPResumeSnapshot{}, false
	}
	manifest, valid := value.(*SFTPResumeManifest)
	if !valid || manifest == nil {
		return SFTPResumeSnapshot{}, false
	}
	manifest.mu.Lock()
	defer manifest.mu.Unlock()
	snapshot := SFTPResumeSnapshot{
		Local:       manifest.Local,
		TempPath:    manifest.TempPath,
		Size:        manifest.Size,
		ChunkSize:   manifest.ChunkSize,
		Fingerprint: manifest.Fingerprint,
	}
	if len(manifest.Completed) > 0 {
		snapshot.Completed = make(map[int64]int64, len(manifest.Completed))
		for index, written := range manifest.Completed {
			snapshot.Completed[index] = written
		}
	}
	if len(manifest.ChunkDigests) > 0 {
		snapshot.ChunkDigests = make(map[int64]string, len(manifest.ChunkDigests))
		for index, digest := range manifest.ChunkDigests {
			snapshot.ChunkDigests[index] = digest
		}
	}
	return snapshot, true
}

func RestoreSFTPResumeManifest(key string, snapshot SFTPResumeSnapshot) bool {
	if key == "" || !snapshot.Local || snapshot.TempPath == "" || snapshot.Size <= 0 {
		return false
	}
	completed := make(map[int64]int64, len(snapshot.Completed))
	for index, written := range snapshot.Completed {
		completed[index] = written
	}
	digests := make(map[int64]string, len(snapshot.ChunkDigests))
	for index, digest := range snapshot.ChunkDigests {
		digests[index] = digest
	}
	manifest := &SFTPResumeManifest{
		Local:        true,
		TempPath:     snapshot.TempPath,
		Size:         snapshot.Size,
		ChunkSize:    snapshot.ChunkSize,
		Fingerprint:  snapshot.Fingerprint,
		Completed:    completed,
		ChunkDigests: digests,
	}
	_, loaded := resumeManifests.LoadOrStore(key, manifest)
	return !loaded
}
