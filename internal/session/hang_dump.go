package session

import (
	"bytes"
	"log/slog"
	"runtime/pprof"
	"strings"
	"sync"
)

var hangDumpOnce sync.Once

const hangDumpLimit = 96 << 10

func dumpHangSnapshot(stage, sessionID string) {
	hangDumpOnce.Do(func() {
		stacks := sanitizedGoroutineStacks()
		if stacks == "" {
			return
		}
		slog.Error("session hang snapshot",
			"event", "session.hang.snapshot",
			"stage", stage,
			"session_id", sessionID,
			"stacks", stacks)
	})
}

func sanitizedGoroutineStacks() string {
	profile := pprof.Lookup("goroutine")
	if profile == nil {
		return ""
	}
	buffer := &bytes.Buffer{}

	if err := profile.WriteTo(buffer, 2); err != nil {
		return ""
	}
	text := sanitizeGoroutineDump(buffer.String())
	if len(text) > hangDumpLimit {
		text = text[:hangDumpLimit] + "\n...(truncated)"
	}
	return text
}

func sanitizeGoroutineDump(raw string) string {
	lines := strings.Split(raw, "\n")
	for index, line := range lines {
		if line == "" || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "goroutine ") {
			continue
		}
		if open := argumentOpenIndex(line); open >= 0 {
			lines[index] = line[:open] + "(…)"
		}
	}
	return strings.Join(lines, "\n")
}

func argumentOpenIndex(line string) int {
	for offset := 0; offset < len(line); offset++ {
		if line[offset] != '(' {
			continue
		}

		if offset+1 < len(line) && line[offset+1] == '*' {
			continue
		}
		return offset
	}
	return -1
}
