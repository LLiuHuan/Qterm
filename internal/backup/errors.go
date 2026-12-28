package backup

import (
	"context"
	"errors"

	"changeme/internal/errno"
)

var (
	ErrInvalidPassword = errors.New("invalid backup password")

	ErrWeakPassword = errors.New("weak backup password")

	ErrPasswordRequired = errors.New("backup password required")

	ErrPasswordNotConfigured = errors.New("backup password not configured")

	ErrKeyRotationPending = errors.New("backup key rotation pending")

	ErrKeyRotationUnsupported = errors.New("backup key rotation unsupported")
)

func targetSafeDetail(err error) string {
	var detail interface{ safeTargetDetail() string }
	if errors.As(err, &detail) {
		return sanitizeTargetDetail(detail.safeTargetDetail())
	}
	if errors.Is(err, ErrTargetTransport) {
		return sanitizeTargetDetail(transportErrorDetail(err))
	}
	return ""
}

func classifyError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {

		return err
	}
	if errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrTargetTransport) {

		return err
	}
	if existing := errno.Extract(err); existing != nil {
		return err
	}
	safeDetail := targetSafeDetail(err)
	switch {
	case errors.Is(err, ErrBackupDisabled):
		return errno.New(errno.CodeInvalidArg, "backup.error.disabled", "")
	case errors.Is(err, ErrInvalidRecoveryKey):
		return errno.New(errno.CodeInvalidArg, "backup.error.invalidRecoveryKey", "")
	case errors.Is(err, ErrKeyringMismatch):
		return errno.New(errno.CodeInvalidArg, "backup.error.keyringMismatch", "")
	case errors.Is(err, ErrRecoveryRequired):
		return errno.New(errno.CodeInvalidArg, "backup.error.recoveryRequired", "")
	case errors.Is(err, ErrInvalidPassword):
		return errno.New(errno.CodeInvalidArg, "backup.error.invalidPassword", "")
	case errors.Is(err, ErrWeakPassword):
		return errno.New(errno.CodeInvalidArg, "backup.error.weakPassword", "")
	case errors.Is(err, ErrPasswordRequired):
		return errno.New(errno.CodeInvalidArg, "backup.error.passwordRequired", "")
	case errors.Is(err, ErrPasswordNotConfigured):
		return errno.New(errno.CodeInvalidArg, "backup.error.passwordNotConfigured", "")
	case errors.Is(err, ErrKeyRotationPending):
		return errno.New(errno.CodeStoreFailed, "backup.error.keyRotationPending", "")
	case errors.Is(err, ErrKeyRotationUnsupported):
		return errno.New(errno.CodeUnsupported, "backup.error.rotationUnsupported", "")
	case errors.Is(err, ErrRollbackDetected):
		return errno.New(errno.CodeStoreFailed, "backup.error.rollbackDetected", "")
	case errors.Is(err, ErrEnvelopeAuth):
		return errno.New(errno.CodeStoreFailed, "backup.error.integrity", "")
	case errors.Is(err, ErrUnsupportedVersion):
		return errno.New(errno.CodeUnsupported, "backup.error.unsupportedVersion", "")
	case errors.Is(err, ErrPayloadTooLarge):
		return errno.New(errno.CodeInvalidArg, "backup.error.tooLarge", "")
	case errors.Is(err, ErrInvalidInput):
		return errno.New(errno.CodeInvalidArg, "backup.error.invalidInput", "")
	case errors.Is(err, ErrNotConfigured), errors.Is(err, ErrURKMissing):
		return errno.New(errno.CodeNotFound, "backup.error.notConfigured", "")
	case errors.Is(err, ErrRecoveryUnavailable):
		return errno.New(errno.CodeNotFound, "backup.error.recoveryUnavailable", "")
	case errors.Is(err, ErrSnapshotNotFound):
		return errno.New(errno.CodeNotFound, "backup.error.snapshotNotFound", "")
	case errors.Is(err, ErrObjectNotFound):
		return errno.New(errno.CodeNotFound, "backup.error.snapshotNotFound", "")
	case errors.Is(err, ErrBusy):
		return errno.New(errno.CodeUnknown, "backup.error.busy", "")
	case errors.Is(err, context.DeadlineExceeded):

		return errno.New(errno.CodeTimeout, "error.timeout", safeDetail)
	case errors.Is(err, ErrTargetAuth):
		return errno.New(errno.CodePermissionDenied, "backup.error.targetAuth", safeDetail)
	case errors.Is(err, ErrTargetTransport):
		return errno.New(errno.CodeConnFailed, "backup.error.targetTransport", safeDetail)
	case errors.Is(err, ErrTargetCapacity):
		return errno.New(errno.CodeStoreFailed, "backup.error.targetCapacity", safeDetail)
	case errors.Is(err, ErrTargetRejected):
		return errno.New(errno.CodeStoreFailed, "backup.error.targetRejected", safeDetail)
	default:
		return errno.New(errno.CodeStoreFailed, "backup.error.failed", "")
	}
}
