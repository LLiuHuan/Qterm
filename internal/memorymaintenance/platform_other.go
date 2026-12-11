//go:build !windows

package memorymaintenance

import "context"

type platformResult struct {
	supported         bool
	targetedProcesses int
	trimmedProcesses  int
	errors            int
	err               error
}

func trimRendererWorkingSets(_ context.Context, _ uint64) platformResult {

	return platformResult{}
}
