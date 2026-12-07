package host

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"changeme/internal/errno"
	"changeme/internal/model"
	storage "changeme/internal/store"
)

func (s *HostService) CreateHost(input model.HostInput) (model.Host, error) {
	hostID, err := randomID("host")
	if err != nil {
		return model.Host{}, errno.New(errno.CodeUnknown, "host.id_failed", "")
	}

	now := time.Now()
	host, err := model.NewHost(hostID, input, now)
	if err != nil {
		return model.Host{}, err
	}
	var group model.Group
	if host.Group != "" {
		groupID, err := randomID("group")
		if err != nil {
			return model.Host{}, errno.New(errno.CodeUnknown, "host.group_id_failed", "")
		}
		group, err = model.NewGroup(groupID, host.Group, now)
		if err != nil {
			return model.Host{}, err
		}
	}
	unlockCredentialLink, err := s.lockCredentialLinks(context.Background(), host.CredentialID, sftpSudoCredentialID(host))
	if err != nil {
		return model.Host{}, err
	}
	defer unlockCredentialLink()

	if err := s.requireProxyExists(context.Background(), host.ProxyID); err != nil {
		return model.Host{}, err
	}

	if err := s.validateJumpChain(context.Background(), host.ID, stringValue(host.JumpHostID)); err != nil {
		return model.Host{}, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return model.Host{}, ErrHostServiceNotReady
	}
	password := []byte(input.Password)
	var proxyPassword []byte
	if hostUsesInlineProxy(host) {
		proxyPassword = []byte(input.ProxyPassword)
	}
	if host.CredentialID != "" {
		clear(password)
		password = nil
	}
	host, err = s.store.CreateHostWithPasswords(context.Background(), host, group, password, proxyPassword)
	clear(password)
	clear(proxyPassword)
	if err != nil {

		slog.Error("host create failed", "event", "host.create.failed",
			"host_id", host.ID, "error", err, "error_key", hostSaveErrorKey(err))
		if errors.Is(err, model.ErrCredentialVaultLocked) {
			return model.Host{}, errno.New(errno.CodePermissionDenied, "host.password_unavailable", "")
		}
		return model.Host{}, errno.New(errno.CodeStoreFailed, "host.save_failed", "")
	}
	return host, nil
}

func (s *HostService) UpdateHost(id string, input model.HostInput) (model.Host, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.Host{}, errno.New(errno.CodeInvalidArg, "host.id_required", "")
	}

	now := time.Now()
	host, err := model.NewHost(id, input, now)
	if err != nil {
		return model.Host{}, err
	}
	var group model.Group
	if host.Group != "" {
		groupID, err := randomID("group")
		if err != nil {
			return model.Host{}, errno.New(errno.CodeUnknown, "host.group_id_failed", "")
		}
		group, err = model.NewGroup(groupID, host.Group, now)
		if err != nil {
			return model.Host{}, err
		}
	}

	unlockCredentialLink, err := s.lockCredentialLinksForUpdate(context.Background(), id, host.CredentialID, sftpSudoCredentialID(host))
	if err != nil {
		return model.Host{}, err
	}
	defer unlockCredentialLink()

	if err := s.requireProxyExists(context.Background(), host.ProxyID); err != nil {
		return model.Host{}, err
	}
	if err := s.validateJumpChain(context.Background(), id, stringValue(host.JumpHostID)); err != nil {
		return model.Host{}, err
	}

	clearProxyPassword := input.ClearProxyPassword || !hostUsesInlineProxy(host)
	if hostUsesInlineProxy(host) && input.ProxyPassword == "" && !clearProxyPassword {
		s.mu.RLock()
		if s.store == nil {
			s.mu.RUnlock()
			return model.Host{}, ErrHostServiceNotReady
		}
		existing, readErr := s.store.GetHost(context.Background(), id)
		s.mu.RUnlock()
		if readErr != nil {
			if errors.Is(readErr, storage.ErrNotFound) {
				return model.Host{}, errno.New(errno.CodeNotFound, "host.not_found", "")
			}

			slog.Error("host read before update failed", "event", "host.read.failed",
				"host_id", id, "stage", "update", "error", readErr)
			return model.Host{}, errno.New(errno.CodeStoreFailed, "host.read_failed", "")
		}
		if existing.ProxyPasswordConfigured && stringValue(host.ProxyUsername) == "" {
			return model.Host{}, &model.ValidationError{
				Field:  "proxyUsername",
				Reason: "配置代理密码时不能为空",
				Err:    model.ErrInvalidHost,
			}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return model.Host{}, ErrHostServiceNotReady
	}
	password := []byte(input.Password)
	var proxyPassword []byte
	if hostUsesInlineProxy(host) {
		proxyPassword = []byte(input.ProxyPassword)
	}
	if host.CredentialID != "" {
		clear(password)
		password = nil
	}
	host, err = s.store.UpdateHostWithPasswords(context.Background(), host, group, password, input.ClearPassword || host.CredentialID != "", proxyPassword, clearProxyPassword)
	clear(password)
	clear(proxyPassword)
	if err != nil {
		slog.Error("host update failed", "event", "host.update.failed",
			"host_id", id, "error", err, "error_key", hostSaveErrorKey(err))
		if errors.Is(err, storage.ErrNotFound) {
			return model.Host{}, errno.New(errno.CodeNotFound, "host.not_found", "")
		}
		if errors.Is(err, model.ErrCredentialVaultLocked) {
			return model.Host{}, errno.New(errno.CodePermissionDenied, "host.password_unavailable", "")
		}
		return model.Host{}, errno.New(errno.CodeStoreFailed, "host.update_failed", "")
	}
	return host, nil
}

