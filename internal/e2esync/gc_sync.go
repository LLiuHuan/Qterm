package e2esync

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"changeme/internal/backup"
)

func gcFatal(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrIntegrity) || errors.Is(err, ErrRollbackDetected) || errors.Is(err, ErrDeviceRevoked) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

func gcOutboxCount(ctx context.Context, q dbtx) (int, error) {
	var count int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count sync outbox: %w", err)
	}
	return count, nil
}

func gcNextAllocated(ctx context.Context, q dbtx) (uint64, error) {
	next, err := nextSequence(ctx, q)
	if err != nil || next == 0 {
		return 0, ErrIntegrity
	}
	return next - 1, nil
}

func gcLatestAttestation(state *gcRemoteState, deviceID string) (gcAttestation, []byte, bool) {
	var best gcAttestation
	var bestRaw []byte
	found := false
	for gen, members := range state.attests {
		att, ok := members[deviceID]
		if !ok {
			continue
		}
		if !found || att.Counter > best.Counter {
			best = att
			bestRaw = state.attestRaw[gen][deviceID]
			found = true
		}
	}
	return best, bestRaw, found
}

func gcCheckSelfAttestation(local gcLocalState, state *gcRemoteState, selfID string) error {
	if local.AttestCounter == 0 {
		return nil
	}
	att, raw, ok := gcLatestAttestation(state, selfID)
	if !ok {
		return ErrRollbackDetected
	}
	if att.Counter < local.AttestCounter {
		return ErrRollbackDetected
	}
	if att.Counter == local.AttestCounter {
		if local.AttestDigest == "" || gcHashHex(raw) != local.AttestDigest {
			return ErrIntegrity
		}
	}
	return nil
}

func gcComputeCut(active []gcActiveMember, listing *remoteListing, baseFloor map[string]uint64) map[string]uint64 {
	cut := gcCloneSeqMap(baseFloor)
	if listing == nil {
		return cut
	}
	for _, member := range active {
		ops := listing.Index.ops[member.DeviceID]
		var maxSeq uint64
		for seq := range ops {
			if seq > maxSeq {
				maxSeq = seq
			}
		}
		if maxSeq > cut[member.DeviceID] {
			cut[member.DeviceID] = maxSeq
		}
	}
	return cut
}

func (m *Manager) gcBuildSnapshot(ctx context.Context, q dbtx, localKey []byte, local gcLocalState, now time.Time) (gcSnapshot, map[string]string, error) {
	rows, err := loadPrimaryRows(ctx, q, localKey)
	if err != nil {
		return gcSnapshot{}, nil, err
	}
	keys := make([]string, 0, len(rows))
	for key := range rows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	tombstones := make(map[string]string, len(local.Tombstones))
	for key, value := range local.Tombstones {
		tombstones[key] = value
	}
	snapshot := gcSnapshot{Format: gcSnapshotFormat, Records: make([]gcSnapshotRecord, 0, len(keys))}
	for _, key := range keys {
		row := rows[key]
		rec := gcSnapshotRecord{
			Collection: row.Collection,
			RecordID:   row.RecordID,
			Deleted:    row.Deleted,
			HLC:        row.HLC,
			VV:         cloneVV(row.VV),
			SeenVV:     cloneVV(row.SeenVV),
			Origin:     row.Origin,
			OpSeq:      row.OpSeq,
		}
		if row.Deleted {
			ref, err := gcTombstoneRefFor(row.Collection, row.RecordID, row.VV)
			if err != nil {
				return gcSnapshot{}, nil, err
			}
			refKey := gcTombstoneKey(ref)
			if _, ok := tombstones[refKey]; !ok {
				tombstones[refKey] = now.Format(time.RFC3339Nano)
			}
		} else {
			rec.Data = append(json.RawMessage(nil), row.Data...)
		}
		snapshot.Records = append(snapshot.Records, rec)
	}
	return snapshot, tombstones, nil
}

func gcTombstonesFromMap(tombstones map[string]string) ([]gcManifestTombstone, error) {
	items := make([]gcManifestTombstone, 0, len(tombstones))
	for key, firstSeen := range tombstones {
		parts := splitGCTombstoneKey(key)
		if parts == nil {
			return nil, ErrIntegrity
		}
		if _, err := gcParseTimestamp(firstSeen); err != nil {
			return nil, err
		}
		items = append(items, gcManifestTombstone{RecordHash: parts[0], VVDigest: parts[1], FirstSeenAt: firstSeen})
	}
	gcSortTombstones(items)
	return items, nil
}

func splitGCTombstoneKey(key string) []string {
	if len(key) != 64+1+64 || key[64] != ':' {
		return nil
	}
	hashPart := key[:64]
	vvPart := key[65:]
	if !isLowerHex(hashPart, 64) || !isLowerHex(vvPart, 64) {
		return nil
	}
	return []string{hashPart, vvPart}
}

