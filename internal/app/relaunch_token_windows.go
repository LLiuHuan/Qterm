//go:build windows

package app

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const logonWithProfile = 0x00000001

var (
	advapi32                = windows.NewLazySystemDLL("advapi32.dll")
	createProcessWithTokenW = advapi32.NewProc("CreateProcessWithTokenW")
)

func createProcessWithToken(
	token windows.Token,
	application *uint16,
	commandLine *uint16,
	creationFlags uint32,
	environment *uint16,
	currentDirectory *uint16,
	startup *windows.StartupInfo,
	processInfo *windows.ProcessInformation,
) error {
	result, _, callErr := createProcessWithTokenW.Call(
		uintptr(token),
		logonWithProfile,
		uintptr(unsafe.Pointer(application)),
		uintptr(unsafe.Pointer(commandLine)),
		uintptr(creationFlags),
		uintptr(unsafe.Pointer(environment)),
		uintptr(unsafe.Pointer(currentDirectory)),
		uintptr(unsafe.Pointer(startup)),
		uintptr(unsafe.Pointer(processInfo)),
	)
	if result != 0 {
		return nil
	}
	if callErr != nil {
		return callErr
	}
	return errors.New("CreateProcessWithTokenW failed")
}

func composeTargetCommandLine(target string, args []string) ([]uint16, error) {
	commandArgs := make([]string, len(args)+1)
	commandArgs[0] = target
	copy(commandArgs[1:], args)
	return windows.UTF16FromString(windows.ComposeCommandLine(commandArgs))
}
