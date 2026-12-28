package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"changeme/internal/model"
)

const (
	SessionHistoryTextFieldLimit = 1 << 10
	SessionHistoryNoteLimit      = 16 << 10
	SessionHistoryRecordLimit    = 64 << 10
)

var (
	ErrSessionHistoryFieldTooLarge  = errors.New("session history field too large")
	ErrSessionHistoryRecordTooLarge = errors.New("session history record too large")
)

type SessionHistoryLimitError struct {
	Field  string
	Limit  int
	Actual int
	Record bool
}

func (e *SessionHistoryLimitError) Error() string {
	if e.Record {
		return fmt.Sprintf("session history record is %d bytes, limit is %d bytes", e.Actual, e.Limit)
	}
	return fmt.Sprintf("session history field %s is %d bytes, limit is %d bytes", e.Field, e.Actual, e.Limit)
}

func (e *SessionHistoryLimitError) Unwrap() error {
	if e.Record {
		return ErrSessionHistoryRecordTooLarge
	}
	return ErrSessionHistoryFieldTooLarge
}

func ValidateSessionHistoryItem(item model.SessionHistory) error {
	if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.HostID) == "" || item.StartedAt.IsZero() {
		return errors.New("session history identifiers are required")
	}
	fields := []struct {
		name  string
		value string
		limit int
	}{
		{"hostName", item.HostName, SessionHistoryTextFieldLimit},
		{"address", item.Address, SessionHistoryTextFieldLimit},
		{"errorKey", item.ErrorKey, SessionHistoryTextFieldLimit},
		{"note", item.Note, SessionHistoryNoteLimit},
	}
	for _, field := range fields {
		if actual := len([]byte(field.value)); actual > field.limit {
			return &SessionHistoryLimitError{Field: field.name, Limit: field.limit, Actual: actual}
		}
	}
	if len([]byte(item.ID)) > 1024 || strings.ContainsRune(item.ID, 0) || strings.ContainsRune(item.HostID, 0) {
		return errors.New("session history identifiers are invalid")
	}
	if len([]byte(item.HostID)) > 1024 {
		return &SessionHistoryLimitError{Field: "hostId", Limit: 1024, Actual: len([]byte(item.HostID))}
	}
	raw, err := json.Marshal(item)
	if err != nil {
		return fmt.Errorf("encode session history: %w", err)
	}
	if len(raw) > SessionHistoryRecordLimit {
		return &SessionHistoryLimitError{Field: "record", Limit: SessionHistoryRecordLimit, Actual: len(raw), Record: true}
	}
	return nil
}

type SessionHistoryChange struct {
	Seq        int64  `json:"seq"`
	SessionID  string `json:"sessionId"`
	Kind       string `json:"kind"`
	BeforeJSON string `json:"before,omitempty"`
	AfterJSON  string `json:"after,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

type historySQLQuerier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var sessionHistorySyncMu sync.Mutex

func (s *Store) BeginSessionHistorySync() func() {
	sessionHistorySyncMu.Lock()
	return sessionHistorySyncMu.Unlock
}

func lockSessionHistorySync() func() {
	sessionHistorySyncMu.Lock()
	return sessionHistorySyncMu.Unlock
}

func (s *Store) SessionHistoryLimit() int {
	return s.sessionHistoryLimitValue()
}

func ensureHistoryChangesTable(ctx context.Context, q historySQLQuerier) error {
	_, err := q.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS history_changes (
		seq INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id TEXT NOT NULL,
		kind TEXT NOT NULL,
		before_json TEXT NOT NULL DEFAULT '',
		after_json TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`)
	if err != nil {
		return fmt.Errorf("ensure history changes table: %w", err)
	}
	if _, err := q.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_history_changes_session ON history_changes(session_id, seq)`); err != nil {
		return fmt.Errorf("ensure history changes index: %w", err)
	}
	return nil
}

func appendSessionHistoryChangeTx(ctx context.Context, tx *sql.Tx, kind string, before, after *model.SessionHistory) error {
	if err := ensureHistoryChangesTable(ctx, tx); err != nil {
		return err
	}
	var beforeRaw, afterRaw string
	sessionID := ""
	if before != nil {
		raw, err := json.Marshal(before)
		if err != nil {
			return fmt.Errorf("encode session history before image: %w", err)
		}
		beforeRaw = string(raw)
		sessionID = before.ID
	}
	if after != nil {
		raw, err := json.Marshal(after)
		if err != nil {
			return fmt.Errorf("encode session history after image: %w", err)
		}
		afterRaw = string(raw)
		sessionID = after.ID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO history_changes(session_id,kind,before_json,after_json,created_at) VALUES(?,?,?,?,?)`, sessionID, kind, beforeRaw, afterRaw, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("append session history change: %w", err)
	}
	return nil
}

