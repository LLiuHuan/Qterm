package historysync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"changeme/internal/backup"
	"changeme/internal/e2esync"
	"changeme/internal/model"
	"changeme/internal/sqlitedsn"
	"changeme/internal/store"

	"modernc.org/sqlite"
)

const (
	metaInitialized = "initialized"
	metaChangeSeq   = "change_seq"
	metaNextSeq     = "next_seq"
	metaLastHLC     = "last_hlc"
	metaLastSyncAt  = "last_sync_at"
	metaLastAttempt = "last_attempt_at"
	metaLastErrCode = "last_error_code"
	metaLastErrKey  = "last_error_key"
)

type Service struct {
	manager *e2esync.Manager
	store   *store.Store
	root    string
	mu      sync.Mutex
}

func NewService(manager *e2esync.Manager, st *store.Store, root string) *Service {
	return &Service{manager: manager, store: st, root: root}
}

func (s *Service) statePath() string {
	return filepath.Join(s.root, "sync", "history.db")
}

func mapBridgeError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, e2esync.ErrHistoryE2ENotConfigured):
		return ErrE2ENotConfigured
	case errors.Is(err, e2esync.ErrHistoryE2EDisabled):
		return ErrE2EDisabled
	case errors.Is(err, e2esync.ErrHistoryTargetUnsupported):
		return ErrTargetUnsupported
	case errors.Is(err, e2esync.ErrTargetChanged):
		return ErrTargetChanged
	case errors.Is(err, e2esync.ErrDeviceRevoked):
		return ErrDeviceRevoked
	case errors.Is(err, e2esync.ErrIntegrity), errors.Is(err, backup.ErrURKMissing):
		return ErrIntegrity
	case errors.Is(err, backup.ErrNotConfigured):
		return ErrE2ENotConfigured
	case errors.Is(err, e2esync.ErrTargetNotConfigured):
		return ErrE2ENotConfigured
	}
	return err
}

func historyTargetSupported(kind string) bool {
	switch backup.TargetKind(kind) {
	case backup.TargetWebDAV, backup.TargetS3, backup.TargetOneDrive,
		backup.TargetGoogleDrive, backup.TargetAliyunDrive, backup.TargetDropbox,
		backup.TargetPan123, backup.TargetYandexDisk:
		return true
	default:
		return false
	}
}

func openRawDB(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	connector, err := sqlite.NewConnector(sqlitedsn.Build(path, sqlitedsn.Options{}))
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	return db, nil
}

func ensureRawMeta(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	return err
}

func readRawHistoryConfig(ctx context.Context, path string) (cfg config, exists bool, err error) {
	cfg = config{Version: Version}
	db, err := openRawDB(path)
	if err != nil || db == nil {
		return cfg, false, err
	}
	defer db.Close()
	var raw string
	err = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key='config'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, false, nil
	}
	if err != nil {

		return cfg, false, nil
	}
	if json.Unmarshal([]byte(raw), &cfg) != nil {
		return config{Version: Version}, false, nil
	}
	if cfg.Version == 0 {
		cfg.Version = Version
	}
	return cfg, true, nil
}

func writeRawHistoryConfig(ctx context.Context, path string, cfg config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	connector, err := sqlite.NewConnector(sqlitedsn.Build(path, sqlitedsn.Options{}))
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	defer db.Close()
	_ = os.Chmod(path, stateFilePermissions)
	if err := ensureRawMeta(ctx, db); err != nil {
		return err
	}
	cfg.Version = Version
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES('config',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(raw))
	return err
}

