package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"changeme/internal/assetdata"
	"changeme/internal/backup"
	"changeme/internal/e2esync"
	"changeme/internal/model"
	"changeme/internal/tunnel"
)

type syncKnownHostsSource interface {
	ManagedKnownHosts(ctx context.Context) ([]string, error)
	ReplaceManagedKnownHosts(ctx context.Context, lines []string) error
}

type appSyncProvider struct {
	service        *Service
	onAssetChanges func([]string)

	knownHosts syncKnownHostsSource
}

func (p *appSyncProvider) backup() *appBackupProvider {
	return &appBackupProvider{service: p.service}
}

func (p *appSyncProvider) knownHostsSource() (syncKnownHostsSource, error) {
	if p != nil && p.knownHosts != nil {
		return p.knownHosts, nil
	}
	if p == nil || p.service == nil || p.service.sessions == nil {
		return nil, errors.New("sync known hosts provider is not ready")
	}
	return p.service.sessions, nil
}

type appSyncScopeSelection struct {
	hosts       bool
	groups      bool
	snippets    bool
	proxies     bool
	promptRules bool
	preferences bool
	ai          bool
	knownHosts  bool
	credentials bool
	allAssets   bool
}

func resolveAppSyncScope(scope []string, includeCredentials bool) appSyncScopeSelection {
	selection := appSyncScopeSelection{credentials: includeCredentials}
	if scope == nil {
		selection.hosts = true
		selection.groups = true
		selection.snippets = true
		selection.proxies = true
		selection.promptRules = true
		selection.preferences = true
		selection.ai = true
		selection.knownHosts = true
		selection.allAssets = true
		return selection
	}
	for _, key := range scope {
		switch key {
		case e2esync.SyncScopeHosts:
			selection.hosts = true
		case e2esync.SyncScopeGroups:
			selection.groups = true
		case e2esync.SyncScopeSnippets:
			selection.snippets = true
		case e2esync.SyncScopeProxies:
			selection.proxies = true
		case e2esync.SyncScopePromptRules:
			selection.promptRules = true
		case e2esync.SyncScopePreferences:
			selection.preferences = true
		case e2esync.SyncScopeAI:
			selection.ai = true
		case e2esync.SyncScopeKnownHosts:
			selection.knownHosts = true
		}
	}
	selection.allAssets = selection.hosts && selection.groups && selection.snippets &&
		selection.proxies && selection.promptRules
	return selection
}

func (s appSyncScopeSelection) anyAssetCategory() bool {
	return s.hosts || s.groups || s.snippets || s.proxies || s.promptRules
}

func (p *appSyncProvider) CaptureState(ctx context.Context, includeCredentials bool, scope []string) (e2esync.StateSnapshot, error) {
	if p == nil || p.service == nil {
		return e2esync.StateSnapshot{}, errors.New("sync provider is not ready")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return e2esync.StateSnapshot{}, err
	}

	p.service.stateMu.RLock()
	defer p.service.stateMu.RUnlock()
	p.service.assetMu.RLock()
	defer p.service.assetMu.RUnlock()
	return p.captureStateLocked(ctx, includeCredentials, scope)
}

