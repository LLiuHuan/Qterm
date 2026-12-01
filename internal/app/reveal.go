package app

import (
	"path/filepath"
	"strings"
)

func revealCommand(goos string, directory string, lookPath func(string) (string, error)) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{directory}
	case "windows":

		return "explorer.exe", []string{directory}
	default:

		candidates := []struct {
			name string
			args []string
		}{
			{"xdg-open", []string{directory}},
			{"gio", []string{"open", directory}},
			{"kde-open", []string{directory}},
			{"gnome-open", []string{directory}},
		}
		for _, candidate := range candidates {
			if lookPath != nil {
				if _, err := lookPath(candidate.name); err != nil {
					continue
				}
			}
			return candidate.name, candidate.args
		}
		return "xdg-open", []string{directory}
	}
}

func normalizeDirectory(directory string) (string, bool) {
	trimmed := strings.TrimSpace(directory)
	if trimmed == "" {
		return "", false
	}
	cleaned := filepath.Clean(trimmed)
	if !filepath.IsAbs(cleaned) {
		return "", false
	}
	return cleaned, true
}