func rawCounts(ctx context.Context, path string) (outbox, conflicts int, changeSeq uint64, lastSync, lastAttempt *time.Time, errCode, errKey string) {
	db, err := openRawDB(path)
	if err != nil || db == nil {
		return 0, 0, 0, nil, nil, "", ""
	}
	defer db.Close()
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&outbox)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts`).Scan(&conflicts)
	var value string
	if db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, metaChangeSeq).Scan(&value) == nil {
		_, _ = fmt.Sscanf(value, "%d", &changeSeq)
	}
	if db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, metaLastSyncAt).Scan(&value) == nil {
		if t, e := time.Parse(time.RFC3339Nano, value); e == nil {
			lastSync = &t
		}
	}
	if db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, metaLastAttempt).Scan(&value) == nil {
		if t, e := time.Parse(time.RFC3339Nano, value); e == nil {
			lastAttempt = &t
		}
	}
	_ = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, metaLastErrCode).Scan(&errCode)
	_ = db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, metaLastErrKey).Scan(&errKey)
	return
}

func errorKeys(err error) (code, key string) {
	if err == nil {
		return "", ""
	}
	var fieldErr *FieldTooLargeError
	if errors.As(err, &fieldErr) {
		return "history.sync.field_too_large", "history.sync.field_too_large"
	}

	errKey := "history.sync.failed"
	switch {
	case errors.Is(err, ErrDisabled):
		errKey = "history.sync.disabled"
	case errors.Is(err, ErrE2ENotConfigured):
		errKey = "history.sync.e2e_not_configured"
	case errors.Is(err, ErrE2EDisabled):
		errKey = "history.sync.e2e_disabled"
	case errors.Is(err, ErrTargetUnsupported):
		errKey = "history.sync.target_unsupported"
	case errors.Is(err, ErrTargetChanged):
		errKey = "history.sync.target_changed"
	case errors.Is(err, ErrDeviceRevoked):
		errKey = "history.sync.device_revoked"
	case errors.Is(err, ErrKeyUnavailable):
		errKey = "history.sync.key_unavailable"
	case errors.Is(err, ErrInvalidRecord), errors.Is(err, ErrInvalidInput):
		errKey = "history.sync.invalid_record"
	case errors.Is(err, ErrIntegrity):
		errKey = "history.sync.integrity"
	case errors.Is(err, ErrConflictNotFound):
		errKey = "history.sync.conflict_not_found"
	case errors.Is(err, ErrBusy):
		errKey = "history.sync.busy"
	}
	return errKey, errKey
}

func ErrorInfo(err error) (code, key string) { return errorKeys(err) }

func (s *Service) Status(ctx context.Context) (Status, error) {
	if s == nil || s.manager == nil || s.store == nil {
		return Status{}, ErrInvalidInput
	}
	if ctx == nil {
		return Status{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	e2eStatus, err := s.manager.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	out := Status{
		Version:           Version,
		E2EConfigured:     e2eStatus.Configured,
		E2EEnabled:        e2eStatus.Enabled,
		E2EDeviceRevoked:  e2eStatus.DeviceRevoked,
		TargetKind:        string(e2eStatus.TargetKind),
		TargetUnsupported: e2eStatus.TargetUnsupported || (e2eStatus.TargetKind != "" && !historyTargetSupported(e2eStatus.TargetKind)),
		DeviceID:          e2eStatus.DeviceID,
		DeviceName:        e2eStatus.DeviceName,
	}
	cfg, exists, cfgErr := readRawHistoryConfig(ctx, s.statePath())
	if cfgErr != nil {
		return Status{}, cfgErr
	}
	if exists {
		out.Configured = true
		out.Enabled = cfg.Enabled
	}
	outbox, conflicts, changeSeq, lastSync, lastAttempt, errCode, errKey := rawCounts(ctx, s.statePath())
	out.PendingOutbox = outbox
	out.ConflictCount = conflicts
	out.LastSyncAt = lastSync
	out.LastAttemptAt = lastAttempt
	out.LastErrorCode = errCode
	out.LastErrorKey = errKey
	maxSeq, seqErr := s.store.MaxSessionHistoryChangeSeq(ctx)
	if seqErr == nil {
		if maxSeq > int64(changeSeq) {
			out.PendingChanges = int(maxSeq - int64(changeSeq))
		}
	}
	return out, nil
}

func (s *Service) Configure(ctx context.Context, input ConfigureInput) (Status, error) {
	if s == nil || s.manager == nil || s.store == nil {
		return Status{}, ErrInvalidInput
	}
	if ctx == nil {
		return Status{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if input.SyncSessionHistory {
		e2eStatus, err := s.manager.Status(ctx)
		if err != nil {
			return Status{}, err
		}
		switch {
		case !e2eStatus.Configured:
			return Status{}, ErrE2ENotConfigured
		case e2eStatus.TargetMismatch:
			return Status{}, ErrTargetChanged
		case !e2eStatus.Enabled:
			return Status{}, ErrE2EDisabled
		case e2eStatus.DeviceRevoked:
			return Status{}, ErrDeviceRevoked
		case e2eStatus.TargetUnsupported || !historyTargetSupported(e2eStatus.TargetKind):
			return Status{}, ErrTargetUnsupported
		}
	}
	cfg, _, err := readRawHistoryConfig(ctx, s.statePath())
	if err != nil {
		return Status{}, err
	}
	cfg.Version = Version
	cfg.Enabled = input.SyncSessionHistory
	if err := writeRawHistoryConfig(ctx, s.statePath(), cfg); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

type seqAllocator struct {
	next uint64
	hlc  uint64
	now  time.Time
}

func (a *seqAllocator) alloc() uint64 {
	a.next++
	return a.next
}

func (a *seqAllocator) bumpHLC() uint64 {
	nowMs := a.now.UnixMilli()
	if nowMs > int64(a.hlc) {
		a.hlc = uint64(nowMs)
	} else {
		a.hlc++
	}
	return a.hlc
}

func (s *Service) SyncNow(ctx context.Context) (SyncResult, error) {
	if s == nil || s.manager == nil || s.store == nil {
		return SyncResult{}, ErrInvalidInput
	}
	if ctx == nil {
		return SyncResult{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return SyncResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, exists, err := readRawHistoryConfig(ctx, s.statePath())
	if err != nil {
		return SyncResult{}, err
	}
	if !exists || !cfg.Enabled {
		s.recordRawError(ctx, ErrDisabled)
		return SyncResult{}, ErrDisabled
	}
	unlock := s.store.BeginSessionHistorySync()
	defer unlock()
	result, err := s.syncWithBridge(ctx)
	if err != nil {
		s.recordRawError(ctx, err)
		return result, err
	}
	return result, nil
}

func (s *Service) recordRawError(ctx context.Context, err error) {
	code, key := errorKeys(err)
	db, openErr := openRawDB(s.statePath())
	if openErr != nil || db == nil {
		return
	}
	defer db.Close()
	if ensureRawMeta(ctx, db) != nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, _ = db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, metaLastAttempt, now)
	_, _ = db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, metaLastErrCode, code)
	_, _ = db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, metaLastErrKey, key)
}

func (s *Service) syncWithBridge(ctx context.Context) (SyncResult, error) {
	var result SyncResult
	err := s.manager.WithHistoryBridge(ctx, func(ctx context.Context, br *e2esync.HistoryBridge) error {
		var runErr error
		result, runErr = s.runSync(ctx, br)
		return runErr
	})
	if err != nil {
		return result, mapBridgeError(err)
	}
	return result, nil
}

type remoteOp struct {
	Key string
	Env opEnvelope
	Pt  opPlaintext
}

func (s *Service) runSync(ctx context.Context, br *e2esync.HistoryBridge) (SyncResult, error) {
	now := br.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	st, err := openHistoryState(ctx, s.statePath(), br.LocalKey)
	if err != nil {
		return SyncResult{}, err
	}
	defer st.close()

	records, err := st.loadRecords(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	cursors, err := st.loadCursors(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	nextSeq, err := st.metaUint(ctx, metaNextSeq)
	if err != nil {
		return SyncResult{}, err
	}
	lastHLC, err := st.metaUint(ctx, metaLastHLC)
	if err != nil {
		return SyncResult{}, err
	}
	changeSeq, err := st.metaInt(ctx, metaChangeSeq)
	if err != nil {
		return SyncResult{}, err
	}
	initializedRaw, initOK, err := st.getMeta(ctx, metaInitialized)
	if err != nil {
		return SyncResult{}, err
	}
	initialized := initOK && initializedRaw == "1"
	alloc := &seqAllocator{next: nextSeq, hlc: lastHLC, now: now}

	var newOutbox []outboxItem
	if !initialized {
		items, listErr := s.store.ListSessionHistory(ctx)
		if listErr != nil {
			return SyncResult{}, listErr
		}
		maxChange, seqErr := s.store.MaxSessionHistoryChangeSeq(ctx)
		if seqErr != nil {
			return SyncResult{}, seqErr
		}
		for _, item := range items {
			rec, recErr := recordFromModel(item)
			if recErr != nil {
				return SyncResult{}, recErr
			}
			seq := alloc.alloc()
			hlc := alloc.bumpHLC()
			vv := map[string]uint64{br.DeviceID: 1}
			stamps := make(map[string]fieldStamp, len(historyFieldNames))
			for _, field := range historyFieldNames {
				stamps[field] = fieldStamp{HLC: hlc, Origin: br.DeviceID, Seq: seq, Version: cloneVV(vv)}
			}
			records[rec.ID] = &storedRecord{ID: rec.ID, Record: &rec, Stamps: stamps, VV: vv, HLC: hlc, UpdatedAt: now}
			raw, envErr := sealAndEncode(br, seq, hlc, vv, rec.ID, false, &rec, stamps)
			if envErr != nil {
				return SyncResult{}, envErr
			}
			newOutbox = append(newOutbox, outboxItem{Seq: seq, ObjectKey: opObjectKey(br.DeviceID, seq), Raw: raw})
		}
		changeSeq = maxChange
		initialized = true
	}

	for {
		changes, listErr := s.store.ListSessionHistoryChanges(ctx, changeSeq, 500)
		if listErr != nil {
			return SyncResult{}, listErr
		}
		if len(changes) == 0 {
			break
		}
		for _, change := range changes {
			if err := applyChange(ctx, br, alloc, records, change, now, &newOutbox); err != nil {
				return SyncResult{}, err
			}
			changeSeq = change.Seq
		}
		if len(changes) < 500 {
			break
		}
	}

	remote, err := listRemoteHistoryOps(ctx, br, cursors)
	if err != nil {
		return SyncResult{}, err
	}
	cursorUpdates := make(map[string]uint64)
	for origin, maxSeq := range remote.maxByOrigin {
		cursorUpdates[origin] = maxSeq
	}

	storedConflicts, err := st.loadConflicts(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	conflictsByID := make(map[string]*historyConflict, len(storedConflicts))
	for _, c := range storedConflicts {
		conflictsByID[c.ID] = c
	}

	pulled := 0

	sort.Slice(remote.ops, func(i, j int) bool {
		if remote.ops[i].Env.HLC != remote.ops[j].Env.HLC {
			return remote.ops[i].Env.HLC < remote.ops[j].Env.HLC
		}
		if remote.ops[i].Env.Origin != remote.ops[j].Env.Origin {
			return remote.ops[i].Env.Origin < remote.ops[j].Env.Origin
		}
		return remote.ops[i].Env.Seq < remote.ops[j].Env.Seq
	})
	for _, op := range remote.ops {
		deviceName := br.DeviceNames[op.Env.Origin]
		newConflicts, mergeErr := mergeIncoming(records, op.Env, op.Pt, deviceName, now)
		if mergeErr != nil {
			return SyncResult{}, mergeErr
		}
		for _, c := range newConflicts {
			conflictsByID[c.ID] = c
		}
		pulled++
	}

	unhideForLimit(records, s.store.SessionHistoryLimit())

	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return SyncResult{}, err
	}
	persistErr := func() error {
		ids := make([]string, 0, len(records))
		for id := range records {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			if err := st.writeRecordTx(ctx, tx, records[id]); err != nil {
				return err
			}
		}
		for _, c := range conflictsByID {
			if err := st.saveConflictTx(ctx, tx, c); err != nil {
				return err
			}
		}
		for origin, seq := range cursorUpdates {
			if err := st.setCursorTx(ctx, tx, origin, seq); err != nil {
				return err
			}
		}
		for _, item := range newOutbox {
			if err := st.insertOutboxTx(ctx, tx, item); err != nil {
				return err
			}
		}
		if err := st.setMetaTx(ctx, tx, metaInitialized, "1"); err != nil {
			return err
		}
		if err := st.setMetaInt(ctx, tx, metaChangeSeq, changeSeq); err != nil {
			return err
		}
		if err := st.setMetaUint(ctx, tx, metaNextSeq, alloc.next); err != nil {
			return err
		}
		if err := st.setMetaUint(ctx, tx, metaLastHLC, alloc.hlc); err != nil {
			return err
		}
		return nil
	}()
	if persistErr != nil {
		_ = tx.Rollback()
		return SyncResult{}, persistErr
	}
	if err := tx.Commit(); err != nil {
		return SyncResult{}, err
	}

	upserts, deletes, applyErr := materializeForApply(records)
	if applyErr != nil {
		return SyncResult{}, applyErr
	}
	trimmedIDs, applyErr := s.store.ApplySyncedSessionHistory(ctx, upserts, deletes)
	if applyErr != nil {
		return SyncResult{}, applyErr
	}
	if len(trimmedIDs) > 0 {
		if markErr := st.markHidden(ctx, trimmedIDs); markErr != nil {
			return SyncResult{}, markErr
		}
	}

	outbox, err := st.loadOutbox(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	pushed := 0
	for _, item := range outbox {
		if err := br.Store.Put(ctx, item.ObjectKey, item.Raw); err != nil {
			return SyncResult{}, err
		}
		pushed++
		atx, txErr := st.db.BeginTx(ctx, nil)
		if txErr != nil {
			return SyncResult{}, txErr
		}
		if err := st.deleteOutboxTx(ctx, atx, item.Seq); err != nil {
			_ = atx.Rollback()
			return SyncResult{}, err
		}
		if err := st.setCursorTx(ctx, atx, br.DeviceID, item.Seq); err != nil {
			_ = atx.Rollback()
			return SyncResult{}, err
		}
		if err := atx.Commit(); err != nil {
			return SyncResult{}, err
		}
	}
	pending, err := st.pendingOutbox(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	if err := st.recordSuccess(ctx, now); err != nil {
		return SyncResult{}, err
	}
	conflictCount, err := st.conflictCount(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	return SyncResult{
		SyncedAt:  now,
		Pushed:    pushed,
		Pulled:    pulled,
		Applied:   len(upserts),
		Deleted:   len(deletes),
		Pending:   pending,
		Conflicts: conflictCount,
	}, nil
}

func sealAndEncode(br *e2esync.HistoryBridge, seq, hlc uint64, vv map[string]uint64, recordID string, deleted bool, rec *record, stamps map[string]fieldStamp) ([]byte, error) {
	env := opEnvelope{
		Epoch:   br.EpochID,
		Origin:  br.DeviceID,
		Seq:     seq,
		HLC:     hlc,
		Version: cloneVV(vv),
	}
	pt := opPlaintext{Version: 1, ID: recordID, Deleted: deleted}
	if !deleted {
		if rec == nil {
			return nil, ErrInvalidInput
		}
		pt.Record = rec
		pt.Stamps = stamps
	}
	if err := sealHistoryOp(br.EpochKey, &env, pt); err != nil {
		return nil, err
	}
	return encodeHistoryOp(env)
}

func applyChange(ctx context.Context, br *e2esync.HistoryBridge, alloc *seqAllocator, records map[string]*storedRecord, change store.SessionHistoryChange, now time.Time, outbox *[]outboxItem) error {
	switch change.Kind {
	case "trim":
		if rec, ok := records[change.SessionID]; ok && rec != nil {
			if !rec.Deleted {
				rec.Hidden = true
				rec.UpdatedAt = now
			}
		}
		return nil
	case "delete", "clear":
		id := change.SessionID
		if id == "" {
			return nil
		}
		if !validRecordID(id) {
			return ErrInvalidRecord
		}
		local := records[id]
		if local != nil && local.Deleted {
			return nil
		}
		seq := alloc.alloc()
		hlc := alloc.bumpHLC()
		baseVV := map[string]uint64{}
		if local != nil {
			baseVV = cloneVV(local.VV)
		}
		vv := nextVersion(baseVV, br.DeviceID)

		records[id] = &storedRecord{ID: id, Deleted: true, Hidden: false, VV: vv, HLC: hlc, UpdatedAt: now}
		raw, err := sealAndEncode(br, seq, hlc, vv, id, true, nil, nil)
		if err != nil {
			return err
		}
		*outbox = append(*outbox, outboxItem{Seq: seq, ObjectKey: opObjectKey(br.DeviceID, seq), Raw: raw})
		return nil
	case "save", "archive", "reconcile":
		if strings.TrimSpace(change.AfterJSON) == "" {
			return nil
		}
		var item model.SessionHistory
		if err := json.Unmarshal([]byte(change.AfterJSON), &item); err != nil {
			return ErrIntegrity
		}
		rec, err := recordFromModel(item)
		if err != nil {
			return err
		}
		local := records[rec.ID]
		if change.Kind == "reconcile" && local == nil {

			return nil
		}

		var changedFields []string
		if local == nil || local.Deleted || local.Hidden || local.Record == nil || len(local.Stamps) != len(historyFieldNames) {
			changedFields = append(changedFields, historyFieldNames...)
		} else {
			for _, field := range historyFieldNames {
				if _, ok := local.Stamps[field]; !ok || local.Record.Fields[field] != rec.Fields[field] {
					changedFields = append(changedFields, field)
				}
			}
		}
		if len(changedFields) == 0 {
			return nil
		}
		seq := alloc.alloc()
		hlc := alloc.bumpHLC()
		baseVV := map[string]uint64{}
		existingStamps := map[string]fieldStamp{}
		if local != nil && !local.Deleted && !local.Hidden && local.Record != nil && len(local.Stamps) == len(historyFieldNames) {
			baseVV = cloneVV(local.VV)
			existingStamps = cloneStamps(local.Stamps)
		}
		vv := nextVersion(baseVV, br.DeviceID)
		stamps := make(map[string]fieldStamp, len(historyFieldNames))
		for _, field := range historyFieldNames {
			if existing, ok := existingStamps[field]; ok {
				if !containsString(changedFields, field) {
					stamps[field] = existing
					continue
				}
			}
			stamps[field] = fieldStamp{HLC: hlc, Origin: br.DeviceID, Seq: seq, Version: cloneVV(vv)}
		}
		records[rec.ID] = &storedRecord{ID: rec.ID, Record: &rec, Stamps: stamps, VV: vv, HLC: hlc, UpdatedAt: now}
		raw, err := sealAndEncode(br, seq, hlc, vv, rec.ID, false, &rec, stamps)
		if err != nil {
			return err
		}
		*outbox = append(*outbox, outboxItem{Seq: seq, ObjectKey: opObjectKey(br.DeviceID, seq), Raw: raw})
		return nil
	default:
		return ErrIntegrity
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

type remoteResult struct {
	ops         []remoteOp
	maxByOrigin map[string]uint64
}

func listRemoteHistoryOps(ctx context.Context, br *e2esync.HistoryBridge, cursors map[string]uint64) (remoteResult, error) {
	out := remoteResult{maxByOrigin: make(map[string]uint64)}
	objects, err := br.Store.List(ctx, "")
	if err != nil {
		return out, err
	}
	byOrigin := make(map[string]map[uint64]string)
	for _, obj := range objects {
		key := obj.Key
		if !strings.HasPrefix(key, historyRemoteKeyPrefix) {
			continue
		}
		origin, seq, ok := parseHistoryObjectKey(key)
		if !ok {
			return out, ErrIntegrity
		}
		if byOrigin[origin] == nil {
			byOrigin[origin] = make(map[uint64]string)
		}
		if _, dup := byOrigin[origin][seq]; dup {
			return out, ErrIntegrity
		}
		byOrigin[origin][seq] = key
	}
	origins := make([]string, 0, len(byOrigin))
	for origin := range byOrigin {
		origins = append(origins, origin)
	}
	sort.Strings(origins)
	for _, origin := range origins {
		seqMap := byOrigin[origin]
		if origin == br.DeviceID {

			continue
		}
		maxSeq := uint64(0)
		for seq := range seqMap {
			if seq > maxSeq {
				maxSeq = seq
			}
		}
		cursor := cursors[origin]
		if maxSeq < cursor {

			return out, ErrIntegrity
		}
		for seq := cursor + 1; seq <= maxSeq; seq++ {
			key, ok := seqMap[seq]
			if !ok {
				return out, ErrIntegrity
			}
			raw, getErr := br.Store.Get(ctx, key)
			if getErr != nil {
				if errors.Is(getErr, backup.ErrObjectNotFound) {
					return out, ErrIntegrity
				}
				return out, getErr
			}
			if len(raw) > HistoryObjectSizeLimit {
				return out, ErrIntegrity
			}
			env, pt, decErr := decodeHistoryOp(key, raw, br.Keyring)
			if decErr != nil {
				return out, decErr
			}
			if env.Origin != origin {
				return out, ErrIntegrity
			}
			out.ops = append(out.ops, remoteOp{Key: key, Env: env, Pt: pt})
		}
		out.maxByOrigin[origin] = maxSeq
	}
	return out, nil
}

func unhideForLimit(records map[string]*storedRecord, limit int) {
	if limit <= 0 {
		return
	}
	visible := 0
	candidates := make([]*storedRecord, 0)
	for _, rec := range records {
		if rec == nil || rec.Deleted || rec.Record == nil {
			continue
		}
		if rec.Hidden {
			candidates = append(candidates, rec)
		} else {
			visible++
		}
	}
	if visible >= limit || len(candidates) == 0 {
		return
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Record.StartedAt != candidates[j].Record.StartedAt {
			return candidates[i].Record.StartedAt > candidates[j].Record.StartedAt
		}
		return candidates[i].ID < candidates[j].ID
	})
	remaining := limit - visible
	for _, rec := range candidates {
		if remaining <= 0 {
			break
		}
		rec.Hidden = false
		remaining--
	}
}

func materializeForApply(records map[string]*storedRecord) ([]model.SessionHistory, []string, error) {
	ids := make([]string, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	upserts := make([]model.SessionHistory, 0, len(ids))
	deletes := make([]string, 0)
	for _, id := range ids {
		rec := records[id]
		if rec == nil {
			continue
		}
		if rec.Deleted {
			deletes = append(deletes, id)
			continue
		}
		if rec.Hidden || rec.Record == nil {
			continue
		}
		if err := validateRecord(*rec.Record); err != nil {
			return nil, nil, err
		}
		item, err := rec.Record.toModel()
		if err != nil {
			return nil, nil, err
		}
		upserts = append(upserts, item)
	}
	return upserts, deletes, nil
}

func (st *stateStore) markHidden(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE records SET hidden=1 WHERE record_id=?`, id); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (st *stateStore) recordSuccess(ctx context.Context, now time.Time) error {
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	at := now.UTC().Format(time.RFC3339Nano)
	for key, value := range map[string]string{
		metaLastSyncAt:  at,
		metaLastAttempt: at,
		metaLastErrCode: "",
		metaLastErrKey:  "",
	} {
		if err := st.setMetaTx(ctx, tx, key, value); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) ListConflicts(ctx context.Context) ([]ConflictInfo, error) {
	if s == nil || s.store == nil {
		return nil, ErrInvalidInput
	}
	if ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db, err := openRawDB(s.statePath())
	if err != nil || db == nil {
		return []ConflictInfo{}, err
	}
	defer db.Close()
	rows, queryErr := db.QueryContext(ctx, `SELECT id,fields,device_name,created_at FROM conflicts ORDER BY created_at ASC, id ASC`)
	if queryErr != nil {

		return []ConflictInfo{}, nil
	}
	defer rows.Close()
	out := make([]ConflictInfo, 0)
	for rows.Next() {
		var id, fieldsRaw, deviceName, createdAt string
		if err := rows.Scan(&id, &fieldsRaw, &deviceName, &createdAt); err != nil {
			return nil, err
		}
		var fields []string
		_ = json.Unmarshal([]byte(fieldsRaw), &fields)
		at, _ := time.Parse(time.RFC3339Nano, createdAt)
		out = append(out, ConflictInfo{ID: id, Label: "会话历史", Fields: conflictFieldsForInfo(fields), DeviceName: deviceName, At: at})
	}
	return out, rows.Err()
}

func (s *Service) ResolveConflict(ctx context.Context, conflictID string, choice ResolveChoice) error {
	if s == nil || s.manager == nil || s.store == nil {
		return ErrInvalidInput
	}
	if ctx == nil {
		return ErrInvalidInput
	}
	if choice != ResolveLocal && choice != ResolveRemote {
		return ErrInvalidInput
	}
	if strings.TrimSpace(conflictID) == "" || len(conflictID) > 128 {
		return ErrConflictNotFound
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock := s.store.BeginSessionHistorySync()
	defer unlock()
	err := s.manager.WithHistoryBridge(ctx, func(ctx context.Context, br *e2esync.HistoryBridge) error {
		return s.resolveWithBridge(ctx, br, conflictID, choice)
	})
	if err != nil {
		return mapBridgeError(err)
	}
	return nil
}

func (s *Service) resolveWithBridge(ctx context.Context, br *e2esync.HistoryBridge, conflictID string, choice ResolveChoice) error {
	st, err := openHistoryState(ctx, s.statePath(), br.LocalKey)
	if err != nil {
		return err
	}
	defer st.close()
	conflicts, err := st.loadConflicts(ctx)
	if err != nil {
		return err
	}
	var target *historyConflict
	for _, c := range conflicts {
		if c.ID == conflictID {
			target = c
			break
		}
	}
	if target == nil {
		return ErrConflictNotFound
	}
	records, err := st.loadRecords(ctx)
	if err != nil {
		return err
	}
	nextSeq, err := st.metaUint(ctx, metaNextSeq)
	if err != nil {
		return err
	}
	lastHLC, err := st.metaUint(ctx, metaLastHLC)
	if err != nil {
		return err
	}
	now := br.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	alloc := &seqAllocator{next: nextSeq, hlc: lastHLC, now: now}

	current := records[target.RecordID]
	if current == nil {
		current = cloneStoredRecord(target.Primary)
	}
	if current == nil {
		return ErrIntegrity
	}

	baseVV := cloneVV(current.VV)
	for _, stamp := range target.RemoteStamp {
		baseVV = vvUnion(baseVV, stamp.Version)
	}
	if target.Remote != nil {
		if current.Record == nil {

		}
	}
	vv := nextVersion(baseVV, br.DeviceID)
	seq := alloc.alloc()
	hlc := alloc.bumpHLC()

	var next *storedRecord
	if choice == ResolveLocal {
		if current.Deleted || current.Record == nil {
			next = &storedRecord{ID: target.RecordID, Deleted: true, Hidden: false, VV: vv, HLC: hlc, UpdatedAt: now}
		} else {
			rec := cloneRecord(*current.Record)
			stamps := make(map[string]fieldStamp, len(historyFieldNames))
			for _, field := range historyFieldNames {
				stamps[field] = fieldStamp{HLC: hlc, Origin: br.DeviceID, Seq: seq, Version: cloneVV(vv)}
			}
			next = &storedRecord{ID: target.RecordID, Record: &rec, Stamps: stamps, VV: vv, HLC: hlc, UpdatedAt: now}
		}
	} else {
		if target.Remote == nil {
			next = &storedRecord{ID: target.RecordID, Deleted: true, Hidden: false, VV: vv, HLC: hlc, UpdatedAt: now}
		} else {
			rec := cloneRecord(*target.Remote)
			if rec.ID != target.RecordID {
				return ErrIntegrity
			}
			stamps := make(map[string]fieldStamp, len(historyFieldNames))
			for _, field := range historyFieldNames {
				stamps[field] = fieldStamp{HLC: hlc, Origin: br.DeviceID, Seq: seq, Version: cloneVV(vv)}
			}
			next = &storedRecord{ID: target.RecordID, Record: &rec, Stamps: stamps, VV: vv, HLC: hlc, UpdatedAt: now}
		}
	}
	records[target.RecordID] = next
	raw, err := sealAndEncode(br, seq, hlc, vv, target.RecordID, next.Deleted, next.Record, next.Stamps)
	if err != nil {
		return err
	}
	item := outboxItem{Seq: seq, ObjectKey: opObjectKey(br.DeviceID, seq), Raw: raw}

	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := st.writeRecordTx(ctx, tx, next); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := st.deleteConflictTx(ctx, tx, target.ID); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := st.insertOutboxTx(ctx, tx, item); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := st.setMetaUint(ctx, tx, metaNextSeq, alloc.next); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := st.setMetaUint(ctx, tx, metaLastHLC, alloc.hlc); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	return nil
}
