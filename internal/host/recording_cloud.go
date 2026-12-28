package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"changeme/internal/errno"
	"changeme/internal/model"
	"changeme/internal/recording"
	storage "changeme/internal/store"
)

var recordingCloudImportMu sync.Mutex

type CloudRecordingImport struct {
	RecordingID string
	HostName    string
	Address     string
	Note        string
	EndedAt     time.Time
}

type ImportedCloudRecording struct {
	Recording model.TerminalRecording
	Created   bool
}

func (s *HostService) OpenFinishedRecordingForCloud(ctx context.Context, recordingID string) (io.ReadCloser, model.TerminalRecording, error) {
	var zero model.TerminalRecording
	if s == nil {
		return nil, zero, ErrHostServiceNotReady
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, zero, err
	}
	recordingID = strings.TrimSpace(recordingID)
	if recordingID == "" {
		return nil, zero, errno.New(errno.CodeInvalidArg, "host.recording_invalid", "")
	}
	s.mu.RLock()
	store := s.store
	root, rootErr := s.recordingRootHeld()
	s.mu.RUnlock()
	if store == nil {
		return nil, zero, ErrHostServiceNotReady
	}
	if rootErr != nil {
		return nil, zero, rootErr
	}
	item, err := store.GetTerminalRecording(ctx, recordingID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, zero, errno.New(errno.CodeNotFound, "host.recording_not_found", "")
		}
		return nil, zero, errno.Wrap(errno.CodeStoreFailed, "host.recording_lookup_failed", err)
	}
	if item.Status == "recording" || item.Status == "paused" {
		return nil, zero, errno.New(errno.CodeInvalidArg, "host.recording_active", "")
	}
	path, err := resolveRecordingPath(root, item.Path)
	if err != nil {
		return nil, zero, err
	}
	canonRoot, err := filepath.EvalSymlinks(root)
	if err != nil {

		if os.IsNotExist(err) {
			return nil, zero, errno.New(errno.CodeNotFound, "host.recording_not_found", "")
		}
		return nil, zero, errno.New(errno.CodeStoreFailed, "host.recording_path_failed", "")
	}
	canonRoot, err = filepath.Abs(canonRoot)
	if err != nil {
		return nil, zero, errno.New(errno.CodeStoreFailed, "host.recording_path_failed", "")
	}

	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, zero, errno.New(errno.CodeNotFound, "host.recording_not_found", "")
		}
		return nil, zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, zero, errno.New(errno.CodePermissionDenied, "host.recording_path_invalid", "")
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, zero, errno.New(errno.CodeStoreFailed, "host.recording_path_failed", "")
	}
	if !pathWithinRoot(canonRoot, realPath) {
		return nil, zero, errno.New(errno.CodePermissionDenied, "host.recording_path_invalid", "")
	}
	file, err := os.Open(realPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, zero, errno.New(errno.CodeNotFound, "host.recording_not_found", "")
		}
		return nil, zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	st, err := file.Stat()
	if err != nil || !st.Mode().IsRegular() {
		_ = file.Close()
		return nil, zero, errno.New(errno.CodePermissionDenied, "host.recording_path_invalid", "")
	}
	return file, item, nil
}

