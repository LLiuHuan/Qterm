package e2esync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"changeme/internal/backup"
)

type gcRemoteState struct {
	keys        []string
	commits     map[uint64]gcCommit
	commitRaw   map[uint64][]byte
	manifests   map[uint64]map[string]gcManifest
	manifestRaw map[uint64]map[string][]byte
	attests     map[uint64]map[string]gcAttestation
	attestRaw   map[uint64]map[string][]byte
	chunkKeys   map[uint64]map[string]map[int]string
}

func gcReadObject(ctx context.Context, store backup.Store, key string, limit int) ([]byte, bool, error) {
	raw, err := store.Get(ctx, key)
	if err != nil {
		if errors.Is(err, backup.ErrObjectNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if limit > 0 && len(raw) > limit {
		return nil, false, ErrIntegrity
	}
	return raw, true, nil
}

func gcDecodeManifestLeader(raw []byte) (string, bool) {
	var shape struct {
		Leader string `json:"leader"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil || !isValidDeviceID(shape.Leader) {
		return "", false
	}
	return shape.Leader, true
}

func gcDecodeCommitLeader(raw []byte) (string, bool) {
	var shape struct {
		Leader string `json:"leader"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil || !isValidDeviceID(shape.Leader) {
		return "", false
	}
	return shape.Leader, true
}

func gcLoadRemoteState(ctx context.Context, store backup.Store, rows map[string]deviceRow) (*gcRemoteState, error) {
	state := &gcRemoteState{
		commits:     map[uint64]gcCommit{},
		commitRaw:   map[uint64][]byte{},
		manifests:   map[uint64]map[string]gcManifest{},
		manifestRaw: map[uint64]map[string][]byte{},
		attests:     map[uint64]map[string]gcAttestation{},
		attestRaw:   map[uint64]map[string][]byte{},
		chunkKeys:   map[uint64]map[string]map[int]string{},
	}

	infos, err := store.List(ctx, "")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(infos))
	for _, info := range infos {
		if strings.HasPrefix(info.Key, gcPrefix) {
			keys = append(keys, info.Key)
		}
	}
	sort.Strings(keys)
	state.keys = keys
	for _, key := range keys {
		switch {
		case strings.HasPrefix(key, gcPrefix+"attest-"):
			gen, deviceID, ok := parseGCAttestKey(key)
			if !ok {
				return nil, ErrIntegrity
			}
			raw, found, err := gcReadObject(ctx, store, key, gcMaxAttestBytes)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			if _, known := rows[deviceID]; !known {

				continue
			}
			attest, err := gcDecodeAttestation(raw, rows)
			if err != nil {
				return nil, err
			}
			if attest.Generation != gen || attest.DeviceID != deviceID {
				return nil, ErrIntegrity
			}
			if state.attests[gen] == nil {
				state.attests[gen] = map[string]gcAttestation{}
				state.attestRaw[gen] = map[string][]byte{}
			}
			if _, dup := state.attests[gen][deviceID]; dup {
				return nil, ErrIntegrity
			}
			state.attests[gen][deviceID] = attest
			state.attestRaw[gen][deviceID] = raw
		case strings.HasPrefix(key, gcPrefix+"manifest-"):
			gen, checkpointID, ok := parseGCManifestKey(key)
			if !ok {
				return nil, ErrIntegrity
			}
			raw, found, err := gcReadObject(ctx, store, key, gcMaxManifestBytes)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			if leader, ok := gcDecodeManifestLeader(raw); !ok {
				return nil, ErrIntegrity
			} else if _, known := rows[leader]; !known {
				continue
			}
			manifest, err := gcDecodeManifest(raw, rows)
			if err != nil {
				return nil, err
			}
			if manifest.Generation != gen || manifest.CheckpointID != checkpointID {
				return nil, ErrIntegrity
			}
			if state.manifests[gen] == nil {
				state.manifests[gen] = map[string]gcManifest{}
				state.manifestRaw[gen] = map[string][]byte{}
			}
			if _, dup := state.manifests[gen][checkpointID]; dup {
				return nil, ErrIntegrity
			}
			state.manifests[gen][checkpointID] = manifest
			state.manifestRaw[gen][checkpointID] = raw
		case strings.HasPrefix(key, gcPrefix+"chunk-"):
			gen, checkpointID, index, ok := parseGCChunkKey(key)
			if !ok {
				return nil, ErrIntegrity
			}
			if state.chunkKeys[gen] == nil {
				state.chunkKeys[gen] = map[string]map[int]string{}
			}
			if state.chunkKeys[gen][checkpointID] == nil {
				state.chunkKeys[gen][checkpointID] = map[int]string{}
			}
			if _, dup := state.chunkKeys[gen][checkpointID][index]; dup {
				return nil, ErrIntegrity
			}
			state.chunkKeys[gen][checkpointID][index] = key
		case strings.HasPrefix(key, gcPrefix+"commit-"):
			gen, ok := parseGCCommitKey(key)
			if !ok {
				return nil, ErrIntegrity
			}
			raw, found, err := gcReadObject(ctx, store, key, gcMaxCommitBytes)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			if leader, ok := gcDecodeCommitLeader(raw); !ok {
				return nil, ErrIntegrity
			} else if _, known := rows[leader]; !known {
				continue
			}
			commit, err := gcDecodeCommit(raw, rows)
			if err != nil {
				return nil, err
			}
			if commit.Generation != gen {
				return nil, ErrIntegrity
			}
			if _, dup := state.commits[gen]; dup {
				return nil, ErrIntegrity
			}
			state.commits[gen] = commit
			state.commitRaw[gen] = raw
		default:
			return nil, ErrIntegrity
		}
	}
	return state, nil
}

func gcHighestCommitted(state *gcRemoteState) uint64 {
	var highest uint64
	for gen := range state.commits {
		if gen > highest {
			highest = gen
		}
	}
	return highest
}

func gcLoadLocalApplied(ctx context.Context, q dbtx, selfID string) (map[string]uint64, uint64, error) {
	applied := map[string]uint64{}
	cursors, err := loadCursors(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	for origin, seq := range cursors {
		applied[origin] = seq
	}
	var ownPushed uint64
	var raw string
	err = q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, ownPushedMetaKey).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, 0, fmt.Errorf("read own pushed sequence: %w", err)
	}
	if err == nil {
		parsed, err := strconvParseSeq(raw)
		if err != nil {
			return nil, 0, ErrIntegrity
		}
		ownPushed = parsed
	}
	applied[selfID] = ownPushed
	return applied, ownPushed, nil
}

func strconvParseSeq(raw string) (uint64, error) {
	if raw == "" || len(raw) > 20 {
		return 0, ErrIntegrity
	}
	var value uint64
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch < '0' || ch > '9' {
			return 0, ErrIntegrity
		}
		next := value*10 + uint64(ch-'0')
		if next < value || next >= gcSeqLimit {
			return 0, ErrIntegrity
		}
		value = next
	}
	return value, nil
}