func (p *appSyncProvider) captureStateLocked(ctx context.Context, includeCredentials bool, scope []string) (e2esync.StateSnapshot, error) {
	selection := resolveAppSyncScope(scope, includeCredentials)
	var assets assetdata.Snapshot
	var prefs map[string]string
	needBackupCapture := selection.anyAssetCategory() || selection.credentials ||
		selection.preferences || selection.ai
	if needBackupCapture {
		captured, capturedPrefs, err := p.backup().captureBackupWithAssetLock(ctx, includeCredentials)
		if err != nil {
			return e2esync.StateSnapshot{}, err
		}
		assets, prefs = captured, capturedPrefs
	}

	if !selection.hosts {
		for i := range assets.Hosts {
			clear(assets.Hosts[i].Password)
			clear(assets.Hosts[i].ProxyPassword)
		}
		assets.Hosts = nil
	}
	if !selection.groups {
		assets.Groups = nil
	}
	if !selection.snippets {
		assets.Snippets = nil
		assets.SnippetGroups = nil
	}
	if !selection.proxies {
		for i := range assets.Proxies {
			clear(assets.Proxies[i].Password)
		}
		assets.Proxies = nil
	}
	if !selection.promptRules {
		assets.CredentialPromptRules = nil
	}
	if !selection.credentials {
		for i := range assets.Credentials {
			clear(assets.Credentials[i].Value)
		}
		assets.Credentials = nil
	}

	knownHostsLines := []string{}
	if selection.knownHosts {
		knownHosts, err := p.knownHostsSource()
		if err != nil {
			assets.Clear()
			return e2esync.StateSnapshot{}, err
		}
		lines, err := knownHosts.ManagedKnownHosts(ctx)
		if err != nil {
			assets.Clear()
			return e2esync.StateSnapshot{}, err
		}
		knownHostsLines = append(knownHostsLines, lines...)
	}
	preferenceCopy := make(map[string]string, 3)
	for key, value := range prefs {
		switch key {
		case backup.SyncableSettingsPreferenceKey:
			if selection.preferences {
				preferenceCopy[key] = value
			}
		case backup.SyncableAIContextPreferenceKey, backup.SyncableAIRulesPreferenceKey:
			if selection.ai {
				preferenceCopy[key] = value
			}
		}
	}
	return e2esync.StateSnapshot{
		Assets:      assets,
		Preferences: preferenceCopy,
		KnownHosts:  knownHostsLines,
	}, nil
}

func (p *appSyncProvider) ApplyState(ctx context.Context, state e2esync.StateSnapshot, includeCredentials bool, scope []string) error {
	return p.applyState(ctx, state, includeCredentials, scope, nil)
}

func (p *appSyncProvider) ApplyStateIfUnchanged(ctx context.Context, state e2esync.StateSnapshot, includeCredentials bool, scope []string, unchanged func(e2esync.StateSnapshot) (bool, error)) error {
	return p.applyState(ctx, state, includeCredentials, scope, unchanged)
}

