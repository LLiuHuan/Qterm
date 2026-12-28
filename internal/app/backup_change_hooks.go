package app

func (s *Service) markBackupDirty() {
	if s == nil {
		return
	}
	if !s.stateMu.TryRLock() {
		return
	}
	s.stateMu.RUnlock()
	if s.backupChangeHook != nil {
		s.backupChangeHook()
	} else if s.backups != nil {
		s.backups.NotifyChange()
	}

	s.markSyncDirty()
}

func (s *Service) markSyncDirty() {
	if s == nil {
		return
	}
	if !s.stateMu.TryRLock() {
		return
	}
	s.stateMu.RUnlock()
	if s.syncChangeHook != nil {
		s.syncChangeHook()
		return
	}
	if s.syncs != nil {
		s.syncs.NotifyChange()
	}
}

func (s *Service) markAuxiliarySyncDirty() {
	if s == nil {
		return
	}
	if !s.stateMu.TryRLock() {
		return
	}
	s.stateMu.RUnlock()
	if s.syncChangeHook != nil {
		s.syncChangeHook()
		return
	}
	if s.syncs != nil {
		s.syncs.NotifyChange()
	}
}
