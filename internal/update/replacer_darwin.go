//go:build darwin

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
	bundle, ok := darwinBundleFromExecutable(executable)
	if !ok {

		slog.Warn("update target is not an app bundle",
			"event", "update.replace.not_app_bundle",
			"target", executable,
		)
		return unsupportedPlatform("not-app-bundle")
	}
	expected, err := s.verifiedUnixUpdateHash(stagedPath)
	if err != nil {
		return err
	}

	command := exec.Command("/bin/sh", "-c", darwinReplacerScript(), "qterm-update", strconv.Itoa(os.Getpid()), bundle, stagedPath, expected)
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	if err := command.Start(); err != nil {
		slog.Warn("update replacer spawn failed",
			"event", "update.replace.spawn_failed",
			"target", bundle,
			"error", err,
		)
		return installFailed("spawn")
	}
	slog.Info("update replacer spawned",
		"event", "update.replace.spawned",
		"target", bundle,
		"method", "shell_script",
	)

	return command.Process.Release()
}
