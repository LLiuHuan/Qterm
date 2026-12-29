package mcpserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"changeme/internal/mcpaccess"
)

const (
	HTTPMaxBodyBytes   = 4 << 20
	httpSessionHeader  = "Mcp-Session-Id"
	httpMaxSessions    = 64
	httpSessionTimeout = 30 * time.Minute
)

type httpSession struct {
	id        string
	srv       *mcpServer
	ctx       context.Context
	cancel    context.CancelFunc
	lastUsed  time.Time
	closeOnce sync.Once
}

type HTTPHandler struct {
	opts     Options
	token    string
	mu       sync.Mutex
	sessions map[string]*httpSession
	now      func() time.Time
}

func NewHTTPHandler(opts Options, token string) *HTTPHandler {
	opts.Stdin = nil
	opts.Stdout = io.Discard
	opts.Stderr = io.Discard
	opts.Transport = mcpaccess.TransportHTTP
	return &HTTPHandler{opts: opts, token: token, sessions: make(map[string]*httpSession), now: time.Now}
}

var (
	errHTTPBadHost      = errors.New("invalid host")
	errHTTPBadOrigin    = errors.New("invalid origin")
	errHTTPUnauthorized = errors.New("unauthorized")
)

func (h *HTTPHandler) Close() {
	h.mu.Lock()
	sessions := make([]*httpSession, 0, len(h.sessions))
	for id, session := range h.sessions {
		sessions = append(sessions, session)
		delete(h.sessions, id)
	}
	h.mu.Unlock()
	for _, session := range sessions {
		session.close()
	}
}

func (h *HTTPHandler) SessionCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions)
}

func (s *httpSession) close() {
	s.closeOnce.Do(func() {
		s.cancel()
		s.srv.closeAllShells()
		s.srv.stopManagedJobs()
	})
}

func (s *mcpServer) stopManagedJobs() {
	s.jobMu.Lock()
	ids := make([]string, 0, len(s.managedJobs))
	for id := range s.managedJobs {
		ids = append(ids, id)
	}
	s.managedJobs = nil
	s.jobMu.Unlock()
	for _, id := range ids {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = s.callAPI(ctx, http.MethodPost, "/v1/terminal/jobs/"+url.PathEscape(id)+"/stop", nil)
		cancel()
	}
}

func newHTTPSessionID() string {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return strings.TrimSpace(time.Now().UTC().Format("20060102150405.000000000")) + "-mcp"
	}
	return hex.EncodeToString(id[:])
}

func (h *HTTPHandler) newSession() *httpSession {
	ctx, cancel := context.WithCancel(context.Background())
	srv := newServer(h.opts)
	srv.trackJobs = true
	s := &httpSession{id: newHTTPSessionID(), srv: srv, ctx: ctx, cancel: cancel, lastUsed: h.now()}
	h.mu.Lock()

	h.expireSessionsLocked(h.now())
	if len(h.sessions) >= httpMaxSessions {

		var oldest *httpSession
		for _, current := range h.sessions {
			if oldest == nil || current.lastUsed.Before(oldest.lastUsed) {
				oldest = current
			}
		}
		if oldest != nil {
			delete(h.sessions, oldest.id)
			go oldest.close()
		}
	}
	h.sessions[s.id] = s
	h.mu.Unlock()
	return s
}

func (h *HTTPHandler) expireSessionsLocked(now time.Time) {
	for id, session := range h.sessions {
		if now.Sub(session.lastUsed) > httpSessionTimeout {
			delete(h.sessions, id)
			go session.close()
		}
	}
}

func (h *HTTPHandler) session(id string) *httpSession {
	h.mu.Lock()
	defer h.mu.Unlock()
	session := h.sessions[id]
	if session != nil {
		now := h.now()
		h.expireSessionsLocked(now)
		if h.sessions[id] == nil {
			return nil
		}
		session.lastUsed = now
	}
	return session
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	}
	name = strings.Trim(name, "[]")
	if strings.EqualFold(name, "localhost") {
		return true
	}
	ip := net.ParseIP(name)
	return ip != nil && ip.IsLoopback()
}

func (h *HTTPHandler) checkHostAndOrigin(r *http.Request) error {
	if !isLoopbackHost(r.Host) {
		return errHTTPBadHost
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return nil
	}
	parsed, err := url.Parse(origin)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errHTTPBadOrigin
	}
	if !strings.EqualFold(parsed.Host, r.Host) && !isLoopbackHost(parsed.Host) {
		return errHTTPBadOrigin
	}
	if !isLoopbackHost(parsed.Host) {
		return errHTTPBadOrigin
	}
	return nil
}

