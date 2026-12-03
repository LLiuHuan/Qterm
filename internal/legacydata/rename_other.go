//go:build !darwin && !linux && !windows

package legacydata

import "errors"

func renameNoReplace(source, target string) error {
	return errors.New("atomic no-replace rename is not supported on this platform")
}
