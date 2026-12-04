//go:build windows

package app

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func relaunchExecutable(path string) error {

	command := exec.Command(path, os.Args[1:]...)

	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
