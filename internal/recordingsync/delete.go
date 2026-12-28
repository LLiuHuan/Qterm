package recordingsync

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"changeme/internal/backup"
)

func (e *Engine) listCleanupKeys(ctx context.Context, target backup.Store, opaqueID string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	objects, err := target.List(ctx, RemoteRootPrefix)
	if err != nil {
		return nil, wrapTarget("list remote recordings", err)
	}
	return cleanupKeys(opaqueID, objects), nil
}

func deleteCleanupObjects(ctx context.Context, target backup.Store, opaqueID string, keys []string) (manifestDeleted bool, objectsDeleted int, errs []error) {
	manifestKey := manifestObjectKey(opaqueID)
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		err := target.Delete(ctx, key)
		if err != nil && !errors.Is(err, backup.ErrObjectNotFound) {
			errs = append(errs, wrapTarget("delete recording object", err))
			if isCtxError(err) || ctx.Err() != nil {
				break
			}
			continue
		}
		if key == manifestKey {
			manifestDeleted = true
		} else {
			objectsDeleted++
		}
	}
	return manifestDeleted, objectsDeleted, errs
}

func (e *Engine) sealTombstoneForManifest(ctx context.Context, env *parsedEnvelope, opaqueID string) ([]byte, error) {
	epochKey, err := fetchEpochKey(ctx, e.provider, env.epochID)
	if err != nil {
		return nil, err
	}
	defer clear(epochKey)
	payload, err := openManifestWithKey(epochKey, env.epochID, opaqueID, env, e.limits())
	if err != nil {
		return nil, fmt.Errorf("%w: manifest failed validation: %w", ErrIntegrity, err)
	}
	tombPayload := tombstonePayload{
		Version:     ProtocolVersion,
		OpaqueID:    opaqueID,
		EpochID:     payload.EpochID,
		RecordingID: payload.RecordingID,
		DeletedAt:   e.nowTime(),
	}
	return sealTombstoneObject(epochKey, opaqueID, tombPayload)
}