func (p *appSyncProvider) applyState(ctx context.Context, state e2esync.StateSnapshot, includeCredentials bool, scope []string, unchanged func(e2esync.StateSnapshot) (bool, error)) error {
	if p == nil || p.service == nil {
		return errors.New("sync provider is not ready")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	selection := resolveAppSyncScope(scope, includeCredentials)

	if err := validateSyncAssetsForScope(state.Assets, selection); err != nil {
		return err
	}
	filteredPreferences, err := filterSyncPreferencesForScope(state.Preferences, selection)
	if err != nil {
		return err
	}
	desiredSettings, desiredContext, desiredRules, err := normalizeSyncStatePreferences(filteredPreferences)
	if err != nil {
		return err
	}
	var desiredKnownHosts []string
	if selection.knownHosts {
		desiredKnownHosts, err = normalizeSyncKnownHosts(state.KnownHosts)
		if err != nil {
			return err
		}
	}
	s := p.service
	if s.hosts == nil || s.credentials == nil || s.preferences == nil {
		return errors.New("backup data sources are not ready")
	}
	var knownHosts syncKnownHostsSource
	if selection.knownHosts {
		knownHosts, err = p.knownHostsSource()
		if err != nil {
			return err
		}
	}
	touchesAssets := selection.anyAssetCategory() || selection.credentials
	touchesPreferences := selection.preferences || selection.ai

	s.stateMu.Lock()
	s.assetMu.Lock()
	var changedKinds []string
	var applied bool
	defer func() {
		s.assetMu.Unlock()
		s.stateMu.Unlock()

		if applied && len(changedKinds) != 0 && p.onAssetChanges != nil {
			p.onAssetChanges(changedKinds)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if unchanged != nil {
		current, err := p.captureStateLocked(ctx, includeCredentials, scope)
		if err != nil {
			return err
		}
		same, err := unchanged(current)
		current.Assets.Clear()
		if err != nil {
			return err
		}
		if !same {
			return e2esync.ErrLocalChanged
		}
	}
	var previousAssets assetdata.Snapshot
	if touchesAssets || touchesPreferences {
		previousAssets, _, err = p.backup().captureBackupWithAssetLock(ctx, true)
		if err != nil {
			return err
		}
		defer previousAssets.Clear()
	}
	var priorPreferences map[string]syncPriorPreference
	if touchesPreferences {
		priorPreferences, err = readSyncPriorPreferences(ctx, s)
		if err != nil {
			return err
		}
	}
	var previousKnownHosts []string
	if selection.knownHosts {
		previousKnownHosts, err = knownHosts.ManagedKnownHosts(ctx)
		if err != nil {
			return err
		}
	}
	previousCache := s.snapshotAICommandRulesCache()

	mutations := make([]syncPreferenceMutation, 0, 3)
	appendMutation := func(key, value string, present bool) {
		prior := priorPreferences[key]
		if prior.found == present && (!present || prior.value == value) {
			return
		}
		mutations = append(mutations, syncPreferenceMutation{key: key, value: value, present: present})
	}
	if selection.preferences {

		settingsPrior := priorPreferences[backup.SyncableSettingsPreferenceKey]
		settingsValue, settingsPresent, err := mergeSyncSettingsForApply(settingsPrior.value, settingsPrior.found, desiredSettings)
		if err != nil {
			return err
		}
		appendMutation(backup.SyncableSettingsPreferenceKey, settingsValue, settingsPresent)
	}
	if selection.ai {
		if desiredContext != nil {
			appendMutation(backup.SyncableAIContextPreferenceKey, *desiredContext, true)
		} else {
			appendMutation(backup.SyncableAIContextPreferenceKey, "", false)
		}
		if desiredRules != nil {
			appendMutation(backup.SyncableAIRulesPreferenceKey, *desiredRules, true)
		} else {
			appendMutation(backup.SyncableAIRulesPreferenceKey, "", false)
		}
	}

	rollback := func(cause error) error {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		var rollbackErrs []error
		restorePreference := func(key string) {
			prior := priorPreferences[key]
			if prior.found {
				if err := s.SetPreference(rollbackCtx, key, prior.value); err != nil {
					rollbackErrs = append(rollbackErrs, err)
				}
			} else if err := s.preferences.Delete(rollbackCtx, key); err != nil {
				rollbackErrs = append(rollbackErrs, err)
			}
		}
		if selection.preferences {
			restorePreference(backup.SyncableSettingsPreferenceKey)
		}
		if selection.ai {
			restorePreference(backup.SyncableAIContextPreferenceKey)
			restorePreference(backup.SyncableAIRulesPreferenceKey)
			s.restoreAICommandRulesCache(previousCache)
		}
		if selection.knownHosts {
			if err := knownHosts.ReplaceManagedKnownHosts(rollbackCtx, previousKnownHosts); err != nil {
				rollbackErrs = append(rollbackErrs, err)
			}
		}
		if touchesAssets {
			if err := p.backup().restoreBackupWithAssetLock(rollbackCtx, previousAssets, nil, true); err != nil {
				rollbackErrs = append(rollbackErrs, err)
			}
		}
		if len(rollbackErrs) > 0 {
			return errors.Join(append([]error{cause}, rollbackErrs...)...)
		}
		return cause
	}

	if touchesAssets {
		merged, mergeErr := mergeSyncAssetsForApply(previousAssets, state.Assets, selection, includeCredentials)
		if mergeErr != nil {
			return mergeErr
		}
		defer merged.Clear()
		changedKinds = syncAssetChangeKinds(previousAssets, merged)
		if err := p.backup().restoreBackupWithAssetLock(ctx, merged, nil, true); err != nil {
			return err
		}
	}

	for _, mutation := range mutations {
		if mutation.present {
			if err := s.SetPreference(ctx, mutation.key, mutation.value); err != nil {
				return rollback(err)
			}
		} else if err := s.preferences.Delete(ctx, mutation.key); err != nil {
			return rollback(err)
		}
	}
	if selection.ai {
		if err := s.refreshAICommandRulesCache(); err != nil {
			return rollback(err)
		}
	}

	if selection.knownHosts {
		if err := knownHosts.ReplaceManagedKnownHosts(ctx, desiredKnownHosts); err != nil {
			return rollback(err)
		}
	}
	applied = true
	return nil
}

func filterSyncPreferencesForScope(prefs map[string]string, selection appSyncScopeSelection) (map[string]string, error) {
	filtered := make(map[string]string, 3)
	if prefs == nil || (!selection.preferences && !selection.ai) {
		return filtered, nil
	}
	for key, value := range prefs {
		switch key {
		case backup.SyncableSettingsPreferenceKey:
			if selection.preferences {
				filtered[key] = value
			}
		case backup.SyncableAIContextPreferenceKey, backup.SyncableAIRulesPreferenceKey:
			if selection.ai {
				filtered[key] = value
			}
		default:
			return nil, fmt.Errorf("%w: unsupported preference key", e2esync.ErrIntegrity)
		}
	}
	return filtered, nil
}

func validateSyncAssetsForScope(assets assetdata.Snapshot, selection appSyncScopeSelection) error {
	if selection.allAssets {
		return assets.Validate()
	}
	invalid := errors.New("invalid asset snapshot")
	validID := func(id string) bool {
		return id != "" && len(id) <= 1024 && utf8.ValidString(id) && !strings.ContainsRune(id, '\x00')
	}
	checkUnique := func(ids []string) bool {
		seen := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			if _, duplicate := seen[id]; duplicate {
				return false
			}
			seen[id] = struct{}{}
		}
		return true
	}
	if selection.hosts {
		ids := make([]string, 0, len(assets.Hosts))
		for _, host := range assets.Hosts {
			ids = append(ids, host.ID)
			if !validID(host.ID) || strings.TrimSpace(host.Name) == "" || strings.TrimSpace(host.Address) == "" ||
				host.Port < 1 || host.Port > 65535 {
				return invalid
			}
		}
		if !checkUnique(ids) {
			return invalid
		}
	}
	if selection.groups {
		ids := make([]string, 0, len(assets.Groups))
		for _, group := range assets.Groups {
			ids = append(ids, group.ID)
			if !validID(group.ID) || strings.TrimSpace(group.Name) == "" {
				return invalid
			}
		}
		if !checkUnique(ids) {
			return invalid
		}
	}
	if selection.snippets {
		ids := make([]string, 0, len(assets.Snippets))
		for _, snippet := range assets.Snippets {
			ids = append(ids, snippet.ID)
			if !validID(snippet.ID) || strings.TrimSpace(snippet.Name) == "" {
				return invalid
			}
		}
		if !checkUnique(ids) {
			return invalid
		}
		groupIDs := make([]string, 0, len(assets.SnippetGroups))
		for _, group := range assets.SnippetGroups {
			groupIDs = append(groupIDs, group.ID)
			if !validID(group.ID) || strings.TrimSpace(group.Name) == "" {
				return invalid
			}
		}
		if !checkUnique(groupIDs) {
			return invalid
		}
	}
	if selection.proxies {
		ids := make([]string, 0, len(assets.Proxies))
		for _, proxy := range assets.Proxies {
			ids = append(ids, proxy.ID)
			if !validID(proxy.ID) || strings.TrimSpace(proxy.Name) == "" || strings.TrimSpace(proxy.Host) == "" ||
				proxy.Port < 1 || proxy.Port > 65535 || !model.ValidProxyMode(proxy.Mode) ||
				proxy.Mode == model.ProxyModeNone || len(proxy.Username) > 1024 || len(proxy.Password) > 16<<20 {
				return invalid
			}
		}
		if !checkUnique(ids) {
			return invalid
		}
	}
	if selection.promptRules {
		ids := make([]string, 0, len(assets.CredentialPromptRules))
		for _, rule := range assets.CredentialPromptRules {
			ids = append(ids, rule.ID)
			if !validID(rule.ID) {
				return invalid
			}
		}
		if !checkUnique(ids) {
			return invalid
		}
	}
	if selection.credentials {
		ids := make([]string, 0, len(assets.Credentials))
		for _, credential := range assets.Credentials {
			ids = append(ids, credential.ID)
			if !validID(credential.ID) || !credential.Kind.Valid() || strings.TrimSpace(credential.Name) == "" ||
				len(credential.Value) == 0 || len(credential.Value) > 16<<20 {
				return invalid
			}
		}
		if !checkUnique(ids) {
			return invalid
		}
	}
	return nil
}

func cloneSyncAssetSnapshot(in assetdata.Snapshot) assetdata.Snapshot {
	out := in
	out.Hosts = make([]assetdata.Host, len(in.Hosts))
	for i, host := range in.Hosts {
		out.Hosts[i] = host
		out.Hosts[i].Password = bytes.Clone(host.Password)
		out.Hosts[i].ProxyPassword = bytes.Clone(host.ProxyPassword)
	}
	out.Groups = append([]model.Group(nil), in.Groups...)
	out.Snippets = append([]assetdata.Snippet(nil), in.Snippets...)
	out.SnippetGroups = append([]model.Group(nil), in.SnippetGroups...)
	out.Proxies = make([]assetdata.Proxy, len(in.Proxies))
	for i, proxy := range in.Proxies {
		out.Proxies[i] = proxy
		out.Proxies[i].Password = bytes.Clone(proxy.Password)
	}
	out.CredentialPromptRules = append([]model.CredentialPromptRule(nil), in.CredentialPromptRules...)
	out.Credentials = make([]assetdata.Credential, len(in.Credentials))
	for i, credential := range in.Credentials {
		out.Credentials[i] = credential
		out.Credentials[i].Value = bytes.Clone(credential.Value)
	}
	return out
}

func mergeSyncAssetsForApply(previous, incoming assetdata.Snapshot, selection appSyncScopeSelection, includeCredentials bool) (assetdata.Snapshot, error) {

	if selection.allAssets && includeCredentials && selection.credentials {
		merged := cloneSyncAssetSnapshot(incoming)
		if err := merged.Validate(); err != nil {
			merged.Clear()
			return assetdata.Snapshot{}, err
		}
		return merged, nil
	}
	merged := cloneSyncAssetSnapshot(previous)
	merged.CreatedAt = time.Now().UTC()
	if merged.Version == 0 {
		merged.Version = incoming.Version
	}
	if selection.hosts {
		localHosts := make(map[string]assetdata.Host, len(previous.Hosts))
		for _, host := range previous.Hosts {
			localHosts[host.ID] = host
		}
		hosts := make([]assetdata.Host, 0, len(incoming.Hosts))
		for _, host := range incoming.Hosts {
			if !includeCredentials {
				if localHost, ok := localHosts[host.ID]; ok {
					host.Password = bytes.Clone(localHost.Password)
					host.ProxyPassword = bytes.Clone(localHost.ProxyPassword)
					host.CredentialID = localHost.CredentialID
					host.PasswordSource = localHost.PasswordSource
					host.PasswordConfigured = localHost.PasswordConfigured
					host.ProxyPasswordConfigured = localHost.ProxyPasswordConfigured
					host.SFTPSudoPasswordSource = localHost.SFTPSudoPasswordSource
					host.SFTPSudoCredentialID = localHost.SFTPSudoCredentialID
				}
			}
			hosts = append(hosts, host)
		}
		merged.Hosts = hosts
	}
	if selection.groups {
		merged.Groups = append([]model.Group(nil), incoming.Groups...)
	}
	if selection.snippets {
		merged.Snippets = append([]assetdata.Snippet(nil), incoming.Snippets...)
		merged.SnippetGroups = append([]model.Group(nil), incoming.SnippetGroups...)
	}
	if selection.proxies {
		localProxies := make(map[string][]byte, len(previous.Proxies))
		for _, proxy := range previous.Proxies {
			localProxies[proxy.ID] = proxy.Password
		}
		proxies := make([]assetdata.Proxy, 0, len(incoming.Proxies))
		for _, proxy := range incoming.Proxies {
			if !includeCredentials {
				if secret, ok := localProxies[proxy.ID]; ok {
					proxy.Password = bytes.Clone(secret)
				}
			}
			proxies = append(proxies, proxy)
		}
		merged.Proxies = proxies
	}
	if selection.promptRules {
		merged.CredentialPromptRules = append([]model.CredentialPromptRule(nil), incoming.CredentialPromptRules...)
	}
	if selection.credentials {
		merged.Credentials = make([]assetdata.Credential, len(incoming.Credentials))
		for i, credential := range incoming.Credentials {
			merged.Credentials[i] = credential
			merged.Credentials[i].Value = bytes.Clone(credential.Value)
		}
	}
	if err := merged.Validate(); err != nil {
		merged.Clear()
		return assetdata.Snapshot{}, err
	}
	return merged, nil
}

type syncPriorPreference struct {
	value string
	found bool
}

type syncPreferenceMutation struct {
	key     string
	value   string
	present bool
}

func readSyncPriorPreferences(ctx context.Context, s *Service) (map[string]syncPriorPreference, error) {
	priors := make(map[string]syncPriorPreference, 3)
	for _, key := range backup.SyncablePreferenceKeys() {
		raw, found, err := s.preferences.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		priors[key] = syncPriorPreference{value: raw, found: found}
	}
	return priors, nil
}

func normalizeSyncStatePreferences(prefs map[string]string) (map[string]json.RawMessage, *string, *string, error) {
	settings := make(map[string]json.RawMessage)
	var desiredContext *string
	var desiredRules *string
	for key, value := range prefs {
		if !backup.IsSyncablePreferenceKey(key) {
			return nil, nil, nil, fmt.Errorf("%w: unsupported preference key", e2esync.ErrIntegrity)
		}
		if len(value) > backup.MaxPreferenceValueBytes || !utf8.ValidString(value) || !json.Valid([]byte(value)) {
			return nil, nil, nil, fmt.Errorf("%w: invalid preference value", e2esync.ErrIntegrity)
		}
		switch key {
		case backup.SyncableSettingsPreferenceKey:
			filtered, ok := backup.FilterSyncableSettings(value)
			if !ok {
				return nil, nil, nil, fmt.Errorf("%w: invalid settings preference", e2esync.ErrIntegrity)
			}
			if filtered == "" {
				continue
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(filtered), &fields); err != nil {
				return nil, nil, nil, fmt.Errorf("%w: invalid settings preference", e2esync.ErrIntegrity)
			}
			for field, raw := range fields {
				if !backup.IsSyncableSettingField(field) || len(raw) == 0 || !json.Valid(raw) {
					return nil, nil, nil, fmt.Errorf("%w: invalid settings field", e2esync.ErrIntegrity)
				}
				settings[field] = append(json.RawMessage(nil), raw...)
			}
		case backup.SyncableAIContextPreferenceKey:
			_, canonical, err := e2esync.NormalizeAIContextPreference(value)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%w: invalid ai context preference", e2esync.ErrIntegrity)
			}
			valueCopy := string(canonical)
			desiredContext = &valueCopy
		case backup.SyncableAIRulesPreferenceKey:
			doc, canonical, err := e2esync.NormalizeAIRulesPreference(value)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%w: invalid ai rules preference", e2esync.ErrIntegrity)
			}
			if len(doc.Rules) == 0 {
				desiredRules = nil
				continue
			}
			valueCopy := string(canonical)
			desiredRules = &valueCopy
		default:
			return nil, nil, nil, fmt.Errorf("%w: unsupported preference key", e2esync.ErrIntegrity)
		}
	}
	return settings, desiredContext, desiredRules, nil
}

