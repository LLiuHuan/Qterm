package app

import (
	"context"
	"errors"
	"log/slog"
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

var (
	errBackupNotificationUnavailable = errors.New("backup notification service unavailable")
	errNotificationPermissionDenied  = errors.New("notification permission not granted")
)

type backupNotificationService struct {
	ns    *notifications.NotificationService
	mu    sync.RWMutex
	ready bool

	requestDisallowed bool

	authorizationCheck   func() (bool, error)
	authorizationRequest func() (bool, error)

	requestInFlight   chan struct{}
	requestAvailable  bool
	requestAuthorized bool
	requestErr        error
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
		slog.Warn("native notification service unavailable; system notifications disabled", "error", err)
		return nil
	}
	s.mu.Lock()
	s.ready = true
	s.requestDisallowed = false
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

func (s *backupNotificationService) permission() (available bool, authorized bool, err error) {
	if s == nil || s.ns == nil {
		return false, false, nil
	}
	s.mu.RLock()
	ready := s.ready
	disallowed := s.requestDisallowed
	s.mu.RUnlock()
	if !ready {
		return false, false, nil
	}
	ok, err := s.checkAuthorization()
	if err == nil && ok {

		if disallowed {
			s.mu.Lock()
			s.requestDisallowed = false
			s.mu.Unlock()
		}
		return true, true, nil
	}
	if disallowed {
		return false, false, nil
	}
	if err != nil {
		return true, false, err
	}
	return true, ok, nil
}

func (s *backupNotificationService) requestPermission() (available bool, authorized bool, err error) {
	if s == nil || s.ns == nil {
		return false, false, nil
	}
	s.mu.Lock()
	ready := s.ready
	disallowed := s.requestDisallowed
	if !ready {
		s.mu.Unlock()
		return false, false, nil
	}
	if inFlight := s.requestInFlight; inFlight != nil {
		s.mu.Unlock()
		<-inFlight
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.requestAvailable, s.requestAuthorized, s.requestErr
	}
	s.requestInFlight = make(chan struct{})
	inFlight := s.requestInFlight
	s.mu.Unlock()
	finish := func(available bool, authorized bool, err error) (bool, bool, error) {
		s.mu.Lock()
		s.requestAvailable = available
		s.requestAuthorized = authorized
		s.requestErr = err
		s.requestInFlight = nil
		close(inFlight)
		s.mu.Unlock()
		return available, authorized, err
	}

	if ok, checkErr := s.checkAuthorization(); checkErr == nil && ok {
		if disallowed {
			s.mu.Lock()
			s.requestDisallowed = false
			s.mu.Unlock()
		}
		return finish(true, true, nil)
	}
	if disallowed {
		return finish(false, false, nil)
	}
	ok, err := s.requestAuthorization()
	if err != nil {
		if notificationRequestNotAllowed(err) {
			s.mu.Lock()
			s.requestDisallowed = true
			s.mu.Unlock()
			slog.Warn("native notification permission is not allowed in this environment; system notifications disabled", "error", err)
			return finish(false, false, nil)
		}
		return finish(true, false, err)
	}
	return finish(true, ok, nil)
}

func notificationRequestNotAllowed(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "not allowed for this application")
}

func (s *backupNotificationService) checkAuthorization() (bool, error) {
	if s.authorizationCheck != nil {
		return s.authorizationCheck()
	}
	if s.ns == nil {
		return false, errBackupNotificationUnavailable
	}
	return s.ns.CheckNotificationAuthorization()
}

func (s *backupNotificationService) requestAuthorization() (bool, error) {
	if s.authorizationRequest != nil {
		return s.authorizationRequest()
	}
	if s.ns == nil {
		return false, errBackupNotificationUnavailable
	}
	return s.ns.RequestNotificationAuthorization()
}

func (s *backupNotificationService) send(title, body string) error {
	return s.sendNotification("qterm-backup-failure-", backupNotificationThreadID, title, body)
}

func (s *backupNotificationService) sendNotification(idPrefix, threadID, title, body string) error {
	if s == nil || s.ns == nil {
		return errBackupNotificationUnavailable
	}
	s.mu.RLock()
	ready := s.ready
	s.mu.RUnlock()
	if !ready {
		return errBackupNotificationUnavailable
	}
	authorized, err := s.checkAuthorization()
	if err != nil {
		return err
	}
	if !authorized {
		return errNotificationPermissionDenied
	}
	now := time.Now().UnixNano()
	err = s.ns.SendNotification(notifications.NotificationOptions{
		ID:       idPrefix + strconv.FormatInt(now, 10),
		Title:    title,
		Body:     body,
		ThreadID: threadID,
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
		if errors.Is(err, errBackupNotificationUnavailable) || errors.Is(err, errNotificationPermissionDenied) {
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
