package e2esync

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"changeme/internal/backup"
	"changeme/internal/errno"
)

const (
	ownPushedMetaKey = "own_pushed_seq"
	conflictIDPrefix = "qterm-sync-conflict/v1\x00"
)

type primaryRow struct {
	Key        string
	Collection string
	RecordID   string
	Data       []byte
	Deleted    bool
	HLC        uint64
	VV         map[string]uint64
	SeenVV     map[string]uint64
	Origin     string
	OpSeq      uint64
}

type conflictRow struct {
	ID         string
	RecordKey  string
	Collection string
	RecordID   string
	Data       []byte
	HLC        uint64
	VV         map[string]uint64
	Origin     string
	OpSeq      uint64
	CreatedAt  string
}

type remoteOp struct {
	Op         opRecord
	Plain      opPlaintext
	Data       []byte
	Collection string
	RecordID   string
}

func (m *Manager) SyncNow(ctx context.Context) (SyncResult, error) {
	if ctx == nil {
		return SyncResult{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return SyncResult{}, ErrInvalidInput
	}
	if err := m.waitForOperation(ctx); err != nil {
		return SyncResult{}, err
	}
	defer m.opMu.Unlock()

	seq := m.changeSeqSnapshot()
	defer m.wake()
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if !exists {
		return SyncResult{}, ErrNotEnabled
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if !configured || !cfg.Enabled {
		return SyncResult{}, ErrNotEnabled
	}
	result, err := m.runSyncWithConcurrentRetry(ctx, ss, cfg)
	if err == nil {
		m.recordAutoSuccess(seq)
	}
	return result, err
}

const syncConcurrentAttempts = 4

func (m *Manager) runSyncWithConcurrentRetry(ctx context.Context, ss *stateStore, cfg Config) (result SyncResult, err error) {
	defer func() {
		if m.syncResultHook != nil && ctx.Err() == nil {
			m.syncResultHook(result, err)
		}
	}()
	for attempt := 0; attempt < syncConcurrentAttempts; attempt++ {
		result, err = m.runSync(ctx, ss, cfg)
		if err == nil || ctx.Err() != nil || (!errors.Is(err, backup.ErrTargetConcurrentUpdate) && !errors.Is(err, ErrLocalChanged)) {
			return result, err
		}
		reloaded, configured, loadErr := ss.loadConfig(ctx)
		if loadErr != nil || !configured {
			return result, err
		}
		cfg = reloaded
	}
	return result, err
}

func (m *Manager) runSync(ctx context.Context, ss *stateStore, cfg Config) (result SyncResult, err error) {
	now := m.now().UTC()
	result.SyncedAt = now
	selection, err := resolveSyncScope(cfg.Scope, cfg.IncludeCredentials)
	if err != nil {
		return result, ErrIntegrity
	}
	defer func() {
		if err == nil || errors.Is(err, context.Canceled) {
			return
		}
		code, key := syncErrorFields(err)
		attempt := m.now().UTC()
		cfg.LastAttemptAt = &attempt
		cfg.LastErrorCode = code
		cfg.LastErrorKey = key
		if saveErr := ss.saveConfig(ctx, cfg); saveErr != nil && err == nil {
			err = saveErr
		}
	}()
	remote, _, err := m.enrolledRemote(ctx, cfg)
	if err != nil {
		return result, err
	}
	_, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return result, err
	}
	defer clear(localKey)
	identity, ok, err := m.loadIdentity(localKey)
	if err != nil {
		return result, err
	}
	if !ok {
		return result, ErrIntegrity
	}
	keyring, err := m.loadKeyring(localKey)
	if err != nil {
		return result, err
	}
	defer clearKeyringCopy(keyring)
	selfID := identity.DeviceID
	selfRevoked, err := m.refreshTrustAndKeys(ctx, ss, remote, identity, localKey, keyring)
	if err != nil {
		return result, err
	}
	if selfRevoked {
		return result, ErrDeviceRevoked
	}
	deviceRows, err := ss.loadDevices(ctx, ss.db)
	if err != nil {
		return result, err
	}

	preGCLocal, err := gcLoadLocalState(ctx, ss.db)
	if err != nil {
		return result, err
	}
	gcLocal, err := m.gcBeforeSync(ctx, ss, remote, identity, keyring, deviceRows, localKey)
	if err != nil {
		return result, err
	}

	if preGCLocal.Bootstrap && preGCLocal.Generation == 0 && gcLocal.Generation > 0 && !gcLocal.Bootstrap {
		if err := m.gcApplyBootstrappedState(ctx, ss, cfg, localKey); err != nil {
			return result, err
		}
	}
	listing, err := remote.List(ctx)
	if err != nil {
		return result, err
	}
	remoteOps, pulled, err := m.fetchRemoteOps(ctx, ss, remote, listing, deviceRows, keyring, selfID, gcLocal.Floor)
	result.Pulled = pulled
	if err != nil {
		return result, err
	}
	captured, err := m.captureCanonical(ctx, cfg.IncludeCredentials, cfg.Scope)
	if err != nil {
		return result, err
	}

	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return result, fmt.Errorf("begin sync transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := loadPrimaryRows(ctx, tx, localKey)
	if err != nil {
		return result, err
	}
	epochID := currentEpochID(keyring)
	if epochID == "" {
		return result, ErrIntegrity
	}
	epochKey, ok := keyring[epochID]
	if !ok || len(epochKey) != 32 {
		return result, ErrIntegrity
	}
	nextSeq, err := nextSequence(ctx, tx)
	if err != nil {
		return result, err
	}
	nextSeqStart := nextSeq
	hlcStart, err := lastHLC(ctx, tx)
	if err != nil {
		return result, err
	}
	hlcCursor := hlcStart
	changeNow := m.now().UTC()
	nowMillis := uint64(changeNow.UnixMilli())
	if nowMillis == 0 {
		nowMillis = 1
	}
	dirty := make(map[string]bool)

	priorGroups := make(map[string]*primaryRow)
	for key, row := range rows {
		if (row.Collection == collectionGroup || row.Collection == collectionSnippetGrp) && !row.Deleted {
			priorGroups[key] = row
		}
	}

	pendingOps := make([]outboxEntry, 0)
	enqueueLocal := func(key, coll, id string, data []byte, deleted bool, seen map[string]uint64) error {
		vv := incrementVV(seen, selfID)
		if hlcCursor+1 > nowMillis {
			hlcCursor++
		} else {
			hlcCursor = nowMillis
		}
		seq := nextSeq
		nextSeq++
		op, err := sealOp(opRecord{
			Format:  opFormat,
			Epoch:   epochID,
			Origin:  selfID,
			Seq:     seq,
			Record:  recordHash(coll, id),
			HLC:     hlcCursor,
			Version: vv,
			Deleted: deleted,
		}, epochKey, opPlaintext{Version: 1, Collection: coll, RecordID: id, Data: data})
		if err != nil {
			return err
		}
		rawOp, err := json.Marshal(op)
		if err != nil {
			return fmt.Errorf("encode sync operation: %w", err)
		}
		remoteKey := opObjectKey(selfID, seq)
		pendingOps = append(pendingOps, outboxEntry{Seq: seq, Key: remoteKey, Raw: rawOp})
		rows[key] = &primaryRow{
			Key:        key,
			Collection: coll,
			RecordID:   id,
			Data:       data,
			Deleted:    deleted,
			HLC:        hlcCursor,
			VV:         vv,
			SeenVV:     cloneVV(vv),
			Origin:     selfID,
			OpSeq:      seq,
		}
		dirty[key] = true
		return nil
	}
	for _, key := range sortedSyncKeys(captured, rows) {
		row, exists := rows[key]
		record, inCapture := captured[key]
		collection := ""
		if inCapture {
			collection = record.Collection
		} else if exists {
			collection = row.Collection
		}

		if !selection.hasCollection(collection) {
			continue
		}
		changed := false
		if inCapture {
			if !exists || row.Deleted || !equalSyncRecordData(record.Collection, row.Data, record.Data) {
				changed = true
			}
		} else if exists && !row.Deleted {
			changed = true
		}
		if !changed {
			continue
		}
		var coll, id string
		var data []byte
		deleted := false
		if inCapture {
			coll, id, data = record.Collection, record.RecordID, record.Data
		} else {
			coll, id = row.Collection, row.RecordID
			deleted = true
		}
		seen := map[string]uint64{}
		if exists {
			seen = cloneVV(row.SeenVV)
		}
		if err := enqueueLocal(key, coll, id, data, deleted, seen); err != nil {
			return result, err
		}
	}

	conflicts := make([]conflictRow, 0)
	for _, remote := range remoteOps {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		incoming := &primaryRow{
			Key:        recordKey(remote.Collection, remote.RecordID),
			Collection: remote.Collection,
			RecordID:   remote.RecordID,
			Data:       remote.Data,
			Deleted:    remote.Op.Deleted,
			HLC:        remote.Op.HLC,
			VV:         cloneVV(remote.Op.Version),
			SeenVV:     cloneVV(remote.Op.Version),
			Origin:     remote.Op.Origin,
			OpSeq:      remote.Op.Seq,
		}
		if remote.Op.HLC > hlcCursor {
			hlcCursor = remote.Op.HLC
		}
		current, exists := rows[incoming.Key]
		if !exists {
			rows[incoming.Key] = incoming
			dirty[incoming.Key] = true
			continue
		}
		if current.Collection != incoming.Collection || current.RecordID != incoming.RecordID {
			return result, ErrIntegrity
		}
		if current.VV == nil || incoming.VV == nil {
			return result, ErrIntegrity
		}
		currentDominates := vvDominates(current.VV, incoming.VV)
		incomingDominates := vvDominates(incoming.VV, current.VV)
		if currentDominates && !incomingDominates {
			current.SeenVV = vvUnion(current.SeenVV, incoming.VV)
			dirty[incoming.Key] = true
			continue
		}
		if vvEqual(current.VV, incoming.VV) && current.Origin == incoming.Origin && current.OpSeq == incoming.OpSeq {
			continue
		}
		concurrent := !currentDominates && !incomingDominates
		winnerIncoming := incomingDominates || (!currentDominates && compareOrder(incoming.HLC, incoming.Origin, incoming.OpSeq, current.HLC, current.Origin, current.OpSeq) > 0)
		mergedSeen := vvUnion(vvUnion(current.SeenVV, current.VV), incoming.VV)
		winner, loser := current, incoming
		if winnerIncoming {
			winner, loser = incoming, current
		}

		if concurrent && !loser.Deleted && (winner.Deleted || !equalSyncConflictContent(winner.Collection, winner.RecordID, winner.Data, loser.Data)) {
			conflicts = append(conflicts, conflictRow{
				ID:         conflictIdentifier(winner.Key, loser.Origin, loser.OpSeq),
				RecordKey:  winner.Key,
				Collection: loser.Collection,
				RecordID:   loser.RecordID,
				Data:       loser.Data,
				HLC:        loser.HLC,
				VV:         cloneVV(loser.VV),
				Origin:     loser.Origin,
				OpSeq:      loser.OpSeq,
				CreatedAt:  changeNow.Format(time.RFC3339Nano),
			})
		}
		winnerCopy := *winner
		winnerCopy.SeenVV = mergedSeen
		rows[winner.Key] = &winnerCopy
		dirty[winner.Key] = true
	}

	for _, key := range sortedSyncKeys(nil, rows) {
		row := rows[key]
		repaired, groupKey, err := repairDeletedGroupReference(row, rows, selection)
		if err != nil {
			return result, err
		}
		if repaired == nil {
			continue
		}
		conflicted, err := hasUnresolvedRecordConflict(ctx, tx, row, conflicts)
		if err != nil {
			return result, err
		}
		if conflicted {

			prior := priorGroups[groupKey]
			deletedGroup := rows[groupKey]
			groupConflicted, err := hasUnresolvedRecordConflict(ctx, tx, deletedGroup, conflicts)
			if err != nil {
				return result, err
			}
			if prior == nil || groupConflicted {
				return result, ErrApplyFailed
			}
			if err := enqueueLocal(groupKey, prior.Collection, prior.RecordID, prior.Data, false, vvUnion(deletedGroup.SeenVV, deletedGroup.VV)); err != nil {
				return result, err
			}
			continue
		}
		if err := enqueueLocal(key, row.Collection, row.RecordID, repaired, false, vvUnion(row.SeenVV, row.VV)); err != nil {
			return result, err
		}
	}

	cycleRoots, err := groupHierarchyCycleRoots(rows, selection)
	if err != nil {
		return result, err
	}
	for _, key := range cycleRoots {
		row := rows[key]
		conflicted, err := hasUnresolvedRecordConflict(ctx, tx, row, conflicts)
		if err != nil {
			return result, err
		}
		if conflicted {
			return result, ErrApplyFailed
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(row.Data, &fields); err != nil {
			return result, ErrIntegrity
		}
		delete(fields, "parentId")
		repaired, err := json.Marshal(fields)
		if err != nil {
			return result, err
		}
		if err := enqueueLocal(key, row.Collection, row.RecordID, repaired, false, vvUnion(row.SeenVV, row.VV)); err != nil {
			return result, err
		}
	}

	if err := branchPreflightOps(listing, identity, pendingOps); err != nil {
		return result, err
	}
	for _, entry := range pendingOps {
		if _, err := tx.ExecContext(ctx, `INSERT INTO outbox(seq, remote_key, op_json) VALUES(?,?,?)`, entry.Seq, entry.Key, entry.Raw); err != nil {
			return result, fmt.Errorf("enqueue sync operation: %w", err)
		}
	}

	finalRecords := make(map[string]syncRecord, len(rows))
	for key, row := range rows {
		if row.Deleted {
			continue
		}
		finalRecords[key] = syncRecord{Collection: row.Collection, RecordID: row.RecordID, Data: row.Data}
	}
	applied := false
	finalScoped := filterSyncRecords(finalRecords, selection)
	if !equalRecordMaps(captured, finalScoped) {
		state, err := stateFromRecordsScope(finalRecords, changeNow, cfg.Scope, cfg.IncludeCredentials)
		if err != nil {
			return result, fmt.Errorf("%w: %v", ErrApplyFailed, err)
		}
		if err := m.applyIfUnchanged(ctx, state, cfg.IncludeCredentials, cfg.Scope, captured); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrLocalChanged) {
				return result, err
			}
			return result, fmt.Errorf("%w: %v", ErrApplyFailed, err)
		}
		applied = true
	}

	for _, key := range sortedDirtyKeys(dirty) {
		row := rows[key]
		var payload []byte
		if !row.Deleted {
			sealed, err := sealLocal(localKey, localRecordAAD(key), row.Data)
			if err != nil {
				return result, err
			}
			payload = sealed
		}
		vvText, err := marshalVV(row.VV)
		if err != nil {
			return result, err
		}
		seenText, err := marshalVV(row.SeenVV)
		if err != nil {
			return result, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO records(record_key, collection, record_id, payload, deleted, hlc, vv, seen_vv, origin, op_seq, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(record_key) DO UPDATE SET collection=excluded.collection, record_id=excluded.record_id, payload=excluded.payload, deleted=excluded.deleted, hlc=excluded.hlc, vv=excluded.vv, seen_vv=excluded.seen_vv, origin=excluded.origin, op_seq=excluded.op_seq, updated_at=excluded.updated_at`,
			key, row.Collection, row.RecordID, payload, boolInt(row.Deleted), row.HLC, vvText, seenText, row.Origin, row.OpSeq, changeNow.Format(time.RFC3339Nano)); err != nil {
			return result, fmt.Errorf("persist sync record: %w", err)
		}
	}
	for _, conflict := range conflicts {
		if err := insertConflictTx(ctx, tx, localKey, conflict); err != nil {
			return result, err
		}
	}
	if err := pruneDominatedConflictsTx(ctx, tx, rows); err != nil {
		return result, err
	}
	if err := updateCursorsTx(ctx, tx, remoteOps); err != nil {
		return result, err
	}
	if nextSeq != nextSeqStart {
		if err := ss.setMetaTx(ctx, tx, nextSeqMetaKey, strconv.FormatUint(nextSeq, 10)); err != nil {
			return result, err
		}
	}
	if hlcCursor != hlcStart {
		if err := ss.setMetaTx(ctx, tx, lastHLCMetaKey, strconv.FormatUint(hlcCursor, 10)); err != nil {
			return result, err
		}
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("commit sync transaction: %w", err)
	}

	pushed, pending, pushErr := m.pushOutbox(ctx, ss, remote, identity)
	result.Pushed = pushed
	result.Pending = pending
	result.Applied = applied
	result.Conflicts, err = countVisibleConflicts(ctx, ss.db, selection)
	if err != nil {
		return result, fmt.Errorf("count sync conflicts: %w", err)
	}
	if pushErr != nil {
		return result, pushErr
	}

	if err := m.gcAfterSync(ctx, ss, remote, identity, keyring, deviceRows, localKey); err != nil {
		return result, err
	}
	finished := m.now().UTC()
	cfg.LastSyncAt = &finished
	cfg.LastAttemptAt = &finished
	cfg.LastErrorCode = ""
	cfg.LastErrorKey = ""
	if err := ss.saveConfig(ctx, cfg); err != nil {
		return result, err
	}
	result.SyncedAt = finished
	return result, nil
}

func (m *Manager) captureCanonical(ctx context.Context, includeCredentials bool, scope []string) (map[string]syncRecord, error) {
	state, err := m.provider.CaptureState(ctx, includeCredentials, scope)
	if err != nil {
		return nil, err
	}
	return canonicalStateRecords(state, includeCredentials, scope)
}

func canonicalStateRecords(state StateSnapshot, includeCredentials bool, scope []string) (map[string]syncRecord, error) {
	records, err := recordsFromStateScope(state, includeCredentials, scope)
	if err != nil {
		return nil, err
	}
	for key, rec := range records {
		canonical, err := canonicalRecordJSON(rec.Data)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrIntegrity, err)
		}
		rec.Data = canonical
		records[key] = rec
	}
	return records, nil
}

func (m *Manager) applyIfUnchanged(ctx context.Context, state StateSnapshot, includeCredentials bool, scope []string, expected map[string]syncRecord) error {
	check := func(current StateSnapshot) (bool, error) {
		records, err := canonicalStateRecords(current, includeCredentials, scope)
		if err != nil {
			return false, err
		}
		return equalRecordMaps(records, expected), nil
	}
	if provider, ok := m.provider.(conditionalStateProvider); ok {
		return provider.ApplyStateIfUnchanged(ctx, state, includeCredentials, scope, check)
	}

	current, err := m.provider.CaptureState(ctx, includeCredentials, scope)
	if err != nil {
		return err
	}
	same, err := check(current)
	if err != nil {
		return err
	}
	if !same {
		return ErrLocalChanged
	}
	return m.provider.ApplyState(ctx, state, includeCredentials, scope)
}

func (m *Manager) pushOutbox(ctx context.Context, ss *stateStore, remote syncRemote, identity deviceIdentity) (pushed, pending int, err error) {
	rows, err := ss.db.QueryContext(ctx, `SELECT seq, remote_key, op_json FROM outbox ORDER BY seq`)
	if err != nil {
		return 0, 0, fmt.Errorf("read sync outbox: %w", err)
	}
	entries := make([]outboxEntry, 0)
	for rows.Next() {
		var entry outboxEntry
		if err := rows.Scan(&entry.Seq, &entry.Key, &entry.Raw); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("scan sync outbox: %w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, fmt.Errorf("iterate sync outbox: %w", err)
	}
	rows.Close()

	if remote.BranchMode() {
		branch, ok := remote.(*branchRemote)
		if !ok {
			return 0, 0, ErrIntegrity
		}
		knownRows, loadErr := ss.loadDevices(ctx, ss.db)
		if loadErr != nil {
			return 0, 0, loadErr
		}
		listing, listErr := remote.List(ctx)
		if listErr != nil {
			return 0, 0, listErr
		}

		pruneKeys := pruneableInviteKeys(ctx, listing, knownRows, identity.DeviceID, m.now().UTC())
		if len(entries) == 0 && len(pruneKeys) > 0 {
			_, result, batchErr := branch.pushBatch(ctx, identity, nil, pruneKeys)
			if batchErr != nil {
				err = batchErr
			} else if result.Changed {
				if saveErr := saveObservedBranches(ctx, ss, filterObservedForRows(result.Observed, knownRows)); saveErr != nil {
					err = saveErr
				}
			}
		}
		for offset := 0; offset < len(entries); {
			if ctxErr := ctx.Err(); ctxErr != nil {
				err = ctxErr
				break
			}
			acked, result, batchErr := branch.pushBatch(ctx, identity, entries[offset:], pruneKeys)
			if len(acked) == 0 {
				if batchErr != nil {
					err = batchErr
				}
				break
			}

			if len(acked) > len(entries)-offset {
				err = ErrIntegrity
				break
			}
			prefixOK := true
			for i, seq := range acked {
				if entries[offset+i].Seq != seq {
					prefixOK = false
					break
				}
			}
			if !prefixOK {
				err = ErrIntegrity
				break
			}
			if ackErr := m.ackOutbox(ctx, ss, remote, acked, knownRows, result.Observed); ackErr != nil {
				err = ackErr
				break
			}
			pushed += len(acked)
			offset += len(acked)
			if batchErr != nil {
				err = batchErr
				break
			}
		}
	} else {
		for _, entry := range entries {
			if ctxErr := ctx.Err(); ctxErr != nil {
				err = ctxErr
				break
			}
			if putErr := remote.PutRaw(ctx, entry.Key, entry.Raw); putErr != nil {
				err = putErr
				break
			}
			if ackErr := m.ackOutbox(ctx, ss, remote, []uint64{entry.Seq}, nil, nil); ackErr != nil {
				err = ackErr
				break
			}
			pushed++
		}
	}
	if countErr := ss.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&pending); countErr != nil && err == nil {
		err = fmt.Errorf("count pending sync operations: %w", countErr)
	}
	return pushed, pending, err
}

func (m *Manager) ackOutbox(ctx context.Context, ss *stateStore, remote syncRemote, seqs []uint64, rows map[string]deviceRow, observed map[string]branchSnapshot) error {
	if len(seqs) == 0 {
		return nil
	}
	tx, err := ss.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin outbox acknowledgement: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	maxSeq := seqs[0]
	for _, seq := range seqs {
		if seq > maxSeq {
			maxSeq = seq
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM outbox WHERE seq = ?`, seq); err != nil {
			return fmt.Errorf("acknowledge sync operation: %w", err)
		}
	}
	if err := setOwnPushedTx(ctx, tx, maxSeq); err != nil {
		return err
	}
	if remote.BranchMode() {
		if err := mergeObservedTx(ctx, tx, filterObservedForRows(observed, rows)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit outbox acknowledgement: %w", err)
	}
	return nil
}

func setOwnPushedTx(ctx context.Context, tx *sql.Tx, seq uint64) error {
	var current uint64
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, ownPushedMetaKey).Scan(&raw)
	if err == nil {
		current, err = strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return ErrIntegrity
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read own pushed sequence: %w", err)
	}
	if seq > current {
		current = seq
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, ownPushedMetaKey, strconv.FormatUint(current, 10)); err != nil {
		return fmt.Errorf("record own pushed sequence: %w", err)
	}
	return nil
}

func loadPrimaryRows(ctx context.Context, q dbtx, localKey []byte) (map[string]*primaryRow, error) {
	cursor, err := q.QueryContext(ctx, `SELECT record_key, collection, record_id, payload, deleted, hlc, vv, seen_vv, origin, op_seq FROM records`)
	if err != nil {
		return nil, fmt.Errorf("read sync primary records: %w", err)
	}
	defer cursor.Close()
	rows := make(map[string]*primaryRow)
	for cursor.Next() {
		var key, collection, recordID, vvText, seenText, origin string
		var payload []byte
		var deleted int
		var hlc, opSeq uint64
		if err := cursor.Scan(&key, &collection, &recordID, &payload, &deleted, &hlc, &vvText, &seenText, &origin, &opSeq); err != nil {
			return nil, fmt.Errorf("scan sync primary record: %w", err)
		}
		if !validCollection(collection) || !validRecordID(recordID) || key != recordKey(collection, recordID) || !isValidDeviceID(origin) || hlc == 0 || opSeq == 0 {
			return nil, ErrIntegrity
		}
		vv, err := unmarshalVV(vvText)
		if err != nil {
			return nil, err
		}
		seen, err := unmarshalVV(seenText)
		if err != nil {
			return nil, err
		}
		isDeleted := deleted != 0
		var data []byte
		if isDeleted {
			if len(payload) != 0 {
				return nil, ErrIntegrity
			}
		} else {
			if len(payload) == 0 {
				return nil, ErrIntegrity
			}
			plain, err := openLocal(localKey, localRecordAAD(key), payload)
			if err != nil {
				return nil, ErrIntegrity
			}
			canonical, err := canonicalRecordJSON(plain)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrIntegrity, err)
			}
			data = canonical
		}
		rows[key] = &primaryRow{
			Key:        key,
			Collection: collection,
			RecordID:   recordID,
			Data:       data,
			Deleted:    isDeleted,
			HLC:        hlc,
			VV:         vv,
			SeenVV:     seen,
			Origin:     origin,
			OpSeq:      opSeq,
		}
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate sync primary records: %w", err)
	}
	return rows, nil
}

