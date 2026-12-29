package e2esync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"changeme/internal/assetdata"
	"changeme/internal/backup"
	"changeme/internal/model"
	"changeme/internal/tunnel"
)

type syncRecord struct {
	Collection string
	RecordID   string
	Data       []byte
}

type syncPreferenceRecord struct {
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
}

type syncKnownHostRecord struct {
	Line string `json:"line"`
}

func putRecord(records map[string]syncRecord, collection, id string, value any) error {
	if !validCollection(collection) || !validRecordID(id) {
		return ErrInvalidInput
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode %s record: %w", collection, err)
	}
	if len(raw) > MaxRecordBytes {
		return ErrInvalidInput
	}
	records[recordKey(collection, id)] = syncRecord{Collection: collection, RecordID: id, Data: raw}
	return nil
}

func filterSyncRecords(records map[string]syncRecord, selection syncScopeSelection) map[string]syncRecord {
	out := make(map[string]syncRecord, len(records))
	for key, rec := range records {
		if selection.hasCollection(rec.Collection) {
			out[key] = rec
		}
	}
	return out
}

func recordsFromSnapshot(snapshot assetdata.Snapshot, includeCredentials bool) (map[string]syncRecord, error) {
	return recordsFromState(StateSnapshot{Assets: snapshot}, includeCredentials)
}

func recordsFromState(state StateSnapshot, includeCredentials bool) (map[string]syncRecord, error) {
	return recordsFromStateScope(state, includeCredentials, nil)
}

func recordsFromStateScope(state StateSnapshot, includeCredentials bool, scope []string) (map[string]syncRecord, error) {
	selection, err := resolveSyncScope(scope, includeCredentials)
	if err != nil {
		return nil, err
	}
	if selection.allAssets {
		if err := state.Assets.Validate(); err != nil {
			return nil, ErrIntegrity
		}
	} else if err := validatePartialSyncAssets(state.Assets, selection); err != nil {
		return nil, err
	}
	records := make(map[string]syncRecord)
	if err := appendAssetRecordsScope(records, state.Assets, selection); err != nil {
		return nil, err
	}

	prefKeys := make([]string, 0, len(state.Preferences))
	for key := range state.Preferences {
		prefKeys = append(prefKeys, key)
	}
	sort.Strings(prefKeys)
	for _, key := range prefKeys {
		value := state.Preferences[key]
		if !backup.IsSyncablePreferenceKey(key) {
			return nil, ErrIntegrity
		}
		switch key {
		case backup.SyncableSettingsPreferenceKey:
			if !selection.preferences {
				continue
			}
		case backup.SyncableAIContextPreferenceKey, backup.SyncableAIRulesPreferenceKey:
			if !selection.ai {
				continue
			}
		}
		if len(value) > backup.MaxPreferenceValueBytes || !utf8.ValidString(value) || !json.Valid([]byte(value)) {
			return nil, ErrIntegrity
		}
		switch key {
		case backup.SyncableSettingsPreferenceKey:
			filtered, ok := backup.FilterSyncableSettings(value)
			if !ok {
				return nil, ErrIntegrity
			}
			if filtered == "" {
				continue
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(filtered), &fields); err != nil {
				return nil, ErrIntegrity
			}
			fieldNames := make([]string, 0, len(fields))
			for field := range fields {
				fieldNames = append(fieldNames, field)
			}
			sort.Strings(fieldNames)
			for _, field := range fieldNames {
				raw := fields[field]
				if !backup.IsSyncableSettingField(field) || len(raw) == 0 || !json.Valid(raw) {
					return nil, ErrIntegrity
				}
				if err := putRecord(records, collectionPreference, field, syncPreferenceRecord{Field: field, Value: raw}); err != nil {
					return nil, err
				}
			}
		case backup.SyncableAIContextPreferenceKey:
			_, canonical, err := NormalizeAIContextPreference(value)
			if err != nil {
				return nil, err
			}
			if err := putRecord(records, collectionAIContext, key, json.RawMessage(canonical)); err != nil {
				return nil, err
			}
		case backup.SyncableAIRulesPreferenceKey:
			doc, canonical, err := NormalizeAIRulesPreference(value)
			if err != nil {
				return nil, err
			}

			if len(doc.Rules) == 0 {
				continue
			}
			if err := putRecord(records, collectionAIRules, key, json.RawMessage(canonical)); err != nil {
				return nil, err
			}
		default:
			return nil, ErrIntegrity
		}
	}

	if selection.knownHosts {
		seenHosts := make(map[string]struct{}, len(state.KnownHosts))
		for _, raw := range state.KnownHosts {
			line, err := normalizeKnownHostLine(raw)
			if err != nil {
				return nil, err
			}
			if _, duplicate := seenHosts[line]; duplicate {
				continue
			}
			seenHosts[line] = struct{}{}
			if err := putRecord(records, collectionKnownHost, knownHostRecordID(line), syncKnownHostRecord{Line: line}); err != nil {
				return nil, err
			}
		}
	}
	return records, nil
}

