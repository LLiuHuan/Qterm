package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"changeme/internal/connecttrace"
)

const (
	traceLogFileName = "connections.log"

	traceLogMaxBytes = 8 << 20

	traceEventsPerSession = 200

	traceSessionsKept = 32
)

type traceStore struct {
	mu        sync.Mutex
	seq       map[string]int
	bySession map[string][]connecttrace.Event
	order     []string
	emitter   func(connecttrace.Event)

	logDir func() (string, error)
	now    func() time.Time

	writeMu sync.Mutex

	logged map[string]struct{}

	hostNameOf func(sessionID string) string
}

func newTraceStore() *traceStore {
	return &traceStore{
		seq:       make(map[string]int),
		bySession: make(map[string][]connecttrace.Event),
		now:       time.Now,
		logged:    make(map[string]struct{}),
	}
}

func (t *traceStore) setEmitter(emitter func(connecttrace.Event)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.emitter = emitter
	t.mu.Unlock()
}

func (t *traceStore) setLogDir(logDir func() (string, error)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.logDir = logDir
	t.mu.Unlock()
}

func (t *traceStore) setHostNameResolver(resolver func(sessionID string) string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.hostNameOf = resolver
	t.mu.Unlock()
}

func (t *traceStore) tracer(sessionID string) connecttrace.Tracer {
	if t == nil || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	return &sessionTracer{store: t, sessionID: sessionID}
}

func (t *traceStore) snapshot(sessionID string) []connecttrace.Event {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	stored := t.bySession[sessionID]
	if len(stored) == 0 {
		return nil
	}
	out := make([]connecttrace.Event, len(stored))
	copy(out, stored)
	return out
}

func (t *traceStore) forget(sessionID string) {
	if t == nil || sessionID == "" {
		return
	}
	t.mu.Lock()
	delete(t.bySession, sessionID)
	delete(t.seq, sessionID)
	for index, id := range t.order {
		if id == sessionID {
			t.order = append(t.order[:index], t.order[index+1:]...)
			break
		}
	}
	t.mu.Unlock()
}

func (t *traceStore) append(event connecttrace.Event) {
	if t == nil || event.SessionID == "" {
		return
	}
	event.Detail = sanitizeFailureDetail(event.Detail)

	t.mu.Lock()
	t.seq[event.SessionID]++
	event.Seq = t.seq[event.SessionID]
	if event.At == 0 {
		event.At = t.now().UnixMilli()
	}
	if _, seen := t.bySession[event.SessionID]; !seen {
		t.order = append(t.order, event.SessionID)
		if len(t.order) > traceSessionsKept {
			oldest := t.order[0]
			t.order = t.order[1:]
			delete(t.bySession, oldest)
			delete(t.seq, oldest)
		}
	}
	stored := append(t.bySession[event.SessionID], event)
	if len(stored) > traceEventsPerSession {
		stored = stored[len(stored)-traceEventsPerSession:]
	}
	t.bySession[event.SessionID] = stored
	emitter := t.emitter
	t.mu.Unlock()

	if emitter != nil {
		emitter(event)
	}
	t.writeLog(event)
}

func (t *traceStore) writeLog(event connecttrace.Event) {
	t.mu.Lock()
	logDir := t.logDir
	hostNameOf := t.hostNameOf
	t.mu.Unlock()
	if logDir == nil {
		return
	}
	root, err := logDir()
	if err != nil || strings.TrimSpace(root) == "" {
		return
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return
	}
	path := filepath.Join(root, traceLogFileName)

	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if info, statErr := os.Stat(path); statErr == nil && info.Size() >= traceLogMaxBytes {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}

	_, alreadyLogged := t.logged[event.SessionID]
	file, openErr := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if openErr != nil {
		return
	}
	defer func() { _ = file.Close() }()
	if !alreadyLogged {

		hostName := ""
		if hostNameOf != nil {
			hostName = hostNameOf(event.SessionID)
		}
		_, _ = file.WriteString(formatTraceAttemptHeader(event, hostName))
		if t.logged == nil {
			t.logged = make(map[string]struct{})
		}
		t.logged[event.SessionID] = struct{}{}
	}
	_, _ = file.WriteString(formatTraceLine(event))
}

