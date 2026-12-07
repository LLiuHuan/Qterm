//go:build windows

package update

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"changeme/internal/datadir"

	"golang.org/x/sys/windows"
)

func (s *Service) launchReplacer(ctx context.Context, stagedPath, executable string) error {
	s.mu.Lock()
	expectedSHA256 := s.stagedSHA256
	s.mu.Unlock()
	if !isSHA256Hex(expectedSHA256) {
		return installFailed("checksum")
	}
	writableErr := verifyTargetWritable(executable)
	if writableErr == nil {
		slog.Info("update target writable, replacing in place",
			"event", "update.replace.in_place",
			"target", executable,
		)
		if err := ApplyVerifiedStagedArchive(stagedPath, executable, expectedSHA256); err != nil {
			var failure *StagedFailure
			if errors.As(err, &failure) {
				return installFailed(failure.Detail)
			}
			return installFailed("archive")
		}

		_ = RecordPendingUpdate(executable)
		relaunchErr := relaunchExecutable(executable)

		if dir := filepath.Dir(stagedPath); dir != "" {
			_ = os.RemoveAll(dir)
		}

		if relaunchErr != nil {
			return fmt.Errorf("%w: %v", ErrRelaunchFailed, relaunchErr)
		}
		return nil
	} else {

		slog.Info("update target not writable, need elevation",
			"event", "update.replace.needs_elevation",
			"target", executable,
			"error", writableErr,
		)
	}

	return launchElevatedHelper(stagedPath, executable, expectedSHA256)
}

func relaunchExecutable(executable string) error {
	if err := SpawnRelaunchHelper(executable, os.Getpid(), os.Args[1:]); err != nil {
		slog.Warn("update relaunch helper spawn failed",
			"event", "update.relaunch.spawn_failed",
			"target", executable,
			"error", err,
		)
		return err
	}
	return nil
}

const errnoCancelled syscall.Errno = 1223

func verifyTargetWritable(executable string) error {
	probe, err := os.CreateTemp(filepath.Dir(executable), ".qterm-write-probe-*")
	if err != nil {
		return installFailed("target-readonly")
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

func cleanupStaleUpdateFiles(executable string) {

	if _, _, pending := readPendingUpdate(executable); !pending {
		_ = os.Remove(executable + ".old")
	}
	_ = os.Remove(executable + ".new")
	_ = os.Remove(executable + ".failed")
}

func launchElevatedHelper(stagedPath, executable, expectedSHA256 string) error {
	dir, err := helperWorkDir()
	if err != nil {
		slog.Warn("update helper work dir unavailable",
			"event", "update.elevate.workdir_failed",
			"error", err,
		)
		return installFailed("elevation-staging")
	}
	archive := filepath.Join(dir, "qterm-update.zip")
	if err := copyFile(stagedPath, archive); err != nil {
		slog.Warn("update helper archive staging failed",
			"event", "update.elevate.staging_failed",
			"archive", archive,
			"error", err,
		)
		return installFailed("elevation-staging")
	}
	planPath := filepath.Join(dir, "update-plan.json")
	args, err := relaunchArgsWithDataDirectory(os.Args[1:], datadir.EnvironmentOverride())
	if err != nil {
		return installFailed("relaunch-arguments")
	}
	plan, err := writeElevatedPlan(planPath, archive, executable, expectedSHA256, args)
	if err != nil {
		_ = os.Remove(archive)
		slog.Warn("update helper plan write failed",
			"event", "update.elevate.plan_failed",
			"plan", planPath,
			"error", err,
		)
		return installFailed("elevation-staging")
	}

	self, err := os.Executable()
	if err != nil {
		_ = os.Remove(archive)
		RemoveUpdatePlan(planPath)
		slog.Warn("update helper executable path unavailable",
			"event", "update.elevate.executable_failed",
			"error", err,
		)
		return installFailed("elevation-spawn")
	}

	slog.Info("update helper launch requested",
		"event", "update.elevate.start",
		"plan", planPath,
		"archive", archive,
		"target", executable,
	)
	parameters := windows.ComposeCommandLine([]string{
		UpdateHelperFlagPrefix + planPath,
		planNoncePrefix + plan.Nonce,
		planBindingPrefix + UpdatePlanDigest(plan),
	})
	if err := runElevated(self, parameters); err != nil {

		_ = os.Remove(archive)
		RemoveUpdatePlan(planPath)

		if code, ok := err.(syscall.Errno); ok && code == errnoCancelled {
			slog.Warn("update elevation cancelled by user",
				"event", "update.elevate.cancelled",
				"target", executable,
				"error_key", keyInstallFailed,
			)
			return installFailed("elevation-cancelled")
		}
		slog.Error("update elevation spawn failed",
			"event", "update.elevate.spawn_failed",
			"target", executable,
			"error", err,
		)
		return installFailed("elevation-spawn")
	}
	slog.Info("update helper launched",
		"event", "update.elevate.launched",
		"plan", planPath,
		"target", executable,
	)

	if dir := filepath.Dir(stagedPath); dir != "" {
		_ = os.RemoveAll(dir)
	}
	return nil
}

func helperWorkDir() (string, error) {
	root := os.Getenv("ProgramData")
	if root == "" {
		root = `C:\ProgramData`
	}
	dir := filepath.Join(root, "Qterm")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func writeElevatedPlan(planPath, archive, executable, expectedSHA256 string, args []string) (UpdatePlan, error) {
	RemoveUpdatePlan(planPath)

	if !isSHA256Hex(expectedSHA256) {
		return UpdatePlan{}, errors.New("verified archive checksum is missing")
	}
	nonce, err := randomNonce()
	if err != nil {
		return UpdatePlan{}, err
	}
	plan := UpdatePlan{
		Archive:       archive,
		ArchiveSHA256: expectedSHA256,
		Target:        executable,
		Pid:           os.Getpid(),
		Nonce:         nonce,
		Args:          append([]string(nil), args...),
	}
	if err := WriteUpdatePlan(planPath, plan); err != nil {
		return UpdatePlan{}, err
	}
	return plan, nil
}

func randomNonce() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}

func runElevated(executable, arg string) error {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return err
	}
	parameters, err := windows.UTF16PtrFromString(arg)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, parameters, nil, windows.SW_HIDE)
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()

	partial := destination + ".part"
	output, err := os.OpenFile(partial, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		_ = os.Remove(partial)
		return err
	}
	if err := output.Sync(); err != nil {
		_ = output.Close()
		_ = os.Remove(partial)
		return err
	}
	if err := output.Close(); err != nil {
		_ = os.Remove(partial)
		return err
	}
	if err := os.Rename(partial, destination); err != nil {
		_ = os.Remove(partial)
		return err
	}
	return nil
}
