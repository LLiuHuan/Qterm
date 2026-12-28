package host

import storage "changeme/internal/store"

func (s *HostService) HistorySyncStore() *storage.Store {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store
}