func (m *Manager) gcSaveLocalState(ctx context.Context, ss *stateStore, state gcLocalState) error {
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin gc state transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := gcPersistLocalState(ctx, tx, state); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit gc state transaction: %w", err)
	}
	return nil
}

func (m *Manager) gcBeforeSync(ctx context.Context, ss *stateStore, remote syncRemote, identity deviceIdentity, keyring map[string][]byte, rows map[string]deviceRow, localKey []byte) (gcLocalState, error) {
	local, err := gcLoadLocalState(ctx, ss.db)
	if err != nil {
		return local, err
	}
	if !m.gcEnabled && gcLocalStateIsZero(local) {
		return local, nil
	}
	store := remote.storeForLegacy()
	state, err := gcLoadRemoteState(ctx, store, rows)
	if err != nil {
		return local, err
	}
	if err := gcCheckSelfAttestation(local, state, identity.DeviceID); err != nil {
		return local, err
	}
	applied, _, err := gcLoadLocalApplied(ctx, ss.db, identity.DeviceID)
	if err != nil {
		return local, err
	}
	if (local.Generation > 0 || len(local.Floor) > 0) && !gcAppliedCoversFloor(applied, local.Floor) {
		return local, ErrRollbackDetected
	}
	highest := gcHighestCommitted(state)
	if !m.gcEnabled {

		if local.Generation > 0 {
			if highest < local.Generation {
				return local, ErrRollbackDetected
			}
			if highest == local.Generation {
				commitRaw := state.commitRaw[local.Generation]
				if len(commitRaw) == 0 || gcHashHex(commitRaw) != local.Digest || !gcSeqMapsEqual(state.commits[local.Generation].Floor, local.Floor) {
					return local, ErrRollbackDetected
				}
				if _, _, err := m.gcManifestForCommit(state, state.commits[local.Generation], rows); err != nil {
					return local, err
				}
			}
		}
		return local, nil
	}
	if highest == 0 {
		if local.Generation > 0 {
			return local, ErrRollbackDetected
		}
		return local, nil
	}
	if local.Generation > 0 {
		if highest < local.Generation {
			return local, ErrRollbackDetected
		}
		if highest == local.Generation {
			commitRaw := state.commitRaw[local.Generation]
			if len(commitRaw) == 0 || gcHashHex(commitRaw) != local.Digest || !gcSeqMapsEqual(state.commits[local.Generation].Floor, local.Floor) {
				return local, ErrRollbackDetected
			}
			if _, _, err := m.gcManifestForCommit(state, state.commits[local.Generation], rows); err != nil {
				return local, err
			}
			return local, nil
		}

		for generation := local.Generation + 1; generation <= highest; generation++ {
			commit, ok := state.commits[generation]
			if !ok {
				return local, ErrRollbackDetected
			}
			manifest, _, err := m.gcManifestForCommit(state, commit, rows)
			if err != nil {
				return local, err
			}
			current, err := gcLoadLocalState(ctx, ss.db)
			if err != nil {
				return current, err
			}
			if commit.PrevDigest != current.Digest {
				return current, ErrRollbackDetected
			}
			if !gcFloorAtLeast(commit.Floor, current.Floor) {
				return current, ErrRollbackDetected
			}
			if !gcAppliedCoversFloor(applied, commit.Floor) {
				return current, ErrRollbackDetected
			}
			if err := m.gcApplyCommitLocal(ctx, ss, commit, manifest, state.commitRaw[generation]); err != nil {
				return current, err
			}
		}
		return gcLoadLocalState(ctx, ss.db)
	}

	if commit1, ok := state.commits[1]; ok {
		if _, _, err := m.gcManifestForCommit(state, commit1, rows); err != nil {
			return local, err
		}
		if gcAppliedCoversFloor(applied, commit1.Floor) {
			for generation := uint64(1); generation <= highest; generation++ {
				commit, ok := state.commits[generation]
				if !ok {
					return local, ErrRollbackDetected
				}
				manifest, _, err := m.gcManifestForCommit(state, commit, rows)
				if err != nil {
					return local, err
				}
				if generation == 1 && commit.PrevDigest != "" {
					return local, ErrIntegrity
				}
				if !gcAppliedCoversFloor(applied, commit.Floor) {
					return local, ErrRollbackDetected
				}
				if err := m.gcApplyCommitLocal(ctx, ss, commit, manifest, state.commitRaw[generation]); err != nil {
					return local, err
				}
			}
			return gcLoadLocalState(ctx, ss.db)
		}
	}
	if !local.Bootstrap {
		return local, ErrRollbackDetected
	}
	if err := m.gcBootstrap(ctx, ss, store, localKey, identity, keyring, state, rows, highest); err != nil {
		return local, err
	}
	return gcLoadLocalState(ctx, ss.db)
}