func (e *Engine) Delete(ctx context.Context, target backup.Store, opaqueID string) (DeleteResult, error) {
	res := DeleteResult{OpaqueID: opaqueID}
	if err := e.ready(ctx, target); err != nil {
		return res, err
	}
	if !validOpaqueID(opaqueID) {
		return DeleteResult{}, fmt.Errorf("%w: invalid opaque id", ErrInvalidInput)
	}
	if !e.acquire(opaqueID) {
		return DeleteResult{}, fmt.Errorf("%w: another operation is running for this recording", ErrBusy)
	}
	defer e.release(opaqueID)

	_, tombFound, err := e.fetchTombstone(ctx, target, opaqueID)
	if err != nil {
		if isCtxError(err) {
			return res, err
		}
		if tombFound {
			return res, fmt.Errorf("%w: existing tombstone failed validation: %w", ErrIntegrity, err)
		}
		return res, err
	}
	rawManifest, manifestFound, err := getRaw(ctx, target, manifestObjectKey(opaqueID))
	if err != nil {
		return res, err
	}
	if !tombFound && !manifestFound {
		res.AlreadyDeleted = true
		return res, nil
	}

	if tombFound {
		res.TombstoneReused = true
	} else {
		if len(rawManifest) > e.opts.MaxManifestBytes {
			return res, fmt.Errorf("%w: manifest exceeds size limit", ErrIntegrity)
		}
		env, err := parseSealedEnvelope(rawManifest, e.opts.MaxManifestBytes)
		if err != nil {
			return res, fmt.Errorf("%w: manifest failed validation: %w", ErrIntegrity, err)
		}
		if env.format != ManifestFormat || env.opaqueID != opaqueID {
			return res, fmt.Errorf("%w: manifest failed validation", ErrIntegrity)
		}
		tombRaw, err := e.sealTombstoneForManifest(ctx, env, opaqueID)
		if err != nil {
			return res, err
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := target.Put(ctx, tombstoneObjectKey(opaqueID), tombRaw); err != nil {
			return res, wrapTarget("commit tombstone", err)
		}
		res.TombstoneWritten = true
	}

	keys, err := e.listCleanupKeys(ctx, target, opaqueID)
	if err != nil {
		res.PendingCleanup = true
		return res, errors.Join(ErrCleanupPending, err)
	}
	manifestKey := manifestObjectKey(opaqueID)
	manifestListed := false
	for _, key := range keys {
		if key == manifestKey {
			manifestListed = true
			break
		}
	}
	manifestDeleted, objectsDeleted, derrs := deleteCleanupObjects(ctx, target, opaqueID, keys)
	if manifestDeleted {
		res.ManifestDeleted = true
	}
	res.ObjectsDeleted += objectsDeleted

	if manifestFound && !manifestListed {
		if cerr := ctx.Err(); cerr != nil {
			derrs = append(derrs, cerr)
		} else {
			deleteErr := target.Delete(ctx, manifestKey)
			if deleteErr != nil && !errors.Is(deleteErr, backup.ErrObjectNotFound) {
				derrs = append(derrs, wrapTarget("delete manifest", deleteErr))
			} else {
				res.ManifestDeleted = true
			}
		}
	}
	if len(derrs) > 0 {
		res.PendingCleanup = true
		return res, errors.Join(append([]error{ErrCleanupPending}, derrs...)...)
	}
	return res, nil
}

func (e *Engine) GC(ctx context.Context, target backup.Store, opaqueIDs ...string) (GCResult, error) {
	res := GCResult{Cleaned: make([]string, 0), Failed: make([]GCItemResult, 0)}
	if err := e.ready(ctx, target); err != nil {
		return res, err
	}
	var ids []string
	if len(opaqueIDs) == 0 {
		objects, err := target.List(ctx, TombstonePrefix)
		if err != nil {
			return res, wrapTarget("list tombstones", err)
		}
		seen := make(map[string]struct{})
		for _, obj := range objects {
			id, ok := parseTombstoneObjectKey(obj.Key)
			if !ok {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	} else {
		seen := make(map[string]struct{}, len(opaqueIDs))
		for _, id := range opaqueIDs {
			if !validOpaqueID(id) {
				return res, fmt.Errorf("%w: invalid opaque id", ErrInvalidInput)
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	var allErrs []error
	for _, opaqueID := range ids {
		if err := ctx.Err(); err != nil {
			allErrs = append(allErrs, err)
			break
		}
		if !e.acquire(opaqueID) {
			item := GCItemResult{
				OpaqueID: opaqueID,
				Err:      fmt.Errorf("%w: another operation is running for this recording", ErrBusy),
			}
			res.Failed = append(res.Failed, item)
			allErrs = append(allErrs, item.Err)
			continue
		}
		item, err := e.gcOne(ctx, target, opaqueID)
		e.release(opaqueID)
		if err != nil {
			item.OpaqueID = opaqueID
			item.Err = err
			res.Failed = append(res.Failed, item)
			allErrs = append(allErrs, err)
			continue
		}
		res.Cleaned = append(res.Cleaned, opaqueID)
		res.ObjectsDeleted += item.ObjectsDeleted
	}
	if len(allErrs) > 0 {
		return res, errors.Join(allErrs...)
	}
	return res, nil
}

func (e *Engine) gcOne(ctx context.Context, target backup.Store, opaqueID string) (GCItemResult, error) {
	item := GCItemResult{OpaqueID: opaqueID}
	_, found, err := e.fetchTombstone(ctx, target, opaqueID)
	if err != nil {
		return item, fmt.Errorf("recordingsync: gc: tombstone validation failed: %w", err)
	}
	if !found {
		return item, fmt.Errorf("%w: gc requires a valid tombstone", ErrNotFound)
	}
	keys, err := e.listCleanupKeys(ctx, target, opaqueID)
	if err != nil {
		return item, err
	}
	manifestDeleted, objectsDeleted, derrs := deleteCleanupObjects(ctx, target, opaqueID, keys)
	item.ObjectsDeleted = objectsDeleted
	if manifestDeleted {
		item.ObjectsDeleted++
	}
	if len(derrs) > 0 {
		return item, errors.Join(append([]error{ErrCleanupPending}, derrs...)...)
	}
	return item, nil
}