func syncErrorFields(err error) (string, string) {
	if classified := errno.Extract(ClassifyError(err)); classified != nil {
		code := string(classified.Code)
		key := classified.MessageKey
		if code == "" {
			code = string(errno.CodeStoreFailed)
		}
		if key == "" {
			key = "sync.error.failed"
		}
		return code, key
	}
	return string(errno.CodeStoreFailed), "sync.error.failed"
}

func conflictIdentifier(recordKeyValue, origin string, seq uint64) string {
	digest := sha256.Sum256([]byte(conflictIDPrefix + recordKeyValue + "\x00" + origin + "\x00" + strconv.FormatUint(seq, 10)))
	return hex.EncodeToString(digest[:])
}

func conflictAAD(id string) []byte {
	return []byte("conflict:" + id)
}

func insertConflictTx(ctx context.Context, tx *sql.Tx, localKey []byte, conflict conflictRow) error {
	payload, err := sealLocal(localKey, conflictAAD(conflict.ID), conflict.Data)
	if err != nil {
		return err
	}
	vvText, err := marshalVV(conflict.VV)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO conflicts(id, record_key, collection, record_id, payload, hlc, vv, origin, op_seq, created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		conflict.ID, conflict.RecordKey, conflict.Collection, conflict.RecordID, payload, conflict.HLC, vvText, conflict.Origin, conflict.OpSeq, conflict.CreatedAt); err != nil {
		return fmt.Errorf("store sync conflict: %w", err)
	}
	return nil
}

