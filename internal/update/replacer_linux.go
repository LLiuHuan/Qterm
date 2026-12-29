//go:build linux

package update

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func (s *Service) launchReplacer(_ context.Context, stagedPath, executable string) error {
	expected, err := s.verifiedUnixUpdateHash(stagedPath)
	if err != nil {
		return err
	}

	command := exec.Command("/bin/sh", "-c", linuxReplacerScript(), "qterm-update", strconv.Itoa(os.Getpid()), executable, stagedPath, expected)
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		slog.Warn("update replacer spawn failed",
			"event", "update.replace.spawn_failed",
			"target", executable,
			"error", err,
		)
		return installFailed("spawn")
	}
	slog.Info("update replacer spawned",
		"event", "update.replace.spawned",
		"target", executable,
		"method", "shell_script",
	)
	return command.Process.Release()
}
