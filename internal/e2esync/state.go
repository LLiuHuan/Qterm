package e2esync

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"changeme/internal/sqlitedsn"

	"modernc.org/sqlite"
)

const (
	stateSchemaVersion = 1
	configMetaKey      = "config"
	nextSeqMetaKey     = "next_seq"
	lastHLCMetaKey     = "last_hlc"
)

type stateStore struct {
	db   *sql.DB
	path string
}

type deviceRow struct {
	DeviceID    string
	Name        string
	DisplayName string
	SigningKey  string
	WrappingKey string
	ApprovedBy  string
	CreatedAt   string
	Revoked     bool
	RevokedAt   string
	RevokedBy   string
}

type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func openState(ctx context.Context, path string) (*stateStore, error) {
	if ctx == nil || ctx.Err() != nil {
		if ctx == nil {
			return nil, ErrInvalidInput
		}
		return nil, ctx.Err()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create sync state directory: %w", err)
	}
	connector, err := sqlite.NewConnector(sqlitedsn.Build(path, sqlitedsn.Options{}))
	if err != nil {
		return nil, fmt.Errorf("create sync state connector: %w", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store := &stateStore{db: db, path: path}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open sync state database: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("restrict sync state database: %w", err)
		}
	}
	if err := store.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *stateStore) close() {
	if s != nil && s.db != nil {
		_ = s.db.Close()
	}
}

func (s *stateStore) migrate(ctx context.Context) error {
	schema := []string{
		`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS records (record_key TEXT PRIMARY KEY, collection TEXT NOT NULL, record_id TEXT NOT NULL, payload BLOB, deleted INTEGER NOT NULL DEFAULT 0, hlc INTEGER NOT NULL, vv TEXT NOT NULL, seen_vv TEXT NOT NULL, origin TEXT NOT NULL, op_seq INTEGER NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS outbox (seq INTEGER PRIMARY KEY, remote_key TEXT NOT NULL UNIQUE, op_json BLOB NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS cursors (origin TEXT PRIMARY KEY, last_seq INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS conflicts (id TEXT PRIMARY KEY, record_key TEXT NOT NULL, collection TEXT NOT NULL, record_id TEXT NOT NULL, payload BLOB NOT NULL, hlc INTEGER NOT NULL, vv TEXT NOT NULL, origin TEXT NOT NULL, op_seq INTEGER NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_conflicts_record_key ON conflicts(record_key)`,
		`CREATE TABLE IF NOT EXISTS devices (device_id TEXT PRIMARY KEY, name TEXT NOT NULL, signing_key TEXT NOT NULL, wrapping_key TEXT NOT NULL, approved_by TEXT NOT NULL, created_at TEXT NOT NULL, revoked INTEGER NOT NULL DEFAULT 0, revoked_at TEXT NOT NULL DEFAULT '', revoked_by TEXT NOT NULL DEFAULT '')`,
	}
	for _, statement := range schema {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize sync state schema: %w", err)
		}
	}
	value, ok, err := s.getMeta(ctx, "schema_version")
	if err != nil {
		return err
	}
	if !ok {
		return s.setMeta(ctx, "schema_version", strconv.Itoa(stateSchemaVersion))
	}
	version, err := strconv.Atoi(value)
	if err != nil || version != stateSchemaVersion {
		return ErrIntegrity
	}
	return nil
}

func (s *stateStore) getMeta(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read sync meta: %w", err)
	}
	return value, true, nil
}

func (s *stateStore) setMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("write sync meta: %w", err)
	}
	return nil
}

func (s *stateStore) setMetaTx(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("write sync meta: %w", err)
	}
	return nil
}

func (s *stateStore) loadConfig(ctx context.Context) (Config, bool, error) {
	value, ok, err := s.getMeta(ctx, configMetaKey)
	if err != nil {
		return Config{}, false, err
	}
	if !ok {
		return Config{Version: Version}, false, nil
	}
	var cfg Config
	if err := json.Unmarshal([]byte(value), &cfg); err != nil {
		return Config{}, false, ErrIntegrity
	}
	if err := validateConfig(&cfg); err != nil {
		return Config{}, false, err
	}
	return cfg, true, nil
}

func (s *stateStore) saveConfig(ctx context.Context, cfg Config) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode sync config: %w", err)
	}
	return s.setMeta(ctx, configMetaKey, string(raw))
}

func nextSequence(ctx context.Context, q dbtx) (uint64, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, nextSeqMetaKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read next sync sequence: %w", err)
	}
	seq, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || seq == 0 || seq >= 1_000_000_000_000 {
		return 0, ErrIntegrity
	}
	return seq, nil
}