func gcAppliedCoversFloor(applied, floor map[string]uint64) bool {
	for origin, seq := range floor {
		if seq == 0 {
			continue
		}
		if applied[origin] < seq {
			return false
		}
	}
	return true
}

func gcLocalStateIsZero(state gcLocalState) bool {
	return state.Generation == 0 && len(state.Floor) == 0 && !state.Bootstrap && state.AttestCounter == 0 && state.AttestDigest == ""
}

func (m *Manager) gcManifestForCommit(state *gcRemoteState, commit gcCommit, rows map[string]deviceRow) (gcManifest, []byte, error) {
	byCheckpoint := state.manifests[commit.Generation]
	if byCheckpoint == nil {
		return gcManifest{}, nil, ErrRollbackDetected
	}
	manifest, ok := byCheckpoint[commit.CheckpointID]
	if !ok {
		return gcManifest{}, nil, ErrRollbackDetected
	}
	raw := state.manifestRaw[commit.Generation][commit.CheckpointID]
	if len(raw) == 0 || gcHashHex(raw) != commit.ManifestDigest {
		return gcManifest{}, nil, ErrIntegrity
	}
	if manifest.Generation != commit.Generation || manifest.CheckpointID != commit.CheckpointID ||
		manifest.Leader != commit.Leader || manifest.Epoch != commit.Epoch || manifest.PrevDigest != commit.PrevDigest ||
		!gcSeqMapsEqual(manifest.Cut, commit.Floor) {
		return gcManifest{}, nil, ErrIntegrity
	}

	chunks := state.chunkKeys[commit.Generation][commit.CheckpointID]
	if len(chunks) < len(manifest.Chunks) {
		return gcManifest{}, nil, ErrRollbackDetected
	}
	for _, desc := range manifest.Chunks {
		if _, ok := chunks[desc.Index]; !ok {
			return gcManifest{}, nil, ErrRollbackDetected
		}
	}
	commitTime, err := gcParseTimestamp(commit.CreatedAt)
	if err != nil {
		return gcManifest{}, nil, err
	}
	tombstones := make(map[string]gcManifestTombstone, len(manifest.Tombstones))
	for _, tomb := range manifest.Tombstones {
		tombstones[tomb.RecordHash+":"+tomb.VVDigest] = tomb
	}
	for _, ref := range commit.PruneTombstones {
		tomb, ok := tombstones[gcTombstoneKey(ref)]
		if !ok {
			return gcManifest{}, nil, ErrIntegrity
		}
		firstSeen, err := gcParseTimestamp(tomb.FirstSeenAt)
		if err != nil {
			return gcManifest{}, nil, err
		}
		if m.gcTombstoneRetention > 0 && commitTime.Before(firstSeen.Add(m.gcTombstoneRetention)) {
			return gcManifest{}, nil, ErrIntegrity
		}
	}

	if err := gcValidateCommitConsensus(state, commit, manifest, rows, commitTime); err != nil {
		return gcManifest{}, nil, err
	}
	return manifest, raw, nil
}

