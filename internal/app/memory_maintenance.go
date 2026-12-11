package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"changeme/internal/memorymaintenance"
)

const memoryMaintenanceIntervalEnv = "QTERM_MEMORY_MAINTENANCE_INTERVAL"

var wailsNetworkExperimentBuild string

const networkTrackingExperimentEnv = "QTERM_EXPERIMENT_DISABLE_NETWORK_TRACKING"

func memoryMaintenanceOptions(raw string) (memorymaintenance.Options, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return memorymaintenance.Options{}, nil
	}
	if value == "0" {
		return memorymaintenance.Options{Disabled: true}, nil
	}
	interval, err := time.ParseDuration(value)

	if err != nil || interval < 5*time.Minute || interval > 24*time.Hour {
		return memorymaintenance.Options{}, errors.New("invalid memory maintenance interval: use 0 or a duration between 5m and 24h")
	}
	return memorymaintenance.Options{Interval: interval}, nil
}

func validateNetworkTrackingExperiment(goos, raw string) error {
	if goos != "windows" || raw == "" {
		return nil
	}
	if raw != "1" {
		return errors.New("invalid network tracking experiment value: use 1 or leave unset")
	}
	if wailsNetworkExperimentBuild != "1" {
		return errors.New("network tracking experiment requires the verified Windows experiment build")
	}
	return nil
}

func (s *Service) collectMemoryForCLI(ctx context.Context) (json.RawMessage, error) {
	if s.memoryMaintenance == nil {
		return nil, errors.New("memory maintenance is unavailable")
	}
	result, err := s.memoryMaintenance.Collect(ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func isNetworkTrackingExperiment(raw string) bool {
	return runtime.GOOS == "windows" && wailsNetworkExperimentBuild == "1" && raw == "1"
}

func (s *Service) startMemoryMaintenance(ctx context.Context) {
	if s.memoryMaintenance != nil {
		if err := s.memoryMaintenance.Start(ctx); err != nil {

			slog.Warn("memory maintenance could not start")
		}
	}
}

func logMemoryMaintenanceResult(result memorymaintenance.Result, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, memorymaintenance.ErrClosed) {
		return
	}

	level := slog.LevelInfo
	if err != nil || result.Errors != 0 {
		level = slog.LevelWarn
	}
	slog.Log(context.Background(), level, "memory maintenance finished",
		"renderer_trim_supported", result.Supported,
		"targeted_processes", result.TargetedProcesses,
		"trimmed_processes", result.TrimmedProcesses,
		"errors", result.Errors,
		"go_heap_released_before", result.GoHeapReleasedBefore,
		"go_heap_released_after", result.GoHeapReleasedAfter,
		"failed", err != nil,
	)
}