func (m *Manager) gcApplyCommitLocal(ctx context.Context, ss *stateStore, commit gcCommit, manifest gcManifest, commitRaw []byte) error {
	digest := gcHashHex(commitRaw)
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin gc commit transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	local, err := gcLoadLocalState(ctx, tx)
	if err != nil {
		return err
	}
	if local.Generation == commit.Generation {
		if local.Digest != digest {
			return ErrIntegrity
		}
		if !gcSeqMapsEqual(local.Floor, commit.Floor) {
			return ErrRollbackDetected
		}
		return nil
	}
	if local.Generation+1 != commit.Generation {
		return ErrRollbackDetected
	}
	if !gcFloorAtLeast(commit.Floor, local.Floor) {
		return ErrRollbackDetected
	}

	if len(commit.PruneTombstones) > 0 {
		commitTime, err := gcParseTimestamp(commit.CreatedAt)
		if err != nil {
			return ErrIntegrity
		}
		for _, ref := range commit.PruneTombstones {
			key := gcTombstoneKey(ref)
			seen, ok := local.Tombstones[key]
			if !ok {
				continue
			}
			firstSeen, err := gcParseTimestamp(seen)
			if err != nil {
				return ErrIntegrity
			}
			if m.gcTombstoneRetention > 0 && commitTime.Before(firstSeen.Add(m.gcTombstoneRetention)) {
				return ErrIntegrity
			}
		}
	}
	pruned, err := gcPruneTombstoneRowsTx(ctx, tx, commit.PruneTombstones)
	if err != nil {
		return err
	}
	merged, err := gcMergeLocalTombstones(local.Tombstones, manifest.Tombstones, pruned)
	if err != nil {
		return err
	}
	local.Generation = commit.Generation
	local.Digest = digest
	local.Floor = gcCloneSeqMap(commit.Floor)
	local.Tombstones = merged
	local.Bootstrap = false

	for origin, seq := range commit.Floor {
		if origin == "" || !isValidDeviceID(origin) || seq == 0 {
			return ErrIntegrity
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO cursors(origin, last_seq) VALUES(?, ?) ON CONFLICT(origin) DO UPDATE SET last_seq = CASE WHEN cursors.last_seq < excluded.last_seq THEN excluded.last_seq ELSE cursors.last_seq END`, origin, seq); err != nil {
			return fmt.Errorf("advance gc floor cursor: %w", err)
		}
	}
	if err := gcPersistLocalState(ctx, tx, local); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit gc state transaction: %w", err)
	}
	return nil
}

func (m *Manager) gcBootstrap(ctx context.Context, ss *stateStore, store backup.Store, localKey []byte, identity deviceIdentity, keyring map[string][]byte, state *gcRemoteState, rows map[string]deviceRow, generation uint64) error {
	commit, ok := state.commits[generation]
	if !ok {
		return ErrRollbackDetected
	}
	manifest, _, err := m.gcManifestForCommit(state, commit, rows)
	if err != nil {
		return err
	}
	epochKey := keyring[manifest.Epoch]
	if len(epochKey) != 32 {
		return ErrIntegrity
	}
	childKey, err := gcSnapshotKey(epochKey, manifest.Epoch)
	if err != nil {
		return err
	}
	total := len(manifest.Chunks)
	chunkRefs := state.chunkKeys[generation][manifest.CheckpointID]
	if total == 0 || len(chunkRefs) < total {
		return ErrRollbackDetected
	}
	plain := make([]byte, 0, manifest.SnapshotBytes)
	for index, desc := range manifest.Chunks {
		if desc.Index != index {
			return ErrIntegrity
		}
		key, ok := chunkRefs[index]
		if !ok {
			return ErrRollbackDetected
		}
		raw, err := store.Get(ctx, key)
		if err != nil {
			if errors.Is(err, backup.ErrObjectNotFound) {
				return ErrRollbackDetected
			}
			return err
		}
		if len(raw) != desc.Bytes || gcHashHex(raw) != desc.SHA256 || len(raw) > gcMaxGCChunkRawBytes {
			return ErrIntegrity
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var chunk gcChunk
		if err := dec.Decode(&chunk); err != nil || dec.More() {
			return ErrIntegrity
		}
		if chunk.Format != gcChunkFormat || chunk.Generation != generation || chunk.CheckpointID != manifest.CheckpointID ||
			chunk.Index != index || chunk.Total != total {
			return ErrIntegrity
		}
		part, err := gcOpenChunk(childKey, chunk)
		if err != nil {
			return ErrIntegrity
		}
		if len(plain)+len(part) > manifest.SnapshotBytes+gcChunkPlainBytes {
			return ErrIntegrity
		}
		plain = append(plain, part...)
	}
	if len(plain) != manifest.SnapshotBytes {
		return ErrIntegrity
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	var snapshot gcSnapshot
	if err := dec.Decode(&snapshot); err != nil || dec.More() {
		return ErrIntegrity
	}
	snapshot, _, err = gcValidateSnapshot(snapshot)
	if err != nil {
		return err
	}
	declared, err := gcCheckSnapshotTombstones(snapshot, manifest)
	if err != nil {
		return err
	}
	commitRaw := state.commitRaw[generation]
	if len(commitRaw) == 0 || commit.Generation != generation {
		return ErrRollbackDetected
	}
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin gc bootstrap transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	local, err := gcLoadLocalState(ctx, tx)
	if err != nil {
		return err
	}
	if local.Generation != 0 || !local.Bootstrap || local.AttestCounter != 0 || len(local.Floor) > 0 {
		return ErrRollbackDetected
	}

	nextSeq, err := nextSequence(ctx, tx)
	if err != nil || nextSeq != 1 {
		return ErrRollbackDetected
	}
	var outboxCount, cursorCount, recordCount, conflictCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&outboxCount); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cursors`).Scan(&cursorCount); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM records`).Scan(&recordCount); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts`).Scan(&conflictCount); err != nil {
		return err
	}
	var ownPushedRaw string
	ownPushedErr := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, ownPushedMetaKey).Scan(&ownPushedRaw)
	if ownPushedErr != nil && !errors.Is(ownPushedErr, sql.ErrNoRows) {
		return ownPushedErr
	}
	if ownPushedErr == nil {
		ownPushed, err := strconvParseSeq(ownPushedRaw)
		if err != nil || ownPushed != 0 {
			return ErrRollbackDetected
		}
	}
	if outboxCount != 0 || cursorCount != 0 || recordCount != 0 || conflictCount != 0 {
		return ErrRollbackDetected
	}
	if err := gcResetBootstrapStateTx(ctx, tx, localKey, snapshot, commit.Floor, identity.DeviceID); err != nil {
		return err
	}
	pruned, err := gcPruneTombstoneRowsTx(ctx, tx, commit.PruneTombstones)
	if err != nil {
		return err
	}
	tombstones := make(map[string]string, len(declared))
	for key, value := range declared {
		if _, removed := pruned[key]; removed {
			continue
		}
		tombstones[key] = value
	}
	local.Generation = commit.Generation
	local.Digest = gcHashHex(commitRaw)
	local.Floor = gcCloneSeqMap(commit.Floor)
	local.Tombstones = tombstones
	local.Bootstrap = false
	local.AttestCounter = 0
	local.AttestDigest = ""
	if err := gcPersistLocalState(ctx, tx, local); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit gc bootstrap transaction: %w", err)
	}
	return nil
}