func appendAssetRecordsScope(records map[string]syncRecord, snapshot assetdata.Snapshot, selection syncScopeSelection) error {
	if selection.hosts {
		for _, item := range snapshot.Hosts {
			if err := putRecord(records, collectionHost, item.ID, item); err != nil {
				return err
			}
		}
	}
	if selection.groups {
		for _, item := range snapshot.Groups {
			if err := putRecord(records, collectionGroup, item.ID, item); err != nil {
				return err
			}
		}
	}
	if selection.snippets {
		for _, item := range snapshot.Snippets {
			if err := putRecord(records, collectionSnippet, item.ID, item); err != nil {
				return err
			}
		}
		for _, item := range snapshot.SnippetGroups {
			if err := putRecord(records, collectionSnippetGrp, item.ID, item); err != nil {
				return err
			}
		}
	}
	if selection.proxies {
		for _, item := range snapshot.Proxies {
			if err := putRecord(records, collectionProxy, item.ID, item); err != nil {
				return err
			}
		}
	}
	if selection.promptRules {
		for _, item := range snapshot.CredentialPromptRules {
			if err := putRecord(records, collectionPromptRule, item.ID, item); err != nil {
				return err
			}
		}
	}
	if selection.credentials {
		for _, item := range snapshot.Credentials {
			if err := putRecord(records, collectionCredential, item.ID, item); err != nil {
				return err
			}
		}
	}
	return nil
}

func snapshotFromRecords(records map[string]syncRecord, createdAt time.Time) (assetdata.Snapshot, error) {
	state, err := stateFromRecords(records, createdAt)
	if err != nil {
		return assetdata.Snapshot{}, err
	}
	return state.Assets, nil
}

func stateFromRecords(records map[string]syncRecord, createdAt time.Time) (StateSnapshot, error) {

	return stateFromRecordsScope(records, createdAt, nil, true)
}

