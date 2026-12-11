package desktoptransport

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	VirtualOrigin = "http://wails.localhost"

	LoopbackTokenHeader = "X-Qterm-Loopback-Token"

	loopbackBindAddress   = "127.0.0.1:0"
	maxHeaderBytes        = 64 << 10
	readHeaderTimeout     = 10 * time.Second
	idleTimeout           = 2 * time.Minute
	shutdownTimeout       = 5 * time.Second
	allowedRequestHeaders = "Content-Type, X-Qterm-Loopback-Token, X-Wails-Window-Id, " +
		"X-Wails-Window-Name, X-Wails-Client-Id, X-Wails-Chunk-Id, X-Wails-Chunk-Index, " +
		"X-Wails-Chunk-Total, X-Wails-Stream-Session, X-Wails-Stream-Generation, " +
		"X-Wails-Stream-Conn, X-Wails-Stream-Kind, X-Wails-Stream-Name, " +
		"X-Wails-Stream-Chunk, X-Wails-Stream-Chunk-Index, X-Wails-Stream-Chunk-Total, " +
		"X-Wails-Stream-Batch"
)

var (
	errNilManager         = errors.New("desktop transport manager is nil")
	errNilContext         = errors.New("transport context is nil")
	errNilDelegate        = errors.New("HTTP transport delegate is nil")
	errAlreadyStarted     = errors.New("transport has already started")
	errAlreadyStopped     = errors.New("transport has already stopped")
	errNotStarted         = errors.New("transport is not started")
	errAssetServerSet     = errors.New("asset server is already configured")
	errNilAssetHandler    = errors.New("asset handler is nil")
	errAssetServerStopped = errors.New("asset server stopped unexpectedly")
)

type lifecycleState uint8

type authenticatedRequestKey struct{}

const (
	stateNew lifecycleState = iota + 1
	stateStarting
	stateStarted
	stateStopping
	stateStopped
)

type Manager struct {
	delegate *application.HTTPTransport

	lifecycleMu sync.Mutex
	mu          sync.RWMutex
	state       lifecycleState

	listener    net.Listener
	server      *http.Server
	serveDone   chan struct{}
	serveErr    error
	cancelWatch context.CancelFunc
	watchDone   chan struct{}
	stopOnce    sync.Once
	stopDone    chan struct{}
	stopErr     error

	expectedHost string
	targetOrigin string
	token        string
}

var (
	_ application.Transport            = (*Manager)(nil)
	_ application.AssetServerTransport = (*Manager)(nil)
	_ application.TransportHTTPHandler = (*Manager)(nil)
)

func NewManager(delegate *application.HTTPTransport) *Manager {
	return &Manager{
		delegate: delegate,
		state:    stateNew,
	}
}

func (m *Manager) Start(ctx context.Context, processor *application.MessageProcessor) error {
	if m == nil {
		return errNilManager
	}
	if ctx == nil {
		return errNilContext
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	if m.state == 0 {
		m.state = stateNew
	}
	switch m.state {
	case stateNew:
		m.state = stateStarting
	case stateStarting, stateStarted:
		m.mu.Unlock()
		return errAlreadyStarted
	case stateStopping, stateStopped:
		m.mu.Unlock()
		return errAlreadyStopped
	default:
		m.mu.Unlock()
		return errAlreadyStopped
	}
	delegate := m.delegate
	m.mu.Unlock()

	if delegate == nil {
		m.markStartFailure()
		return errNilDelegate
	}
	if err := ctx.Err(); err != nil {
		m.markStartFailure()
		return err
	}

	listener, err := net.Listen("tcp4", loopbackBindAddress)
	if err != nil {
		m.markStartFailure()
		return fmt.Errorf("bind loopback transport: %w", err)
	}

	token, err := newLoopbackToken()
	if err != nil {
		m.markStartFailure()
		return errors.Join(err, closeListener(listener))
	}

	if err := delegate.Start(ctx, processor); err != nil {
		m.markStartFailure()
		return errors.Join(fmt.Errorf("start HTTP transport: %w", err), closeListener(listener))
	}

	if err := ctx.Err(); err != nil {
		stopErr := delegate.Stop()
		m.markStartFailure()
		return errors.Join(err, stopErr, closeListener(listener))
	}

	expectedHost := listener.Addr().String()
	watchCtx, cancelWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	stopDone := make(chan struct{})

	m.mu.Lock()
	m.listener = listener
	m.expectedHost = expectedHost
	m.targetOrigin = "http://" + expectedHost
	m.token = token
	m.cancelWatch = cancelWatch
	m.watchDone = watchDone
	m.stopDone = stopDone
	m.state = stateStarted
	m.mu.Unlock()

	go m.watchContext(watchCtx, watchDone)
	return nil
}

func (m *Manager) JSClient() []byte {
	if m == nil || m.delegate == nil {
		return nil
	}
	return m.delegate.JSClient()
}

func (m *Manager) Stop() error {
	if m == nil {
		return nil
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.RLock()
	state := m.state
	cancelWatch := m.cancelWatch
	watchDone := m.watchDone
	stopDone := m.stopDone
	m.mu.RUnlock()

	if state == 0 || state == stateNew {
		m.mu.Lock()
		m.state = stateStopped
		m.mu.Unlock()
		return nil
	}
	if state == stateStopped {
		if stopDone != nil {
			<-stopDone
		}
		m.waitForWatch()
		m.mu.RLock()
		err := m.stopErr
		m.mu.RUnlock()
		return err
	}

	if cancelWatch != nil {
		cancelWatch()
	}
	m.stopInternal()

	if stopDone != nil {
		<-stopDone
	}
	if watchDone != nil {
		<-watchDone
	}

	m.mu.RLock()
	err := m.stopErr
	m.mu.RUnlock()
	return err
}

func (m *Manager) Handler() func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if next == nil {
			next = http.NotFoundHandler()
		}
		if m == nil || m.delegate == nil {
			return next
		}
		return m.GuardAssets(m.delegate.Handler()(next))
	}
}

