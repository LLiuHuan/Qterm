package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const storeMaxObjectBytes = MaxSnapshotBytes + 1<<20

type ObjectInfo struct {
	Key     string
	Size    int64
	ModTime time.Time
}

type Store interface {
	Test(ctx context.Context) error
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, data []byte) error
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)
}

type BatchStore interface {
	Store
	BeginBatch(ctx context.Context) error
	CommitBatch(ctx context.Context, message string) error
	AbortBatch()
}

func validateObjectKey(key string) error {
	if key == "" || len(key) > 256 || strings.HasPrefix(key, "/") || strings.HasSuffix(key, "/") {
		return ErrInvalidInput
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." || len(seg) > 128 {
			return ErrInvalidInput
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
				return ErrInvalidInput
			}
		}
	}
	return nil
}

func validatePrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	if !strings.HasSuffix(prefix, "/") || len(prefix) > 256 {
		return ErrInvalidInput
	}
	return validateObjectKey(strings.TrimSuffix(prefix, "/"))
}

type LocalStore struct {
	root string
}

func NewLocalStore(root string) (*LocalStore, error) {
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, ErrInvalidInput
	}
	return &LocalStore{root: root}, nil
}

func (s *LocalStore) resolve(key string) (string, error) {
	if err := validateObjectKey(key); err != nil {
		return "", err
	}
	path := filepath.Join(s.root, filepath.FromSlash(key))
	rel, err := filepath.Rel(s.root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", ErrInvalidInput
	}
	return path, nil
}

func (s *LocalStore) ensureRoot(create bool) (bool, error) {
	info, err := os.Lstat(s.root)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return false, nil
		}
		if err := os.MkdirAll(s.root, 0o700); err != nil {
			return false, fmt.Errorf("%w: %v", ErrTargetRejected, err)
		}
		return s.ensureRoot(false)
	}
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false, fmt.Errorf("%w: unsafe backup root", ErrTargetRejected)
	}
	return true, nil
}

func (s *LocalStore) ensureParentDirs(parents []string) error {
	if _, err := s.ensureRoot(true); err != nil {
		return err
	}
	current := s.root
	for _, seg := range parents {
		current = filepath.Join(current, seg)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.Mkdir(current, 0o700); err != nil {
				return fmt.Errorf("%w: %v", ErrTargetRejected, err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrTargetRejected, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("%w: unsafe backup path", ErrTargetRejected)
		}
	}
	return nil
}

func (s *LocalStore) checkParentDirs(parents []string) (bool, error) {
	exists, err := s.ensureRoot(false)
	if err != nil || !exists {
		return false, err
	}
	current := s.root
	for _, seg := range parents {
		current = filepath.Join(current, seg)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("%w: %v", ErrTargetRejected, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return false, fmt.Errorf("%w: unsafe backup path", ErrTargetRejected)
		}
	}
	return true, nil
}

func parentSegments(key string) []string {
	parts := strings.Split(key, "/")
	return parts[:len(parts)-1]
}

func (s *LocalStore) Test(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.ensureRoot(true); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.root, ".qterm-backup-test-*")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	name := f.Name()
	if _, err := f.Write([]byte("qterm-backup-test")); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	return nil
}

func (s *LocalStore) Get(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := s.resolve(key)
	if err != nil {
		return nil, err
	}
	parentsExist, err := s.checkParentDirs(parentSegments(key))
	if err != nil {
		return nil, err
	}
	if !parentsExist {
		return nil, ErrObjectNotFound
	}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrObjectNotFound
		}
		return nil, fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: not a regular file", ErrTargetRejected)
	}
	if info.Size() > storeMaxObjectBytes {
		return nil, fmt.Errorf("%w: object too large", ErrTargetRejected)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrObjectNotFound
		}
		return nil, fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	return data, nil
}

func (s *LocalStore) Put(ctx context.Context, key string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.resolve(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := s.ensureParentDirs(parentSegments(key)); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".qterm-backup-*.tmp")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	cleanup = false

	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func (s *LocalStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.resolve(key)
	if err != nil {
		return err
	}
	parentsExist, err := s.checkParentDirs(parentSegments(key))
	if err != nil {
		return err
	}
	if !parentsExist {
		return nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: expected file", ErrTargetRejected)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	return nil
}

func (s *LocalStore) List(ctx context.Context, prefix string) ([]ObjectInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validatePrefix(prefix); err != nil {
		return nil, err
	}
	dir := s.root
	if prefix != "" {
		trimmed := strings.TrimSuffix(prefix, "/")
		parentsExist, err := s.checkParentDirs(strings.Split(trimmed, "/"))
		if err != nil {
			return nil, err
		}
		if !parentsExist {
			return nil, nil
		}
		dir = filepath.Join(s.root, filepath.FromSlash(trimmed))
	} else {
		exists, err := s.ensureRoot(false)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %v", ErrTargetRejected, err)
	}
	out := make([]ObjectInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, ObjectInfo{Key: prefix + entry.Name(), Size: info.Size(), ModTime: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
