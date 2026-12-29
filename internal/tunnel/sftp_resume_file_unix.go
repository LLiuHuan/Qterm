//go:build unix

package tunnel

import (
	"os"
	"syscall"
)

func resumeTempFileMetadataOK(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return stat.Nlink == 1 && int(stat.Uid) == os.Geteuid()
}

func openExistingResumeTempFile(tempPath string) (*os.File, error) {
	return os.OpenFile(tempPath, os.O_RDWR|syscall.O_NOFOLLOW, 0)
}
