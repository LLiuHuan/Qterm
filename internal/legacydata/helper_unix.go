//go:build !windows

package legacydata

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}

	return errors.Is(err, syscall.EPERM)
}

func launchDetached(args []string) error {
	executable, err := ExecutablePath()
	if err != nil {
		return err
	}
	if bundle := darwinBundleFromExecutable(executable); bundle != "" {
		arguments := []string{bundle}
		if len(args) > 0 {
			arguments = append(arguments, "--args")
			arguments = append(arguments, args...)
		}
		command := exec.Command("open", arguments...)
		if err := command.Start(); err != nil {
			return fmt.Errorf("open %s: %w", bundle, err)
		}
		return command.Process.Release()
	}
	command := exec.Command(executable, args...)
	command.SysProcAttr = detachSysProcAttr()
	if err := command.Start(); err != nil {
		return fmt.Errorf("relaunch %s: %w", executable, err)
	}
	return command.Process.Release()
}

func darwinBundleFromExecutable(executable string) string {
	clean := filepath.Clean(executable)
	macOS := filepath.Dir(clean)
	contents := filepath.Dir(macOS)
	bundle := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" {
		return ""
	}
	if !strings.HasSuffix(bundle, ".app") {
		return ""
	}
	if info, err := os.Stat(bundle); err != nil || !info.IsDir() {
		return ""
	}
	return bundle
}