func (m *Manager) gcCapacityOK(ctx context.Context, remote syncRemote, store backup.Store, plannedKeys []string, reserve int) (bool, error) {
	br, ok := remote.(*branchRemote)
	if !ok {
		return true, nil
	}
	limit, supported := backup.SyncTargetFileLimit(br.kind)
	if !supported || limit <= 0 {
		return false, nil
	}
	infos, err := store.List(ctx, "")
	if err != nil {
		return false, err
	}
	existing := make(map[string]struct{}, len(infos))
	for _, info := range infos {
		existing[info.Key] = struct{}{}
	}
	count := len(infos)
	seen := map[string]struct{}{}
	for _, key := range plannedKeys {
		if key == "" {
			continue
		}
		if _, exists := existing[key]; exists {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		count++
	}
	if reserve < 0 {
		reserve = 0
	}
	return count+reserve <= limit, nil
}

func gcPlannedAttestKeys(active []gcActiveMember, generation uint64, checkpointID string) []string {
	keys := make([]string, 0, len(active)+1)
	for _, member := range active {
		keys = append(keys, gcAttestKey(generation, member.DeviceID))
	}
	keys = append(keys, gcCommitKey(generation))
	return keys
}

func (m *Manager) gcWriteAttestation(ctx context.Context, ss *stateStore, store backup.Store, identity deviceIdentity, rs *gcRemoteState, local gcLocalState, manifest gcManifest, rawManifest []byte, generation uint64, prevDigest string, applied map[string]uint64, ownAllocated, ownPushed uint64) (gcLocalState, error) {
	baseCounter := local.AttestCounter
	baseDigest := local.AttestDigest
	if remote, raw, ok := gcLatestAttestation(rs, identity.DeviceID); ok {
		switch {
		case remote.Counter > baseCounter:
			baseCounter = remote.Counter
			baseDigest = gcHashHex(raw)
		case remote.Counter == baseCounter && baseCounter > 0:
			if baseDigest == "" || gcHashHex(raw) != baseDigest {
				return local, ErrIntegrity
			}
		}
	}
	issuedAt := m.now().UTC().Format(time.RFC3339Nano)
	att := gcAttestation{
		Generation:    generation,
		DeviceID:      identity.DeviceID,
		Counter:       baseCounter + 1,
		PrevDigest:    baseDigest,
		Applied:       gcCloneSeqMap(applied),
		OwnAllocated:  ownAllocated,
		OwnPushed:     ownPushed,
		AckCheckpoint: manifest.CheckpointID,
		IssuedAt:      issuedAt,
	}
	sealed, raw, err := gcSealAttestation(identity, att)
	if err != nil {
		return local, err
	}
	if err := store.Put(ctx, gcAttestKey(generation, identity.DeviceID), raw); err != nil {
		return local, err
	}
	local.AttestCounter = sealed.Counter
	local.AttestDigest = gcHashHex(raw)
	if err := m.gcSaveLocalState(ctx, ss, local); err != nil {
		return local, err
	}
	return local, nil
}

func gcCommitReadiness(state *gcRemoteState, manifest gcManifest, generation uint64, now time.Time, retention time.Duration) ([]gcTombstoneRef, bool, error) {
	pruneAllowed := true
	for _, member := range manifest.Active {
		att, ok := state.attests[generation][member.DeviceID]
		if !ok {
			return nil, false, nil
		}
		if att.Counter == 0 || att.Generation != generation || att.AckCheckpoint != manifest.CheckpointID ||
			att.OwnAllocated != att.OwnPushed {
			return nil, false, nil
		}
		if att.Applied[member.DeviceID] != att.OwnAllocated || !gcAppliedCoversFloor(att.Applied, manifest.Cut) {
			return nil, false, nil
		}
		if att.OwnAllocated > manifest.Cut[member.DeviceID] {
			pruneAllowed = false
		}
	}
	prune := make([]gcTombstoneRef, 0, len(manifest.Tombstones))
	if pruneAllowed {
		for _, tomb := range manifest.Tombstones {
			firstSeen, err := gcParseTimestamp(tomb.FirstSeenAt)
			if err != nil {
				return nil, false, err
			}
			if retention > 0 && now.Before(firstSeen.Add(retention)) {
				continue
			}
			prune = append(prune, gcTombstoneRef{RecordHash: tomb.RecordHash, VVDigest: tomb.VVDigest})
		}
	}
	gcSortRefs(prune)
	return prune, true, nil
}

func (m *Manager) gcCompactOps(ctx context.Context, ss *stateStore, remote syncRemote, identity deviceIdentity, floor map[string]uint64, rows map[string]deviceRow) {
	if !m.gcEnabled || len(floor) == 0 {
		return
	}
	if br, ok := remote.(*branchRemote); ok {
		m.gcCompactOwnBranch(ctx, ss, br, identity, floor[identity.DeviceID], rows)
		return
	}
	store := remote.storeForLegacy()
	origins := make([]string, 0, len(floor))
	for origin := range floor {
		origins = append(origins, origin)
	}
	sort.Strings(origins)
	for _, origin := range origins {
		cut := floor[origin]
		if cut == 0 || !isValidDeviceID(origin) {
			continue
		}
		for seq := uint64(1); seq <= cut; seq++ {
			_ = store.Delete(ctx, opObjectKey(origin, seq))
		}
	}
}

func (m *Manager) gcCompactOwnBranch(ctx context.Context, ss *stateStore, br *branchRemote, identity deviceIdentity, cut uint64, rows map[string]deviceRow) {
	if cut == 0 {
		return
	}
	listing, err := br.List(ctx)
	if err != nil {
		return
	}
	objects, ok := listing.BranchObjects[identity.DeviceID]
	if !ok {
		return
	}
	snap, ok := listing.Branches[identity.DeviceID]
	if !ok || snap.Generation == 0 || snap.Generation >= branchMaxGeneration {
		return
	}
	merged := cloneObjectMap(objects)
	removed := false
	for seq := uint64(1); seq <= cut; seq++ {
		key := opObjectKey(identity.DeviceID, seq)
		if _, exists := merged[key]; exists {
			delete(merged, key)
			removed = true
		}
	}
	if !removed {
		return
	}
	raw, digest, err := encodeSignedBranch(identity, snap.Generation+1, merged)
	if err != nil || len(raw) > branchBudgetBytes {
		return
	}
	if err := br.store.Put(ctx, branchObjectKey(identity.DeviceID), raw); err != nil {
		return
	}
	override := branchSnapshot{Owner: identity.DeviceID, Generation: snap.Generation + 1, Digest: digest}
	_ = saveObservedBranches(ctx, ss, filterObservedForRows(observedBranches(listing, &override), rows))
}

func (m *Manager) gcAfterSync(ctx context.Context, ss *stateStore, remote syncRemote, identity deviceIdentity, keyring map[string][]byte, rows map[string]deviceRow, localKey []byte) error {
	if !m.gcEnabled {
		return nil
	}

	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return gcFatal(err)
	}
	if selfRevoked {
		return ErrDeviceRevoked
	}
	rows, err = ss.loadDevices(ctx, ss.db)
	if err != nil {
		return gcFatal(err)
	}
	return gcFatal(m.gcRound(ctx, ss, remote, identity, keyring, rows, localKey))
}

