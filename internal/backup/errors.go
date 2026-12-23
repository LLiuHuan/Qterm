package backup

import (
	"context"
	"errors"

	"changeme/internal/errno"
)

func classifyError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {

		return err
	}
	if existing := errno.Extract(err); existing != nil {
		return err
	}
	switch {
	case errors.Is(err, ErrInvalidRecoveryKey):
		return errno.New(errno.CodeInvalidArg, "backup.error.invalidRecoveryKey", "")
	case errors.Is(err, ErrKeyringMismatch):
		return errno.New(errno.CodeInvalidArg, "backup.error.keyringMismatch", "")
	case errors.Is(err, ErrRecoveryRequired):
		return errno.New(errno.CodeInvalidArg, "backup.error.recoveryRequired", "")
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
	case errors.Is(err, ErrTargetAuth):
		return errno.New(errno.CodePermissionDenied, "backup.error.targetAuth", "")
	case errors.Is(err, ErrTargetTransport):
		return errno.New(errno.CodeConnFailed, "backup.error.targetTransport", "")
	case errors.Is(err, ErrTargetRejected):
		return errno.New(errno.CodeStoreFailed, "backup.error.targetRejected", "")
	default:
		return errno.New(errno.CodeStoreFailed, "backup.error.failed", "")
	}
}
