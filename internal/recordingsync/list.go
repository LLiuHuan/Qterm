package recordingsync

import (
	"context"
	"fmt"
	"sort"

	"changeme/internal/backup"
)

func (e *Engine) loadManifest(ctx context.Context, target backup.Store, opaqueID string, lim limits) (manifestPayload, []byte, bool, error) {
	raw, found, err := getRaw(ctx, target, manifestObjectKey(opaqueID))
	if err != nil || !found {
		return manifestPayload{}, nil, false, err
	}
	if len(raw) > lim.MaxManifestBytes {
		return manifestPayload{}, nil, true, fmt.Errorf("%w: manifest exceeds size limit", ErrIntegrity)
	}
	env, err := parseSealedEnvelope(raw, lim.MaxManifestBytes)
	if err != nil {
		return manifestPayload{}, nil, true, err
	}
	if env.format != ManifestFormat {
		return manifestPayload{}, nil, true, fmt.Errorf("%w: unexpected manifest envelope format", ErrIntegrity)
	}
	if env.opaqueID != opaqueID {
		return manifestPayload{}, nil, true, fmt.Errorf("%w: manifest opaque id mismatch", ErrIntegrity)
	}
	epochKey, err := fetchEpochKey(ctx, e.provider, env.epochID)
	if err != nil {
		return manifestPayload{}, nil, true, err
	}
	payload, err := openManifestWithKey(epochKey, env.epochID, opaqueID, env, lim)
	if err != nil {
		clear(epochKey)
		return manifestPayload{}, nil, true, err
	}
	return payload, epochKey, true, nil
}

func (e *Engine) fetchTombstone(ctx context.Context, target backup.Store, opaqueID string) (TombstoneInfo, bool, error) {
	raw, found, err := getRaw(ctx, target, tombstoneObjectKey(opaqueID))
	if err != nil || !found {
		return TombstoneInfo{}, false, err
	}
	if len(raw) > MaxTombstoneBytes {
		return TombstoneInfo{}, true, fmt.Errorf("%w: tombstone exceeds size limit", ErrIntegrity)
	}
	env, err := parseSealedEnvelope(raw, MaxTombstoneBytes)
	if err != nil {
		return TombstoneInfo{}, true, err
	}
	if env.format != TombstoneFormat {
		return TombstoneInfo{}, true, fmt.Errorf("%w: unexpected tombstone envelope format", ErrIntegrity)
	}
	if env.opaqueID != opaqueID {
		return TombstoneInfo{}, true, fmt.Errorf("%w: tombstone opaque id mismatch", ErrIntegrity)
	}
	epochKey, err := fetchEpochKey(ctx, e.provider, env.epochID)
	if err != nil {
		return TombstoneInfo{}, true, err
	}
	defer clear(epochKey)
	payload, err := openTombstoneWithKey(epochKey, opaqueID, env)
	if err != nil {
		return TombstoneInfo{}, true, err
	}
	return tombstoneInfoFromPayload(payload), true, nil
}

func (e *Engine) Scan(ctx context.Context, target backup.Store) (ScanResult, error) {
	if err := e.ready(ctx, target); err != nil {
		return ScanResult{}, err
	}
	objects, err := target.List(ctx, RemoteRootPrefix)
	if err != nil {
		return ScanResult{}, wrapTarget("list remote recordings", err)
	}
	tombstoneObjects, err := target.List(ctx, TombstonePrefix)
	if err != nil {
		return ScanResult{}, wrapTarget("list remote tombstones", err)
	}
	manifestIDs := make(map[string]struct{})
	tombstoneIDs := make(map[string]struct{})
	allIDs := make(map[string]struct{})
	for _, obj := range objects {
		if id, ok := parseManifestObjectKey(obj.Key); ok {
			manifestIDs[id] = struct{}{}
			allIDs[id] = struct{}{}
		}
		if id, ok := parseTombstoneObjectKey(obj.Key); ok {
			tombstoneIDs[id] = struct{}{}
			allIDs[id] = struct{}{}
		}
	}
	for _, obj := range tombstoneObjects {
		if id, ok := parseTombstoneObjectKey(obj.Key); ok {
			tombstoneIDs[id] = struct{}{}
			allIDs[id] = struct{}{}
		}
	}
	ids := make([]string, 0, len(allIDs))
	for id := range allIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	result := ScanResult{
		Recordings: make([]RecordingInfo, 0),
		Tombstones: make([]TombstoneInfo, 0),
		Skipped:    make([]SkippedObject, 0),
	}
	for _, opaqueID := range ids {
		if err := ctx.Err(); err != nil {
			return ScanResult{}, err
		}
		validTombstone := false
		if _, hasTombstone := tombstoneIDs[opaqueID]; hasTombstone {
			info, found, err := e.fetchTombstone(ctx, target, opaqueID)
			if err != nil {
				if isCtxError(err) || isTargetError(err) {
					return ScanResult{}, err
				}

				result.Skipped = append(result.Skipped, SkippedObject{Kind: "tombstone", OpaqueID: opaqueID, Reason: err})
			} else if found {
				validTombstone = true
				result.Tombstones = append(result.Tombstones, info)
			}
		}
		if _, hasManifest := manifestIDs[opaqueID]; hasManifest {
			payload, epochKey, found, err := e.loadManifest(ctx, target, opaqueID, e.limits())
			if epochKey != nil {
				clear(epochKey)
			}
			if err != nil {
				if isCtxError(err) || isTargetError(err) {
					return ScanResult{}, err
				}
				result.Skipped = append(result.Skipped, SkippedObject{Kind: "manifest", OpaqueID: opaqueID, Reason: err})
				continue
			}
			if found && !validTombstone {
				result.Recordings = append(result.Recordings, infoFromManifest(payload))
			}
		}
	}

	sort.SliceStable(result.Recordings, func(i, j int) bool {
		a, b := result.Recordings[i], result.Recordings[j]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.OpaqueID < b.OpaqueID
	})
	sort.SliceStable(result.Tombstones, func(i, j int) bool {
		a, b := result.Tombstones[i], result.Tombstones[j]
		if !a.DeletedAt.Equal(b.DeletedAt) {
			return a.DeletedAt.After(b.DeletedAt)
		}
		return a.OpaqueID < b.OpaqueID
	})
	sort.SliceStable(result.Skipped, func(i, j int) bool {
		a, b := result.Skipped[i], result.Skipped[j]
		if a.Kind != b.Kind {
			return a.Kind == "tombstone"
		}
		return a.OpaqueID < b.OpaqueID
	})
	return result, nil
}

func (e *Engine) List(ctx context.Context, target backup.Store) ([]RecordingInfo, error) {
	result, err := e.Scan(ctx, target)
	if err != nil {
		return nil, err
	}
	return result.Recordings, nil
}
