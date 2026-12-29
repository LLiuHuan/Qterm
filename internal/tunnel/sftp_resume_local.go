package tunnel

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

var errUnsafeResumeTemp = errors.New("resume temporary file is not a safe regular file")

func (m *SFTPResumeManifest) tempPath() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.TempPath
}

func (m *SFTPResumeManifest) replaceTempPath(tempPath string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.TempPath = tempPath
	m.mu.Unlock()
}

func openExistingResumeTemp(tempPath string) (*os.File, error) {
	if tempPath == "" {
		return nil, errUnsafeResumeTemp
	}
	linked, err := os.Lstat(tempPath)
	if err != nil {
		return nil, err
	}
	if !linked.Mode().IsRegular() || !resumeTempFileMetadataOK(linked) {
		return nil, errUnsafeResumeTemp
	}
	temporary, err := openExistingResumeTempFile(tempPath)
	if err != nil {
		return nil, err
	}
	opened, err := temporary.Stat()
	if err != nil {
		_ = temporary.Close()
		return nil, fmt.Errorf("stat opened resume temporary file: %w", err)
	}
	if !opened.Mode().IsRegular() || !resumeTempFileMetadataOK(opened) || !os.SameFile(linked, opened) {
		_ = temporary.Close()
		return nil, errUnsafeResumeTemp
	}
	return temporary, nil
}

func removeResumeTempPath(tempPath string) {
	if tempPath == "" {
		return
	}
	info, err := os.Lstat(tempPath)
	if err != nil {
		return
	}
	if info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(tempPath)
	}
}

func openResumeDownloadTemp(manifest *SFTPResumeManifest, localPath string, expectedSize, chunkSize int64, fingerprint string) (*os.File, error) {
	if manifest == nil {
		return nil, errors.New("resume manifest is nil")
	}
	oldPath := manifest.tempPath()
	temporary, err := openExistingResumeTemp(oldPath)
	if err == nil {
		verifyErr := verifyDownloadResumeFile(manifest, expectedSize, temporary)
		if verifyErr == nil {
			return temporary, nil
		}
		_ = temporary.Close()
		removeResumeTempPath(oldPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		removeResumeTempPath(oldPath)
	}

	manifest.Reset(expectedSize, chunkSize, fingerprint)
	for attempt := 0; attempt < 4; attempt++ {
		newPath := resumeDownloadTemporaryPath(localPath, resumeRandomSuffix(""))
		fresh, createErr := os.OpenFile(newPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if createErr == nil {
			manifest.replaceTempPath(newPath)
			return fresh, nil
		}
		if !errors.Is(createErr, fs.ErrExist) {
			return nil, fmt.Errorf("create local resume temporary file: %w", createErr)
		}
	}
	return nil, errors.New("create local resume temporary file: too many name collisions")
}
