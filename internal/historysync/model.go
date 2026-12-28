package historysync

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"changeme/internal/model"
	"changeme/internal/store"
)

const (
	Version                = 1
	MaxRecordBytes         = store.SessionHistoryRecordLimit
	HistoryObjectSizeLimit = MaxRecordBytes + 1<<20
	HistoryTextFieldLimit  = store.SessionHistoryTextFieldLimit
	HistoryNoteLimit       = store.SessionHistoryNoteLimit
	opFormat               = "qterm-history-op/v1"
	historyRemoteKeyPrefix = "qt-history-"
	historyRemoteKeySuffix = ".json"
	conflictPrefix         = "hconf-"
)

var historyFieldNames = []string{"hostName", "address", "endedAt", "status", "errorKey", "note", "archived"}

var (
	ErrInvalidInput      = errors.New("historysync: invalid input")
	ErrDisabled          = errors.New("historysync: session history sync is disabled")
	ErrE2ENotConfigured  = errors.New("historysync: e2e sync is not configured")
	ErrE2EDisabled       = errors.New("historysync: e2e sync is disabled")
	ErrTargetUnsupported = errors.New("historysync: target does not support history sync")
	ErrTargetChanged     = errors.New("historysync: target changed")
	ErrDeviceRevoked     = errors.New("historysync: device revoked")
	ErrKeyUnavailable    = errors.New("historysync: epoch key unavailable")
	ErrInvalidRecord     = errors.New("historysync: invalid record")
	ErrIntegrity         = errors.New("historysync: integrity check failed")
	ErrConflictNotFound  = errors.New("historysync: conflict not found")
	ErrBusy              = errors.New("historysync: busy")
	ErrApplyFailed       = errors.New("historysync: apply failed")
)

type FieldTooLargeError struct {
	RecordID string
	Field    string
	Limit    int
	Actual   int
	Record   bool
}

func (e *FieldTooLargeError) Error() string {
	if e.Record {
		return fmt.Sprintf("session history %s: record is %d bytes, limit %d", e.RecordID, e.Actual, e.Limit)
	}
	return fmt.Sprintf("session history %s: field %s is %d bytes, limit %d", e.RecordID, e.Field, e.Actual, e.Limit)
}

func (e *FieldTooLargeError) Unwrap() error { return ErrInvalidRecord }

func validRecordID(id string) bool {
	if id == "" || len([]byte(id)) > 1024 || !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		return false
	}
	return true
}

type ConfigureInput struct {
	SyncSessionHistory bool `json:"syncSessionHistory"`
}

type Status struct {
	Version           int        `json:"version"`
	Configured        bool       `json:"configured"`
	Enabled           bool       `json:"enabled"`
	E2EConfigured     bool       `json:"e2eConfigured"`
	E2EEnabled        bool       `json:"e2eEnabled"`
	E2EDeviceRevoked  bool       `json:"e2eDeviceRevoked"`
	TargetKind        string     `json:"targetKind"`
	TargetUnsupported bool       `json:"targetUnsupported"`
	PendingOutbox     int        `json:"pendingOutbox"`
	PendingChanges    int        `json:"pendingChanges"`
	LastSyncAt        *time.Time `json:"lastSyncAt,omitempty"`
	LastAttemptAt     *time.Time `json:"lastAttemptAt,omitempty"`
	LastErrorCode     string     `json:"lastErrorCode,omitempty"`
	LastErrorKey      string     `json:"lastErrorKey,omitempty"`
	ConflictCount     int        `json:"conflictCount"`
	DeviceID          string     `json:"deviceId,omitempty"`
	DeviceName        string     `json:"deviceName,omitempty"`
}

type SyncResult struct {
	SyncedAt  time.Time `json:"syncedAt"`
	Pushed    int       `json:"pushed"`
	Pulled    int       `json:"pulled"`
	Applied   int       `json:"applied"`
	Deleted   int       `json:"deleted"`
	Pending   int       `json:"pending"`
	Conflicts int       `json:"conflicts"`
}

type ConflictInfo struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	Fields     []string  `json:"fields"`
	DeviceName string    `json:"deviceName"`
	At         time.Time `json:"at"`
}

type ResolveChoice string

const (
	ResolveLocal  ResolveChoice = "local"
	ResolveRemote ResolveChoice = "remote"
)

type config struct {
	Version int  `json:"version"`
	Enabled bool `json:"enabled"`
}

type record struct {
	ID        string            `json:"id"`
	HostID    string            `json:"hostId"`
	StartedAt string            `json:"startedAt"`
	Fields    map[string]string `json:"fields"`
}

func canonicalTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func recordFromModel(item model.SessionHistory) (record, error) {
	if err := validateModelItem(item); err != nil {
		return record{}, err
	}
	ended := ""
	if !item.EndedAt.IsZero() {
		ended = canonicalTime(item.EndedAt)
	}
	return record{
		ID:        item.ID,
		HostID:    item.HostID,
		StartedAt: canonicalTime(item.StartedAt),
		Fields: map[string]string{
			"hostName": item.HostName,
			"address":  item.Address,
			"endedAt":  ended,
			"status":   item.Status,
			"errorKey": item.ErrorKey,
			"note":     item.Note,
			"archived": boolString(item.Archived),
		},
	}, nil
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func validateModelItem(item model.SessionHistory) error {
	if err := store.ValidateSessionHistoryItem(item); err != nil {
		var limitErr *store.SessionHistoryLimitError
		if errors.As(err, &limitErr) {
			return &FieldTooLargeError{RecordID: item.ID, Field: limitErr.Field, Limit: limitErr.Limit, Actual: limitErr.Actual, Record: limitErr.Record}
		}
		if errors.Is(err, store.ErrSessionHistoryRecordTooLarge) || errors.Is(err, store.ErrSessionHistoryFieldTooLarge) {
			return &FieldTooLargeError{RecordID: item.ID, Field: "record", Limit: MaxRecordBytes, Actual: 0, Record: true}
		}
		return fmt.Errorf("%w: %v", ErrInvalidRecord, err)
	}
	if !validRecordID(item.ID) {
		return ErrInvalidRecord
	}
	if item.HostID == "" || len([]byte(item.HostID)) > 1024 || strings.ContainsRune(item.HostID, 0) || item.StartedAt.IsZero() {
		return ErrInvalidRecord
	}
	return nil
}

func validateRecord(rec record) error {
	if !validRecordID(rec.ID) || rec.HostID == "" || len([]byte(rec.HostID)) > 1024 || strings.ContainsRune(rec.HostID, 0) {
		return ErrInvalidRecord
	}
	if _, err := time.Parse(time.RFC3339Nano, rec.StartedAt); err != nil {
		return ErrInvalidRecord
	}
	if len(rec.Fields) != len(historyFieldNames) {
		return ErrInvalidRecord
	}
	for _, name := range historyFieldNames {
		value, ok := rec.Fields[name]
		if !ok || !utf8.ValidString(value) {
			return ErrInvalidRecord
		}
		switch name {
		case "hostName", "address", "errorKey":
			if len([]byte(value)) > HistoryTextFieldLimit {
				return &FieldTooLargeError{RecordID: rec.ID, Field: name, Limit: HistoryTextFieldLimit, Actual: len([]byte(value))}
			}
		case "note":
			if len([]byte(value)) > HistoryNoteLimit {
				return &FieldTooLargeError{RecordID: rec.ID, Field: "note", Limit: HistoryNoteLimit, Actual: len([]byte(value))}
			}
		case "archived":
			if value != "0" && value != "1" {
				return ErrInvalidRecord
			}
		case "endedAt":
			if value != "" {
				if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
					return ErrInvalidRecord
				}
			}
		case "status":
			if len([]byte(value)) > HistoryTextFieldLimit {
				return ErrInvalidRecord
			}
		}
	}
	raw, err := rec.canonicalJSON()
	if err != nil || len(raw) > MaxRecordBytes {
		return &FieldTooLargeError{RecordID: rec.ID, Field: "record", Limit: MaxRecordBytes, Actual: len(raw), Record: true}
	}
	return nil
}

func (r record) canonicalJSON() ([]byte, error) {

	var b strings.Builder
	b.WriteString(`{"id":`)
	writeJSONString(&b, r.ID)
	b.WriteString(`,"hostId":`)
	writeJSONString(&b, r.HostID)
	b.WriteString(`,"startedAt":`)
	writeJSONString(&b, r.StartedAt)
	b.WriteString(`,"fields":{`)
	for i, name := range historyFieldNames {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJSONString(&b, name)
		b.WriteByte(':')
		writeJSONString(&b, r.Fields[name])
	}
	b.WriteString(`}}`)
	return []byte(b.String()), nil
}

func writeJSONString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(fmt.Sprintf(`\u%04x`, r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

func (r record) toModel() (model.SessionHistory, error) {
	started, err := time.Parse(time.RFC3339Nano, r.StartedAt)
	if err != nil {
		return model.SessionHistory{}, ErrInvalidRecord
	}
	var ended time.Time
	if v := r.Fields["endedAt"]; v != "" {
		ended, err = time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return model.SessionHistory{}, ErrInvalidRecord
		}
	}
	return model.SessionHistory{
		ID:        r.ID,
		HostID:    r.HostID,
		HostName:  r.Fields["hostName"],
		Address:   r.Fields["address"],
		StartedAt: started,
		EndedAt:   ended,
		Status:    r.Fields["status"],
		ErrorKey:  r.Fields["errorKey"],
		Note:      r.Fields["note"],
		Archived:  r.Fields["archived"] == "1",
	}, nil
}
