package backup

import "encoding/json"

const (
	SyncableSettingsPreferenceKey = "qterm.settings.v1"

	SyncableAIContextPreferenceKey = "qterm.aiContext.v1"

	SyncableAIRulesPreferenceKey = "qterm.aiCommandRules.v1"
)

var syncablePreferenceKeys = []string{
	SyncableSettingsPreferenceKey,
	SyncableAIContextPreferenceKey,
	SyncableAIRulesPreferenceKey,
}

var syncableSettingsFields = map[string]struct{}{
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
	"terminalConfirmMultiLinePaste": {}, "terminalCursorBlink": {}, "terminalKittyKeyboard": {},
	"terminalWin32InputMode": {}, "terminalInlineImages": {},
	"terminalDetectFileLinks":      {},
	"terminalFontLigatures":        {},
	"terminalRecordCommandHistory": {},
	"terminalCompletionEnabled":    {}, "terminalHistoryMinLength": {}, "terminalHistoryMaxLength": {},
	"terminalWordSeparators": {}, "terminalMacOptionIsMeta": {}, "terminalCursorStyle": {},
	"terminalRightClickBehavior": {}, "terminalModifierRightClickBehavior": {}, "terminalDisconnectBehavior": {},
	"terminalRenderEngine": {}, "showTabIndex": {}, "tabDoubleClickBehavior": {},
	"terminalLowLatency": {}, "osc52Clipboard": {}, "sshLegacyAlgorithms": {},
	"keywordHighlightEnabled": {}, "keywordHighlightRules": {}, "terminalOutputTriggers": {},
	"toolRailOrder": {}, "layoutSidebarWidth": {}, "layoutToolPanelWidth": {},
	"rdpShowResolution": {}, "rdpShowFps": {}, "rdpFirstFrameTimeoutSeconds": {}, "rdpHostProbeTimeoutSeconds": {},
}

func SyncablePreferenceKeys() []string {
	return append([]string(nil), syncablePreferenceKeys...)
}

func SyncableSettingsFields() map[string]struct{} {
	out := make(map[string]struct{}, len(syncableSettingsFields))
	for field := range syncableSettingsFields {
		out[field] = struct{}{}
	}
	return out
}

func IsSyncableSettingField(field string) bool {
	_, ok := syncableSettingsFields[field]
	return ok
}

func IsSyncablePreferenceKey(key string) bool {
	for _, candidate := range syncablePreferenceKeys {
		if key == candidate {
			return true
		}
	}
	return false
}

func FilterSyncableSettings(raw string) (string, bool) {
	var current map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &current); err != nil {
		return "", false
	}
	filtered := make(map[string]json.RawMessage)
	for field := range syncableSettingsFields {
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
