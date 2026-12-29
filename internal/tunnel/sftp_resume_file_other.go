//go:build !unix

package tunnel

import "os"

func resumeTempFileMetadataOK(info os.FileInfo) bool {
	return info != nil && info.Mode().IsRegular()
}

func openExistingResumeTempFile(tempPath string) (*os.File, error) {
	return os.OpenFile(tempPath, os.O_RDWR, 0)
}
