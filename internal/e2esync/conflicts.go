package e2esync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"
)

func (m *Manager) ListConflicts(ctx context.Context) ([]ConflictInfo, error) {
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrInvalidInput
	}
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return nil, err
	}
	if !exists {
		return []ConflictInfo{}, nil
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !configured {
		return []ConflictInfo{}, nil
	}
	selection, err := resolveSyncScope(cfg.Scope, cfg.IncludeCredentials)
	if err != nil {
		return nil, ErrIntegrity
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return nil, err
	}
	defer clear(localKey)
	devices, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return nil, err
	}

	cursor, err := ss.db.QueryContext(ctx, `SELECT c.id, c.record_key, c.collection, c.record_id, c.payload, c.hlc, c.vv, c.origin, c.op_seq, c.created_at, r.vv
		FROM conflicts c LEFT JOIN records r ON r.record_key = c.record_key
		ORDER BY c.created_at DESC, c.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("read sync conflicts: %w", err)
	}
	items := make([]ConflictInfo, 0)
	for cursor.Next() {
		var id, recordKeyValue, collection, recordID, vvText, origin, opSeq, createdAt string
		var payload []byte
		var hlc uint64
		var primaryVVText sql.NullString
		if err := cursor.Scan(&id, &recordKeyValue, &collection, &recordID, &payload, &hlc, &vvText, &origin, &opSeq, &createdAt, &primaryVVText); err != nil {
			cursor.Close()
			return nil, fmt.Errorf("scan sync conflict: %w", err)
		}
		if !validCollection(collection) {
			cursor.Close()
			return nil, ErrIntegrity
		}

		if !selection.hasCollection(collection) {
			continue
		}
		if !validRecordID(recordID) || recordKeyValue != recordKey(collection, recordID) || !isValidDeviceID(origin) || hlc == 0 {
			cursor.Close()
			return nil, ErrIntegrity
		}
		seq, err := strconv.ParseUint(opSeq, 10, 64)
		if err != nil || seq == 0 || id != conflictIdentifier(recordKeyValue, origin, seq) {
			cursor.Close()
			return nil, ErrIntegrity
		}
		conflictVV, err := unmarshalVV(vvText)
		if err != nil {
			cursor.Close()
			return nil, err
		}
		if primaryVVText.Valid {
			primaryVV, err := unmarshalVV(primaryVVText.String)
			if err != nil {
				cursor.Close()
				return nil, ErrIntegrity
			}
			if vvDominates(primaryVV, conflictVV) {
				continue
			}
		}
		plain, err := openLocal(localKey, conflictAAD(id), payload)
		if err != nil {
			cursor.Close()
			return nil, ErrIntegrity
		}
		data, err := canonicalRecordJSON(plain)
		if err != nil {
			cursor.Close()
			return nil, ErrIntegrity
		}
		name := ""
		if row, ok := devices[origin]; ok {
			name = row.effectiveName()
		}
		items = append(items, ConflictInfo{
			ID:         id,
			Collection: collection,
			Label:      recordLabel(collection, data),
			DeviceID:   origin,
			DeviceName: name,
			At:         recordTime(createdAt),
		})
	}
	if err := cursor.Err(); err != nil {
		cursor.Close()
		return nil, fmt.Errorf("iterate sync conflicts: %w", err)
	}
	cursor.Close()
	return items, nil
}

func (m *Manager) ResolveConflict(ctx context.Context, conflictID string, keep bool) error {
	if ctx == nil || conflictID == "" || len(conflictID) > 128 {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return ErrInvalidInput
	}
	if err := m.waitForOperation(ctx); err != nil {
		return err
	}
	defer m.opMu.Unlock()
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrConflictNotFound
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return err
	}
	if !configured {
		return ErrNotEnabled
	}
	localKey, err := m.syncLocalKey(ctx)
	if err != nil {
		return err
	}
	defer clear(localKey)
	selection, err := resolveSyncScope(cfg.Scope, cfg.IncludeCredentials)
	if err != nil {
		return ErrIntegrity
	}

	var conflictCollection string
	err = ss.db.QueryRowContext(ctx, `SELECT collection FROM conflicts WHERE id = ?`, conflictID).Scan(&conflictCollection)
	if errors.Is(err, sql.ErrNoRows) {

		if !keep {
			return ErrConflictNotFound
		}
	} else if err != nil {
		return fmt.Errorf("read sync conflict: %w", err)
	} else if !validCollection(conflictCollection) {
		return ErrIntegrity
	} else if !selection.hasCollection(conflictCollection) {
		return ErrInvalidInput
	}

	if !keep {
		var conflictVersion string
		var primaryVersion sql.NullString
		err := ss.db.QueryRowContext(ctx, `SELECT c.vv, r.vv FROM conflicts c
			LEFT JOIN records r ON r.record_key = c.record_key WHERE c.id = ?`, conflictID).
			Scan(&conflictVersion, &primaryVersion)
		if err != nil {
			return err
		}
		if primaryVersion.Valid {
			cv, err := unmarshalVV(conflictVersion)
			if err != nil {
				return err
			}
			pv, err := unmarshalVV(primaryVersion.String)
			if err != nil {
				return err
			}
			if vvDominates(pv, cv) {
				_, err := ss.db.ExecContext(ctx, `DELETE FROM conflicts WHERE id = ?`, conflictID)
				return err
			}
		}
	}

	remote, _, err := m.enrolledRemote(ctx, cfg)
	if err != nil {
		return err
	}
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil {
		return err
	}
	if !ok {
		return ErrIntegrity
	}
	keyring, err := m.loadKeyring(localKey)
	if err != nil {
		return err
	}
	defer clearKeyringCopy(keyring)
	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return err
	}
	if selfRevoked {
		return ErrDeviceRevoked
	}
	epochID := currentEpochID(keyring)
	if epochID == "" {
		return ErrIntegrity
	}
	epochKey, ok := keyring[epochID]
	if !ok || len(epochKey) != 32 {
		return ErrIntegrity
	}
	now := m.now().UTC()
	nowMillis := uint64(now.UnixMilli())
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin conflict resolution: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var conflict conflictRow
	var payload []byte
	var vvText, opSeqText string
	var hlc uint64
	err = tx.QueryRowContext(ctx, `SELECT id, record_key, collection, record_id, payload, hlc, vv, origin, op_seq, created_at FROM conflicts WHERE id = ?`, conflictID).
		Scan(&conflict.ID, &conflict.RecordKey, &conflict.Collection, &conflict.RecordID, &payload, &hlc, &vvText, &conflict.Origin, &opSeqText, &conflict.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflictNotFound
	}
	if err != nil {
		return fmt.Errorf("read sync conflict: %w", err)
	}
	opSeq, err := strconv.ParseUint(opSeqText, 10, 64)
	if err != nil || opSeq == 0 || conflict.ID != conflictIdentifier(conflict.RecordKey, conflict.Origin, opSeq) {
		return ErrIntegrity
	}
	if !validCollection(conflict.Collection) || !validRecordID(conflict.RecordID) || conflict.RecordKey != recordKey(conflict.Collection, conflict.RecordID) {
		return ErrIntegrity
	}
	if !selection.hasCollection(conflict.Collection) {
		return ErrInvalidInput
	}
	conflict.VV, err = unmarshalVV(vvText)
	if err != nil {
		return err
	}
	conflict.HLC = hlc
	conflict.OpSeq = opSeq
	plain, err := openLocal(localKey, conflictAAD(conflict.ID), payload)
	if err != nil {
		return ErrIntegrity
	}
	data, err := canonicalRecordJSON(plain)
	if err != nil {
		return ErrIntegrity
	}

	rows, err := loadPrimaryRows(ctx, tx, localKey)
	if err != nil {
		return err
	}
	nextSeq, err := nextSequence(ctx, tx)
	if err != nil {
		return err
	}
	lastHCL, err := lastHLC(ctx, tx)
	if err != nil {
		return err
	}
	primary, hasPrimary := rows[conflict.RecordKey]

	if hasPrimary && primary != nil && vvDominates(primary.VV, conflict.VV) {
		return ErrConflictNotFound
	}
	captured, err := m.captureCanonical(ctx, cfg.IncludeCredentials, cfg.Scope)
	if err != nil {
		return err
	}
	localRecord, localPresent := captured[conflict.RecordKey]
	deleted := false
	if keep {

		if localPresent != (hasPrimary && !primary.Deleted) ||
			(localPresent && !equalSyncRecordData(conflict.Collection, localRecord.Data, primary.Data)) {
			m.NotifyChange()
			return ErrLocalChanged
		}
	} else {

		data = localRecord.Data
		deleted = !localPresent
	}
	baseSeen := map[string]uint64{}
	if hasPrimary {
		baseSeen = vvUnion(primary.SeenVV, primary.VV)
	}
	baseSeen = vvUnion(baseSeen, conflict.VV)
	vv := incrementVV(baseSeen, identity.DeviceID)
	hlc = lastHCL + 1
	if nowMillis > hlc {
		hlc = nowMillis
	}
	seq := nextSeq
	nextSeq++
	op, err := sealOp(opRecord{
		Format:  opFormat,
		Epoch:   epochID,
		Origin:  identity.DeviceID,
		Seq:     seq,
		Record:  recordHash(conflict.Collection, conflict.RecordID),
		HLC:     hlc,
		Version: vv,
		Deleted: deleted,
	}, epochKey, opPlaintext{Version: 1, Collection: conflict.Collection, RecordID: conflict.RecordID, Data: data})
	if err != nil {
		return err
	}
	rawOp, err := json.Marshal(op)
	if err != nil {
		return fmt.Errorf("encode conflict resolution: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO outbox(seq, remote_key, op_json) VALUES(?,?,?)`, seq, opObjectKey(identity.DeviceID, seq), rawOp); err != nil {
		return fmt.Errorf("enqueue conflict resolution: %w", err)
	}
	resolved := &primaryRow{
		Key:        conflict.RecordKey,
		Collection: conflict.Collection,
		RecordID:   conflict.RecordID,
		Data:       data,
		Deleted:    deleted,
		HLC:        hlc,
		VV:         vv,
		SeenVV:     cloneVV(vv),
		Origin:     identity.DeviceID,
		OpSeq:      seq,
	}
	rows[conflict.RecordKey] = resolved

	finalRecords := make(map[string]syncRecord, len(captured)+1)
	for key, record := range captured {
		finalRecords[key] = record
	}
	if resolved.Deleted {
		delete(finalRecords, resolved.Key)
	} else {
		finalRecords[resolved.Key] = syncRecord{Collection: resolved.Collection, RecordID: resolved.RecordID, Data: resolved.Data}
	}
	finalScoped := filterSyncRecords(finalRecords, selection)
	if !equalRecordMaps(captured, finalScoped) {
		state, err := stateFromRecordsScope(finalRecords, now, cfg.Scope, cfg.IncludeCredentials)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrApplyFailed, err)
		}
		if err := m.applyIfUnchanged(ctx, state, cfg.IncludeCredentials, cfg.Scope, captured); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrLocalChanged) {
				return err
			}
			return fmt.Errorf("%w: %v", ErrApplyFailed, err)
		}
	}
	var sealed []byte
	if !resolved.Deleted {
		sealed, err = sealLocal(localKey, localRecordAAD(resolved.Key), resolved.Data)
		if err != nil {
			return err
		}
	}
	vvJSON, err := marshalVV(resolved.VV)
	if err != nil {
		return err
	}
	seenJSON, err := marshalVV(resolved.SeenVV)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO records(record_key, collection, record_id, payload, deleted, hlc, vv, seen_vv, origin, op_seq, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(record_key) DO UPDATE SET collection=excluded.collection, record_id=excluded.record_id, payload=excluded.payload, deleted=excluded.deleted, hlc=excluded.hlc, vv=excluded.vv, seen_vv=excluded.seen_vv, origin=excluded.origin, op_seq=excluded.op_seq, updated_at=excluded.updated_at`,
		resolved.Key, resolved.Collection, resolved.RecordID, sealed, boolInt(resolved.Deleted), resolved.HLC, vvJSON, seenJSON, resolved.Origin, resolved.OpSeq, now.Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("persist conflict resolution: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM conflicts WHERE record_key = ?`, conflict.RecordKey); err != nil {
		return fmt.Errorf("clear resolved conflicts: %w", err)
	}
	if err := ss.setMetaTx(ctx, tx, nextSeqMetaKey, strconv.FormatUint(nextSeq, 10)); err != nil {
		return err
	}
	if err := ss.setMetaTx(ctx, tx, lastHLCMetaKey, strconv.FormatUint(hlc, 10)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit conflict resolution: %w", err)
	}
	m.NotifyChange()
	return nil
}