const traceTimeLayout = "2006-01-02T15:04:05.000Z07:00"

func formatTraceAt(atMS int64) string {
	return time.UnixMilli(atMS).Format(traceTimeLayout)
}

func formatTraceAttemptHeader(event connecttrace.Event, hostName string) string {
	name := strings.TrimSpace(oneLine(hostName))
	if name == "" {
		name = "未知主机"
	}
	return fmt.Sprintf("\n===== 新连接 %s %s =====\n", formatTraceAt(event.At), name)
}

func formatTraceLine(event connecttrace.Event) string {
	at := formatTraceAt(event.At)
	line := fmt.Sprintf("%s\tsession=%s\tseq=%d\tstage=%s\tstatus=%s\thop=%d",
		at, event.SessionID, event.Seq, event.Stage, event.Status, event.HopIndex)
	if event.Detail != "" {
		line += "\tdetail=" + oneLine(event.Detail)
	}
	if event.DurationMS > 0 {
		line += fmt.Sprintf("\tdur=%dms", event.DurationMS)
	}
	return line + "\n"
}

func oneLine(text string) string {
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.Join(strings.Fields(text), " ")
}

type sessionTracer struct {
	store     *traceStore
	sessionID string
}

func (t *sessionTracer) Record(event connecttrace.Event) {
	if t == nil || t.store == nil {
		return
	}
	event.SessionID = t.sessionID
	t.store.append(event)
}

func (s *Service) traceContext(ctx context.Context, sessionID string) context.Context {
	if s == nil || s.trace == nil || ctx == nil {
		return ctx
	}
	return connecttrace.With(ctx, s.trace.tracer(sessionID))
}

func (s *Service) SetTraceEmitter(emitter func(connecttrace.Event)) {
	if s == nil {
		return
	}
	if s.trace == nil {
		s.trace = newTraceStore()
	}
	s.trace.setEmitter(emitter)
}

func (s *Service) SessionTrace(sessionID string) []connecttrace.Event {
	if s == nil || s.trace == nil {
		return nil
	}
	return s.trace.snapshot(strings.TrimSpace(sessionID))
}

func (s *Service) ConnectionLogPath() string {
	if s == nil || s.trace == nil {
		return ""
	}
	s.trace.mu.Lock()
	logDir := s.trace.logDir
	s.trace.mu.Unlock()
	if logDir == nil {
		return ""
	}
	root, err := logDir()
	if err != nil || strings.TrimSpace(root) == "" {
		return ""
	}
	return filepath.Join(root, traceLogFileName)
}

func failureTraceDetail(errorKey string, err error) string {
	if cause := describeFailureCause(err); cause != "" {
		return errorKey + " · " + cause
	}
	return errorKey
}

func routeTraceDetail(route resolvedRoute) string {
	parts := make([]string, 0, 2)
	if route.proxyCommand != "" {
		parts = append(parts, "ProxyCommand（第一段由本机子进程拨号）")
	}
	if route.proxy != nil {
		parts = append(parts, "代理 "+route.proxy.Mode+" "+route.proxy.AddressString())
	}
	if len(route.hops) == 0 {
		parts = append(parts, "直连目标")
		return strings.Join(parts, " + ")
	}
	labels := make([]string, 0, len(route.hops))
	for index, hop := range route.hops {
		label := strings.TrimSpace(hop.Label)
		if label == "" {
			label = hop.Target.Address
		}
		if index < len(route.hopHosts) {
			if name := strings.TrimSpace(route.hopHosts[index].Name); name != "" {
				label = name
			}
		}
		labels = append(labels, label)
	}
	parts = append(parts, fmt.Sprintf("经 %d 跳：%s", len(route.hops), strings.Join(labels, " → ")))
	return strings.Join(parts, " + ")
}

func routeProxyDetail(route resolvedRoute) string {
	switch {
	case route.proxyCommand != "":
		return "第一段使用本机 ProxyCommand"
	case route.proxy != nil:
		return "经 " + route.proxy.Mode + " 代理解析到 " + route.proxy.AddressString()
	default:
		return ""
	}
}
