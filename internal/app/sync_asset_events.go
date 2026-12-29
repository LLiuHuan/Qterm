package app

import (
	"reflect"

	"changeme/internal/assetdata"
	"changeme/internal/e2esync"
	"changeme/internal/model"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const syncAssetChangedBridgeEvent = "qterm:asset-changed-bridge"

func syncAssetChangeKinds(before, after assetdata.Snapshot) []string {
	var kinds []string
	if !equalSyncAssets(before.Hosts, after.Hosts, func(v assetdata.Host) string { return v.ID }) {
		kinds = append(kinds, "host")
	}
	if !equalSyncAssets(before.Groups, after.Groups, func(v model.Group) string { return v.ID }) {
		kinds = append(kinds, "group")
	}
	if !equalSyncAssets(before.Snippets, after.Snippets, func(v assetdata.Snippet) string { return v.ID }) {
		kinds = append(kinds, "snippet")
	}
	if !equalSyncAssets(before.SnippetGroups, after.SnippetGroups, func(v model.Group) string { return v.ID }) {
		kinds = append(kinds, "snippetGroup")
	}
	if !equalSyncAssets(before.Credentials, after.Credentials, func(v assetdata.Credential) string { return v.ID }) {
		kinds = append(kinds, "credential")
	}
	if !equalSyncAssets(before.Proxies, after.Proxies, func(v assetdata.Proxy) string { return v.ID }) {
		kinds = append(kinds, "proxy")
	}
	if !equalSyncAssets(before.CredentialPromptRules, after.CredentialPromptRules, func(v model.CredentialPromptRule) string { return v.ID }) {
		kinds = append(kinds, "credentialPromptRule")
	}
	return kinds
}

func equalSyncAssets[T any](before, after []T, id func(T) string) bool {
	if len(before) != len(after) {
		return false
	}
	byID := make(map[string]T, len(before))
	for _, v := range before {
		byID[id(v)] = v
	}
	for _, v := range after {
		if previous, ok := byID[id(v)]; !ok || !reflect.DeepEqual(previous, v) {
			return false
		}
	}
	return true
}

func emitSyncAssetChanges(kinds []string) {
	app := application.Get()
	if app == nil {
		return
	}
	for _, kind := range kinds {
		app.Event.Emit(syncAssetChangedBridgeEvent, struct {
			Kind   string `json:"kind"`
			Action string `json:"action"`
			Origin string `json:"origin"`
		}{Kind: kind, Action: "invalidate", Origin: "sync"})
	}
}

func emitSyncResult(result e2esync.SyncResult, err error) {
	app := application.Get()
	if app == nil {
		return
	}
	var count *int
	if err == nil {
		count = &result.Conflicts
	}
	app.Event.Emit("qterm:sync-result", struct {
		Conflicts *int `json:"conflicts"`
	}{Conflicts: count})
}