func (m *Manager) syncLocalKey(ctx context.Context) ([]byte, error) {
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return nil, err
	}
	return localKey, nil
}

func (m *Manager) fetchRemoteOps(ctx context.Context, ss *stateStore, remote syncRemote, listing *remoteListing, devices map[string]deviceRow, keyring map[string][]byte, selfID string, floor map[string]uint64) ([]remoteOp, int, error) {
	cursors, err := loadCursors(ctx, ss.db)
	if err != nil {
		return nil, 0, err
	}
	var ownPushed uint64
	if raw, ok, err := ss.getMeta(ctx, ownPushedMetaKey); err != nil {
		return nil, 0, err
	} else if ok && raw != "" {
		ownPushed, err = strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return nil, 0, ErrIntegrity
		}
	}
	ownOps := listing.Index.ops[selfID]
	ownMax := uint64(0)
	for seq := range ownOps {
		if seq > ownMax {
			ownMax = seq
		}
	}
	ownFloor := floor[selfID]
	if ownPushed < ownFloor {
		return nil, 0, ErrRollbackDetected
	}

	if ownMax < ownPushed && ownPushed > ownFloor {
		return nil, 0, ErrRollbackDetected
	}
	for seq := ownFloor + 1; seq <= ownPushed; seq++ {
		if _, ok := ownOps[seq]; !ok {
			return nil, 0, ErrRollbackDetected
		}
	}

	origins := make(map[string]struct{})
	for origin := range listing.Index.ops {
		origins[origin] = struct{}{}
	}
	for origin := range cursors {
		origins[origin] = struct{}{}
	}
	ordered := make([]string, 0, len(origins))
	for origin := range origins {
		ordered = append(ordered, origin)
	}
	sort.Strings(ordered)
	result := make([]remoteOp, 0)
	for _, origin := range ordered {
		if origin == selfID {
			continue
		}
		row, trusted := devices[origin]
		if !trusted || row.Revoked {
			continue
		}
		seqMap := listing.Index.ops[origin]
		lastSeq := cursors[origin]
		maxSeq := uint64(0)
		for seq := range seqMap {
			if seq > maxSeq {
				maxSeq = seq
			}
		}
		originFloor := floor[origin]
		if originFloor > lastSeq {

			return nil, 0, ErrRollbackDetected
		}
		if maxSeq < lastSeq && lastSeq > originFloor {

			return nil, 0, ErrRollbackDetected
		}
		firstNext := lastSeq + 1
		if firstNext <= originFloor {
			firstNext = originFloor + 1
		}
		for seq := firstNext; seq <= maxSeq; seq++ {
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			key, ok := seqMap[seq]
			if !ok {
				return nil, 0, ErrIntegrity
			}
			var op opRecord
			found, err := readRemoteJSON(ctx, remote, listing, key, &op)
			if err != nil {
				return nil, 0, err
			}
			if !found {
				return nil, 0, ErrIntegrity
			}
			if err := validateOpShape(op, origin, seq); err != nil {
				return nil, 0, err
			}
			plain, err := decryptOp(op, keyring)
			if err != nil {
				return nil, 0, err
			}
			var data []byte
			if !op.Deleted {
				canonical, err := canonicalRecordJSON(plain.Data)
				if err != nil {
					return nil, 0, ErrIntegrity
				}
				data = canonical
			}
			result = append(result, remoteOp{Op: op, Plain: plain, Data: data, Collection: plain.Collection, RecordID: plain.RecordID})
		}
	}
	return result, len(result), nil
}

func loadCursors(ctx context.Context, q dbtx) (map[string]uint64, error) {
	cursor, err := q.QueryContext(ctx, `SELECT origin, last_seq FROM cursors`)
	if err != nil {
		return nil, fmt.Errorf("read sync cursors: %w", err)
	}
	defer cursor.Close()
	cursors := make(map[string]uint64)
	for cursor.Next() {
		var origin string
		var seq uint64
		if err := cursor.Scan(&origin, &seq); err != nil {
			return nil, fmt.Errorf("scan sync cursor: %w", err)
		}
		if !isValidDeviceID(origin) || seq == 0 {
			return nil, ErrIntegrity
		}
		cursors[origin] = seq
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate sync cursors: %w", err)
	}
	return cursors, nil
}
