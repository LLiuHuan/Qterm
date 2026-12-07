package tunnel

import (
	"sync/atomic"

	"golang.org/x/crypto/ssh"
)

var legacyAlgorithms atomic.Bool

func SetLegacyAlgorithms(enabled bool) {
	legacyAlgorithms.Store(enabled)
}

func LegacyAlgorithmsEnabled() bool {
	return legacyAlgorithms.Load()
}

func effectiveHostKeyAlgorithms(candidates []string) []string {
	if len(candidates) > 0 {

		return append([]string(nil), candidates...)
	}
	if LegacyAlgorithmsEnabled() {
		return mergeAlgorithms(hostKeyAlgorithms, ssh.InsecureAlgorithms().HostKeys)
	}
	return append([]string(nil), hostKeyAlgorithms...)
}

func effectiveKeyExchanges(candidates []string) []string {
	if len(candidates) > 0 {
		return append([]string(nil), candidates...)
	}
	if LegacyAlgorithmsEnabled() {
		return mergeAlgorithms(keyExchanges, ssh.InsecureAlgorithms().KeyExchanges)
	}
	return append([]string(nil), keyExchanges...)
}

func effectiveCiphers(candidates []string) []string {
	if len(candidates) > 0 {
		return append([]string(nil), candidates...)
	}
	if !LegacyAlgorithmsEnabled() {
		return nil
	}
	return mergeAlgorithms(ssh.SupportedAlgorithms().Ciphers, ssh.InsecureAlgorithms().Ciphers)
}

func effectiveMACs(candidates []string) []string {
	if len(candidates) > 0 {
		return append([]string(nil), candidates...)
	}
	if !LegacyAlgorithmsEnabled() {
		return nil
	}
	return mergeAlgorithms(ssh.SupportedAlgorithms().MACs, ssh.InsecureAlgorithms().MACs)
}

func mergeAlgorithms(primary, extra []string) []string {
	merged := make([]string, 0, len(primary)+len(extra))
	seen := make(map[string]struct{}, len(primary)+len(extra))
	for _, list := range [][]string{primary, extra} {
		for _, name := range list {
			if _, dup := seen[name]; dup {
				continue
			}
			seen[name] = struct{}{}
			merged = append(merged, name)
		}
	}
	return merged
}
