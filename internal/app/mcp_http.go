package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"changeme/internal/errno"
	"changeme/internal/mcpserver"
	"changeme/internal/preferences"
)

const (
	mcpHTTPPreferenceKey  = "qterm.mcpHTTP.v1"
	mcpHTTPTokenFile      = "mcp-http.token"
	mcpHTTPDefaultPort    = 45871
	mcpHTTPMinPort        = 1024
	mcpHTTPMaxPort        = 65535
	mcpHTTPShutdownGrace  = 3 * time.Second
	mcpHTTPRequestTimeout = 2 * time.Minute
)

type MCPHTTPSettings struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

type MCPHTTPState struct {
	Enabled  bool   `json:"enabled"`
	Running  bool   `json:"running"`
	Port     int    `json:"port"`
	Endpoint string `json:"endpoint"`
	Token    string `json:"token"`
	Error    string `json:"error,omitempty"`
}

type mcpHTTPManager struct {
	mu            sync.Mutex
	prefs         *preferences.Store
	tokenPath     string
	handshakePath string

	loaded  bool
	enabled bool
	port    int
	token   string

	server   *http.Server
	listener net.Listener
	handler  *mcpserver.HTTPHandler
	endpoint string
	lastErr  string
}

func newMCPHTTPManager(prefs *preferences.Store, handshakePath string) *mcpHTTPManager {
	if strings.TrimSpace(handshakePath) == "" {
		if directory, err := os.UserConfigDir(); err == nil {
			handshakePath = filepath.Join(directory, "Qterm", "cli.json")
		}
	}
	directory := filepath.Dir(handshakePath)
	return &mcpHTTPManager{
		prefs:         prefs,
		handshakePath: handshakePath,
		tokenPath:     filepath.Join(directory, mcpHTTPTokenFile),
		port:          mcpHTTPDefaultPort,
	}
}

func (m *mcpHTTPManager) ensureLoadedLocked(ctx context.Context) error {
	if m.loaded {
		return nil
	}
	port := mcpHTTPDefaultPort
	enabled := false
	if m.prefs != nil {
		raw, ok, err := m.prefs.Get(ctx, mcpHTTPPreferenceKey)
		if err != nil {
			return err
		}
		if ok && strings.TrimSpace(raw) != "" {
			var value MCPHTTPSettings
			if json.Unmarshal([]byte(raw), &value) == nil {
				if value.Port >= mcpHTTPMinPort && value.Port <= mcpHTTPMaxPort {
					port = value.Port
				}
				enabled = value.Enabled
			}
		}
	}
	token, err := readOrCreateMCPHTTPToken(m.tokenPath)
	if err != nil {
		return err
	}
	m.port = port
	m.enabled = enabled
	m.token = token
	m.loaded = true
	return nil
}

func readOrCreateMCPHTTPToken(path string) (string, error) {
	if existing, err := os.ReadFile(path); err == nil {
		token := strings.TrimSpace(string(existing))
		if len(token) >= 32 {
			_ = os.Chmod(path, 0o600)
			return token, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return writeNewMCPHTTPToken(path)
}

func writeNewMCPHTTPToken(path string) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw[:])
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
		return "", err
	}
	_ = os.Chmod(path, 0o600)
	return token, nil
}

func (m *mcpHTTPManager) persistLocked(ctx context.Context) error {
	if m.prefs == nil {
		return nil
	}
	encoded, err := json.Marshal(MCPHTTPSettings{Enabled: m.enabled, Port: m.port})
	if err != nil {
		return err
	}
	return m.prefs.Set(ctx, mcpHTTPPreferenceKey, string(encoded))
}

func (m *mcpHTTPManager) stateLocked() MCPHTTPState {
	running := m.server != nil
	state := MCPHTTPState{
		Enabled: m.enabled,
		Running: running,
		Port:    m.port,
		Token:   m.token,
		Error:   m.lastErr,
	}
	if running {
		state.Endpoint = m.endpoint
	}
	return state
}

func (m *mcpHTTPManager) StartIfEnabled(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLoadedLocked(ctx); err != nil {
		return publicMCPAccessError(err)
	}
	if !m.enabled || m.server != nil {
		return nil
	}
	if err := m.startLocked(); err != nil {
		m.lastErr = err.Error()
		return err
	}
	m.lastErr = ""
	return nil
}

