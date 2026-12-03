//go:build windows

package app

import (
	"fmt"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func relaunchExecutable(path string) error {
	script := fmt.Sprintf(`ping -n 5 127.0.0.1 >nul & start "" "%s"`, path)
	command := exec.Command("cmd.exe", "/c", script)
	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
