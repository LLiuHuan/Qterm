package datadir

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func systemInstallRoots(home string) []string {
	roots := make([]string, 0, 8)
	add := func(path string) {
		if strings.TrimSpace(path) != "" {
			roots = append(roots, filepath.Clean(path))
		}
	}
	switch runtime.GOOS {
	case "darwin":
		add("/Applications")
		add("/Applications/Utilities")
		if home != "" {
			add(filepath.Join(home, "Applications"))
		}
	case "windows":

		add(os.Getenv("ProgramFiles"))
		add(os.Getenv("ProgramFiles(x86)"))
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			add(filepath.Join(localAppData, "Programs"))
		}
		if home != "" {
			add(filepath.Join(home, "AppData", "Local", "Programs"))
		}
	case "linux":
		add("/opt")
		add("/usr/bin")
		add("/usr/local/bin")
		add("/usr/share")
		add("/snap")
		add("/var/lib")
		if home != "" {
			add(filepath.Join(home, ".local", "bin"))
			add(filepath.Join(home, ".local", "share"))
		}
	}
	return roots
}

func isInstallLocation(directory string, roots []string) bool {
	if strings.TrimSpace(directory) == "" {
		return false
	}
	target := filepath.Clean(directory)
	for _, root := range roots {
		if target == root {
			return true
		}
		if strings.HasPrefix(target, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
