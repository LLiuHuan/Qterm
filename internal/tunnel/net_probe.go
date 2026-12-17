package tunnel

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"changeme/internal/model"
)

const (
	netProbeOutputLimit = 512 * 1024
	netProbeTimeout     = 6 * time.Second
)

const (
	netConnectionsSSCommand       = `ss -tunap 2>/dev/null`
	netConnectionsNetstatCommand  = `netstat -tunap 2>/dev/null`
	netConnectionsLsofCommand     = `lsof -nP -i 2>/dev/null`
	netConnectionsSockstatCommand = `sockstat -4 -6 2>/dev/null`
)

var errNetConnectionsUnavailable = errors.New("tunnel: remote network connections are unavailable")

func (c *Connection) ReadNetConnections(ctx context.Context) (model.NetConnectionSnapshot, error) {
	if c == nil {
		return model.NetConnectionSnapshot{}, ErrRemoteOSUnsupported
	}
	probeCtx, cancel := context.WithTimeout(ctx, netProbeTimeout)
	defer cancel()

	probes := []struct {
		command string
		parse   func(string) []model.NetConnection
	}{
		{netConnectionsSSCommand, parseSSConnections},
		{netConnectionsNetstatCommand, parseNetstatConnections},
		{netConnectionsLsofCommand, parseLsofConnections},
		{netConnectionsSockstatCommand, parseSockstatConnections},
	}
	var lastErr error

	toolsMissing := true
	connections := make([]model.NetConnection, 0, 64)
	for _, probe := range probes {
		output, err := c.runProbe(probeCtx, probe.command, netProbeOutputLimit)
		if err != nil {
			if !isProbeCommandMissing(err) {
				toolsMissing = false
			}
			lastErr = err
			continue
		}
		toolsMissing = false
		connections = probe.parse(output)
		if len(connections) > 0 {
			break
		}
	}
	now := time.Now().UnixMilli()
	if len(connections) == 0 {
		if toolsMissing {

			return model.NetConnectionSnapshot{
				Connections: make([]model.NetConnection, 0),
				Supported:   false,
				Warning:     "monitor.net_tools_missing",
				CollectedAt: now,
			}, nil
		}
		if lastErr != nil {
			return model.NetConnectionSnapshot{}, lastErr
		}
		return model.NetConnectionSnapshot{}, errNetConnectionsUnavailable
	}

	processVisible := false
	for _, connection := range connections {
		if connection.PID > 0 || connection.Process != "" {
			processVisible = true
			break
		}
	}
	return model.NetConnectionSnapshot{
		Connections:    connections,
		Supported:      true,
		ProcessVisible: processVisible,
		CollectedAt:    now,
	}, nil
}

func isProbeCommandMissing(err error) bool {
	var exitErr interface{ ExitStatus() int }
	if !errors.As(err, &exitErr) {
		return false
	}
	status := exitErr.ExitStatus()
	return status == 126 || status == 127
}

func parseSSConnections(output string) []model.NetConnection {
	connections := make([]model.NetConnection, 0, 64)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)

		if len(fields) < 6 {
			continue
		}
		protocol, ok := normalizeNetProtocol(fields[0])
		if !ok {
			continue
		}
		connection := model.NetConnection{
			Protocol: protocol,
			State:    normalizeNetState(fields[1]),
			Local:    fields[4],
			Remote:   fields[5],
		}
		if len(fields) > 6 {

			connection.Process, connection.PID = parseSSProcess(strings.Join(fields[6:], " "))
		}
		connections = append(connections, connection)
	}
	return connections
}

func parseSSProcess(raw string) (string, int) {
	name := ""
	if index := strings.Index(raw, `("`); index >= 0 {
		rest := raw[index+2:]
		if end := strings.Index(rest, `"`); end >= 0 {
			name = rest[:end]
		}
	}
	pid := 0
	if index := strings.Index(raw, "pid="); index >= 0 {
		rest := raw[index+4:]
		end := strings.IndexAny(rest, ",)")
		if end < 0 {
			end = len(rest)
		}
		if parsed, err := strconv.Atoi(rest[:end]); err == nil && parsed > 0 {
			pid = parsed
		}
	}
	return name, pid
}

func parseNetstatConnections(output string) []model.NetConnection {
	connections := make([]model.NetConnection, 0, 64)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		protocol, ok := normalizeNetProtocol(fields[0])
		if !ok {
			continue
		}
		stateField := ""
		processField := ""
		if len(fields) >= 7 {
			stateField = fields[5]
			processField = fields[6]
		} else if isNetstatProcessToken(fields[5]) {

			processField = fields[5]
		} else {

			stateField = fields[5]
		}
		connection := model.NetConnection{
			Protocol: protocol,
			State:    normalizeNetState(stateField),
			Local:    fields[3],
			Remote:   fields[4],
		}
		if processField != "" && processField != "-" {
			connection.PID, connection.Process = parseNetstatProcess(processField)
		}

		if connection.State == "" && strings.HasPrefix(protocol, "udp") {
			connection.State = "UNCONN"
		}
		connections = append(connections, connection)
	}
	return connections
}

func isNetstatProcessToken(token string) bool {
	if token == "-" || strings.Contains(token, "/") {
		return true
	}
	_, err := strconv.Atoi(token)
	return err == nil
}

