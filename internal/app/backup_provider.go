package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"changeme/internal/assetdata"
	"changeme/internal/backup"
)

var backupPreferenceKeys = []string{
	"qterm.settings.v1",
	"qterm.aiContext.v1",
	"qterm.aiCommandRules.v1",
}

var backupSettingsFields = map[string]struct{}{
	"locale": {}, "assetLibraryLayout": {}, "hostColorStyle": {}, "toolbarVisibility": {},
	"closeToTray": {}, "quitConfirm": {}, "autoReconnect": {},
	"themeMode": {}, "minimalAppearance": {}, "uiScale": {}, "uiFont": {}, "showHostAddress": {},
	"lightBackgroundEnabled": {}, "lightBackgroundOpacity": {}, "lightBackgroundColor": {},
	"darkBackgroundEnabled": {}, "darkBackgroundOpacity": {}, "darkBackgroundColor": {},
	"pageBackgroundSize": {},
	"terminalFontSize":   {}, "terminalFontWeight": {}, "terminalLineHeight": {}, "terminalFontFamily": {},
	"terminalLightTheme": {}, "terminalDarkTheme": {}, "terminalThemeBackgroundScope": {},
	"terminalAutoCopySelection": {}, "terminalCopyFeedback": {}, "terminalShowLatency": {},
	"terminalShowMetrics": {}, "terminalMetricsChart": {}, "terminalGutterMode": {},
	"translateEnabled": {}, "translateTarget": {}, "translateProvider": {},
	"terminalGutterShowTimestamps": {}, "terminalGutterTimestampFormat": {}, "terminalShowLineNumbers": {},
	"terminalBatchCommand": {}, "terminalConfirmClose": {}, "terminalScrollback": {},
	"terminalConfirmMultiLinePaste": {}, "terminalCursorBlink": {}, "terminalRecordCommandHistory": {},
	"terminalCompletionEnabled": {}, "terminalHistoryMinLength": {}, "terminalHistoryMaxLength": {},
	"terminalWordSeparators": {}, "terminalMacOptionIsMeta": {}, "terminalCursorStyle": {},
	"terminalRightClickBehavior": {}, "terminalModifierRightClickBehavior": {}, "terminalDisconnectBehavior": {},
	"terminalRenderEngine": {}, "showTabIndex": {}, "tabDoubleClickBehavior": {},
	"terminalLowLatency": {}, "osc52Clipboard": {}, "sshLegacyAlgorithms": {},
	"keywordHighlightEnabled": {}, "keywordHighlightRules": {},
	"toolRailOrder": {}, "layoutSidebarWidth": {}, "layoutToolPanelWidth": {},
	"rdpShowResolution": {}, "rdpShowFps": {}, "rdpFirstFrameTimeoutSeconds": {}, "rdpHostProbeTimeoutSeconds": {},
}

const backupSettingsPreferenceKey = "qterm.settings.v1"

type appBackupProvider struct {
	service *Service
}

func (p *appBackupProvider) AppVersion() string {
	if p == nil || p.service == nil {
		return "dev"
	}
	return p.service.appVersion()
}

func (p *appBackupProvider) CaptureBackup(ctx context.Context, includeCredentials bool) (assetdata.Snapshot, map[string]string, error) {
	if p == nil || p.service == nil {
		return assetdata.Snapshot{}, nil, errors.New("backup provider is not ready")
	}
	s := p.service
	if s.hosts == nil || s.credentials == nil || s.preferences == nil {
		return assetdata.Snapshot{}, nil, errors.New("backup data sources are not ready")
	}
	if err := ctx.Err(); err != nil {
		return assetdata.Snapshot{}, nil, err
	}

	s.assetMu.RLock()
	defer s.assetMu.RUnlock()

	assets, err := s.hosts.ExportAssets(ctx)
	if err != nil {
		assets.Clear()
		return assetdata.Snapshot{}, nil, err
	}
	if includeCredentials {
		credentials, err := s.credentials.ExportAssets(ctx)
		if err != nil {
			assets.Clear()
			return assetdata.Snapshot{}, nil, err
		}
		assets.Credentials = credentials
	} else {

		stripBackupCredentials(&assets)
	}
	assets.CreatedAt = time.Now().UTC()
	if err := assets.Validate(); err != nil {
		assets.Clear()
		return assetdata.Snapshot{}, nil, fmt.Errorf("backup assets invalid: %w", err)
	}
	prefs, err := p.capturePreferences(ctx)
	if err != nil {
		assets.Clear()
		return assetdata.Snapshot{}, nil, err
	}
	return assets, prefs, nil
}