func (m *Manager) gcRound(ctx context.Context, ss *stateStore, remote syncRemote, identity deviceIdentity, keyring map[string][]byte, rows map[string]deviceRow, localKey []byte) error {
	store := remote.storeForLegacy()
	local, err := gcLoadLocalState(ctx, ss.db)
	if err != nil {
		return err
	}
	state, err := gcLoadRemoteState(ctx, store, rows)
	if err != nil {
		return err
	}
	if err := gcCheckSelfAttestation(local, state, identity.DeviceID); err != nil {
		return err
	}
	highest := gcHighestCommitted(state)
	if highest > local.Generation {

		return nil
	}
	if highest < local.Generation {
		return ErrRollbackDetected
	}
	applied, ownPushed, err := gcLoadLocalApplied(ctx, ss.db, identity.DeviceID)
	if err != nil {
		return err
	}
	if (local.Generation > 0 || len(local.Floor) > 0) && !gcAppliedCoversFloor(applied, local.Floor) {
		return ErrRollbackDetected
	}
	ownAllocated, err := gcNextAllocated(ctx, ss.db)
	if err != nil {
		return err
	}
	if ownAllocated < ownPushed {
		return ErrIntegrity
	}
	var committedManifest gcManifest
	advancedView := false
	if highest == local.Generation && local.Generation > 0 {
		commitRaw := state.commitRaw[local.Generation]
		if len(commitRaw) == 0 || gcHashHex(commitRaw) != local.Digest || !gcSeqMapsEqual(state.commits[local.Generation].Floor, local.Floor) {
			return ErrRollbackDetected
		}
		manifestOfCommit, _, err := m.gcManifestForCommit(state, state.commits[local.Generation], rows)
		if err != nil {
			return err
		}
		committedManifest = manifestOfCommit

		m.gcCompactOps(ctx, ss, remote, identity, local.Floor, rows)
		advancedView = true
	}
	active := gcActiveMembers(rows)
	if len(active) == 0 {
		return ErrIntegrity
	}
	if advancedView {
		need, err := m.gcNeedsNewGeneration(ctx, remote, active, local, committedManifest)
		if err != nil {
			return gcFatal(err)
		}
		if !need {
			return nil
		}
	}
	leaderID := active[0].DeviceID
	epochID := currentEpochID(keyring)
	if !validEpochID(epochID) {
		return ErrIntegrity
	}
	generation := local.Generation + 1
	if generation >= uint64(1)<<62 {
		return ErrRollbackDetected
	}
	prevDigest := local.Digest
	candidates, err := gcCompatibleManifests(state, generation, prevDigest, leaderID, epochID, active)
	if err != nil {
		return err
	}
	var manifest gcManifest
	var manifestRaw []byte
	var hasManifest bool
	for _, candidate := range candidates {
		if !gcFloorAtLeast(candidate.Cut, local.Floor) {
			return ErrRollbackDetected
		}
	}
	if len(candidates) > 0 {
		manifest = candidates[0]
		manifestRaw = state.manifestRaw[generation][manifest.CheckpointID]
		hasManifest = true
	}
	outboxCount, err := gcOutboxCount(ctx, ss.db)
	if err != nil {
		return err
	}
	if leaderID == identity.DeviceID {
		if !hasManifest {
			if ownAllocated != ownPushed || outboxCount != 0 {
				return nil
			}
			listing, err := remote.List(ctx)
			if err != nil {
				return err
			}

			cut := gcComputeCut(active, listing, local.Floor)
			if !gcAppliedCoversFloor(applied, cut) {
				return nil
			}
			now := gcMonotonicGCDeadline(m.now().UTC(), state, generation)
			snapshot, tombstonesMap, err := m.gcBuildSnapshot(ctx, ss.db, localKey, local, now)
			if err != nil {
				return err
			}
			snapshotRaw, err := json.Marshal(snapshot)
			if err != nil {
				return ErrIntegrity
			}
			tombstones, err := gcTombstonesFromMap(tombstonesMap)
			if err != nil {
				return err
			}
			checkpointID, err := gcDeriveCheckpointID(prevDigest, generatorSafeLeader(leaderID), epochID, cut, active, tombstones, snapshotRaw)
			if err != nil {
				return err
			}
			epochKey := keyring[epochID]
			childKey, err := gcSnapshotKey(epochKey, epochID)
			if err != nil {
				return err
			}
			chunkDescs, chunks, err := gcSnapshotChunks(snapshot, childKey, generation, checkpointID)
			if err != nil {
				return err
			}
			manifest = gcManifest{
				Format: gcManifestFormat, Generation: generation, CheckpointID: checkpointID,
				PrevDigest: prevDigest, Leader: leaderID, Epoch: epochID, Cut: cut,
				Active: append([]gcActiveMember(nil), active...), Chunks: chunkDescs,
				Tombstones: tombstones, SnapshotBytes: len(snapshotRaw),
				CreatedAt: now.Format(time.RFC3339Nano),
			}
			sealed, raw, err := gcSealManifest(identity, manifest)
			if err != nil {
				return err
			}
			chunkRaw := make([][]byte, len(chunks))
			planned := make([]string, 0, len(chunks)+2+len(active))
			for i := range chunks {
				rawChunk, err := json.Marshal(chunks[i])
				if err != nil {
					return ErrIntegrity
				}
				chunkRaw[i] = rawChunk
				planned = append(planned, gcChunkKey(generation, checkpointID, i))
			}
			manifestKey := gcManifestKey(generation, checkpointID)
			planned = append(planned, manifestKey)
			planned = append(planned, gcPlannedAttestKeys(active, generation, checkpointID)...)
			if _, ok := remote.(*branchRemote); ok && len(raw) > gcBranchMaxObjectBytes {
				return nil
			}
			ok, err := m.gcCapacityOK(ctx, remote, store, planned, 1)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			if !gcSameTombstones(local.Tombstones, tombstonesMap) {
				local.Tombstones = tombstonesMap
				if err := m.gcSaveLocalState(ctx, ss, local); err != nil {
					return err
				}
			}
			for i := range chunks {
				if err := store.Put(ctx, gcChunkKey(generation, checkpointID, i), chunkRaw[i]); err != nil {
					return err
				}
			}
			if err := store.Put(ctx, manifestKey, raw); err != nil {
				return err
			}
			manifest = sealed
			manifestRaw = raw
			hasManifest = true
		}
	} else if !hasManifest {

		return nil
	}
	if !hasManifest || len(manifestRaw) == 0 {
		return nil
	}
	if !gcAppliedCoversFloor(applied, manifest.Cut) {
		return nil
	}
	if ownAllocated != ownPushed || outboxCount != 0 {
		return nil
	}

	plannedAttest := gcPlannedAttestKeys(manifest.Active, generation, manifest.CheckpointID)
	if _, ok := remote.(*branchRemote); ok {
		if len(manifestRaw) > gcBranchMaxObjectBytes {
			return nil
		}
	}
	ok, err := m.gcCapacityOK(ctx, remote, store, plannedAttest, 1)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	local, err = m.gcWriteAttestation(ctx, ss, store, identity, state, local, manifest, manifestRaw, generation, prevDigest, applied, ownAllocated, ownPushed)
	if err != nil {
		return gcFatal(err)
	}
	if leaderID != identity.DeviceID {
		return nil
	}

	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return gcFatal(err)
	}
	if selfRevoked {
		return ErrDeviceRevoked
	}
	rows2, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return err
	}
	active2 := gcActiveMembers(rows2)
	if !gcActiveEqual(active2, manifest.Active) || gcActiveMembers(rows2)[0].DeviceID != leaderID {
		return nil
	}
	if currentEpochID(keyring) != manifest.Epoch {
		return nil
	}
	fresh, err := gcLoadRemoteState(ctx, store, rows2)
	if err != nil {
		return err
	}
	if _, committed := fresh.commits[generation]; committed {

		return nil
	}
	rawFresh, ok := fresh.manifestRaw[generation][manifest.CheckpointID]
	if !ok || !bytes.Equal(rawFresh, manifestRaw) {
		return ErrRollbackDetected
	}
	now := gcMonotonicGCDeadline(m.now().UTC(), state, generation)
	if manifestTime, err := gcParseTimestamp(manifest.CreatedAt); err == nil && now.Before(manifestTime) {
		now = manifestTime
	}
	prune, ready, err := gcCommitReadiness(fresh, manifest, generation, now, m.gcTombstoneRetention)
	if err != nil {
		return err
	}
	if !ready {
		return nil
	}
	commit := gcCommit{
		Format: gcCommitFormat, Generation: generation, CheckpointID: manifest.CheckpointID,
		ManifestDigest: gcHashHex(manifestRaw), PrevDigest: prevDigest,
		Floor: gcCloneSeqMap(manifest.Cut), PruneTombstones: prune,
		Leader: leaderID, Epoch: manifest.Epoch, CreatedAt: now.Format(time.RFC3339Nano),
	}
	sealedCommit, rawCommit, err := gcSealCommit(identity, commit)
	if err != nil {
		return err
	}
	if _, ok := remote.(*branchRemote); ok && len(rawCommit) > gcBranchMaxObjectBytes {
		return nil
	}
	ok, err = m.gcCapacityOK(ctx, remote, store, []string{gcCommitKey(generation)}, 1)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if err := store.Put(ctx, gcCommitKey(generation), rawCommit); err != nil {
		return gcFatal(err)
	}
	if err := m.gcApplyCommitLocal(ctx, ss, sealedCommit, manifest, rawCommit); err != nil {
		return err
	}
	m.gcCompactOps(ctx, ss, remote, identity, sealedCommit.Floor, rows2)
	return nil
}

