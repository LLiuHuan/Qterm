package app

import (
	"context"
	"log/slog"

	"changeme/internal/errno"
	"changeme/internal/model"
)

func (s *Service) NotificationPermission() (model.NotificationPermission, error) {
	if s == nil || s.backupNotifications == nil {
		return model.NotificationPermission{}, nil
	}
	available, authorized, err := s.backupNotifications.permission()
	if err != nil {
		slog.Warn("check native notification permission failed", "error", err)
		return model.NotificationPermission{Available: available}, publicError(errno.New(errno.CodeStoreFailed, "ai.agent.notification_unavailable", ""))
	}
	return model.NotificationPermission{Available: available, Authorized: authorized}, nil
}

func (s *Service) RequestNotificationPermission(ctx context.Context) (model.NotificationPermission, error) {
	if err := contextReady(ctx); err != nil {
		return model.NotificationPermission{}, err
	}
	if s == nil || s.backupNotifications == nil {
		return model.NotificationPermission{}, nil
	}
	available, authorized, err := s.backupNotifications.requestPermission()
	if err != nil {
		slog.Warn("request native notification permission failed", "error", err)
		return model.NotificationPermission{Available: available}, publicError(errno.New(errno.CodeStoreFailed, "ai.agent.notification_unavailable", ""))
	}
	return model.NotificationPermission{Available: available, Authorized: authorized}, nil
}
