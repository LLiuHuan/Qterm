package update

import (
	"strings"

	"changeme/internal/datadir"
)

func relaunchArgsWithDataDirectory(args []string, environment string) ([]string, error) {
	override, _, err := datadir.ParseOverride(args)
	if err != nil {
		return nil, err
	}
	out := append([]string(nil), args...)
	if override == "" && strings.TrimSpace(environment) != "" {
		out = append(out, datadir.DataDirectoryFlag, environment)
	}
	return out, nil
}
