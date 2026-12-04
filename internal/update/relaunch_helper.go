package update

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const RelaunchHelperFlag = "--qterm-relaunch-helper"

const (
	relaunchTargetFlagPrefix = "--qterm-relaunch-target="

	relaunchWaitPIDFlagPrefix = "--qterm-relaunch-wait-pid="

	relaunchPassthroughFlag = "--qterm-relaunch-passthrough"
)

const relaunchWaitTimeout = 30 * time.Second

type RelaunchRequest struct {
	Target string

	WaitPID int

	Passthrough []string
}

func ParseRelaunchHelper(args []string) (RelaunchRequest, bool) {
	request := RelaunchRequest{}
	found := false
	for index, arg := range args {
		if arg == relaunchPassthroughFlag {
			request.Passthrough = append(request.Passthrough, args[index+1:]...)
			break
		}
		switch {
		case arg == RelaunchHelperFlag:
			found = true
		case strings.HasPrefix(arg, relaunchTargetFlagPrefix):
			request.Target = strings.TrimPrefix(arg, relaunchTargetFlagPrefix)
		case strings.HasPrefix(arg, relaunchWaitPIDFlagPrefix):
			if pid, err := strconv.Atoi(strings.TrimPrefix(arg, relaunchWaitPIDFlagPrefix)); err == nil {
				request.WaitPID = pid
			}
		}
	}
	return request, found
}

func SpawnRelaunchHelper(target string, waitPID int, passthrough []string) error {
	if target == "" {
		return errors.New("重启助手缺少目标程序")
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("定位可执行文件失败：%w", err)
	}
	arguments := []string{
		RelaunchHelperFlag,
		relaunchTargetFlagPrefix + target,
		relaunchWaitPIDFlagPrefix + strconv.Itoa(waitPID),
		relaunchPassthroughFlag,
	}

	arguments = append(arguments, passthrough...)
	command := exec.Command(executable, arguments...)
	command.SysProcAttr = detachSysProcAttr()

	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	if err := command.Start(); err != nil {
		return fmt.Errorf("启动重启助手失败：%w", err)
	}
	return command.Process.Release()
}

func RunRelaunchHelperIfRequested(args []string) (handled bool, err error) {
	request, isHelper := ParseRelaunchHelper(args)
	if !isHelper {
		return false, nil
	}
	if request.Target == "" {
		return true, errors.New("重启助手缺少目标程序")
	}
	if request.WaitPID > 0 {
		waitForProcessExit(request.WaitPID, relaunchWaitTimeout)
	}
	if err := launchDetached(request.Target, request.Passthrough); err != nil {
		return true, fmt.Errorf("更新后启动 %s 失败：%w", request.Target, err)
	}
	slog.Info("update relaunch helper started application",
		"event", "update.relaunch.helper",
		"target", request.Target,
		"waited_pid", request.WaitPID,
	)
	return true, nil
}
