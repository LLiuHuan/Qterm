package app

import (
	"context"
	"errors"
	"strings"

	"changeme/internal/errno"
)

const (
	agentNotificationTitleMax = 200
	agentNotificationBodyMax  = 1000
	agentNotificationThreadID = "qterm-ai"
	agentNotificationIDPrefix = "qterm-agent-approval-"
)

func (s *Service) NotifyAgentApproval(ctx context.Context, title, body string) error {
	if err := contextReady(ctx); err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(body)
	if !validNotificationText(title, agentNotificationTitleMax) || !validNotificationText(body, agentNotificationBodyMax) {
		return publicError(errno.New(errno.CodeInvalidArg, "ai.agent.notification_invalid", ""))
	}
	if s == nil || s.backupNotifications == nil {
		return publicError(errno.New(errno.CodeStoreFailed, "ai.agent.notification_unavailable", ""))
	}
	if err := s.backupNotifications.sendNotification(agentNotificationIDPrefix, agentNotificationThreadID, title, body); err != nil {
		if errors.Is(err, errBackupNotificationUnavailable) || errors.Is(err, errNotificationPermissionDenied) {
			return publicError(errno.New(errno.CodeStoreFailed, "ai.agent.notification_unavailable", ""))
		}
		return publicError(errno.New(errno.CodeStoreFailed, "ai.agent.notification_failed", ""))
	}
	return nil
}