func parseNetstatProcess(field string) (int, string) {
	pidPart, namePart, found := strings.Cut(field, "/")
	if !found {
		pid, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || pid <= 0 {
			return 0, ""
		}
		return pid, ""
	}
	pid, err := strconv.Atoi(strings.TrimSpace(pidPart))
	if err != nil || pid <= 0 {
		pid = 0
	}
	name := strings.TrimSpace(namePart)
	if index := strings.IndexAny(name, " \t"); index > 0 {
		name = name[:index]
	}
	name = strings.TrimSuffix(name, ":")
	return pid, name
}

func parseLsofConnections(output string) []model.NetConnection {
	connections := make([]model.NetConnection, 0, 64)
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 8 {
			continue
		}
		protocolIndex := -1
		for index := 7; index < len(fields); index++ {
			if fields[index] == "TCP" || fields[index] == "UDP" {
				protocolIndex = index
				break
			}
		}
		if protocolIndex < 0 || protocolIndex+1 >= len(fields) {
			continue
		}

		pid := 0
		pidIndex := -1
		for index := 1; index < protocolIndex; index++ {
			if parsed, err := strconv.Atoi(fields[index]); err == nil && parsed > 0 {
				pid = parsed
				pidIndex = index
				break
			}
		}
		if pidIndex < 0 {
			continue
		}
		command := fields[0]
		if pidIndex > 1 {
			command = strings.Join(fields[:pidIndex], " ")
		}
		ipv6 := false
		for _, field := range fields[:protocolIndex] {
			if field == "IPv6" {
				ipv6 = true
				break
			}
		}
		protocol := strings.ToLower(fields[protocolIndex])
		if ipv6 {
			protocol += "6"
		}
		name := strings.Join(fields[protocolIndex+1:], " ")
		local, remote := splitLsofName(name)
		state := ""
		if index := strings.LastIndex(name, "("); index >= 0 && strings.HasSuffix(name, ")") {

			if candidate := normalizeNetState(name[index+1 : len(name)-1]); isKnownNetState(candidate) {
				state = candidate
			}
		}
		if state == "" && strings.HasPrefix(protocol, "udp") {
			state = "UNCONN"
		}
		connections = append(connections, model.NetConnection{
			Protocol: protocol,
			State:    state,
			Local:    local,
			Remote:   remote,
			Process:  command,
			PID:      pid,
		})
	}
	return connections
}

func splitLsofName(name string) (string, string) {
	cleaned := name
	if index := strings.LastIndex(cleaned, " ("); index >= 0 {
		cleaned = cleaned[:index]
	}
	cleaned = strings.TrimSpace(cleaned)
	local, remote, found := strings.Cut(cleaned, "->")
	local = strings.TrimSpace(local)
	if !found {
		return local, ""
	}
	return local, strings.TrimSpace(remote)
}

func parseSockstatConnections(output string) []model.NetConnection {
	connections := make([]model.NetConnection, 0, 64)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 7 {
			continue
		}
		protocol, ok := normalizeNetProtocol(fields[4])
		if !ok {
			continue
		}

		pid, _ := strconv.Atoi(fields[2])
		if pid < 0 {
			pid = 0
		}
		state := ""
		if strings.HasPrefix(protocol, "udp") {
			state = "UNCONN"
		}

		process := fields[1]
		if process == "?" {
			process = ""
		}
		connections = append(connections, model.NetConnection{
			Protocol: protocol,
			State:    state,
			Local:    fields[5],
			Remote:   fields[6],
			Process:  process,
			PID:      pid,
		})
	}
	return connections
}

func normalizeNetProtocol(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tcp", "tcp4":
		return "tcp", true
	case "tcp6":
		return "tcp6", true
	case "udp", "udp4":
		return "udp", true
	case "udp6":
		return "udp6", true
	default:
		return "", false
	}
}

var netStateAliases = map[string]string{
	"ESTABLISHED":  "ESTAB",
	"TIME_WAIT":    "TIME-WAIT",
	"TIME-WAITED":  "TIME-WAIT",
	"CLOSE_WAIT":   "CLOSE-WAIT",
	"LAST_ACK":     "LAST-ACK",
	"SYN_SENT":     "SYN-SENT",
	"SYN_RECV":     "SYN-RECV",
	"SYN_RECEIVED": "SYN-RECV",
	"FIN_WAIT1":    "FIN-WAIT-1",
	"FIN_WAIT_1":   "FIN-WAIT-1",
	"FIN_WAIT2":    "FIN-WAIT-2",
	"FIN_WAIT_2":   "FIN-WAIT-2",
	"NONE":         "",
}

var knownNetStates = map[string]bool{
	"ESTAB":      true,
	"LISTEN":     true,
	"UNCONN":     true,
	"TIME-WAIT":  true,
	"CLOSE-WAIT": true,
	"LAST-ACK":   true,
	"SYN-SENT":   true,
	"SYN-RECV":   true,
	"FIN-WAIT-1": true,
	"FIN-WAIT-2": true,
	"CLOSING":    true,
	"CLOSED":     true,
}

func isKnownNetState(state string) bool { return knownNetStates[state] }

func normalizeNetState(raw string) string {
	state := strings.ToUpper(strings.TrimSpace(raw))
	if state == "" {
		return ""
	}
	if alias, found := netStateAliases[state]; found {
		return alias
	}

	return strings.ReplaceAll(state, "_", "-")
}