func gcValidateCommitConsensus(state *gcRemoteState, commit gcCommit, manifest gcManifest, rows map[string]deviceRow, commitTime time.Time) error {
	if rows == nil || len(manifest.Active) == 0 || manifest.Leader != manifest.Active[0].DeviceID {
		return ErrIntegrity
	}
	manifestTime, err := gcParseTimestamp(manifest.CreatedAt)
	if err != nil || commitTime.Before(manifestTime) {
		return ErrIntegrity
	}
	prevFloor := map[string]uint64{}
	if commit.Generation > 1 {
		prev, ok := state.commits[commit.Generation-1]
		prevRaw := state.commitRaw[commit.Generation-1]
		if !ok || len(prevRaw) == 0 || commit.PrevDigest != gcHashHex(prevRaw) || manifest.PrevDigest != commit.PrevDigest {
			return ErrIntegrity
		}
		prevTime, err := gcParseTimestamp(prev.CreatedAt)
		if err != nil || commitTime.Before(prevTime) || manifestTime.Before(prevTime) {
			return ErrIntegrity
		}
		prevFloor = prev.Floor
	} else if commit.PrevDigest != "" || manifest.PrevDigest != "" {
		return ErrIntegrity
	}
	activeSet := make(map[string]struct{}, len(manifest.Active))
	for i, member := range manifest.Active {
		if !isValidDeviceID(member.DeviceID) {
			return ErrIntegrity
		}
		if i > 0 && manifest.Active[i-1].DeviceID >= member.DeviceID {
			return ErrIntegrity
		}
		row, ok := rows[member.DeviceID]
		if !ok || gcDeviceDigest(row) != member.DeviceDigest {
			return ErrIntegrity
		}
		activeSet[member.DeviceID] = struct{}{}
		att, ok := state.attests[commit.Generation][member.DeviceID]
		if !ok || att.Generation != commit.Generation || att.DeviceID != member.DeviceID ||
			att.AckCheckpoint != manifest.CheckpointID || att.OwnAllocated != att.OwnPushed ||
			att.Applied[member.DeviceID] != att.OwnAllocated || !gcAppliedCoversFloor(att.Applied, manifest.Cut) {
			return ErrIntegrity
		}

		if len(commit.PruneTombstones) > 0 && att.OwnAllocated > manifest.Cut[member.DeviceID] {
			return ErrIntegrity
		}
	}
	for id, row := range rows {
		if row.Revoked {
			continue
		}
		createdAt, err := gcParseTimestamp(row.CreatedAt)
		if err != nil {
			return ErrIntegrity
		}
		if createdAt.Before(commitTime) {
			if _, ok := activeSet[id]; !ok {
				return ErrIntegrity
			}
		}
	}
	if !gcFloorAtLeast(commit.Floor, prevFloor) {
		return ErrIntegrity
	}
	for origin, seq := range commit.Floor {
		if !isValidDeviceID(origin) || seq == 0 {
			return ErrIntegrity
		}
		if _, active := activeSet[origin]; active {
			continue
		}
		if prevFloor[origin] != seq {
			return ErrIntegrity
		}
	}
	return nil
}

