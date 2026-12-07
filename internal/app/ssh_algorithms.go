package app

import (
	"context"
	"encoding/json"

	"changeme/internal/tunnel"
)

const sshLegacyAlgorithmsSettingField = "sshLegacyAlgorithms"

func applySSHAlgorithmCompatibility(raw string) {
	enabled := true
	if raw != "" {
		var settings struct {
			Legacy *bool `json:"sshLegacyAlgorithms"`
		}

		if json.Unmarshal([]byte(raw), &settings) == nil && settings.Legacy != nil {
			enabled = *settings.Legacy
		}
	}
	tunnel.SetLegacyAlgorithms(enabled)
}

func (s *Service) applySSHAlgorithmCompatibilityFromPreferences(ctx context.Context) {
	if s == nil || s.preferences == nil {
		applySSHAlgorithmCompatibility("")
		return
	}
	raw, found, err := s.preferences.Get(ctx, settingsPreferenceKey)
	if err != nil || !found {
		applySSHAlgorithmCompatibility("")
		return
	}
	applySSHAlgorithmCompatibility(raw)
}