func (m *mcpHTTPManager) startLocked() error {
	handler := mcpserver.NewHTTPHandler(mcpserver.Options{
		HandshakePath: m.handshakePath,
		Timeout:       mcpHTTPRequestTimeout,
	}, m.token)
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(m.port))
	if err != nil {
		return errno.New(errno.CodeInvalidArg, "settings.mcp.http.port_unavailable", "")
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	m.server = server
	m.listener = listener
	m.handler = handler
	m.endpoint = "http://127.0.0.1:" + strconv.Itoa(m.port) + "/mcp"
	go func() {
		served := server.Serve(listener)
		if served == nil || errors.Is(served, http.ErrServerClosed) {
			return
		}
		m.mu.Lock()
		if m.server == server {
			m.lastErr = served.Error()
			m.server = nil
			m.handler = nil
			m.listener = nil
			m.endpoint = ""
		}
		m.mu.Unlock()
	}()
	return nil
}

func (m *mcpHTTPManager) stopLocked() {
	server := m.server
	handler := m.handler
	m.server = nil
	m.handler = nil
	m.listener = nil
	m.endpoint = ""
	if server == nil {
		return
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), mcpHTTPShutdownGrace)
	_ = server.Shutdown(shutdownCtx)
	cancel()
	if handler != nil {
		handler.Close()
	}
}

func (m *mcpHTTPManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *mcpHTTPManager) State(ctx context.Context) (MCPHTTPState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLoadedLocked(ctx); err != nil {
		return MCPHTTPState{}, publicMCPAccessError(err)
	}
	return m.stateLocked(), nil
}

func (m *mcpHTTPManager) Apply(ctx context.Context, settings MCPHTTPSettings) (MCPHTTPState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLoadedLocked(ctx); err != nil {
		return MCPHTTPState{}, publicMCPAccessError(err)
	}
	if settings.Port < mcpHTTPMinPort || settings.Port > mcpHTTPMaxPort {
		return m.stateLocked(), errno.New(errno.CodeInvalidArg, "settings.mcp.http.port_invalid", "")
	}
	previousPort := m.port
	previousEnabled := m.enabled
	m.port = settings.Port
	m.enabled = settings.Enabled
	if err := m.persistLocked(ctx); err != nil {
		m.port = previousPort
		m.enabled = previousEnabled
		return m.stateLocked(), publicMCPAccessError(err)
	}
	if !m.enabled {
		m.stopLocked()
		m.lastErr = ""
		return m.stateLocked(), nil
	}
	if m.server != nil && previousPort == m.port {
		return m.stateLocked(), nil
	}
	m.stopLocked()
	if err := m.startLocked(); err != nil {
		m.lastErr = err.Error()
		return m.stateLocked(), err
	}
	m.lastErr = ""
	return m.stateLocked(), nil
}

func (m *mcpHTTPManager) ResetToken(ctx context.Context) (MCPHTTPState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureLoadedLocked(ctx); err != nil {
		return MCPHTTPState{}, publicMCPAccessError(err)
	}
	token, err := writeNewMCPHTTPToken(m.tokenPath)
	if err != nil {
		return m.stateLocked(), publicMCPAccessError(err)
	}
	wasRunning := m.server != nil
	if wasRunning {
		m.stopLocked()
	}
	m.token = token
	if wasRunning {
		if err := m.startLocked(); err != nil {
			m.lastErr = err.Error()
			return m.stateLocked(), err
		}
	}
	m.lastErr = ""
	return m.stateLocked(), nil
}

func (s *Service) MCPHTTPState(ctx context.Context) (MCPHTTPState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPHTTPState{}, err
	}
	if s.mcpHTTP == nil {
		return MCPHTTPState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	return s.mcpHTTP.State(ctx)
}

func (s *Service) ApplyMCPHTTPSettings(ctx context.Context, settings MCPHTTPSettings) (MCPHTTPState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPHTTPState{}, err
	}
	if s.mcpHTTP == nil {
		return MCPHTTPState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	return s.mcpHTTP.Apply(ctx, settings)
}

func (s *Service) ResetMCPHTTPToken(ctx context.Context) (MCPHTTPState, error) {
	if err := contextReady(ctx); err != nil {
		return MCPHTTPState{}, err
	}
	if s.mcpHTTP == nil {
		return MCPHTTPState{}, errno.New(errno.CodeStoreFailed, "settings.mcp.error.unavailable", "")
	}
	return s.mcpHTTP.ResetToken(ctx)
}
