//go:build windows

package update

import (
	"archive/zip"
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

type verifiedArchive struct {
	file   *os.File
	reader *zip.Reader
}

func openArchiveReadHandle(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errors.New("update archive path is invalid")
	}
	handle, err := windows.CreateFile(
		name,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, errors.New("update archive handle is invalid")
	}
	return file, nil
}
