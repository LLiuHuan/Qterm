package app

import (
	"changeme/internal/connecttrace"
)

const sessionTraceEventName = "qterm:session-trace"

func (s *Service) SessionTrace(sessionID string) []connecttrace.Event {
	if s == nil || s.sessions == nil {
		return nil
	}
	return s.sessions.SessionTrace(sessionID)
}

func (s *Service) ConnectionLogPath() string {
	if s == nil || s.sessions == nil {
		return ""
	}
	return s.sessions.ConnectionLogPath()
}
