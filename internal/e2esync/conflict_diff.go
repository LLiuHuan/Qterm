package e2esync

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ConflictDiffMaxFields = 64

	ConflictDiffMaxValueRunes = 512
)

type SyncConflictFieldDiff struct {
	Field            string `json:"field"`
	CurrentValue     string `json:"currentValue"`
	CandidateValue   string `json:"candidateValue"`
	CurrentPresent   bool   `json:"currentPresent"`
	CandidatePresent bool   `json:"candidatePresent"`
	Redacted         bool   `json:"redacted"`
	Truncated        bool   `json:"truncated"`
}

type SyncConflictDiff struct {
	ID               string                  `json:"id"`
	Collection       string                  `json:"collection"`
	Label            string                  `json:"label"`
	At               time.Time               `json:"at"`
	CurrentPresent   bool                    `json:"currentPresent"`
	CurrentDeleted   bool                    `json:"currentDeleted"`
	CandidatePresent bool                    `json:"candidatePresent"`
	Redacted         bool                    `json:"redacted"`
	Truncated        bool                    `json:"truncated"`
	Fields           []SyncConflictFieldDiff `json:"fields"`
}

func (m *Manager) GetConflictDiff(ctx context.Context, conflictID string) (SyncConflictDiff, error) {
	if ctx == nil || conflictID == "" || len(conflictID) > 128 {
		return SyncConflictDiff{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return SyncConflictDiff{}, err
	}
	if m == nil || providersMissing(m.provider, m.targets) {
		return SyncConflictDiff{}, ErrInvalidInput
	}
	ss, exists, err := m.openStateIfExists(ctx)
	if err != nil {
		return SyncConflictDiff{}, err
	}
	if !exists {
		return SyncConflictDiff{}, ErrConflictNotFound
	}
	defer ss.close()
	cfg, configured, err := ss.loadConfig(ctx)
	if err != nil {
		return SyncConflictDiff{}, err
	}
	if !configured {
		return SyncConflictDiff{}, ErrNotEnabled
	}
	selection, err := resolveSyncScope(cfg.Scope, cfg.IncludeCredentials)
	if err != nil {
		return SyncConflictDiff{}, ErrIntegrity
	}
	syncKey, localKey, err := m.keyMaterial(ctx)
	if err != nil {
		return SyncConflictDiff{}, err
	}
	defer clear(syncKey)
	defer clear(localKey)

	tx, err := ss.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SyncConflictDiff{}, fmt.Errorf("begin conflict diff: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		id, recordKeyValue, collection, recordID string
		payload                                  []byte
		hlc                                      uint64
		vvText, origin, opSeqText, createdAt     string
	)
	err = tx.QueryRowContext(ctx, `SELECT id, record_key, collection, record_id, payload, hlc, vv, origin, op_seq, created_at FROM conflicts WHERE id = ?`, conflictID).
		Scan(&id, &recordKeyValue, &collection, &recordID, &payload, &hlc, &vvText, &origin, &opSeqText, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SyncConflictDiff{}, ErrConflictNotFound
	}
	if err != nil {
		return SyncConflictDiff{}, fmt.Errorf("read sync conflict: %w", err)
	}
	if !validCollection(collection) {
		return SyncConflictDiff{}, ErrIntegrity
	}

	if !selection.hasCollection(collection) {
		return SyncConflictDiff{}, ErrInvalidInput
	}
	if !validRecordID(recordID) || recordKeyValue != recordKey(collection, recordID) || !isValidDeviceID(origin) || hlc == 0 {
		return SyncConflictDiff{}, ErrIntegrity
	}
	seq, err := strconv.ParseUint(opSeqText, 10, 64)
	if err != nil || seq == 0 || id != conflictIdentifier(recordKeyValue, origin, seq) {
		return SyncConflictDiff{}, ErrIntegrity
	}
	conflictVV, err := unmarshalVV(vvText)
	if err != nil {
		return SyncConflictDiff{}, ErrIntegrity
	}

	var (
		primaryPayload []byte
		primaryDeleted int
		primaryVVText  string
	)
	hasPrimary := true
	err = tx.QueryRowContext(ctx, `SELECT payload, deleted, vv FROM records WHERE record_key = ?`, recordKeyValue).
		Scan(&primaryPayload, &primaryDeleted, &primaryVVText)
	if errors.Is(err, sql.ErrNoRows) {
		hasPrimary = false
	} else if err != nil {
		return SyncConflictDiff{}, fmt.Errorf("read sync primary record: %w", err)
	}
	if hasPrimary {
		primaryVV, err := unmarshalVV(primaryVVText)
		if err != nil {
			return SyncConflictDiff{}, ErrIntegrity
		}

		if vvDominates(primaryVV, conflictVV) {
			return SyncConflictDiff{}, ErrConflictNotFound
		}
		if primaryDeleted != 0 && primaryDeleted != 1 {
			return SyncConflictDiff{}, ErrIntegrity
		}
	}

	diff := SyncConflictDiff{
		ID:               id,
		Collection:       collection,
		At:               recordTime(createdAt),
		CurrentPresent:   hasPrimary && primaryDeleted == 0,
		CurrentDeleted:   hasPrimary && primaryDeleted == 1,
		CandidatePresent: true,
		Fields:           []SyncConflictFieldDiff{},
	}

	plain, err := openLocal(localKey, conflictAAD(id), payload)
	if err != nil {
		return SyncConflictDiff{}, ErrIntegrity
	}
	candidateData, err := canonicalRecordJSON(plain)
	if err != nil {
		return SyncConflictDiff{}, ErrIntegrity
	}
	diff.Label = recordLabel(collection, candidateData)

	if collection == collectionCredential {
		diff.Redacted = true
		return diff, nil
	}

	var currentData []byte
	if hasPrimary {
		if primaryDeleted == 1 {

			if len(primaryPayload) != 0 {
				return SyncConflictDiff{}, ErrIntegrity
			}
		} else {
			if len(primaryPayload) == 0 {
				return SyncConflictDiff{}, ErrIntegrity
			}
			plainCurrent, err := openLocal(localKey, localRecordAAD(recordKeyValue), primaryPayload)
			if err != nil {
				return SyncConflictDiff{}, ErrIntegrity
			}
			currentData, err = canonicalRecordJSON(plainCurrent)
			if err != nil {
				return SyncConflictDiff{}, ErrIntegrity
			}
		}
	}

	var currentFields, candidateFields map[string]json.RawMessage
	if len(currentData) > 0 {
		if err := json.Unmarshal(currentData, &currentFields); err != nil {
			return SyncConflictDiff{}, ErrIntegrity
		}
	}
	if err := json.Unmarshal(candidateData, &candidateFields); err != nil {
		return SyncConflictDiff{}, ErrIntegrity
	}

	names := make([]string, 0, len(currentFields)+len(candidateFields))
	seenNames := make(map[string]struct{}, len(currentFields)+len(candidateFields))
	for name := range currentFields {
		seenNames[name] = struct{}{}
		names = append(names, name)
	}
	for name := range candidateFields {
		if _, ok := seenNames[name]; ok {
			continue
		}
		seenNames[name] = struct{}{}
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		currentRaw, currentOK := currentFields[name]
		candidateRaw, candidateOK := candidateFields[name]
		if currentOK && candidateOK {
			currentCompact, err := compactConflictValue(currentRaw)
			if err != nil {
				return SyncConflictDiff{}, ErrIntegrity
			}
			candidateCompact, err := compactConflictValue(candidateRaw)
			if err != nil {
				return SyncConflictDiff{}, ErrIntegrity
			}
			if bytes.Equal(currentCompact, candidateCompact) {
				continue
			}
		}
		entry := SyncConflictFieldDiff{
			Field:            name,
			CurrentPresent:   currentOK,
			CandidatePresent: candidateOK,
		}
		if conflictDiffSensitiveField(name) {
			entry.Redacted = true
			diff.Redacted = true
		} else {
			if currentOK {
				value, truncated, err := formatConflictDiffValue(currentRaw)
				if err != nil {
					return SyncConflictDiff{}, ErrIntegrity
				}
				entry.CurrentValue = value
				entry.Truncated = entry.Truncated || truncated
			}
			if candidateOK {
				value, truncated, err := formatConflictDiffValue(candidateRaw)
				if err != nil {
					return SyncConflictDiff{}, ErrIntegrity
				}
				entry.CandidateValue = value
				entry.Truncated = entry.Truncated || truncated
			}
			if entry.Truncated {
				diff.Truncated = true
			}
		}
		diff.Fields = append(diff.Fields, entry)
		if len(diff.Fields) >= ConflictDiffMaxFields {

			if len(names) > ConflictDiffMaxFields {
				diff.Truncated = true
			}
			break
		}
	}
	return diff, nil
}

func compactConflictValue(raw json.RawMessage) ([]byte, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func formatConflictDiffValue(raw json.RawMessage) (string, bool, error) {
	compact, err := compactConflictValue(raw)
	if err != nil {
		return "", false, err
	}
	if len(compact) > 0 && compact[0] == '"' {
		var text string
		if err := json.Unmarshal(compact, &text); err != nil {
			return "", false, err
		}
		runes := []rune(text)
		if len(runes) > ConflictDiffMaxValueRunes {
			return string(runes[:ConflictDiffMaxValueRunes]), true, nil
		}
		return text, false, nil
	}
	runes := []rune(string(compact))
	if len(runes) > ConflictDiffMaxValueRunes {
		return string(runes[:ConflictDiffMaxValueRunes]), true, nil
	}
	return string(compact), false, nil
}

func conflictDiffSensitiveField(field string) bool {
	norm := strings.ToLower(strings.TrimSpace(field))
	norm = strings.NewReplacer("_", "", "-", "").Replace(norm)
	if norm == "" {
		return false
	}
	for _, marker := range []string{
		"password", "passwd", "passphrase", "privatekey", "token",
		"secret", "credential", "apikey", "accesskey",
	} {
		if norm == marker || strings.HasSuffix(norm, marker) {
			return true
		}
	}
	return false
}