func gcPruneTombstoneRowsTx(ctx context.Context, tx *sql.Tx, prune []gcTombstoneRef) (map[string]struct{}, error) {
	removed := map[string]struct{}{}
	if len(prune) == 0 {
		return removed, nil
	}
	want := make(map[string]struct{}, len(prune))
	for _, ref := range prune {
		want[gcTombstoneKey(ref)] = struct{}{}
	}
	rows, err := tx.QueryContext(ctx, `SELECT record_key, collection, record_id, vv FROM records WHERE deleted = 1`)
	if err != nil {
		return nil, fmt.Errorf("load gc tombstones: %w", err)
	}
	type victim struct {
		key string
		ref gcTombstoneRef
	}
	victims := []victim{}
	for rows.Next() {
		var key, collection, recordID, vvText string
		if err := rows.Scan(&key, &collection, &recordID, &vvText); err != nil {
			rows.Close()
			return nil, ErrIntegrity
		}
		vv, err := unmarshalVV(vvText)
		if err != nil {
			rows.Close()
			return nil, ErrIntegrity
		}
		ref, err := gcTombstoneRefFor(collection, recordID, vv)
		if err != nil {
			rows.Close()
			return nil, err
		}

		if key != recordKey(collection, recordID) {
			rows.Close()
			return nil, ErrIntegrity
		}
		if _, ok := want[gcTombstoneKey(ref)]; ok {
			victims = append(victims, victim{key: key, ref: ref})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, item := range victims {
		if _, err := tx.ExecContext(ctx, `DELETE FROM conflicts WHERE record_key = ?`, item.key); err != nil {
			return nil, fmt.Errorf("delete pruned gc conflicts: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM records WHERE record_key = ? AND deleted = 1`, item.key); err != nil {
			return nil, fmt.Errorf("delete pruned gc tombstone: %w", err)
		}
		removed[gcTombstoneKey(item.ref)] = struct{}{}
	}
	return removed, nil
}

func gcMergeLocalTombstones(local map[string]string, manifest []gcManifestTombstone, pruned map[string]struct{}) (map[string]string, error) {
	merged := make(map[string]string, len(local)+len(manifest))
	for key, value := range local {
		merged[key] = value
	}
	for _, tomb := range manifest {
		key := tomb.RecordHash + ":" + tomb.VVDigest
		firstSeen, err := gcParseTimestamp(tomb.FirstSeenAt)
		if err != nil {
			return nil, err
		}
		normalized := firstSeen.Format(time.RFC3339Nano)
		existing, ok := merged[key]
		if !ok {
			merged[key] = normalized
			continue
		}
		existingTime, err := gcParseTimestamp(existing)
		if err != nil {
			return nil, err
		}
		if firstSeen.Before(existingTime) {
			merged[key] = normalized
		}
	}
	for key := range pruned {
		delete(merged, key)
	}
	return merged, nil
}

func gcCheckSnapshotTombstones(snapshot gcSnapshot, manifest gcManifest) (map[string]string, error) {
	declared := make(map[string]string, len(manifest.Tombstones))
	for _, tomb := range manifest.Tombstones {
		if _, err := gcParseTimestamp(tomb.FirstSeenAt); err != nil {
			return nil, err
		}
		declared[tomb.RecordHash+":"+tomb.VVDigest] = tomb.FirstSeenAt
	}
	actual := map[string]struct{}{}
	for _, rec := range snapshot.Records {
		if !rec.Deleted {
			continue
		}
		ref, err := gcTombstoneRefFor(rec.Collection, rec.RecordID, rec.VV)
		if err != nil {
			return nil, err
		}
		key := gcTombstoneKey(ref)
		if _, ok := declared[key]; !ok {
			return nil, ErrIntegrity
		}
		actual[key] = struct{}{}
	}
	if len(actual) != len(declared) {
		return nil, ErrIntegrity
	}
	return declared, nil
}

func gcValidateSnapshot(snapshot gcSnapshot) (gcSnapshot, map[string]string, error) {
	if snapshot.Format != gcSnapshotFormat || snapshot.Records == nil {
		return gcSnapshot{}, nil, ErrIntegrity
	}
	if len(snapshot.Records) > 2_000_000 {
		return gcSnapshot{}, nil, ErrIntegrity
	}
	hashes := make(map[string]string, len(snapshot.Records))
	seenKeys := map[string]struct{}{}
	out := gcSnapshot{Format: gcSnapshotFormat, Records: make([]gcSnapshotRecord, 0, len(snapshot.Records))}
	for _, rec := range snapshot.Records {
		if !validCollection(rec.Collection) || !validRecordID(rec.RecordID) || rec.HLC == 0 || rec.OpSeq == 0 ||
			!isValidDeviceID(rec.Origin) {
			return gcSnapshot{}, nil, ErrIntegrity
		}
		key := recordKey(rec.Collection, rec.RecordID)
		if _, dup := seenKeys[key]; dup {
			return gcSnapshot{}, nil, ErrIntegrity
		}
		seenKeys[key] = struct{}{}
		if _, err := gcVVText(rec.VV); err != nil {
			return gcSnapshot{}, nil, ErrIntegrity
		}
		if _, err := gcVVText(rec.SeenVV); err != nil {

			return gcSnapshot{}, nil, ErrIntegrity
		}
		if rec.Deleted {
			if len(rec.Data) != 0 {
				return gcSnapshot{}, nil, ErrIntegrity
			}
			rec.Data = nil
		} else {
			if len(rec.Data) == 0 || len(rec.Data) > MaxRecordBytes+1<<20 {
				return gcSnapshot{}, nil, ErrIntegrity
			}
			canonical, err := canonicalRecordJSON(rec.Data)
			if err != nil {
				return gcSnapshot{}, nil, ErrIntegrity
			}
			rec.Data = append(json.RawMessage(nil), canonical...)
		}
		hashes[key] = recordHash(rec.Collection, rec.RecordID)
		out.Records = append(out.Records, rec)
	}
	return out, hashes, nil
}

func gcResetBootstrapStateTx(ctx context.Context, tx *sql.Tx, localKey []byte, snapshot gcSnapshot, cut map[string]uint64, selfID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM conflicts`); err != nil {
		return fmt.Errorf("reset gc conflicts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM records`); err != nil {
		return fmt.Errorf("reset gc records: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cursors`); err != nil {
		return fmt.Errorf("reset gc cursors: %w", err)
	}
	for key, snapshotRec := range mapSnapshotForBootstrap(snapshot) {
		rec := snapshotRec
		key := key
		vvText, err := gcVVText(rec.VV)
		if err != nil {
			return err
		}
		seenText, err := gcVVText(rec.SeenVV)
		if err != nil {
			return err
		}
		var payload []byte
		if !rec.Deleted {
			payload, err = sealLocal(localKey, localRecordAAD(key), []byte(rec.Data))
			if err != nil {
				return ErrIntegrity
			}
		}
		deleted := 0
		if rec.Deleted {
			deleted = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO records(record_key, collection, record_id, payload, deleted, hlc, vv, seen_vv, origin, op_seq, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			key, rec.Collection, rec.RecordID, payload, deleted, rec.HLC, vvText, seenText, rec.Origin, rec.OpSeq, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("insert gc bootstrap record: %w", err)
		}
	}
	origins := make([]string, 0, len(cut))
	for origin := range cut {
		origins = append(origins, origin)
	}
	sort.Strings(origins)
	for _, origin := range origins {
		seq := cut[origin]
		if seq == 0 {
			continue
		}
		if origin == selfID {

		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO cursors(origin, last_seq) VALUES(?, ?) ON CONFLICT(origin) DO UPDATE SET last_seq = excluded.last_seq`, origin, seq); err != nil {
			return fmt.Errorf("insert gc bootstrap cursor: %w", err)
		}
	}
	return nil
}

func mapSnapshotForBootstrap(snapshot gcSnapshot) map[string]gcSnapshotRecord {
	out := make(map[string]gcSnapshotRecord, len(snapshot.Records))
	for _, rec := range snapshot.Records {
		out[recordKey(rec.Collection, rec.RecordID)] = rec
	}
	return out
}