func hostUsesInlineProxy(host model.Host) bool {
	if strings.TrimSpace(host.ProxyID) != "" || host.ProxyMode == nil {
		return false
	}
	return strings.TrimSpace(*host.ProxyMode) != "" && strings.TrimSpace(*host.ProxyMode) != model.ProxyModeNone
}

func sftpSudoCredentialID(host model.Host) string {

	if !host.SFTPSudoEnabled {
		return ""
	}
	if host.SFTPSudoPasswordSource != model.SFTPSudoPasswordSourceCredential {
		return ""
	}
	return strings.TrimSpace(host.SFTPSudoCredentialID)
}

func (s *HostService) DuplicateHost(id, name string) (model.Host, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.Host{}, errno.New(errno.CodeInvalidArg, "host.id_required", "")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Host{}, &model.ValidationError{
			Field:  "name",
			Reason: "不能为空",
			Err:    model.ErrInvalidHost,
		}
	}

	newHostID, err := randomID("host")
	if err != nil {
		return model.Host{}, errno.New(errno.CodeUnknown, "host.id_failed", "")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return model.Host{}, ErrHostServiceNotReady
	}

	duplicated, err := s.store.DuplicateHost(context.Background(), id, newHostID, name)
	if err != nil {
		slog.Error("host duplicate failed", "event", "host.duplicate.failed",
			"host_id", id, "error", err, "error_key", hostSaveErrorKey(err))
		if errors.Is(err, storage.ErrNotFound) {
			return model.Host{}, errno.New(errno.CodeNotFound, "host.not_found", "")
		}
		if errors.Is(err, model.ErrCredentialVaultLocked) {
			return model.Host{}, errno.New(errno.CodePermissionDenied, "host.password_unavailable", "")
		}
		return model.Host{}, errno.New(errno.CodeStoreFailed, "host.save_failed", "")
	}
	return duplicated, nil
}

func (s *HostService) DeleteHost(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errno.New(errno.CodeInvalidArg, "host.id_required", "")
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}

	referenceCount, err := s.store.CountHostsByJumpHostID(context.Background(), id)
	if err != nil {
		slog.Error("host delete reference check failed", "event", "host.delete.failed",
			"host_id", id, "stage", "reference_check", "error", err)
		return errno.New(errno.CodeStoreFailed, "host.read_failed", "")
	}
	if referenceCount > 0 {
		return jumpHostInUseError(referenceCount)
	}
	if err := s.store.DeleteHost(context.Background(), id); err != nil {

		if errors.Is(err, storage.ErrJumpHostReferenced) {
			latest, countErr := s.store.CountHostsByJumpHostID(context.Background(), id)
			if countErr == nil && latest > 0 {
				return jumpHostInUseError(latest)
			}
			return jumpHostInUseError(0)
		}
		if errors.Is(err, storage.ErrNotFound) {
			return errno.New(errno.CodeNotFound, "host.not_found", "")
		}
		slog.Error("host delete failed", "event", "host.delete.failed",
			"host_id", id, "stage", "delete", "error", err)
		return errno.New(errno.CodeStoreFailed, "host.delete_failed", "")
	}
	return nil
}

