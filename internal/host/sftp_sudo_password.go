package host

import (
	"context"

	"changeme/internal/model"
)

func (s *HostService) UseHostLoginPassword(ctx context.Context, target model.Host, use func([]byte) error) error {
	if s == nil || use == nil {
		return ErrHostServiceNotReady
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	return s.store.UseHostLoginPassword(ctx, target, use)
}
