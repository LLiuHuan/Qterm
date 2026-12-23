package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"changeme/internal/backup"
	"changeme/internal/errno"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

const (
	backupFailureEventName     = "backup:failed"
	backupNotificationTitleMax = 200
	backupNotificationBodyMax  = 1000
	backupNotificationThreadID = "qterm-backup"
)

var errBackupNotificationUnavailable = errors.New("backup notification service unavailable")

type backupNotificationService struct {
	ns    *notifications.NotificationService
	mu    sync.RWMutex
	ready bool
}

func newBackupNotificationService() *backupNotificationService {
	return &backupNotificationService{ns: notifications.New()}
}

func (s *backupNotificationService) ServiceName() string {
	return "BackupNotificationService"
}

func (s *backupNotificationService) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	if s == nil || s.ns == nil {
		return nil
	}
	if err := s.ns.ServiceStartup(ctx, options); err != nil {
		return nil
	}
	s.mu.Lock()
	s.ready = true
	s.mu.Unlock()
	return nil
}

func (s *backupNotificationService) ServiceShutdown() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	ready := s.ready
	s.ready = false
	s.mu.Unlock()
	if !ready || s.ns == nil {
		return nil
	}
	_ = s.ns.ServiceShutdown()
	return nil
}

func (s *backupNotificationService) send(title, body string) error {
	if s == nil || s.ns == nil {
		return errBackupNotificationUnavailable
	}
	s.mu.RLock()
	ready := s.ready
	s.mu.RUnlock()
	if !ready {
		return errBackupNotificationUnavailable
	}
	now := time.Now().UnixNano()
	err := s.ns.SendNotification(notifications.NotificationOptions{
		ID:       "qterm-backup-failure-" + strconv.FormatInt(now, 10),
		Title:    title,
		Body:     body,
		ThreadID: backupNotificationThreadID,
	})
	if err != nil {
		return err
	}
	return nil
}

func (s *Service) NotifyBackupFailure(ctx context.Context, title, body string) error {
	if err := contextReady(ctx); err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if !validNotificationText(title, backupNotificationTitleMax) || !validNotificationText(body, backupNotificationBodyMax) {
		return publicError(errno.New(errno.CodeInvalidArg, "backup.error.invalidInput", ""))
	}
	if s == nil || s.backupNotifications == nil {
		return publicError(errno.New(errno.CodeStoreFailed, "backup.error.notificationUnavailable", ""))
	}
	if err := s.backupNotifications.send(title, body); err != nil {
		if errors.Is(err, errBackupNotificationUnavailable) {
			return publicError(errno.New(errno.CodeStoreFailed, "backup.error.notificationUnavailable", ""))
		}
		return publicError(errno.New(errno.CodeStoreFailed, "backup.error.notificationFailed", ""))
	}
	return nil
}

func validNotificationText(value string, maxBytes int) bool {
	if value == "" || len(value) > maxBytes || !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') {
		return false
	}
	return true
}

func (s *Service) onBackupFailure(event backup.FailureEvent) {
	app := application.Get()
	if app == nil || app.Event == nil {
		return
	}
	app.Event.Emit(backupFailureEventName, event)
}
