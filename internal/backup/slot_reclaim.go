package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
)

type targetSlotCapacityError struct {
	reason string
}

func (e *targetSlotCapacityError) Error() string { return e.reason }

func (e *targetSlotCapacityError) Unwrap() error { return ErrTargetCapacity }

func newTargetSlotCapacityError(reason string) error {
	return &targetSlotCapacityError{reason: reason}
}

func isTargetSlotCapacityError(err error) bool {
	var slotErr *targetSlotCapacityError
	return errors.As(err, &slotErr)
}

func reclaimableRemoteSnapshots(infos []SnapshotInfo, currentID string, retention Retention, mode BackupMode) []SnapshotInfo {
	if len(infos) == 0 {
		return nil
	}
	keep := retention.Keep
	if normalizeBackupMode(mode) == BackupModeLatest {
		keep = 1
	}
	existingKeep := keep - 1
	if existingKeep < 1 {
		existingKeep = 1
	}
	ordered := append([]SnapshotInfo(nil), infos...)
	sortSnapshotInfosDesc(ordered)
	protected := make(map[string]struct{}, existingKeep+2)
	for i, snap := range ordered {
		if i >= existingKeep {
			break
		}
		protected[snap.SnapshotID] = struct{}{}
	}
	var maxGeneration uint64
	for _, snap := range infos {
		if snap.Generation > maxGeneration {
			maxGeneration = snap.Generation
		}
	}
	if maxGeneration > 0 {
		for _, snap := range infos {
			if snap.Generation == maxGeneration {
				protected[snap.SnapshotID] = struct{}{}
			}
		}
	}
	if currentID != "" {
		protected[currentID] = struct{}{}
	}
	candidates := make([]SnapshotInfo, 0, len(infos))
	seen := make(map[string]struct{}, len(infos))
	for _, snap := range infos {
		if snap.SnapshotID == "" {
			continue
		}
		if _, dup := seen[snap.SnapshotID]; dup {
			continue
		}
		seen[snap.SnapshotID] = struct{}{}
		if _, ok := protected[snap.SnapshotID]; ok {
			continue
		}
		candidates = append(candidates, snap)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].SnapshotID < candidates[j].SnapshotID
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	return candidates
}

func (m *Manager) verifyReclaimableRemoteSnapshot(ctx context.Context, store Store, urk []byte, snap SnapshotInfo) error {
	if snap.Source != "remote" || !validSnapshotID(snap.SnapshotID) {
		return ErrInvalidInput
	}
	manifestRef := snapshotsPrefix + snap.SnapshotID + ".manifest"
	rawManifest, err := store.Get(ctx, manifestRef)
	if err != nil {
		return err
	}
	if len(rawManifest) > MaxManifestBytes {
		return ErrInvalidInput
	}
	plainManifest, err := OpenBackupEnvelope(KindManifest, snap.SnapshotID, urk, rawManifest)
	if err != nil {
		return err
	}
	var manifest Manifest
	unmarshalErr := json.Unmarshal(plainManifest, &manifest)
	clear(plainManifest)
	if unmarshalErr != nil {
		return ErrEnvelopeAuth
	}
	if err := validateManifest(&manifest, snap.SnapshotID); err != nil {
		return err
	}

	if manifest.Generation != snap.Generation || !manifest.CreatedAt.Equal(snap.CreatedAt) || manifest.Payload.Size != snap.SizeBytes {
		return ErrInvalidInput
	}
	rawPayload, err := store.Get(ctx, manifest.Payload.Object)
	if err != nil {
		return err
	}
	if int64(len(rawPayload)) != manifest.Payload.Size {
		return ErrInvalidInput
	}
	digest := sha256.Sum256(rawPayload)
	if hex.EncodeToString(digest[:]) != manifest.Payload.SHA256 {
		return ErrEnvelopeAuth
	}

	opened, err := OpenBackupEnvelope(KindPayload, snap.SnapshotID, urk, rawPayload)
	if err != nil {
		return err
	}
	clear(opened)
	return nil
}

type slotReclaimResult struct {
	Freed int

	Pruned int
}

func (m *Manager) reclaimRemoteSnapshotSlots(ctx context.Context, store Store, urk []byte, currentID string, retention Retention, mode BackupMode, needed int) (slotReclaimResult, error) {
	var result slotReclaimResult
	if needed <= 0 {
		return result, nil
	}
	infos, err := m.listStoreSnapshots(ctx, store, urk, "remote")
	if err != nil {
		return result, err
	}
	candidates := reclaimableRemoteSnapshots(infos, currentID, retention, mode)
	var reclaimErr error
	for _, snap := range candidates {
		if result.Freed >= needed {
			break
		}
		if err := ctx.Err(); err != nil {
			return result, errors.Join(reclaimErr, err)
		}
		if err := m.verifyReclaimableRemoteSnapshot(ctx, store, urk, snap); err != nil {
			reclaimErr = errors.Join(reclaimErr, err)
			continue
		}
		manifestRef := snapshotsPrefix + snap.SnapshotID + ".manifest"
		dataRef := snapshotsPrefix + snap.SnapshotID + ".data"
		if err := store.Delete(ctx, manifestRef); err != nil {
			reclaimErr = errors.Join(reclaimErr, err)
			continue
		}
		result.Freed++
		if err := store.Delete(ctx, dataRef); err != nil {
			reclaimErr = errors.Join(reclaimErr, err)
			continue
		}
		result.Freed++
		result.Pruned++
	}
	return result, reclaimErr
}