func (s *HostService) ImportDownloadedRecording(ctx context.Context, meta CloudRecordingImport, write func(io.Writer) error) (ImportedCloudRecording, error) {
	var zero ImportedCloudRecording
	if s == nil {
		return zero, ErrHostServiceNotReady
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if write == nil {
		return zero, errno.New(errno.CodeInvalidArg, "host.recording_invalid", "")
	}
	localID, ok := cloudRecordingLocalID(meta.RecordingID)
	if !ok || !validCloudRecordingImport(meta) {
		return zero, errno.New(errno.CodeInvalidArg, "host.recording_invalid", "")
	}
	s.mu.RLock()
	store := s.store
	root, rootErr := s.recordingRootHeld()
	s.mu.RUnlock()
	if store == nil {
		return zero, ErrHostServiceNotReady
	}
	if rootErr != nil {
		return zero, rootErr
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	canonRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_path_failed", "")
	}
	canonRoot, err = filepath.Abs(canonRoot)
	if err != nil {
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_path_failed", "")
	}
	finalPath, err := resolveRecordingPath(root, filepath.Join(root, localID+".qtr"))
	if err != nil {
		return zero, err
	}

	recordingCloudImportMu.Lock()
	defer recordingCloudImportMu.Unlock()

	if existing, getErr := store.GetTerminalRecording(ctx, localID); getErr == nil {
		if existing.Status == "recording" || existing.Status == "paused" {
			return zero, errno.New(errno.CodeInvalidArg, "host.recording_active", "")
		}
		existingPath, pathErr := resolveRecordingPath(root, existing.Path)
		if pathErr != nil || !regularFileWithinRoot(canonRoot, existingPath) {
			return zero, errno.New(errno.CodeStoreFailed, "host.recording_exists", "")
		}
		return ImportedCloudRecording{Recording: existing, Created: false}, nil
	} else if !errors.Is(getErr, storage.ErrNotFound) {
		return zero, errno.Wrap(errno.CodeStoreFailed, "host.recording_lookup_failed", getErr)
	}
	if _, statErr := os.Lstat(finalPath); statErr == nil {
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_exists", "")
	} else if !os.IsNotExist(statErr) {
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}

	temp, err := os.CreateTemp(root, ".qterm-recording-*.tmp")
	if err != nil {
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	tempPath := temp.Name()
	cleanupTemp := func() {
		_ = temp.Close()
		_ = os.Remove(tempPath)
	}
	if err := temp.Chmod(0o600); err != nil {
		cleanupTemp()
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}

	if err := write(temp); err != nil {
		cleanupTemp()
		return zero, err
	}
	if err := temp.Sync(); err != nil {
		cleanupTemp()
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	info, err := validateDownloadedRecordingFile(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		return zero, errno.New(errno.CodeInvalidArg, "host.recording_invalid", "")
	}
	endedAt := meta.EndedAt
	if endedAt.IsZero() || endedAt.Before(info.startedAt) {
		endedAt = info.startedAt
	}

	reserve, err := os.OpenFile(finalPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = os.Remove(tempPath)
		if os.IsExist(err) {
			return zero, errno.New(errno.CodeStoreFailed, "host.recording_exists", "")
		}
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	if err := reserve.Close(); err != nil {
		_ = os.Remove(finalPath)
		_ = os.Remove(tempPath)
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		_ = os.Remove(finalPath)
		_ = os.Remove(tempPath)
		return zero, errno.New(errno.CodeStoreFailed, "host.recording_file_failed", "")
	}
	if dir, derr := os.Open(root); derr == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	item := model.TerminalRecording{
		ID:         localID,
		Mode:       "segment",
		Path:       finalPath,
		StartedAt:  info.startedAt,
		EndedAt:    endedAt,
		Status:     "completed",
		Bytes:      info.size,
		EventCount: info.eventCount,
		HostName:   meta.HostName,
		Address:    meta.Address,
		Note:       meta.Note,
	}
	if err := store.SaveTerminalRecording(ctx, item); err != nil {
		_ = os.Remove(finalPath)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}
		return zero, errno.New(errno.CodeStoreFailed, "host.save_recording_failed", "")
	}
	return ImportedCloudRecording{Recording: item, Created: true}, nil
}

func cloudRecordingLocalID(remoteID string) (string, bool) {
	if len(remoteID) == 0 || len(remoteID) > 256 || !utf8.ValidString(remoteID) {
		return "", false
	}
	for i := 0; i < len(remoteID); i++ {
		c := remoteID[i]
		if c < 0x20 || c == 0x7f {
			return "", false
		}
	}
	if safeCloudRecordingLocalID(remoteID) {
		return remoteID, true
	}
	sum := sha256.Sum256([]byte(remoteID))
	return "cloud-" + hex.EncodeToString(sum[:]), true
}

func safeCloudRecordingLocalID(id string) bool {
	if len(id) < 1 || len(id) > 180 {
		return false
	}
	if id == "." || id == ".." || id[0] == '.' {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

func validCloudRecordingImport(meta CloudRecordingImport) bool {
	if !utf8.ValidString(meta.HostName) || !utf8.ValidString(meta.Address) || !utf8.ValidString(meta.Note) {
		return false
	}
	if len(meta.HostName) > 512 || len(meta.Address) > 512 || len(meta.Note) > 4096 {
		return false
	}
	return !strings.ContainsRune(meta.HostName, 0) && !strings.ContainsRune(meta.Address, 0) && !strings.ContainsRune(meta.Note, 0)
}

type validatedDownloadedRecording struct {
	startedAt  time.Time
	size       int64
	eventCount int64
}

func validateDownloadedRecordingFile(path string) (validatedDownloadedRecording, error) {
	var zero validatedDownloadedRecording
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return zero, errors.New("recording file is not a regular file")
	}
	reader, err := recording.Open(path)
	if err != nil {
		return zero, err
	}
	defer reader.Close()
	val := validatedDownloadedRecording{startedAt: reader.StartedAt(), size: st.Size()}
	var lastAt time.Duration
	ended := false
	for {
		event, nextErr := reader.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return zero, nextErr
		}
		if ended {
			return zero, errors.New("recording has frames after end event")
		}
		if event.At < 0 {
			return zero, errors.New("recording event time is negative")
		}
		if val.eventCount > 0 && event.At < lastAt {
			return zero, errors.New("recording event time goes backwards")
		}
		switch event.Type {
		case recording.EventOutput, recording.EventResize, recording.EventEnd, recording.EventInput:
		default:
			return zero, errors.New("recording event type is invalid")
		}
		if event.Type == recording.EventEnd {
			ended = true
		}
		lastAt = event.At
		val.eventCount++
	}
	if !ended {
		return zero, errors.New("recording is missing end event")
	}
	return val, nil
}

func pathWithinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func regularFileWithinRoot(root, path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return pathWithinRoot(root, realPath)
}
