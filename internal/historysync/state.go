package historysync

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"changeme/internal/sqlitedsn"

	"modernc.org/sqlite"
)

const (
	stateFilePermissions = 0o600
)

type storedRecord struct {
	ID        string
	Record    *record
	Stamps    map[string]fieldStamp
	VV        map[string]uint64
	Deleted   bool
	Hidden    bool
	HLC       uint64
	UpdatedAt time.Time
}

type outboxItem struct {
	Seq       uint64
	ObjectKey string
	Raw       []byte
}

type historyConflict struct {
	ID          string
	RecordID    string
	Fields      []string
	Remote      *record
	RemoteStamp map[string]fieldStamp
	Primary     *storedRecord
	DeviceName  string
	HLC         uint64
	Origin      string
	Seq         uint64
	At          time.Time
}

type conflictPayload struct {
	Remote         *record               `json:"remote,omitempty"`
	RemoteStamp    map[string]fieldStamp `json:"remoteStamps,omitempty"`
	PrimaryID      string                `json:"primaryId"`
	PrimaryDeleted bool                  `json:"primaryDeleted"`
	PrimaryRecord  *record               `json:"primaryRecord,omitempty"`
	PrimaryStamps  map[string]fieldStamp `json:"primaryStamps,omitempty"`
	PrimaryVV      map[string]uint64     `json:"primaryVv,omitempty"`
	PrimaryHidden  bool                  `json:"primaryHidden,omitempty"`
	PrimaryHLC     uint64                `json:"primaryHlc,omitempty"`
}

type stateStore struct {
	db       *sql.DB
	localKey []byte
	path     string
}

func openHistoryState(ctx context.Context, path string, localKey []byte) (*stateStore, error) {
	if path == "" || len(localKey) != 32 {
		return nil, ErrKeyUnavailable
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("history state directory: %w", err)
	}
	connector, err := sqlite.NewConnector(sqlitedsn.Build(path, sqlitedsn.Options{}))
	if err != nil {
		return nil, fmt.Errorf("history state connector: %w", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("history state open: %w", err)
	}
	_ = os.Chmod(path, stateFilePermissions)
	st := &stateStore{db: db, localKey: append([]byte(nil), localKey...), path: path}
	if err := st.migrate(ctx); err != nil {
		_ = st.close()
		return nil, err
	}
	return st, nil
}

func (s *stateStore) close() error {
	for i := range s.localKey {
		s.localKey[i] = 0
	}
	if s.db != nil {
		return s.db.Close()
	}
	return nil
}

func (s *stateStore) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS records(
			record_id TEXT PRIMARY KEY,
			payload BLOB NOT NULL,
			stamps TEXT NOT NULL,
			vv TEXT NOT NULL,
			deleted INTEGER NOT NULL DEFAULT 0,
			hidden INTEGER NOT NULL DEFAULT 0,
			hlc INTEGER NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS outbox(
			seq INTEGER PRIMARY KEY,
			object_key TEXT NOT NULL UNIQUE,
			payload BLOB NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS cursors(origin TEXT PRIMARY KEY, last_seq INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS conflicts(
			id TEXT PRIMARY KEY,
			record_id TEXT NOT NULL,
			fields TEXT NOT NULL,
			payload BLOB NOT NULL,
			device_name TEXT NOT NULL,
			hlc INTEGER NOT NULL,
			origin TEXT NOT NULL,
			seq INTEGER NOT NULL,
			created_at TEXT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("history state migrate: %w", err)
		}
	}
	return nil
}

func (s *stateStore) getMeta(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key=?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (s *stateStore) setMetaTx(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *stateStore) setMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *stateStore) metaInt(ctx context.Context, key string) (int64, error) {
	value, ok, err := s.getMeta(ctx, key)
	if err != nil || !ok || value == "" {
		return 0, err
	}
	var out int64
	_, err = fmt.Sscanf(value, "%d", &out)
	return out, err
}

func (s *stateStore) metaUint(ctx context.Context, key string) (uint64, error) {
	value, ok, err := s.getMeta(ctx, key)
	if err != nil || !ok || value == "" {
		return 0, err
	}
	var out uint64
	_, err = fmt.Sscanf(value, "%d", &out)
	return out, err
}

func (s *stateStore) setMetaInt(ctx context.Context, tx *sql.Tx, key string, value int64) error {
	return s.setMetaTx(ctx, tx, key, fmt.Sprintf("%d", value))
}

func (s *stateStore) setMetaUint(ctx context.Context, tx *sql.Tx, key string, value uint64) error {
	return s.setMetaTx(ctx, tx, key, fmt.Sprintf("%d", value))
}

func (s *stateStore) loadConfig(ctx context.Context) (config, error) {
	cfg := config{Version: Version}
	raw, ok, err := s.getMeta(ctx, "config")
	if err != nil {
		return cfg, err
	}
	if !ok || strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return config{}, ErrIntegrity
	}
	if cfg.Version == 0 {
		cfg.Version = Version
	}
	if cfg.Version != Version {
		return config{}, ErrIntegrity
	}
	return cfg, nil
}

func (s *stateStore) saveConfig(ctx context.Context, cfg config) error {
	cfg.Version = Version
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.setMeta(ctx, "config", string(raw))
}

func historyLocalAAD(recordID string) []byte {
	return []byte("qterm/history/v1/local\x00" + recordTag(recordID))
}

func (s *stateStore) sealLocalBytes(aad []byte, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.localKey)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, ErrKeyUnavailable
	}
	ct := gcm.Seal(nil, nonce, plain, aad)
	out := make([]byte, 0, len(nonce)+len(ct))
	out = append(out, nonce...)
	out = append(out, ct...)
	return out, nil
}

