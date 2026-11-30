package legacydata

import (
	"fmt"
	"os"
	"path/filepath"
)

const Relaunch = "--legacy-migration-relaunch"

func ParseRelaunch(args []string) (remaining []string, relaunched bool) {
	remaining = make([]string, 0, len(args))
	for _, arg := range args {
		if arg == Relaunch {
			relaunched = true
			continue
		}
		remaining = append(remaining, arg)
	}
	return remaining, relaunched
}

func ExecutablePath() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return executable, nil
}