func (m *Manager) GuardAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authenticated, _ := r.Context().Value(authenticatedRequestKey{}).(bool); !authenticated {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manager) ServeAssets(assetHandler http.Handler) error {
	if m == nil {
		return errNilManager
	}
	if assetHandler == nil {
		return errNilAssetHandler
	}

	m.mu.Lock()
	if m.state != stateStarted {
		err := errNotStarted
		if m.state == stateStopped || m.state == stateStopping {
			err = errAlreadyStopped
		}
		m.mu.Unlock()
		return err
	}
	if m.server != nil {
		m.mu.Unlock()
		return errAssetServerSet
	}

	listener := m.listener
	expectedHost := m.expectedHost
	token := m.token
	serveDone := make(chan struct{})
	server := &http.Server{
		Handler:           m.authenticatedHandler(assetHandler, expectedHost, token),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	m.server = server
	m.serveDone = serveDone
	m.mu.Unlock()

	go func() {
		defer close(serveDone)
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.mu.Lock()
			if m.state == stateStarted {
				m.serveErr = errAssetServerStopped
			}
			m.mu.Unlock()

			go func() {
				m.stopInternal()
				m.waitForWatch()
			}()
		}
	}()
	return nil
}

func (m *Manager) WailsLoopbackAuth() (targetOrigin, token string) {
	if m == nil {
		return "", ""
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.state != stateStarted {
		return "", ""
	}
	return m.targetOrigin, m.token
}

func (m *Manager) watchContext(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	<-ctx.Done()
	m.stopInternal()
}

func (m *Manager) stopInternal() {
	if m == nil {
		return
	}
	m.stopOnce.Do(m.stopResources)
}

func (m *Manager) stopResources() {
	var stopErr error

	m.mu.Lock()
	if m.state == 0 || m.state == stateNew || m.state == stateStopped {
		m.mu.Unlock()
		if m.stopDone != nil {
			close(m.stopDone)
		}
		return
	}

	m.state = stateStopping
	server := m.server
	listener := m.listener
	serveDone := m.serveDone
	delegate := m.delegate
	cancelWatch := m.cancelWatch
	stopDone := m.stopDone
	m.targetOrigin = ""
	m.token = ""
	m.expectedHost = ""
	m.mu.Unlock()
	if cancelWatch != nil {

		cancelWatch()
	}

	if server != nil {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		shutdownErr := server.Shutdown(shutdownCtx)
		cancel()
		if shutdownErr != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("shutdown asset server: %w", shutdownErr))
			if closeErr := server.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				stopErr = errors.Join(stopErr, fmt.Errorf("close asset server: %w", closeErr))
			}
		}
	} else {
		stopErr = errors.Join(stopErr, closeListener(listener))
	}

	if serveDone != nil {
		<-serveDone
	}

	m.mu.Lock()
	serveErr := m.serveErr
	m.mu.Unlock()
	if serveErr != nil {
		stopErr = errors.Join(stopErr, serveErr)
	}

	if delegate != nil {
		if err := delegate.Stop(); err != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("stop HTTP transport: %w", err))
		}
	}

	m.mu.Lock()
	m.state = stateStopped
	m.stopErr = stopErr
	m.listener = nil
	m.server = nil
	m.serveDone = nil
	m.cancelWatch = nil
	m.mu.Unlock()
	if stopDone != nil {
		close(stopDone)
	}
}

func (m *Manager) waitForWatch() {
	m.mu.RLock()
	watchDone := m.watchDone
	m.mu.RUnlock()
	if watchDone != nil {
		<-watchDone
	}
}

func (m *Manager) markStartFailure() {
	m.mu.Lock()
	m.state = stateStopped
	m.listener = nil
	m.server = nil
	m.targetOrigin = ""
	m.token = ""
	m.expectedHost = ""
	m.mu.Unlock()
}

func (m *Manager) authenticatedHandler(next http.Handler, expectedHost, expectedToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.isStarted() {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Host != expectedHost {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		origin := r.Header.Get("Origin")
		if origin != "" && origin != VirtualOrigin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		if r.Method == http.MethodOptions {
			if origin != VirtualOrigin || hasRequestBody(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			writePreflightHeaders(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		if !isReadOnlyMethod(r.Method) && origin != VirtualOrigin {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(LoopbackTokenHeader)), []byte(expectedToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		if origin == VirtualOrigin {
			writeCORSOrigin(w)
		}
		request := r.Clone(context.WithValue(r.Context(), authenticatedRequestKey{}, true))
		request.Header.Del(LoopbackTokenHeader)
		next.ServeHTTP(w, request)
	})
}

func (m *Manager) isStarted() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state == stateStarted
}

func hasRequestBody(r *http.Request) bool {
	if r.ContentLength > 0 {
		return true
	}
	return r.ContentLength < 0 && r.Body != nil && r.Body != http.NoBody
}

func isReadOnlyMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead
}

func writeCORSOrigin(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", VirtualOrigin)
	w.Header().Set("Access-Control-Expose-Headers", "X-Wails-Stream-Batch")
	w.Header().Add("Vary", "Origin")
}

func writePreflightHeaders(w http.ResponseWriter) {
	writeCORSOrigin(w)
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", allowedRequestHeaders)
}

func newLoopbackToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate loopback authentication token: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func closeListener(listener net.Listener) error {
	if listener == nil {
		return nil
	}
	if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return fmt.Errorf("close loopback listener: %w", err)
	}
	return nil
}