func (s *stateStore) openLocalBytes(aad []byte, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(s.localKey)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrKeyUnavailable
	}
	if len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return nil, ErrIntegrity
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], aad)
	if err != nil {
		return nil, ErrIntegrity
	}
	return plain, nil
}

func (s *stateStore) loadRecords(ctx context.Context) (map[string]*storedRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT record_id,payload,stamps,vv,deleted,hidden,hlc,updated_at FROM records`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]*storedRecord)
	for rows.Next() {
		var id string
		var payload []byte
		var stampsRaw, vvRaw, updatedRaw string
		var deleted, hidden int
		var hlc uint64
		if err := rows.Scan(&id, &payload, &stampsRaw, &vvRaw, &deleted, &hidden, &hlc, &updatedRaw); err != nil {
			return nil, err
		}
		var plain []byte
		var rec *record
		if len(payload) > 0 {
			plain, err = s.openLocalBytes(historyLocalAAD(id), payload)
			if err != nil {
				return nil, ErrIntegrity
			}
			var r record
			if err := json.Unmarshal(plain, &r); err != nil {
				clear(plain)
				return nil, ErrIntegrity
			}
			clear(plain)
			rec = &r
		}
		var stamps map[string]fieldStamp
		if err := json.Unmarshal([]byte(stampsRaw), &stamps); err != nil {
			return nil, ErrIntegrity
		}
		var vv map[string]uint64
		if err := json.Unmarshal([]byte(vvRaw), &vv); err != nil {
			return nil, ErrIntegrity
		}
		updated, _ := time.Parse(time.RFC3339Nano, updatedRaw)
		out[id] = &storedRecord{ID: id, Record: rec, Stamps: stamps, VV: vv, Deleted: deleted != 0, Hidden: hidden != 0, HLC: hlc, UpdatedAt: updated}
	}
	return out, rows.Err()
}

func (s *stateStore) writeRecordTx(ctx context.Context, tx *sql.Tx, rec *storedRecord) error {
	var payload []byte
	if rec.Record != nil {
		plain, err := rec.Record.canonicalJSON()
		if err != nil {
			return err
		}
		payload, err = s.sealLocalBytes(historyLocalAAD(rec.ID), plain)
		clear(plain)
		if err != nil {
			return err
		}
	}
	if payload == nil {

		payload = []byte{}
	}
	stampsRaw, err := json.Marshal(rec.Stamps)
	if err != nil {
		return err
	}
	vvRaw, err := json.Marshal(rec.VV)
	if err != nil {
		return err
	}
	updated := rec.UpdatedAt
	if updated.IsZero() {
		updated = time.Now().UTC()
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO records(record_id,payload,stamps,vv,deleted,hidden,hlc,updated_at) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(record_id) DO UPDATE SET payload=excluded.payload, stamps=excluded.stamps, vv=excluded.vv, deleted=excluded.deleted, hidden=excluded.hidden, hlc=excluded.hlc, updated_at=excluded.updated_at`,
		rec.ID, payload, string(stampsRaw), string(vvRaw), boolInt(rec.Deleted), boolInt(rec.Hidden), rec.HLC, updated.UTC().Format(time.RFC3339Nano))
	return err
}

func (s *stateStore) deleteRecordTx(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM records WHERE record_id=?`, id)
	return err
}

func (s *stateStore) loadOutbox(ctx context.Context) ([]outboxItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq,object_key,payload FROM outbox ORDER BY seq ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []outboxItem
	for rows.Next() {
		var item outboxItem
		if err := rows.Scan(&item.Seq, &item.ObjectKey, &item.Raw); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *stateStore) insertOutboxTx(ctx context.Context, tx *sql.Tx, item outboxItem) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox(seq,object_key,payload) VALUES(?,?,?)`, item.Seq, item.ObjectKey, item.Raw)
	return err
}

