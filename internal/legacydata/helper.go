package legacydata

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const HelperFlag = "--legacy-migration-apply"

const helperPIDFlagPrefix = "--legacy-migration-wait-pid="

const helperPassthroughFlag = "--legacy-migration-passthrough"

const helperExitTimeout = 30 * time.Second

func SpawnHelper(dataRoot string, passThrough []string) error {
	executable, err := ExecutablePath()
	if err != nil {
		return err
	}
	if dataRoot == "" {
		return errors.New("legacy migration helper requires a data root")
	}
	arguments := []string{
		HelperFlag + "=" + dataRoot,
		helperPIDFlagPrefix + strconv.Itoa(os.Getpid()),
	}

	arguments = append(arguments, helperPassthroughFlag)
	for _, arg := range passThrough {
		if arg == "" || arg == helperPassthroughFlag {
			continue
		}
		arguments = append(arguments, arg)
	}
	command := exec.Command(executable, arguments...)
	command.SysProcAttr = detachSysProcAttr()

	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	if err := command.Start(); err != nil {
		return fmt.Errorf("spawn legacy migration helper: %w", err)
	}
	return command.Process.Release()
}

type HelperRequest struct {
	DataRoot string

	WaitPID int

	Passthrough []string
}

func ParseHelper(args []string) (HelperRequest, bool) {
	request := HelperRequest{}
	found := false
	for index, arg := range args {
		if arg == helperPassthroughFlag {
			request.Passthrough = append(request.Passthrough, args[index+1:]...)
			break
		}
		switch {
		case strings.HasPrefix(arg, HelperFlag+"="):
			request.DataRoot = strings.TrimPrefix(arg, HelperFlag+"=")
			found = true
		case strings.HasPrefix(arg, helperPIDFlagPrefix):
			if pid, err := strconv.Atoi(strings.TrimPrefix(arg, helperPIDFlagPrefix)); err == nil {
				request.WaitPID = pid
			}
		}
	}
	return request, found
}

func RunHelper(args []string) (handled bool, err error) {
	request, isHelper := ParseHelper(args)
	if !isHelper {
		return false, nil
	}
	if request.DataRoot == "" {
		return true, errors.New("迁移助手缺少数据目录参数")
	}
	if request.WaitPID > 0 {
		waitForProcessExit(request.WaitPID, helperExitTimeout)
	}
	options := Options{DataRoot: request.DataRoot}
	if _, err := ApplyPending(options); err != nil && !errors.Is(err, ErrTargetNotEmpty) {
		return true, fmt.Errorf("迁移落位失败：%w", err)
	}

	if err := launchDetached(RelaunchArguments(request.Passthrough)); err != nil {
		return true, fmt.Errorf("迁移完成后重新启动失败：%w", err)
	}
	return true, nil
}

func ExecutableUserArgs() []string {
	return RelaunchArguments(nil)
}

func RelaunchArguments(passthrough []string) []string {
	arguments := make([]string, 0, len(passthrough)+1)
	arguments = append(arguments, Relaunch)
	for _, arg := range passthrough {
		if arg == Relaunch {
			continue
		}
		arguments = append(arguments, arg)
	}
	return arguments
}
