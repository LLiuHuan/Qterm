//go:build !windows

package update

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func detachSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func waitForProcessExit(pid int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}

func launchDetached(path string, args []string) error {
	command := exec.Command(path, args...)
	command.SysProcAttr = detachSysProcAttr()
	if err := command.Start(); err != nil {
		return fmt.Errorf("start %s: %w", path, err)
	}
	return command.Process.Release()
}
