package session

import (
	"context"
	"errors"
	"log/slog"

	"changeme/internal/errno"
	"changeme/internal/model"
	"changeme/internal/store"
	sshclient "changeme/internal/tunnel"
	"changeme/internal/vault"
)

func (c *Connector) installSFTPElevation(connection SessionConnection, host model.Host) {
	production, ok := connection.(*productionSessionConnection)
	if !ok || !host.SFTPSudoEnabled {
		return
	}

	user := host.SFTPSudoUser
	if user == "" {
		user = "root"
	}
	production.connection.SetSFTPElevation(sshclient.SFTPElevation{
		User:       user,
		ServerPath: host.SFTPSudoServerPath,
		UsePassword: func(ctx context.Context, use func([]byte) error) error {
			return c.useSFTPSudoPassword(ctx, host, use)
		},
	})
}

func (c *productionSessionConnection) sftpSudoUser() string {
	return c.connection.SFTPElevationUser()
}

func (c *Connector) useSFTPSudoPassword(ctx context.Context, host model.Host, use func([]byte) error) error {
	if host.SFTPSudoPasswordSource == model.SFTPSudoPasswordSourceCredential {
		if host.SFTPSudoCredentialID == "" {
			return errno.New(errno.CodePermissionDenied, "sftp.sudo_saved_password_required", "")
		}
		return sftpSudoPasswordError(c.useCredentialPassword(ctx, host.SFTPSudoCredentialID, use))
	}

	loginErr := c.useHostLoginPassword(ctx, host, use)
	if loginErr == nil || !isMissingHostPassword(loginErr) {
		return sftpSudoPasswordError(loginErr)
	}
	if host.CredentialID == "" {
		return errno.New(errno.CodePermissionDenied, "sftp.sudo_saved_password_required", "")
	}
	return sftpSudoPasswordError(c.useCredentialPassword(ctx, host.CredentialID, use))
}

func (c *Connector) useHostLoginPassword(ctx context.Context, host model.Host, use func([]byte) error) error {
	if targetSource, ok := c.hosts.(interface {
		UseHostLoginPassword(context.Context, model.Host, func([]byte) error) error
	}); ok {
		return targetSource.UseHostLoginPassword(ctx, host, use)
	}
	return c.hosts.UseHostPassword(ctx, host.ID, use)
}

func (c *Connector) useCredentialPassword(ctx context.Context, credentialID string, use func([]byte) error) error {
	return c.credentials.UseCredentialSecret(ctx, credentialID, func(kind model.CredentialKind, secret []byte) error {

		if kind != model.CredentialKindPassword {
			return errno.New(errno.CodePermissionDenied, "sftp.sudo_saved_password_required", "")
		}
		return use(secret)
	})
}

func isMissingHostPassword(err error) bool {
	return errors.Is(err, store.ErrNotFound) || errors.Is(err, vault.ErrNotFound)
}

func sftpSudoPasswordError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, model.ErrCredentialVaultLocked):
		return errno.New(errno.CodePermissionDenied, "host.credential_locked", "")
	case errors.Is(err, vault.ErrNotFound), errors.Is(err, store.ErrNotFound):
		return errno.New(errno.CodePermissionDenied, "sftp.sudo_saved_password_required", "")
	default:
		return err
	}
}

func sftpElevationReason(err error) string {
	switch {
	case errors.Is(err, sshclient.ErrSFTPElevationPasswordRequired):
		return "password_required"
	case errors.Is(err, sshclient.ErrSFTPElevationPasswordRejected):
		return "password_rejected"
	case errors.Is(err, sshclient.ErrSFTPElevationServerMissing):
		return "server_missing"
	case errors.Is(err, sshclient.ErrSFTPElevationRequiresTTY):
		return "requires_tty"
	case errors.Is(err, sshclient.ErrSFTPElevationUserDenied):
		return "user_denied"
	case errors.Is(err, sshclient.ErrSFTPElevationCommandDenied):
		return "command_denied"
	case errors.Is(err, sshclient.ErrSFTPElevationFailed):
		return "handshake_or_command"
	default:
		return "other"
	}
}

func sftpElevationError(err error) error {
	if err != nil && errors.Is(err, sshclient.ErrSFTPSubsystemUnavailable) {

		return err
	}
	if err != nil {
		slog.Warn("sftp elevation failed", "event", "sftp.elevation.failed",
			"reason", sftpElevationReason(err), "error", err)
	}
	switch {
	case errors.Is(err, sshclient.ErrSFTPElevationPasswordRequired):
		return errno.Wrap(errno.CodePermissionDenied, "sftp.sudo_saved_password_required", err)
	case errors.Is(err, sshclient.ErrSFTPElevationPasswordRejected):
		return errno.Wrap(errno.CodePermissionDenied, "sftp.sudo_password_rejected", err)
	case errors.Is(err, sshclient.ErrSFTPElevationServerMissing):
		return errno.Wrap(errno.CodeNotFound, "sftp.sudo_server_missing", err)
	case errors.Is(err, sshclient.ErrSFTPElevationRequiresTTY):
		return errno.Wrap(errno.CodeUnsupported, "sftp.sudo_requires_tty", err)
	case errors.Is(err, sshclient.ErrSFTPElevationUserDenied):
		return errno.Wrap(errno.CodePermissionDenied, "sftp.sudo_user_denied", err)
	case errors.Is(err, sshclient.ErrSFTPElevationCommandDenied):
		return errno.Wrap(errno.CodePermissionDenied, "sftp.sudo_command_denied", err)
	case errors.Is(err, sshclient.ErrSFTPElevationFailed):
		return errno.Wrap(errno.CodeConnFailed, "sftp.sudo_failed", err)
	default:
		return err
	}
}