func normalizeSyncKnownHosts(lines []string) ([]string, error) {
	if err := tunnel.ValidateManagedKnownHosts(lines); err != nil {
		return nil, fmt.Errorf("%w: invalid sync known_hosts", e2esync.ErrIntegrity)
	}
	normalized := make([]string, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if _, duplicate := seen[line]; duplicate {
			continue
		}
		seen[line] = struct{}{}
		normalized = append(normalized, line)
	}
	return normalized, nil
}

func mergeSyncSettingsForApply(currentRaw string, currentFound bool, desired map[string]json.RawMessage) (string, bool, error) {
	current := make(map[string]json.RawMessage)
	if currentFound && strings.TrimSpace(currentRaw) != "" {
		if err := json.Unmarshal([]byte(currentRaw), &current); err != nil || current == nil {
			return "", false, fmt.Errorf("current settings are invalid: %w", backup.ErrInvalidInput)
		}
	}
	merged := make(map[string]json.RawMessage, len(current))
	for field, raw := range current {
		merged[field] = append(json.RawMessage(nil), raw...)
	}
	for field := range backup.SyncableSettingsFields() {
		if raw, ok := desired[field]; ok {
			merged[field] = append(json.RawMessage(nil), raw...)
		} else {
			delete(merged, field)
		}
	}
	if len(merged) == 0 {
		return "", false, nil
	}
	data, err := json.Marshal(merged)
	if err != nil {
		return "", false, fmt.Errorf("merge settings: %w", backup.ErrInvalidInput)
	}
	return string(data), true, nil
}

