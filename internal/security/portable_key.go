package security

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const portableKeyFileName = "local-data.key"

type portableKeyStore struct {
	path string
}

func newPortableKeyStore(root string) *portableKeyStore {
	return &portableKeyStore{path: filepath.Join(root, "security", portableKeyFileName)}
}

func (s *portableKeyStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *portableKeyStore) Load(ctx context.Context) ([]byte, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if s == nil || s.path == "" {
		return nil, ErrKeyringUnavailable
	}
	info, err := os.Lstat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrKeyNotFound
		}
		return nil, fmt.Errorf("%w: stat portable key: %w", ErrKeyringUnavailable, err)
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: portable key is a symbolic link", ErrInvalidPath)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: portable key is not a regular file", ErrInvalidPath)
	}
	if info.Size() > int64(base64.RawStdEncoding.EncodedLen(DEKSize))+8 {
		return nil, ErrInvalidDEK
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("%w: read portable key: %w", ErrKeyringUnavailable, err)
	}
	trimmed := strings.TrimSpace(string(raw))
	clear(raw)
	dek, decodeErr := base64.RawStdEncoding.DecodeString(trimmed)
	if decodeErr != nil || !validDEK(dek) {
		clear(dek)
		return nil, ErrInvalidDEK
	}
	if err := checkContext(ctx); err != nil {
		clear(dek)
		return nil, err
	}
	return dek, nil
}

func (s *portableKeyStore) LoadOrCreate(ctx context.Context) ([]byte, error) {
	dek, err := s.Load(ctx)
	if err == nil {
		return dek, nil
	}
	if !errors.Is(err, ErrKeyNotFound) {
		return nil, err
	}
	dek, err = GenerateDEK()
	if err != nil {
		return nil, err
	}
	if err := s.Save(ctx, dek); err != nil {
		clear(dek)
		if errors.Is(err, ErrKeyExists) {
			return s.Load(ctx)
		}
		return nil, err
	}
	return dek, nil
}

func (s *portableKeyStore) Save(ctx context.Context, dek []byte) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	if !validDEK(dek) {
		return ErrInvalidDEK
	}
	return s.write(ctx, dek, false)
}

func (s *portableKeyStore) Replace(ctx context.Context, dek []byte) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	if !validDEK(dek) {
		return ErrInvalidDEK
	}
	return s.write(ctx, dek, true)
}

func (s *portableKeyStore) Delete(ctx context.Context) error {
	if err := checkContext(ctx); err != nil {
		return err
	}
	if s == nil || s.path == "" {
		return ErrKeyringUnavailable
	}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete portable key: %w", err)
	}
	return nil
}

func (s *portableKeyStore) write(ctx context.Context, dek []byte, replace bool) error {
	if s == nil || s.path == "" {
		return ErrKeyringUnavailable
	}
	if err := checkContext(ctx); err != nil {
		return err
	}
	directory := filepath.Dir(s.path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("prepare portable key directory: %w", err)
	}
	if !replace {
		if _, err := os.Lstat(s.path); err == nil {
			return ErrKeyExists
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect portable key: %w", err)
		}
	}
	encoded := base64.RawStdEncoding.EncodeToString(dek)
	temporary, err := os.CreateTemp(directory, ".local-data-*.tmp")
	if err != nil {
		return fmt.Errorf("create portable key temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	cleanup := func() {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
	}

	if err := temporary.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("restrict portable key permissions: %w", err)
	}
	if _, err := temporary.WriteString(encoded + "\n"); err != nil {
		cleanup()
		return fmt.Errorf("write portable key: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("flush portable key: %w", err)
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("close portable key: %w", err)
	}
	if !replace {

		if _, err := os.Lstat(s.path); err == nil {
			_ = os.Remove(temporaryPath)
			return ErrKeyExists
		}
	}
	if err := replaceFileAtomically(temporaryPath, s.path); err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("install portable key: %w", err)
	}

	if err := syncSecurityDirectory(directory); err != nil {
		return fmt.Errorf("flush portable key directory: %w", err)
	}
	return nil
}
