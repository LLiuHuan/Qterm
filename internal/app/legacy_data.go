package app

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"changeme/internal/datadir"
	"changeme/internal/errno"
	"changeme/internal/legacydata"
	"changeme/internal/security"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const LegacyDataSnapshotEvent = "legacyData:status"

type LegacyDataSnapshot struct {
	Available bool `json:"available"`

	Pending bool `json:"pending"`

	Staged bool `json:"staged"`

	DataRoot   string `json:"dataRoot"`
	LegacyRoot string `json:"legacyRoot"`

	TotalSize int64 `json:"totalSize"`

	Mode string `json:"mode"`

	Redirected bool `json:"redirected"`
}

func (s *Service) legacyDataOptions() legacydata.Options {
	return legacydata.Options{DataRoot: s.dataRoot, MarkerPath: s.markerPath}
}

func (s *Service) legacyDataStatus() LegacyDataSnapshot {
	if s == nil {
		return LegacyDataSnapshot{}
	}
	status := LegacyDataSnapshot{Available: s.portable, DataRoot: s.dataRoot, Redirected: s.redirected}
	if !s.portable {
		return status
	}
	options := s.legacyDataOptions()
	if detection, err := legacydata.Detect(options); err == nil {
		status.Pending = detection.NeedsAttention()
		status.Staged = detection.Staged
		status.LegacyRoot = detection.Root
		status.TotalSize = detection.TotalSize
		if detection.Record != nil {
			status.Mode = string(detection.Record.Mode)
		}
	} else {

		slog.Warn("legacydata: detect failed", "error", err)
	}
	return status
}

func (s *Service) LegacyDataState() LegacyDataSnapshot {
	return s.legacyDataStatus()
}

func (s *Service) legacyDataEmit() {
	app := application.Get()
	if app == nil {
		return
	}
	app.Event.Emit(LegacyDataSnapshotEvent, s.legacyDataStatus())
}

func legacyDataUnavailable() error {
	return errno.New(errno.CodeUnsupported, "legacydata.portableOnly", "")
}

func (s *Service) LegacyDataImport(ctx context.Context) (LegacyDataSnapshot, error) {
	if s == nil || !s.portable {
		return LegacyDataSnapshot{}, legacyDataUnavailable()
	}
	options := s.legacyDataOptions()
	if _, err := legacydata.Stage(ctx, options, security.ReadLegacyDataKey); err != nil {
		return s.legacyDataStatus(), legacyDataError(err)
	}

	if err := legacydata.SpawnHelper(s.dataRoot, os.Args[1:]); err != nil {
		return s.legacyDataStatus(), errno.Wrap(errno.CodeStoreFailed, "legacydata.importFailed", err)
	}
	slog.Info("legacydata: staged, restarting to apply", "data_root", s.dataRoot)
	if s.tray != nil {

		s.tray.quitNow()
		return s.legacyDataStatus(), nil
	}

	return s.legacyDataStatus(), errno.New(errno.CodeUnsupported, "legacydata.restartUnavailable", "")
}

func (s *Service) LegacyDataAdopt(_ context.Context) (LegacyDataSnapshot, error) {
	if s == nil || !s.portable {
		return LegacyDataSnapshot{}, legacyDataUnavailable()
	}
	if err := legacydata.Adopt(s.legacyDataOptions()); err != nil {
		return s.legacyDataStatus(), legacyDataError(err)
	}
	s.legacyDataEmit()
	return s.legacyDataStatus(), nil
}

func (s *Service) LegacyDataSkip(_ context.Context) (LegacyDataSnapshot, error) {
	if s == nil || !s.portable {
		return LegacyDataSnapshot{}, legacyDataUnavailable()
	}
	if err := legacydata.Skip(s.legacyDataOptions()); err != nil {
		return s.legacyDataStatus(), legacyDataError(err)
	}
	s.legacyDataEmit()
	return s.legacyDataStatus(), nil
}

func legacyDataError(err error) error {
	switch {
	case errors.Is(err, legacydata.ErrTargetNotEmpty):
		return errno.Wrap(errno.CodeInvalidArg, "legacydata.targetNotEmpty", err)
	case errors.Is(err, legacydata.ErrStagingEmpty):
		return errno.Wrap(errno.CodeNotFound, "legacydata.nothingToImport", err)
	case errors.Is(err, datadir.ErrPortableMarkerInvalid), errors.Is(err, datadir.ErrNotAbsolute):
		return errno.Wrap(errno.CodeInvalidArg, "legacydata.markerInvalid", err)
	case errors.Is(err, datadir.ErrPortableMarkerRedirect):
		return errno.Wrap(errno.CodeNotFound, "legacydata.legacyMissing", err)
	case errors.Is(err, os.ErrPermission):
		return errno.Wrap(errno.CodePermissionDenied, "legacydata.permissionDenied", err)
	default:
		return errno.Wrap(errno.CodeStoreFailed, "legacydata.importFailed", err)
	}
}