func mergeSkeletonWithLocalSecrets(incoming, local assetdata.Snapshot) (assetdata.Snapshot, error) {
	if err := incoming.Validate(); err != nil {
		return assetdata.Snapshot{}, err
	}
	localHosts := make(map[string]assetdata.Host, len(local.Hosts))
	for _, host := range local.Hosts {
		localHosts[host.ID] = host
	}
	localProxies := make(map[string][]byte, len(local.Proxies))
	for _, proxy := range local.Proxies {
		localProxies[proxy.ID] = proxy.Password
	}
	merged := assetdata.Snapshot{
		Version:               incoming.Version,
		CreatedAt:             time.Now().UTC(),
		Hosts:                 make([]assetdata.Host, 0, len(incoming.Hosts)),
		Groups:                append([]model.Group(nil), incoming.Groups...),
		Snippets:              append([]assetdata.Snippet(nil), incoming.Snippets...),
		SnippetGroups:         append([]model.Group(nil), incoming.SnippetGroups...),
		Proxies:               make([]assetdata.Proxy, 0, len(incoming.Proxies)),
		CredentialPromptRules: append([]model.CredentialPromptRule(nil), incoming.CredentialPromptRules...),
		Credentials:           make([]assetdata.Credential, 0, len(local.Credentials)),
	}
	for _, host := range incoming.Hosts {
		if localHost, ok := localHosts[host.ID]; ok {
			host.Password = bytes.Clone(localHost.Password)
			host.ProxyPassword = bytes.Clone(localHost.ProxyPassword)
			host.CredentialID = localHost.CredentialID
			host.PasswordSource = localHost.PasswordSource
			host.PasswordConfigured = localHost.PasswordConfigured
			host.ProxyPasswordConfigured = localHost.ProxyPasswordConfigured
			host.SFTPSudoPasswordSource = localHost.SFTPSudoPasswordSource
			host.SFTPSudoCredentialID = localHost.SFTPSudoCredentialID
		}
		merged.Hosts = append(merged.Hosts, host)
	}
	for _, proxy := range incoming.Proxies {
		if secret, ok := localProxies[proxy.ID]; ok {
			proxy.Password = bytes.Clone(secret)
		}
		merged.Proxies = append(merged.Proxies, proxy)
	}
	for _, cred := range local.Credentials {
		c := cred
		c.Value = bytes.Clone(cred.Value)
		merged.Credentials = append(merged.Credentials, c)
	}
	if err := merged.Validate(); err != nil {
		merged.Clear()
		return assetdata.Snapshot{}, err
	}
	return merged, nil
}

var (
	_ e2esync.StateProvider = (*appSyncProvider)(nil)
	_ interface {
		OpenSyncTarget(context.Context) (backup.Store, backup.TargetConfig, error)
	} = (*backup.Manager)(nil)
)