func (s *stateStore) deleteOutboxTx(ctx context.Context, tx *sql.Tx, seq uint64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM outbox WHERE seq=?`, seq)
	return err
}

func (s *stateStore) loadCursors(ctx context.Context) (map[string]uint64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT origin,last_seq FROM cursors`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]uint64)
	for rows.Next() {
		var origin string
		var seq uint64
		if err := rows.Scan(&origin, &seq); err != nil {
			return nil, err
		}
		out[origin] = seq
	}
	return out, rows.Err()
}

func (s *stateStore) setCursorTx(ctx context.Context, tx *sql.Tx, origin string, seq uint64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO cursors(origin,last_seq) VALUES(?,?) ON CONFLICT(origin) DO UPDATE SET last_seq=MAX(last_seq,excluded.last_seq)`, origin, seq)
	return err
}

func (s *stateStore) loadConflicts(ctx context.Context) ([]*historyConflict, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,record_id,fields,payload,device_name,hlc,origin,seq,created_at FROM conflicts ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*historyConflict
	for rows.Next() {
		var c historyConflict
		var fieldsRaw, createdRaw string
		var payload []byte
		if err := rows.Scan(&c.ID, &c.RecordID, &fieldsRaw, &payload, &c.DeviceName, &c.HLC, &c.Origin, &c.Seq, &createdRaw); err != nil {
			return nil, err
		}
		var fields []string
		if err := json.Unmarshal([]byte(fieldsRaw), &fields); err != nil {
			return nil, ErrIntegrity
		}
		c.Fields = fields
		if len(payload) == 0 {
			return nil, ErrIntegrity
		}
		plain, err := s.openLocalBytes(historyLocalAAD(c.RecordID), payload)
		if err != nil {
			return nil, ErrIntegrity
		}
		var p conflictPayload
		if err := json.Unmarshal(plain, &p); err != nil {
			clear(plain)
			return nil, ErrIntegrity
		}
		clear(plain)
		c.Remote = p.Remote
		c.RemoteStamp = p.RemoteStamp
		c.Primary = &storedRecord{ID: p.PrimaryID, Record: p.PrimaryRecord, Stamps: p.PrimaryStamps, VV: p.PrimaryVV, Deleted: p.PrimaryDeleted, Hidden: p.PrimaryHidden, HLC: p.PrimaryHLC}
		c.At, _ = time.Parse(time.RFC3339Nano, createdRaw)
		out = append(out, &c)
	}
	return out, rows.Err()
}

func (s *stateStore) saveConflictTx(ctx context.Context, tx *sql.Tx, c *historyConflict) error {
	p := conflictPayload{
		Remote:         c.Remote,
		RemoteStamp:    c.RemoteStamp,
		PrimaryID:      c.RecordID,
		PrimaryDeleted: c.Primary != nil && c.Primary.Deleted,
		PrimaryHidden:  c.Primary != nil && c.Primary.Hidden,
		PrimaryHLC:     c.Primary.HLC,
	}
	if c.Primary != nil {
		p.PrimaryRecord = c.Primary.Record
		p.PrimaryStamps = c.Primary.Stamps
		p.PrimaryVV = c.Primary.VV
	}
	plain, err := json.Marshal(p)
	if err != nil {
		return err
	}
	payload, err := s.sealLocalBytes(historyLocalAAD(c.RecordID), plain)
	clear(plain)
	if err != nil {
		return err
	}
	fieldsRaw, err := json.Marshal(c.Fields)
	if err != nil {
		return err
	}
	at := c.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO conflicts(id,record_id,fields,payload,device_name,hlc,origin,seq,created_at) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET record_id=excluded.record_id,fields=excluded.fields,payload=excluded.payload,device_name=excluded.device_name,hlc=excluded.hlc,origin=excluded.origin,seq=excluded.seq,created_at=excluded.created_at`,
		c.ID, c.RecordID, string(fieldsRaw), payload, c.DeviceName, c.HLC, c.Origin, c.Seq, at.UTC().Format(time.RFC3339Nano))
	return err
}

func (s *stateStore) deleteConflictTx(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	res, err := tx.ExecContext(ctx, `DELETE FROM conflicts WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *stateStore) conflictCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts`).Scan(&n)
	return n, err
}

func (s *stateStore) pendingOutbox(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox`).Scan(&n)
	return n, err
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
