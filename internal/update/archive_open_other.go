//go:build !windows

package update

import (
	"archive/zip"
	"os"
)

type verifiedArchive struct {
	file   *os.File
	reader *zip.Reader
}

func openArchiveReadHandle(path string) (*os.File, error) {
	return os.Open(path)
}
