package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"changeme/internal/errno"
)

var dataDirectoryHighlights = []string{
	"qterm.db",
	"preferences.db",
	"vault.db",
	"security",
	"logs",
	"recordings",
}

type DataDirectoryEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Present bool   `json:"present"`
}

type DataDirectoryInfo struct {
	Path       string               `json:"path"`
	Kind       string               `json:"kind"`
	Portable   bool                 `json:"portable"`
	Redirected bool                 `json:"redirected"`
	MarkerPath string               `json:"markerPath,omitempty"`
	KeyFile    string               `json:"keyFile"`
	Entries    []DataDirectoryEntry `json:"entries"`
}

const (
	dataDirectoryKindDefault  = "default"
	dataDirectoryKindPortable = "portable"
	dataDirectoryKindAdopted  = "adopted"
)

func (s *Service) DataDirectory() DataDirectoryInfo {
	if s == nil || s.dataRoot == "" {
		return DataDirectoryInfo{Entries: []DataDirectoryEntry{}}
	}
	info := DataDirectoryInfo{
		Path:     s.dataRoot,
		Kind:     dataDirectoryKindDefault,
		Portable: s.portable,
		Entries:  []DataDirectoryEntry{},
	}
	switch {
	case s.portable && s.redirected:

		info.Kind = dataDirectoryKindAdopted
		info.Redirected = true
		info.MarkerPath = s.markerPath
	case s.portable:
		info.Kind = dataDirectoryKindPortable
		info.MarkerPath = s.markerPath
	}
	if s.security != nil {

		info.KeyFile = s.security.KeyPath()
	}
	for _, name := range dataDirectoryHighlights {
		path := filepath.Join(s.dataRoot, name)
		_, err := os.Stat(path)
		info.Entries = append(info.Entries, DataDirectoryEntry{Name: name, Path: path, Present: err == nil})
	}
	return info
}

func (s *Service) RevealDataDirectory(directory string) (bool, error) {
	target, ok := normalizeDirectory(directory)
	if !ok {
		return false, errno.New(errno.CodeInvalidArg, "dataDirectory.invalid", "")
	}
	if s == nil || s.dataRoot == "" {
		return false, errno.New(errno.CodeUnknown, "dataDirectory.unavailable", "")
	}
	if !samePath(target, s.dataRoot) {
		return false, errno.New(errno.CodeInvalidArg, "dataDirectory.notCurrent", "")
	}
	status, err := os.Stat(target)
	if err != nil || !status.IsDir() {
		return false, errno.New(errno.CodeNotFound, "dataDirectory.missing", "")
	}
	name, args := revealCommand(runtime.GOOS, target, exec.LookPath)
	if err := startDetached(name, args); err != nil {
		return false, errno.New(errno.CodeUnknown, "dataDirectory.revealFailed", "")
	}
	return true, nil
}

func samePath(left, right string) bool {
	if pathEqual(filepath.Clean(left), filepath.Clean(right)) {
		return true
	}
	leftResolved, leftErr := filepath.EvalSymlinks(left)
	rightResolved, rightErr := filepath.EvalSymlinks(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return pathEqual(leftResolved, rightResolved)
}

func pathEqual(left, right string) bool {
	if runtime.GOOS == "linux" {
		return left == right
	}
	return strings.EqualFold(left, right)
}