func gcMonotonicGCDeadline(now time.Time, state *gcRemoteState, generation uint64) time.Time {
	if generation > 1 && state != nil {
		if prev, ok := state.commits[generation-1]; ok {
			if prevTime, err := gcParseTimestamp(prev.CreatedAt); err == nil && now.Before(prevTime) {
				now = prevTime
			}
		}
	}
	return now.UTC()
}

func generatorSafeLeader(leaderID string) string { return leaderID }

func gcSameTombstones(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func (m *Manager) gcApplyBootstrappedState(ctx context.Context, ss *stateStore, cfg Config, localKey []byte) error {
	rows, err := loadPrimaryRows(ctx, ss.db, localKey)
	if err != nil {
		return err
	}
	finalRecords := make(map[string]syncRecord, len(rows))
	for key, row := range rows {
		if row.Deleted {
			continue
		}
		finalRecords[key] = syncRecord{Collection: row.Collection, RecordID: row.RecordID, Data: row.Data}
	}
	state, err := stateFromRecordsScope(finalRecords, m.now().UTC(), cfg.Scope, cfg.IncludeCredentials)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrIntegrity, err)
	}
	if err := m.provider.ApplyState(ctx, state, cfg.IncludeCredentials, cfg.Scope); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return fmt.Errorf("%w: %v", ErrApplyFailed, err)
	}
	return nil
}