func (s *HostService) ReorderHost(id, groupID, targetID, position string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	if err := s.store.ReorderHost(context.Background(), strings.TrimSpace(id), strings.TrimSpace(groupID), strings.TrimSpace(targetID), strings.TrimSpace(position)); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return errno.New(errno.CodeNotFound, "host.target_not_found", "")
		}

		slog.Warn("host reorder failed", "event", "host.reorder.failed",
			"host_id", strings.TrimSpace(id), "error", err)
		return errno.New(errno.CodeStoreFailed, "host.reorder_failed", "")
	}
	return nil
}

func (s *HostService) MoveHost(id, groupID string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	if err := s.store.MoveHost(context.Background(), strings.TrimSpace(id), strings.TrimSpace(groupID)); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return errno.New(errno.CodeNotFound, "host.target_not_found", "")
		}
		slog.Warn("host move failed", "event", "host.move.failed",
			"host_id", strings.TrimSpace(id), "error", err)
		return errno.New(errno.CodeStoreFailed, "host.move_failed", "")
	}
	return nil
}

func SetDetectedDeviceProfile(s *HostService, ctx context.Context, id string, connectionType string, backspaceMode string, terminalType string) error {
	if s == nil {
		return ErrHostServiceNotReady
	}
	return s.setDetectedDeviceProfile(ctx, id, connectionType, backspaceMode, terminalType)
}

func SetDetectedHostIcon(s *HostService, ctx context.Context, id string, icon string) error {
	if s == nil {
		return ErrHostServiceNotReady
	}
	return s.setDetectedHostIcon(ctx, id, icon)
}

func CredentialReferenceCount(s *HostService, ctx context.Context, id string) (int, error) {
	if s == nil {
		return 0, ErrHostServiceNotReady
	}
	return s.credentialReferenceCount(ctx, id)
}

func SessionHost(s *HostService, ctx context.Context, id string) (model.Host, error) {
	if s == nil {
		return model.Host{}, ErrHostServiceNotReady
	}
	return s.sessionHost(ctx, id)
}

func (s *HostService) UseHostPassword(ctx context.Context, id string, use func([]byte) error) error {
	if s == nil || use == nil {
		return ErrHostServiceNotReady
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	return s.store.UseHostPassword(ctx, id, use)
}

func (s *HostService) RememberHostPassword(ctx context.Context, id string, password []byte) error {
	if s == nil {
		return ErrHostServiceNotReady
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	if err := s.store.RememberHostPassword(ctx, id, password); err != nil {

		slog.Warn("remember host password failed", "event", "host.password.remember_failed",
			"host_id", id, "error", err)
		return err
	}
	return nil
}

func (s *HostService) RememberHostCredential(ctx context.Context, id, credentialID string) error {
	id = strings.TrimSpace(id)
	credentialID = strings.TrimSpace(credentialID)
	if s == nil || id == "" || credentialID == "" {
		return ErrHostServiceNotReady
	}
	unlockCredentialLink, err := s.lockCredentialLinkForUpdate(ctx, id, credentialID)
	if err != nil {
		return err
	}
	defer unlockCredentialLink()

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	return s.store.RememberHostCredential(ctx, id, credentialID)
}

func (s *HostService) setDetectedDeviceProfile(ctx context.Context, id string, connectionType string, backspaceMode string, terminalType string) error {
	if s == nil || ctx == nil {
		return ErrHostServiceNotReady
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	return s.store.SetHostDeviceProfile(ctx, id, connectionType, backspaceMode, terminalType)
}

func (s *HostService) setDetectedHostIcon(ctx context.Context, id string, icon string) error {
	if s == nil || ctx == nil {
		return ErrHostServiceNotReady
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.store == nil {
		return ErrHostServiceNotReady
	}
	return s.store.SetHostIcon(ctx, id, icon)
}

func hostSaveErrorKey(err error) string {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "host.not_found"
	case errors.Is(err, model.ErrCredentialVaultLocked):
		return "host.password_unavailable"
	}
	return "host.save_failed"
}