func stripBackupCredentials(assets *assetdata.Snapshot) {
	if assets == nil {
		return
	}

	for i := range assets.Credentials {
		clear(assets.Credentials[i].Value)
		assets.Credentials[i].Value = nil
	}
	assets.Credentials = nil
	for i := range assets.Proxies {
		clear(assets.Proxies[i].Password)
		assets.Proxies[i].Password = nil
	}
	for i := range assets.Hosts {
		h := &assets.Hosts[i]
		clear(h.Password)
		h.Password = nil
		clear(h.ProxyPassword)
		h.ProxyPassword = nil
		h.CredentialID = ""

		if h.PasswordSource != "none" {
			h.PasswordSource = "prompt"
		}
		h.PasswordConfigured = false
		h.ProxyPasswordConfigured = false
		if h.SFTPSudoPasswordSource == "credential" || h.SFTPSudoCredentialID != "" {
			h.SFTPSudoPasswordSource = "hostLogin"
		}
		h.SFTPSudoCredentialID = ""
	}
}

func (p *appBackupProvider) capturePreferences(ctx context.Context) (map[string]string, error) {
	s := p.service
	out := make(map[string]string)
	rawSettings, found, err := s.preferences.Get(ctx, backupSettingsPreferenceKey)
	if err != nil {
		return nil, err
	}
	if found {
		if filtered, ok := filterBackupSettings(rawSettings); ok && filtered != "" {
			out[backupSettingsPreferenceKey] = filtered
		}
	}
	for _, key := range backupPreferenceKeys {
		if key == backupSettingsPreferenceKey {
			continue
		}
		value, found, err := s.preferences.Get(ctx, key)
		if err != nil {
			return nil, err
		}
		if !found || len(value) > backup.MaxPreferenceValueBytes || !utf8.ValidString(value) || !json.Valid([]byte(value)) {
			continue
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func filterBackupSettings(raw string) (string, bool) {
	var current map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &current); err != nil {
		return "", false
	}
	filtered := make(map[string]json.RawMessage)
	for field := range backupSettingsFields {
		if value, ok := current[field]; ok {
			filtered[field] = value
		}
	}
	if len(filtered) == 0 {
		return "", true
	}
	data, err := json.Marshal(filtered)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func validateRestorePreferences(prefs map[string]string) (map[string]json.RawMessage, error) {
	var settings map[string]json.RawMessage
	for key, value := range prefs {
		if len(value) > backup.MaxPreferenceValueBytes || !utf8.ValidString(value) || !json.Valid([]byte(value)) {
			return nil, backup.ErrInvalidInput
		}
		switch key {
		case backupSettingsPreferenceKey:
			var object map[string]json.RawMessage
			if err := json.Unmarshal([]byte(value), &object); err != nil {
				return nil, backup.ErrInvalidInput
			}
			for field := range object {
				if _, ok := backupSettingsFields[field]; !ok {
					return nil, backup.ErrInvalidInput
				}
			}
			settings = object
		case "qterm.aiContext.v1", "qterm.aiCommandRules.v1":
		default:
			return nil, backup.ErrInvalidInput
		}
	}
	return settings, nil
}

type priorPreference struct {
	value string
	found bool
}

type preferenceUpdate struct {
	key   string
	value string
}

func (p *appBackupProvider) buildPreferenceUpdates(ctx context.Context, prefs map[string]string, settings map[string]json.RawMessage) ([]preferenceUpdate, map[string]priorPreference, error) {
	s := p.service
	prior := make(map[string]priorPreference, len(prefs))
	updates := make([]preferenceUpdate, 0, len(prefs))
	if len(settings) > 0 {
		raw, found, err := s.preferences.Get(ctx, backupSettingsPreferenceKey)
		if err != nil {
			return nil, nil, err
		}
		prior[backupSettingsPreferenceKey] = priorPreference{value: raw, found: found}
		merged := make(map[string]json.RawMessage)
		if found {

			if err := json.Unmarshal([]byte(raw), &merged); err != nil && raw != "" {
				return nil, nil, fmt.Errorf("current settings are invalid: %w", backup.ErrInvalidInput)
			}
			if merged == nil {
				merged = make(map[string]json.RawMessage)
			}
		}
		for field, value := range settings {
			merged[field] = value
		}
		data, err := json.Marshal(merged)
		if err != nil {
			return nil, nil, err
		}
		updates = append(updates, preferenceUpdate{key: backupSettingsPreferenceKey, value: string(data)})
	}
	for _, key := range backupPreferenceKeys {
		if key == backupSettingsPreferenceKey {
			continue
		}
		value, ok := prefs[key]
		if !ok {
			continue
		}
		raw, found, err := s.preferences.Get(ctx, key)
		if err != nil {
			return nil, nil, err
		}
		prior[key] = priorPreference{value: raw, found: found}
		updates = append(updates, preferenceUpdate{key: key, value: value})
	}
	return updates, prior, nil
}

func (p *appBackupProvider) RestoreBackup(ctx context.Context, assets assetdata.Snapshot, prefs map[string]string, includeCredentials bool) error {
	if p == nil || p.service == nil {
		return errors.New("backup provider is not ready")
	}
	s := p.service
	if s.hosts == nil || s.credentials == nil || s.preferences == nil {
		return errors.New("backup data sources are not ready")
	}
	if err := assets.Validate(); err != nil {
		return fmt.Errorf("%w: %v", backup.ErrInvalidInput, err)
	}
	if !includeCredentials && len(assets.Credentials) != 0 {
		return backup.ErrInvalidInput
	}
	settings, err := validateRestorePreferences(prefs)
	if err != nil {
		return err
	}

	updates, prior, err := p.buildPreferenceUpdates(ctx, prefs, settings)
	if err != nil {
		return err
	}

	s.assetMu.Lock()
	defer s.assetMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	previousAssets, err := s.hosts.ExportAssets(ctx)
	if err != nil {
		previousAssets.Clear()
		return err
	}
	defer previousAssets.Clear()
	var previousCredentials []assetdata.Credential
	if includeCredentials {
		previousCredentials, err = s.credentials.ExportAssets(ctx)
		if err != nil {
			return err
		}
		defer func() {
			for i := range previousCredentials {
				clear(previousCredentials[i].Value)
			}
		}()
	}

	rollback := func(cause error) error {

		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		var rollbackErrs []error
		if len(updates) > 0 {
			for _, update := range updates {
				prev := prior[update.key]
				if prev.found {
					if err := s.SetPreference(rollbackCtx, update.key, prev.value); err != nil {
						rollbackErrs = append(rollbackErrs, err)
					}
				} else if err := s.preferences.Delete(rollbackCtx, update.key); err != nil {
					rollbackErrs = append(rollbackErrs, err)
				}
			}
		}
		if err := s.hosts.ReplaceAssets(rollbackCtx, previousAssets); err != nil {
			rollbackErrs = append(rollbackErrs, err)
		}
		if includeCredentials {
			if err := s.credentials.ReplaceAssets(rollbackCtx, previousCredentials); err != nil {
				rollbackErrs = append(rollbackErrs, err)
			}
		}
		if len(rollbackErrs) > 0 {
			return errors.Join(append([]error{cause}, rollbackErrs...)...)
		}
		return cause
	}

	if includeCredentials {
		if err := s.credentials.ReplaceAssets(ctx, assets.Credentials); err != nil {
			return rollback(err)
		}
	}
	if err := s.hosts.ReplaceAssets(ctx, assets); err != nil {
		return rollback(err)
	}
	for _, update := range updates {
		if err := s.SetPreference(ctx, update.key, update.value); err != nil {
			return rollback(err)
		}
	}
	return nil
}
