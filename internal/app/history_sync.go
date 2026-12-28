package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"changeme/internal/errno"
	"changeme/internal/historysync"
)

var historySyncServices sync.Map

func (s *Service) historySync() (*historysync.Service, error) {
	if s == nil || s.syncs == nil || s.hosts == nil {
		return nil, historyPublicError(historysync.ErrE2ENotConfigured)
	}
	root := s.dataRoot
	if s.security != nil {
		root = s.security.Root()
	}
	if root == "" {
		return nil, historyPublicError(historysync.ErrE2ENotConfigured)
	}
	if existing, ok := historySyncServices.Load(s); ok {
		if svc, ok := existing.(*historysync.Service); ok && svc != nil {
			return svc, nil
		}
	}
	st := s.hosts.HistorySyncStore()
	if st == nil {
		return nil, historyPublicError(historysync.ErrIntegrity)
	}
	svc := historysync.NewService(s.syncs, st, root)
	actual, _ := historySyncServices.LoadOrStore(s, svc)
	if existing, ok := actual.(*historysync.Service); ok && existing != nil {
		return existing, nil
	}
	return svc, nil
}

func historyPublicError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var fieldErr *historysync.FieldTooLargeError
	if errors.As(err, &fieldErr) {
		field := fieldErr.Field
		if fieldErr.Record {
			field = "record"
		}
		return errno.New(errno.CodeInvalidArg, "history.sync.field_too_large", fmt.Sprintf("record=%s field=%s", fieldErr.RecordID, field))
	}
	code, key := historysync.ErrorInfo(err)
	if key == "" || code == "history.sync.failed" {
		return errno.New(errno.CodeStoreFailed, "history.sync.failed", "")
	}
	return errno.New(historyErrnoCode(err), key, "")
}

func historyErrnoCode(err error) errno.Code {
	switch {
	case errors.Is(err, historysync.ErrInvalidInput), errors.Is(err, historysync.ErrInvalidRecord):
		return errno.CodeInvalidArg
	case errors.Is(err, historysync.ErrDisabled),
		errors.Is(err, historysync.ErrE2ENotConfigured),
		errors.Is(err, historysync.ErrE2EDisabled):
		return errno.CodeInvalidArg
	case errors.Is(err, historysync.ErrTargetUnsupported):
		return errno.CodeUnsupported
	case errors.Is(err, historysync.ErrDeviceRevoked):
		return errno.CodePermissionDenied
	case errors.Is(err, historysync.ErrConflictNotFound):
		return errno.CodeNotFound
	default:
		return errno.CodeStoreFailed
	}
}

func (s *Service) GetHistorySyncStatus(ctx context.Context) (historysync.Status, error) {
	if err := contextReady(ctx); err != nil {
		return historysync.Status{}, err
	}
	svc, err := s.historySync()
	if err != nil {
		return historysync.Status{}, err
	}
	status, err := svc.Status(ctx)
	if err != nil {
		return historysync.Status{}, historyPublicError(err)
	}
	return status, nil
}

func (s *Service) ConfigureHistorySync(ctx context.Context, input historysync.ConfigureInput) (historysync.Status, error) {
	if err := contextReady(ctx); err != nil {
		return historysync.Status{}, err
	}
	svc, err := s.historySync()
	if err != nil {
		return historysync.Status{}, err
	}
	status, err := svc.Configure(ctx, input)
	if err != nil {
		return historysync.Status{}, historyPublicError(err)
	}

	if status.Enabled {
		s.markAuxiliarySyncDirty()
	}
	return status, nil
}

func (s *Service) SyncHistoryNow(ctx context.Context) (historysync.SyncResult, error) {
	if err := contextReady(ctx); err != nil {
		return historysync.SyncResult{}, err
	}
	svc, err := s.historySync()
	if err != nil {
		return historysync.SyncResult{}, err
	}
	result, err := svc.SyncNow(ctx)
	if err != nil {
		return historysync.SyncResult{}, historyPublicError(err)
	}
	return result, nil
}

func (s *Service) ListHistorySyncConflicts(ctx context.Context) ([]historysync.ConflictInfo, error) {
	if err := contextReady(ctx); err != nil {
		return nil, err
	}
	svc, err := s.historySync()
	if err != nil {
		return nil, err
	}
	conflicts, err := svc.ListConflicts(ctx)
	if err != nil {
		return nil, historyPublicError(err)
	}
	return conflicts, nil
}

func (s *Service) ResolveHistorySyncConflict(ctx context.Context, conflictID string, choice historysync.ResolveChoice) error {
	if err := contextReady(ctx); err != nil {
		return err
	}
	svc, err := s.historySync()
	if err != nil {
		return err
	}
	if err := svc.ResolveConflict(ctx, conflictID, choice); err != nil {
		return historyPublicError(err)
	}

	s.markAuxiliarySyncDirty()
	return nil
}