func stateFromRecordsScope(records map[string]syncRecord, createdAt time.Time, scope []string, includeCredentials bool) (StateSnapshot, error) {
	selection, err := resolveSyncScope(scope, includeCredentials)
	if err != nil {
		return StateSnapshot{}, err
	}
	snapshot := assetdata.Snapshot{Version: 1, CreatedAt: createdAt.UTC()}
	preferences := make(map[string]string)
	settingsFields := make(map[string]json.RawMessage)
	knownHosts := make([]string, 0)
	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		rec := records[key]
		if !validCollection(rec.Collection) {
			return StateSnapshot{}, ErrIntegrity
		}
		if !selection.hasCollection(rec.Collection) {
			continue
		}
		if !validRecordID(rec.RecordID) || recordKey(rec.Collection, rec.RecordID) != key {
			return StateSnapshot{}, ErrIntegrity
		}
		if len(rec.Data) == 0 || len(rec.Data) > MaxRecordBytes || !json.Valid(rec.Data) {
			return StateSnapshot{}, ErrIntegrity
		}
		switch rec.Collection {
		case collectionHost:
			var item assetdata.Host
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.Hosts = append(snapshot.Hosts, item)
		case collectionGroup:
			var item model.Group
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.Groups = append(snapshot.Groups, item)
		case collectionSnippet:
			var item assetdata.Snippet
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.Snippets = append(snapshot.Snippets, item)
		case collectionSnippetGrp:
			var item model.Group
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.SnippetGroups = append(snapshot.SnippetGroups, item)
		case collectionCredential:
			var item assetdata.Credential
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.Credentials = append(snapshot.Credentials, item)
		case collectionProxy:
			var item assetdata.Proxy
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.Proxies = append(snapshot.Proxies, item)
		case collectionPromptRule:
			var item model.CredentialPromptRule
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			snapshot.CredentialPromptRules = append(snapshot.CredentialPromptRules, item)
		case collectionPreference:
			var item syncPreferenceRecord
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			if item.Field == "" || item.Field != rec.RecordID || !backup.IsSyncableSettingField(item.Field) {
				return StateSnapshot{}, ErrIntegrity
			}
			if len(item.Value) == 0 || len(item.Value) > backup.MaxPreferenceValueBytes || !json.Valid(item.Value) {
				return StateSnapshot{}, ErrIntegrity
			}
			if _, duplicate := settingsFields[item.Field]; duplicate {
				return StateSnapshot{}, ErrIntegrity
			}
			settingsFields[item.Field] = append(json.RawMessage(nil), item.Value...)
		case collectionAIContext:
			if rec.RecordID != backup.SyncableAIContextPreferenceKey {
				return StateSnapshot{}, ErrIntegrity
			}
			settings, _, err := NormalizeAIContextPreference(string(rec.Data))
			if err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			if _, duplicate := preferences[backup.SyncableAIContextPreferenceKey]; duplicate {
				return StateSnapshot{}, ErrIntegrity
			}
			canonical, err := json.Marshal(settings)
			if err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			preferences[backup.SyncableAIContextPreferenceKey] = string(canonical)
		case collectionAIRules:
			if rec.RecordID != backup.SyncableAIRulesPreferenceKey {
				return StateSnapshot{}, ErrIntegrity
			}
			doc, canonical, err := NormalizeAIRulesPreference(string(rec.Data))
			if err != nil {
				return StateSnapshot{}, ErrIntegrity
			}

			if len(doc.Rules) == 0 {
				continue
			}
			if _, duplicate := preferences[backup.SyncableAIRulesPreferenceKey]; duplicate {
				return StateSnapshot{}, ErrIntegrity
			}
			preferences[backup.SyncableAIRulesPreferenceKey] = string(canonical)
		case collectionKnownHost:
			var item syncKnownHostRecord
			if err := json.Unmarshal(rec.Data, &item); err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			line, err := normalizeKnownHostLine(item.Line)
			if err != nil {
				return StateSnapshot{}, ErrIntegrity
			}
			if rec.RecordID != knownHostRecordID(line) {
				return StateSnapshot{}, ErrIntegrity
			}
			knownHosts = append(knownHosts, line)
		default:
			return StateSnapshot{}, ErrIntegrity
		}
	}
	if len(settingsFields) > 0 {
		data, err := json.Marshal(settingsFields)
		if err != nil {
			return StateSnapshot{}, ErrIntegrity
		}
		preferences[backup.SyncableSettingsPreferenceKey] = string(data)
	}
	if selection.allAssets {
		if err := snapshot.Validate(); err != nil {
			return StateSnapshot{}, ErrIntegrity
		}
	} else if err := validatePartialSyncAssets(snapshot, selection); err != nil {
		return StateSnapshot{}, err
	}
	sort.Strings(knownHosts)
	return StateSnapshot{Assets: snapshot, Preferences: preferences, KnownHosts: knownHosts}, nil
}