func lastHLC(ctx context.Context, q dbtx) (uint64, error) {
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, lastHLCMetaKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read sync hlc: %w", err)
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, ErrIntegrity
	}
	return value, nil
}

func (s *stateStore) loadDevices(ctx context.Context, q dbtx) (map[string]deviceRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.device_id, d.name, d.signing_key, d.wrapping_key, d.approved_by, d.created_at, d.revoked, d.revoked_at, d.revoked_by, COALESCE(m.value, '') FROM devices d LEFT JOIN meta m ON m.key = 'device_display_name:' || d.device_id`)
	if err != nil {
		return nil, fmt.Errorf("list sync devices: %w", err)
	}
	defer rows.Close()
	result := make(map[string]deviceRow)
	for rows.Next() {
		var row deviceRow
		var revoked int
		if err := rows.Scan(&row.DeviceID, &row.Name, &row.SigningKey, &row.WrappingKey, &row.ApprovedBy, &row.CreatedAt, &revoked, &row.RevokedAt, &row.RevokedBy, &row.DisplayName); err != nil {
			return nil, fmt.Errorf("scan sync device: %w", err)
		}
		if row.DisplayName != "" && !validDeviceName(row.DisplayName) {
			return nil, ErrIntegrity
		}
		row.Revoked = revoked != 0
		result[row.DeviceID] = row
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sync devices: %w", err)
	}
	return result, nil
}

func assertRowIsKnownDevice(row deviceRow) error {
	if !isValidDeviceID(row.DeviceID) || !validDeviceName(row.Name) || !isValidDeviceID(row.ApprovedBy) || row.SigningKey == "" || row.WrappingKey == "" {
		return ErrIntegrity
	}
	if _, err := signingPublicKey(row.SigningKey); err != nil {
		return ErrIntegrity
	}
	if _, err := wrappingPublicKey(row.WrappingKey); err != nil {
		return ErrIntegrity
	}
	return nil
}

func (r deviceRow) record() deviceRecord {
	return deviceRecord{
		Format:      deviceRecordFormat,
		DeviceID:    r.DeviceID,
		Name:        r.Name,
		SigningKey:  r.SigningKey,
		WrappingKey: r.WrappingKey,
		CreatedAt:   r.CreatedAt,
		ApprovedBy:  r.ApprovedBy,
	}
}

func (r deviceRow) effectiveName() string {
	if r.DisplayName != "" {
		return r.DisplayName
	}
	return r.Name
}

func (r deviceRow) info() DeviceInfo {
	return DeviceInfo{
		DeviceID:   r.DeviceID,
		Name:       r.effectiveName(),
		Revoked:    r.Revoked,
		ApprovedBy: r.ApprovedBy,
		CreatedAt:  r.CreatedAt,
		RevokedAt:  r.RevokedAt,
		RevokedBy:  r.RevokedBy,
	}
}

func saveDeviceRows(ctx context.Context, q dbtx, rows []deviceRow, insertOnly bool) error {
	for _, row := range rows {
		if err := assertRowIsKnownDevice(row); err != nil {
			return err
		}
		if row.DisplayName != "" && !validDeviceName(row.DisplayName) {
			return ErrIntegrity
		}
		if insertOnly {
			if _, err := q.ExecContext(ctx, `INSERT INTO devices(device_id, name, signing_key, wrapping_key, approved_by, created_at, revoked, revoked_at, revoked_by) VALUES(?,?,?,?,?,?,?,?,?)`, row.DeviceID, row.Name, row.SigningKey, row.WrappingKey, row.ApprovedBy, row.CreatedAt, boolInt(row.Revoked), row.RevokedAt, row.RevokedBy); err != nil {
				return fmt.Errorf("insert sync device: %w", err)
			}
		} else if _, err := q.ExecContext(ctx, `UPDATE devices SET revoked = ?, revoked_at = ?, revoked_by = ? WHERE device_id = ?`, boolInt(row.Revoked), row.RevokedAt, row.RevokedBy, row.DeviceID); err != nil {
			return fmt.Errorf("update sync device: %w", err)
		}
		if row.DisplayName != "" {

			key := "device_display_name:" + row.DeviceID
			if _, err := q.ExecContext(ctx, `INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, key, row.DisplayName); err != nil {
				return fmt.Errorf("pin sync device display name: %w", err)
			}
			var pinned string
			if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&pinned); err != nil {
				return fmt.Errorf("read pinned sync device display name: %w", err)
			}
			if pinned != row.DisplayName {
				return ErrIntegrity
			}
		}
	}
	return nil
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