func pruneDominatedConflictsTx(ctx context.Context, tx *sql.Tx, primaries map[string]*primaryRow) error {
	cursor, err := tx.QueryContext(ctx, `SELECT id, record_key, vv FROM conflicts`)
	if err != nil {
		return fmt.Errorf("read sync conflicts: %w", err)
	}
	type stale struct {
		id        string
		recordKey string
		vv        map[string]uint64
	}
	all := make([]stale, 0)
	for cursor.Next() {
		var item stale
		var vvText string
		if err := cursor.Scan(&item.id, &item.recordKey, &vvText); err != nil {
			cursor.Close()
			return fmt.Errorf("scan sync conflict: %w", err)
		}
		item.vv, err = unmarshalVV(vvText)
		if err != nil {
			cursor.Close()
			return err
		}
		all = append(all, item)
	}
	if err := cursor.Err(); err != nil {
		cursor.Close()
		return fmt.Errorf("iterate sync conflicts: %w", err)
	}
	cursor.Close()
	for _, item := range all {
		primary, ok := primaries[item.recordKey]
		if !ok || primary == nil || vvDominates(primary.VV, item.vv) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM conflicts WHERE id = ?`, item.id); err != nil {
				return fmt.Errorf("prune sync conflict: %w", err)
			}
		}
	}
	return nil
}

func updateCursorsTx(ctx context.Context, tx *sql.Tx, remoteOps []remoteOp) error {
	maxByOrigin := make(map[string]uint64)
	for _, op := range remoteOps {
		origin := op.Op.Origin
		if op.Op.Seq > maxByOrigin[origin] {
			maxByOrigin[origin] = op.Op.Seq
		}
	}
	origins := make([]string, 0, len(maxByOrigin))
	for origin := range maxByOrigin {
		origins = append(origins, origin)
	}
	sort.Strings(origins)
	for _, origin := range origins {
		if _, err := tx.ExecContext(ctx, `INSERT INTO cursors(origin, last_seq) VALUES(?, ?) ON CONFLICT(origin) DO UPDATE SET last_seq=excluded.last_seq`, origin, maxByOrigin[origin]); err != nil {
			return fmt.Errorf("update sync cursor: %w", err)
		}
	}
	return nil
}

func sortedSyncKeys(records map[string]syncRecord, rows map[string]*primaryRow) []string {
	set := make(map[string]struct{}, len(records)+len(rows))
	for key := range records {
		set[key] = struct{}{}
	}
	for key := range rows {
		set[key] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func sortedDirtyKeys(dirty map[string]bool) []string {
	out := make([]string, 0, len(dirty))
	for key := range dirty {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func equalRecordMaps(a, b map[string]syncRecord) bool {
	if len(a) != len(b) {
		return false
	}
	for key, rec := range a {
		other, ok := b[key]
		if !ok || rec.Collection != other.Collection || rec.RecordID != other.RecordID || !equalSyncRecordData(rec.Collection, rec.Data, other.Data) {
			return false
		}
	}
	return true
}

func cloneVV(value map[string]uint64) map[string]uint64 {
	out := make(map[string]uint64, len(value))
	for device, seq := range value {
		out[device] = seq
	}
	return out
}

func incrementVV(value map[string]uint64, device string) map[string]uint64 {
	out := cloneVV(value)
	out[device] = out[device] + 1
	return out
}

func vvUnion(a, b map[string]uint64) map[string]uint64 {
	out := cloneVV(a)
	for device, seq := range b {
		if seq > out[device] {
			out[device] = seq
		}
	}
	return out
}

func vvDominates(a, b map[string]uint64) bool {
	greater := false
	for device, value := range a {
		if value > b[device] {
			greater = true
		} else if value < b[device] {
			return false
		}
	}
	for device, value := range b {
		if value > a[device] {
			return false
		}
	}
	return greater
}

func vvEqual(a, b map[string]uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for device, value := range a {
		if b[device] != value {
			return false
		}
	}
	return true
}

func compareOrder(aHLC uint64, aOrigin string, aSeq uint64, bHLC uint64, bOrigin string, bSeq uint64) int {
	if aHLC != bHLC {
		if aHLC > bHLC {
			return 1
		}
		return -1
	}
	if aOrigin != bOrigin {
		if aOrigin > bOrigin {
			return 1
		}
		return -1
	}
	if aSeq != bSeq {
		if aSeq > bSeq {
			return 1
		}
		return -1
	}
	return 0
}

func marshalVV(value map[string]uint64) (string, error) {
	if len(value) == 0 {
		return "", ErrIntegrity
	}
	for device, seq := range value {
		if !isValidDeviceID(device) || seq == 0 {
			return "", ErrIntegrity
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode version vector: %w", err)
	}
	return string(raw), nil
}

func unmarshalVV(raw string) (map[string]uint64, error) {
	if raw == "" || len(raw) > 64*1024 {
		return nil, ErrIntegrity
	}
	value := make(map[string]uint64)
	if err := json.Unmarshal([]byte(raw), &value); err != nil || len(value) == 0 {
		return nil, ErrIntegrity
	}
	for device, seq := range value {
		if !isValidDeviceID(device) || seq == 0 {
			return nil, ErrIntegrity
		}
	}
	return value, nil
}