func sessionHistoryRowColumns() string {
	return `id,host_id,host_name,address,started_at,ended_at,status,error_key,note,archived`
}

func scanSessionHistoryRow(scan func(dest ...any) error) (model.SessionHistory, error) {
	var item model.SessionHistory
	var started, ended string
	var archived int
	if err := scan(&item.ID, &item.HostID, &item.HostName, &item.Address, &started, &ended, &item.Status, &item.ErrorKey, &item.Note, &archived); err != nil {
		return model.SessionHistory{}, err
	}
	item.Archived = archived != 0
	var err error
	item.StartedAt, err = parseTime(started)
	if err != nil {
		return model.SessionHistory{}, fmt.Errorf("parse session history start: %w", err)
	}
	if ended != "" {
		item.EndedAt, err = parseTime(ended)
		if err != nil {
			return model.SessionHistory{}, fmt.Errorf("parse session history end: %w", err)
		}
	}
	return item, nil
}

func sessionHistoryByIDQuery(ctx context.Context, q historySQLQuerier, id string) (*model.SessionHistory, error) {
	item, err := scanSessionHistoryRow(q.QueryRowContext(ctx, `SELECT `+sessionHistoryRowColumns()+` FROM session_history WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get session history row: %w", err)
	}
	return &item, nil
}

func sessionHistoryRowsQuery(ctx context.Context, q historySQLQuerier, query string, args ...any) ([]model.SessionHistory, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.SessionHistory, 0)
	for rows.Next() {
		item, err := scanSessionHistoryRow(rows.Scan)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func sessionHistoryEqual(a, b model.SessionHistory) bool {
	return a.ID == b.ID && a.HostID == b.HostID && a.HostName == b.HostName && a.Address == b.Address &&
		a.StartedAt.Equal(b.StartedAt) && a.EndedAt.Equal(b.EndedAt) && a.Status == b.Status &&
		a.ErrorKey == b.ErrorKey && a.Note == b.Note && a.Archived == b.Archived
}

func selectTrimVictimsTx(ctx context.Context, tx *sql.Tx, limit int) ([]model.SessionHistory, error) {
	return sessionHistoryRowsQuery(ctx, tx, `SELECT `+sessionHistoryRowColumns()+` FROM session_history WHERE archived = 0 AND id NOT IN (SELECT id FROM session_history WHERE archived = 0 ORDER BY julianday(started_at) DESC, started_at DESC, id DESC LIMIT ?)`, limit)
}

func trimSessionHistoryTxLogged(ctx context.Context, tx *sql.Tx, limit int) error {
	limit, err := normalizeSessionHistoryLimit(limit)
	if err != nil {
		return err
	}
	victims, err := selectTrimVictimsTx(ctx, tx, limit)
	if err != nil {
		return fmt.Errorf("select over-limit session history: %w", err)
	}
	if len(victims) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_history WHERE archived = 0 AND id NOT IN (SELECT id FROM session_history WHERE archived = 0 ORDER BY julianday(started_at) DESC, started_at DESC, id DESC LIMIT ?)`, limit); err != nil {
		return fmt.Errorf("delete over-limit session history: %w", err)
	}
	for i := range victims {
		if err := appendSessionHistoryChangeTx(ctx, tx, "trim", &victims[i], nil); err != nil {
			return err
		}
	}
	return nil
}

func trimSessionHistoryTxUnlogged(ctx context.Context, tx *sql.Tx, limit int) ([]model.SessionHistory, error) {
	limit, err := normalizeSessionHistoryLimit(limit)
	if err != nil {
		return nil, err
	}
	victims, err := selectTrimVictimsTx(ctx, tx, limit)
	if err != nil {
		return nil, fmt.Errorf("select over-limit session history: %w", err)
	}
	if len(victims) == 0 {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_history WHERE archived = 0 AND id NOT IN (SELECT id FROM session_history WHERE archived = 0 ORDER BY julianday(started_at) DESC, started_at DESC, id DESC LIMIT ?)`, limit); err != nil {
		return nil, fmt.Errorf("delete over-limit session history: %w", err)
	}
	return victims, nil
}

func (s *Store) ListSessionHistoryChanges(ctx context.Context, afterSeq int64, limit int) ([]SessionHistoryChange, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	if err := ensureHistoryChangesTable(ctx, s.db); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq,session_id,kind,before_json,after_json,created_at FROM history_changes WHERE seq > ? ORDER BY seq ASC LIMIT ?`, afterSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("list session history changes: %w", err)
	}
	defer rows.Close()
	changes := make([]SessionHistoryChange, 0)
	for rows.Next() {
		var change SessionHistoryChange
		if err := rows.Scan(&change.Seq, &change.SessionID, &change.Kind, &change.BeforeJSON, &change.AfterJSON, &change.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan session history change: %w", err)
		}
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate session history changes: %w", err)
	}
	return changes, nil
}

func (s *Store) MaxSessionHistoryChangeSeq(ctx context.Context) (int64, error) {
	if err := ensureHistoryChangesTable(ctx, s.db); err != nil {
		return 0, err
	}
	var seq int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM history_changes`).Scan(&seq); err != nil {
		return 0, fmt.Errorf("max session history change seq: %w", err)
	}
	return seq, nil
}

func (s *Store) ApplySyncedSessionHistory(ctx context.Context, upserts []model.SessionHistory, deletes []string) ([]string, error) {
	for i := range upserts {
		if err := ValidateSessionHistoryItem(upserts[i]); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin apply synced session history: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range deletes {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM session_history WHERE id = ?`, id); err != nil {
			return nil, fmt.Errorf("delete synced session history: %w", err)
		}
	}
	for i := range upserts {
		item := upserts[i]
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_history(id,host_id,host_name,address,started_at,ended_at,status,error_key,note,archived) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET host_id=excluded.host_id,host_name=excluded.host_name,address=excluded.address,started_at=excluded.started_at,ended_at=excluded.ended_at,status=excluded.status,error_key=excluded.error_key,note=excluded.note,archived=excluded.archived`,
			item.ID, item.HostID, item.HostName, item.Address, formatTime(item.StartedAt), formatOptionalTime(item.EndedAt), item.Status, item.ErrorKey, item.Note, boolInt(item.Archived)); err != nil {
			return nil, fmt.Errorf("upsert synced session history: %w", err)
		}
	}
	trimmed, err := trimSessionHistoryTxUnlogged(ctx, tx, s.sessionHistoryLimitValue())
	if err != nil {
		return nil, fmt.Errorf("trim after synced session history apply: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit synced session history apply: %w", err)
	}
	trimmedIDs := make([]string, 0, len(trimmed))
	for i := range trimmed {
		trimmedIDs = append(trimmedIDs, trimmed[i].ID)
	}
	return trimmedIDs, nil
}
