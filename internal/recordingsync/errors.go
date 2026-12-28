package recordingsync

import "errors"

var (
	ErrInvalidInput = errors.New("recordingsync: invalid input")

	ErrInvalidKey = errors.New("recordingsync: invalid key material")

	ErrCapacity = errors.New("recordingsync: capacity limit exceeded")

	ErrIntegrity = errors.New("recordingsync: integrity check failed")

	ErrUnsupportedVersion = errors.New("recordingsync: unsupported version")

	ErrManifestConflict = errors.New("recordingsync: manifest conflict")

	ErrNotFound = errors.New("recordingsync: recording not found")

	ErrDeleted = errors.New("recordingsync: recording deleted")

	ErrBusy = errors.New("recordingsync: recording operation busy")

	ErrCleanupPending = errors.New("recordingsync: tombstone committed but cleanup pending")
)