func (m *Manager) gcNeedsNewGeneration(ctx context.Context, remote syncRemote, active []gcActiveMember, local gcLocalState, committed gcManifest) (bool, error) {
	if !gcActiveEqual(active, committed.Active) {
		return true, nil
	}
	listing, err := remote.List(ctx)
	if err != nil {
		return false, err
	}
	cutNow := gcComputeCut(active, listing, local.Floor)
	for _, member := range active {
		if cutNow[member.DeviceID] > local.Floor[member.DeviceID] {
			return true, nil
		}
	}
	for origin, seq := range local.Floor {
		if cutNow[origin] < seq {
			return false, ErrRollbackDetected
		}
	}
	now := m.now().UTC()
	for _, tomb := range committed.Tombstones {

		if _, tracked := local.Tombstones[tomb.RecordHash+":"+tomb.VVDigest]; !tracked {
			continue
		}
		firstSeen, err := gcParseTimestamp(tomb.FirstSeenAt)
		if err != nil {
			return false, err
		}
		if m.gcTombstoneRetention <= 0 || !now.Before(firstSeen.Add(m.gcTombstoneRetention)) {
			return true, nil
		}
	}
	return false, nil
}

func gcCompatibleManifests(state *gcRemoteState, generation uint64, prevDigest, leaderID, epochID string, active []gcActiveMember) ([]gcManifest, error) {
	byCheckpoint := state.manifests[generation]
	if len(byCheckpoint) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(byCheckpoint))
	for id := range byCheckpoint {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]gcManifest, 0, len(ids))
	for _, id := range ids {
		manifest := byCheckpoint[id]
		if manifest.PrevDigest != prevDigest || manifest.Leader != leaderID || manifest.Epoch != epochID {
			continue
		}
		if !gcActiveEqual(manifest.Active, active) {
			continue
		}
		out = append(out, manifest)
	}
	if len(out) > 1 {
		return nil, ErrIntegrity
	}
	return out, nil
}

const gcBranchMaxObjectBytes = 4 << 20

var _ = backup.MaxGistObjectBytes
