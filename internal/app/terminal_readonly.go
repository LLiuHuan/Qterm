package app

import "sync"

type terminalReadOnlyState struct {
	mu  sync.RWMutex
	ids map[string]struct{}
}

func (s *terminalReadOnlyState) set(sessionID string, readOnly bool) bool {
	if sessionID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !readOnly {
		delete(s.ids, sessionID)
		return false
	}
	if s.ids == nil {
		s.ids = make(map[string]struct{})
	}
	s.ids[sessionID] = struct{}{}
	return true
}

func (s *terminalReadOnlyState) has(sessionID string) bool {
	if s == nil || sessionID == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.ids[sessionID]
	return ok
}

func (s *terminalReadOnlyState) drop(sessionID string) {
	_ = s.set(sessionID, false)
}

func (s *Service) SetTerminalReadOnly(sessionID string, readOnly bool) bool {
	if s == nil {
		return false
	}
	return s.terminalReadOnly.set(sessionID, readOnly)
}

func (s *Service) TerminalReadOnly(sessionID string) bool {
	if s == nil {
		return false
	}
	return s.terminalReadOnly.has(sessionID)
}

func (s *Service) terminalReadOnlyGate(sessionID string) bool {
	return s.TerminalReadOnly(sessionID)
}
