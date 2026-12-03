package legacydata

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

func copyStagedNoReplace(source, target, expected string) error {
	from, err := os.Open(source)
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	pathInfo, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !pathInfo.Mode().IsRegular() || !os.SameFile(info, pathInfo) {
		return fmt.Errorf("%w: staged source changed", ErrTargetNotEmpty)
	}
	if expected == "" {

		digest := sha256.New()
		if _, err := io.Copy(digest, from); err != nil {
			return err
		}
		expected = hex.EncodeToString(digest.Sum(nil))
		if _, err := from.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	permissions := os.FileMode(0o600)
	if info.Mode()&0o100 != 0 {
		permissions = 0o700
	}
	to, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, permissions)
	if err != nil {
		return err
	}
	digest := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(to, digest), from)
	syncErr := to.Sync()
	closeErr := to.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return fmt.Errorf("copy incomplete; staged source retained: %w", err)
	}
	if hex.EncodeToString(digest.Sum(nil)) != expected {
		return fmt.Errorf("%w: copied content changed; staged source retained", ErrTargetNotEmpty)
	}

	targetInfo, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if err := verifyTargetFile(target, targetInfo, expected); err != nil {
		return err
	}
	current, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return fmt.Errorf("%w: staged source replaced during copy", ErrTargetNotEmpty)
	}

	if err := from.Close(); err != nil {
		return err
	}
	return os.Remove(source)
}