func validatePartialSyncAssets(snapshot assetdata.Snapshot, selection syncScopeSelection) error {
	invalid := ErrIntegrity
	checkUnique := func(ids []string) (map[string]bool, error) {
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if !validRecordID(id) || seen[id] {
				return nil, invalid
			}
			seen[id] = true
		}
		return seen, nil
	}
	if selection.hosts {
		ids := make([]string, 0, len(snapshot.Hosts))
		for _, h := range snapshot.Hosts {
			ids = append(ids, h.ID)
			if strings.TrimSpace(h.Name) == "" || strings.TrimSpace(h.Address) == "" || h.Port < 1 || h.Port > 65535 {
				return invalid
			}
		}
		if _, err := checkUnique(ids); err != nil {
			return err
		}
	}
	if selection.groups {
		ids := make([]string, 0, len(snapshot.Groups))
		for _, g := range snapshot.Groups {
			ids = append(ids, g.ID)
			if strings.TrimSpace(g.Name) == "" {
				return invalid
			}
		}
		if _, err := checkUnique(ids); err != nil {
			return err
		}
	}
	if selection.snippets {
		ids := make([]string, 0, len(snapshot.Snippets))
		for _, s := range snapshot.Snippets {
			ids = append(ids, s.ID)
			if strings.TrimSpace(s.Name) == "" {
				return invalid
			}
		}
		if _, err := checkUnique(ids); err != nil {
			return err
		}
		groupIDs := make([]string, 0, len(snapshot.SnippetGroups))
		for _, g := range snapshot.SnippetGroups {
			groupIDs = append(groupIDs, g.ID)
			if strings.TrimSpace(g.Name) == "" {
				return invalid
			}
		}
		if _, err := checkUnique(groupIDs); err != nil {
			return err
		}
	}
	if selection.proxies {
		ids := make([]string, 0, len(snapshot.Proxies))
		for _, p := range snapshot.Proxies {
			ids = append(ids, p.ID)
			if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Host) == "" ||
				p.Port < 1 || p.Port > 65535 || !model.ValidProxyMode(p.Mode) || p.Mode == model.ProxyModeNone ||
				len(p.Username) > 1024 || len(p.Password) > 16<<20 {
				return invalid
			}
		}
		if _, err := checkUnique(ids); err != nil {
			return err
		}
	}
	if selection.promptRules {
		ids := make([]string, 0, len(snapshot.CredentialPromptRules))
		for _, rule := range snapshot.CredentialPromptRules {
			ids = append(ids, rule.ID)
		}
		if _, err := checkUnique(ids); err != nil {
			return err
		}
	}
	if selection.credentials {
		ids := make([]string, 0, len(snapshot.Credentials))
		for _, c := range snapshot.Credentials {
			ids = append(ids, c.ID)
			if !c.Kind.Valid() || strings.TrimSpace(c.Name) == "" || len(c.Value) == 0 || len(c.Value) > 16<<20 {
				return invalid
			}
		}
		if _, err := checkUnique(ids); err != nil {
			return err
		}
	}
	return nil
}

func NormalizeAIContextPreference(raw string) (model.AIContextSettings, []byte, error) {
	trimmed := bytes.TrimSpace([]byte(raw))
	if len(trimmed) == 0 || len(raw) > backup.MaxPreferenceValueBytes || !utf8.ValidString(raw) || trimmed[0] != '{' {
		return model.AIContextSettings{}, nil, ErrIntegrity
	}
	var settings model.AIContextSettings
	if err := json.Unmarshal(trimmed, &settings); err != nil {
		return model.AIContextSettings{}, nil, ErrIntegrity
	}
	normalized, err := model.NormalizeAIContextSettings(settings)
	if err != nil {
		return model.AIContextSettings{}, nil, ErrIntegrity
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return model.AIContextSettings{}, nil, ErrIntegrity
	}
	return normalized, data, nil
}

func NormalizeAIRulesPreference(raw string) (model.AICommandRuleImport, []byte, error) {
	trimmed := bytes.TrimSpace([]byte(raw))
	if len(trimmed) == 0 || len(raw) > backup.MaxPreferenceValueBytes || !utf8.ValidString(raw) || trimmed[0] != '{' {
		return model.AICommandRuleImport{}, nil, ErrIntegrity
	}
	var document model.AICommandRuleImport
	if err := json.Unmarshal(trimmed, &document); err != nil {
		return model.AICommandRuleImport{}, nil, ErrIntegrity
	}
	if document.Version < 0 || document.Version > model.AICommandRuleImportVersion {
		return model.AICommandRuleImport{}, nil, ErrIntegrity
	}
	if len(document.Rules) > model.MaxAICommandRules {
		return model.AICommandRuleImport{}, nil, ErrIntegrity
	}
	rules := make([]model.AICommandRule, 0, len(document.Rules))
	usedIDs := make(map[string]struct{}, len(document.Rules))
	for index, rule := range document.Rules {
		normalized, err := model.NormalizeAICommandRule(model.AICommandRuleInput{
			Pattern: rule.Pattern,
			Action:  rule.Action,
			Note:    rule.Note,
		})
		if err != nil {
			return model.AICommandRuleImport{}, nil, ErrIntegrity
		}
		id := strings.TrimSpace(rule.ID)
		if validSyncAIRuleID(id) {
			if _, duplicate := usedIDs[id]; duplicate {
				id = ""
			}
		} else {
			id = ""
		}
		if id == "" {
			id = deterministicSyncAIRuleID(normalized, index, usedIDs)
		}
		normalized.ID = id
		usedIDs[id] = struct{}{}
		rules = append(rules, normalized)
	}
	document.Version = model.AICommandRuleImportVersion
	document.Rules = rules
	data, err := json.Marshal(document)
	if err != nil || len(data) > MaxRecordBytes {
		return model.AICommandRuleImport{}, nil, ErrIntegrity
	}
	return document, data, nil
}

