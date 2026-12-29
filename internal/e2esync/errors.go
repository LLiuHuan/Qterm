package e2esync

import (
	"context"
	"errors"

	"changeme/internal/backup"
	"changeme/internal/errno"
)

var (
	ErrInvalidInput = errors.New("e2esync: invalid input")

	ErrNotEnabled = errors.New("e2esync: sync is not enabled")

	ErrAlreadyConfigured = errors.New("e2esync: sync is already configured")

	ErrPolicyLocked = errors.New("e2esync: include-credentials policy is locked")

	ErrInvalidInvite = errors.New("e2esync: invalid invite")

	ErrInviteExpired = errors.New("e2esync: invite expired")

	ErrInviteUnavailable = errors.New("e2esync: invite unavailable")

	ErrTargetMismatch = errors.New("e2esync: invite target mismatch")

	ErrTargetNotConfigured = errors.New("e2esync: backup target is not configured")

	ErrTargetChanged = errors.New("e2esync: backup target changed")

	ErrTargetUnsupported = errors.New("e2esync: backup target does not support sync")

	ErrDeviceRevoked = errors.New("e2esync: device revoked")

	ErrDeviceNotFound = errors.New("e2esync: device not found")

	ErrConflictNotFound = errors.New("e2esync: conflict not found")

	ErrIntegrity = errors.New("e2esync: integrity check failed")

	ErrRollbackDetected = errors.New("e2esync: remote rollback detected")

	ErrApplyFailed = errors.New("e2esync: apply synced assets failed")

	ErrBusy = errors.New("e2esync: sync busy")

	ErrLocalChanged = errors.New("e2esync: local state changed during sync")

	ErrResetFailed = errors.New("e2esync: reset local sync state failed")
)

func ClassifyError(err error) error {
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
	case errors.Is(err, ErrInvalidInput):
		return errno.New(errno.CodeInvalidArg, "sync.error.invalidInput", "")
	case errors.Is(err, ErrNotEnabled):
		return errno.New(errno.CodeInvalidArg, "sync.error.notEnabled", "")
	case errors.Is(err, ErrAlreadyConfigured):
		return errno.New(errno.CodeInvalidArg, "sync.error.alreadyConfigured", "")
	case errors.Is(err, ErrPolicyLocked):
		return errno.New(errno.CodeInvalidArg, "sync.error.policyLocked", "")
	case errors.Is(err, ErrInvalidInvite):
		return errno.New(errno.CodeInvalidArg, "sync.error.invalidInvite", "")
	case errors.Is(err, ErrInviteExpired):
		return errno.New(errno.CodeInvalidArg, "sync.error.inviteExpired", "")
	case errors.Is(err, ErrInviteUnavailable):
		return errno.New(errno.CodeNotFound, "sync.error.inviteUnavailable", "")
	case errors.Is(err, ErrTargetMismatch):
		return errno.New(errno.CodeInvalidArg, "sync.error.targetMismatch", "")
	case errors.Is(err, ErrTargetNotConfigured):
		return errno.New(errno.CodeNotFound, "sync.error.targetNotConfigured", "")
	case errors.Is(err, ErrTargetChanged):
		return errno.New(errno.CodeInvalidArg, "sync.error.targetChanged", "")
	case errors.Is(err, backup.ErrSyncTargetUnsupported), errors.Is(err, ErrTargetUnsupported):
		return errno.New(errno.CodeInvalidArg, "sync.error.targetUnsupported", "")
	case errors.Is(err, ErrDeviceRevoked):
		return errno.New(errno.CodePermissionDenied, "sync.error.deviceRevoked", "")
	case errors.Is(err, ErrDeviceNotFound):
		return errno.New(errno.CodeNotFound, "sync.error.deviceNotFound", "")
	case errors.Is(err, ErrConflictNotFound):
		return errno.New(errno.CodeNotFound, "sync.error.conflictNotFound", "")
	case errors.Is(err, ErrRollbackDetected):
		return errno.New(errno.CodeStoreFailed, "sync.error.rollbackDetected", "")
	case errors.Is(err, ErrIntegrity):
		return errno.New(errno.CodeStoreFailed, "sync.error.integrity", "")
	case errors.Is(err, ErrApplyFailed):
		return errno.New(errno.CodeStoreFailed, "sync.error.applyFailed", "")
	case errors.Is(err, ErrLocalChanged):
		return errno.New(errno.CodeUnknown, "sync.error.localChanged", "")
	case errors.Is(err, ErrBusy):
		return errno.New(errno.CodeUnknown, "sync.error.busy", "")
	case errors.Is(err, ErrResetFailed):
		return errno.New(errno.CodeStoreFailed, "sync.error.resetFailed", "")
	case errors.Is(err, backup.ErrNotConfigured), errors.Is(err, backup.ErrURKMissing), errors.Is(err, backup.ErrRecoveryUnavailable):
		return errno.New(errno.CodeNotFound, "sync.error.targetNotConfigured", "")
	case errors.Is(err, backup.ErrTargetAuth):
		return errno.New(errno.CodePermissionDenied, "sync.error.targetAuth", "")
	case errors.Is(err, backup.ErrTargetTransport):
		return errno.New(errno.CodeConnFailed, "sync.error.targetTransport", "")
	case errors.Is(err, backup.ErrTargetRejected):
		return errno.New(errno.CodeStoreFailed, "sync.error.targetRejected", "")
	case errors.Is(err, backup.ErrTargetCapacity):

		return errno.New(errno.CodeStoreFailed, "backup.error.targetCapacity", "")
	case errors.Is(err, backup.ErrInvalidInput), errors.Is(err, backup.ErrPayloadTooLarge):
		return errno.New(errno.CodeInvalidArg, "sync.error.invalidInput", "")
	case errors.Is(err, backup.ErrObjectNotFound):
		return errno.New(errno.CodeStoreFailed, "sync.error.integrity", "")
	default:
		return errno.New(errno.CodeStoreFailed, "sync.error.failed", "")
	}
}
