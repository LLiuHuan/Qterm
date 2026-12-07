package tunnel

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	terminalTypeProbeTimeout = 3 * time.Second

	terminalTypeProbeMarker = "qterm-term-probe:"
)

var terminalTypeFallbacks = []string{"xterm", "vt100", "ansi"}

type terminalTypeProbeStatus int

const (
	terminalTypeProbeUnknown terminalTypeProbeStatus = iota

	terminalTypeProbeSupported

	terminalTypeProbeUnsupported
)

func terminalTypeProbeCommand(term string) string {

	return fmt.Sprintf("infocmp '%s' >/dev/null 2>&1; printf '%s%%s\\n' \"$?\"", term, terminalTypeProbeMarker)
}

func parseTerminalTypeProbe(output []byte) terminalTypeProbeStatus {
	index := strings.LastIndex(string(output), terminalTypeProbeMarker)
	if index < 0 {
		return terminalTypeProbeUnknown
	}
	raw := strings.TrimSpace(string(output)[index+len(terminalTypeProbeMarker):])
	if newline := strings.IndexAny(raw, "\r\n"); newline >= 0 {
		raw = raw[:newline]
	}
	code, err := strconv.Atoi(raw)
	if err != nil {
		return terminalTypeProbeUnknown
	}
	switch code {
	case 0:
		return terminalTypeProbeSupported
	case 126, 127:

		return terminalTypeProbeUnknown
	default:
		return terminalTypeProbeUnsupported
	}
}

func probeTerminalType(client *ssh.Client, term string) terminalTypeProbeStatus {
	if client == nil || term == "" {
		return terminalTypeProbeUnknown
	}
	session, err := client.NewSession()
	if err != nil {
		return terminalTypeProbeUnknown
	}
	defer func() { _ = session.Close() }()

	type probeResult struct {
		output []byte
	}
	done := make(chan probeResult, 1)
	go func() {
		output, runErr := session.CombinedOutput(terminalTypeProbeCommand(term))
		if runErr != nil && len(output) == 0 {
			done <- probeResult{}
			return
		}
		done <- probeResult{output: output}
	}()

	timer := time.NewTimer(terminalTypeProbeTimeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return parseTerminalTypeProbe(result.output)
	case <-timer.C:
		_ = session.Close()
		return terminalTypeProbeUnknown
	}
}

func (c *Connection) resolveTerminalType(configured string, networkDevice bool) (string, bool) {
	if c == nil || c.client == nil || networkDevice || configured != defaultTerminalType {
		return configured, false
	}
	if probeTerminalType(c.client, configured) != terminalTypeProbeUnsupported {
		return configured, false
	}
	for _, candidate := range terminalTypeFallbacks {
		if probeTerminalType(c.client, candidate) == terminalTypeProbeSupported {
			return candidate, true
		}
	}

	return configured, false
}