func authorizedHTTPRequest(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	presented := strings.TrimSpace(header[len(prefix):])
	return len(presented) == len(token) && subtle.ConstantTimeCompare([]byte(presented), []byte(token)) == 1
}

func writeHTTPAuthError(w http.ResponseWriter, message string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="qterm-mcp"`)
	http.Error(w, message, http.StatusUnauthorized)
}

func httpRPCError(code int, message string) []byte {
	encoded, _ := json.Marshal(mcpResponse{
		JSONRPC: "2.0",
		ID:      json.RawMessage("null"),
		Error:   &mcpRPCError{Code: code, Message: message},
	})
	return encoded
}

func (s *mcpServer) handleMessage(ctx context.Context, line []byte) (response []byte, hasResponse bool) {
	if len(line) > 0 && line[0] == '[' {
		return httpRPCError(-32600, "Invalid Request: batch requests are not supported"), true
	}
	var envelope rpcRequestEnvelope
	if err := json.Unmarshal(line, &envelope); err != nil {
		return httpRPCError(-32700, "Parse error"), true
	}
	if envelope.Method == "" {
		return nil, false
	}
	id := bytes.TrimSpace(envelope.ID)
	hasID := len(id) > 0 && !bytes.Equal(id, []byte("null"))
	if envelope.JSONRPC != "2.0" {
		if hasID {
			return encodeRPCErrorResponse(id, -32600, `Invalid Request: jsonrpc must be "2.0"`), true
		}
		return nil, false
	}
	if !hasID {
		s.handleNotification(envelope.Method, envelope.Params)
		return nil, false
	}
	key := canonicalRPCID(id)
	requestCtx, cancel := context.WithCancel(ctx)
	s.pendingMu.Lock()
	if s.pending == nil {
		s.pending = make(map[string]context.CancelFunc)
	}
	s.pending[key] = cancel
	s.pendingMu.Unlock()
	defer func() {
		cancel()
		s.pendingMu.Lock()
		delete(s.pending, key)
		s.pendingMu.Unlock()
	}()
	outcome := s.handleRequest(requestCtx, envelope.Method, envelope.Params)
	if requestCtx.Err() != nil {
		return nil, false
	}
	if outcome.rpcError != nil {
		return encodeRPCErrorResponse(id, outcome.rpcError.Code, outcome.rpcError.Message), true
	}
	encoded, err := json.Marshal(mcpResponse{JSONRPC: "2.0", ID: id, Result: outcome.result})
	if err != nil {
		return httpRPCError(-32603, "Internal error"), true
	}
	return encoded, true
}

func encodeRPCErrorResponse(id json.RawMessage, code int, message string) []byte {
	encoded, _ := json.Marshal(mcpResponse{JSONRPC: "2.0", ID: id, Error: &mcpRPCError{Code: code, Message: message}})
	return encoded
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	if err := h.checkHostAndOrigin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if !authorizedHTTPRequest(r, h.token) {
		writeHTTPAuthError(w, "missing or invalid bearer token")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodPost:
		h.handlePost(w, r)
	case http.MethodDelete:
		h.handleDelete(w, r)
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *HTTPHandler) handlePost(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	defer func() { _ = r.Body.Close() }()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, HTTPMaxBodyBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "cannot read request body", http.StatusBadRequest)
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		http.Error(w, "request body is empty", http.StatusBadRequest)
		return
	}

	sessionID := strings.TrimSpace(r.Header.Get(httpSessionHeader))
	var session *httpSession
	created := false
	if sessionID == "" {
		var probe struct {
			Method string `json:"method"`
		}
		if json.Unmarshal(body, &probe) != nil || probe.Method != "initialize" {
			http.Error(w, "Mcp-Session-Id header is required", http.StatusBadRequest)
			return
		}
		session = h.newSession()
		created = true
	} else {
		session = h.session(sessionID)
		if session == nil {
			http.Error(w, "unknown MCP session", http.StatusNotFound)
			return
		}
	}

	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(session.ctx, cancel)
	defer func() {
		stop()
		cancel()
	}()
	response, hasResponse := session.srv.handleMessage(ctx, body)
	if created {
		w.Header().Set(httpSessionHeader, session.id)
	}
	if !hasResponse {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(response, '\n'))
}

func (h *HTTPHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.Header.Get(httpSessionHeader))
	if sessionID == "" {
		http.Error(w, "Mcp-Session-Id header is required", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	session := h.sessions[sessionID]
	delete(h.sessions, sessionID)
	h.mu.Unlock()
	if session == nil {
		http.Error(w, "unknown MCP session", http.StatusNotFound)
		return
	}
	session.close()
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) resetHTTPHandlerForTest() {
	h.Close()
}