func validSyncAIRuleID(id string) bool {
	if id == "" || len(id) > 128 || !utf8.ValidString(id) || strings.TrimSpace(id) != id {
		return false
	}
	for _, r := range id {
		if r == '\x00' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func deterministicSyncAIRuleID(rule model.AICommandRule, occurrence int, used map[string]struct{}) string {
	for attempt := occurrence; ; attempt++ {
		material := fmt.Sprintf("qterm-sync-ai-rule/v1\x00%s\x00%s\x00%s\x00%d", rule.Pattern, rule.Action, rule.Note, attempt)
		sum := sha256.Sum256([]byte(material))
		id := "rule-" + hex.EncodeToString(sum[:8])
		if _, exists := used[id]; !exists {
			return id
		}
	}
}

func knownHostRecordID(line string) string {
	sum := sha256.Sum256([]byte(line))
	return hex.EncodeToString(sum[:])
}

func normalizeKnownHostLine(raw string) (string, error) {
	line := strings.TrimSpace(raw)
	if err := tunnel.ValidateManagedKnownHostLine(line); err != nil {
		return "", ErrIntegrity
	}
	return line, nil
}

func recordLabel(collection string, data []byte) string {
	switch collection {
	case collectionPreference:
		var fields struct {
			Field string `json:"field"`
		}
		if err := json.Unmarshal(data, &fields); err == nil {
			if label := strings.TrimSpace(fields.Field); label != "" {
				runes := []rune(label)
				if len(runes) > 120 {
					label = string(runes[:120])
				}
				return label
			}
		}
		return collection
	case collectionKnownHost:
		return "host"
	case collectionAIContext, collectionAIRules:
		return ""
	}
	var fields struct {
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(data, &fields); err == nil {
		label := strings.TrimSpace(fields.Name)
		if label == "" {
			label = strings.TrimSpace(fields.Pattern)
		}
		if label == "" {
			label = strings.TrimSpace(fields.Kind)
		}
		if label != "" {
			runes := []rune(label)
			if len(runes) > 120 {
				label = string(runes[:120])
			}
			return label
		}
	}
	return collection
}

func canonicalRecordJSON(raw []byte) ([]byte, error) {
	if len(raw) == 0 || len(raw) > MaxRecordBytes || !json.Valid(raw) {
		return nil, ErrIntegrity
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, ErrIntegrity
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, ErrIntegrity
	}
	object, ok := value.(map[string]any)
	if !ok || object == nil {
		return nil, ErrIntegrity
	}
	canonical, err := json.Marshal(object)
	if err != nil || len(canonical) > MaxRecordBytes {
		return nil, ErrIntegrity
	}
	return canonical, nil
}

func equalSyncRecordData(collection string, a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	if collection != collectionHost {
		return false
	}
	var left, right map[string]json.RawMessage
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil || left == nil || right == nil {
		return false
	}
	var leftProtocol, rightProtocol string
	if json.Unmarshal(left["protocol"], &leftProtocol) != nil || json.Unmarshal(right["protocol"], &rightProtocol) != nil ||
		leftProtocol != rightProtocol || leftProtocol == model.ProtocolSerial {
		return false
	}
	for _, field := range []string{"serialBaud", "serialDataBits", "serialParity", "serialStopBits"} {
		delete(left, field)
		delete(right, field)
	}
	return equalSyncJSONFields(left, right)
}

func equalSyncJSONFields(left, right map[string]json.RawMessage) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if other, ok := right[key]; !ok || !bytes.Equal(value, other) {
			return false
		}
	}
	return true
}

func equalSyncConflictContent(collection, id string, a, b []byte) bool {
	if equalSyncRecordData(collection, a, b) {
		return true
	}
	if collection != collectionGroup || id != "default" {
		return false
	}
	var left, right map[string]json.RawMessage
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil || left == nil || right == nil {
		return false
	}
	for _, field := range []string{"createdAt", "updatedAt"} {
		delete(left, field)
		delete(right, field)
	}
	return equalSyncJSONFields(left, right)
}
