package tunnel

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"changeme/internal/connecttrace"

	"golang.org/x/crypto/ssh"
)

type DialerFunc func(ctx context.Context, network, address string) (net.Conn, error)

type interactiveWaitContextKey struct{}

type InteractiveWait struct {
	mu         sync.Mutex
	conn       net.Conn
	cancel     context.CancelFunc
	timer      *time.Timer
	deadline   time.Time
	remaining  time.Duration
	generation uint64
	configured bool
	paused     bool
}

func WithInteractiveWait(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, interactiveWaitContextKey{}, &InteractiveWait{})
}

func InteractiveWaitFromContext(ctx context.Context) *InteractiveWait {
	if ctx == nil {
		return nil
	}
	wait, _ := ctx.Value(interactiveWaitContextKey{}).(*InteractiveWait)
	return wait
}

func (w *InteractiveWait) configure(conn net.Conn, timeout time.Duration, cancel context.CancelFunc) {
	if w == nil || conn == nil || timeout <= 0 {
		return
	}
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
	}
	w.generation++
	generation := w.generation
	w.conn = conn
	w.cancel = cancel
	w.remaining = timeout
	w.deadline = time.Now().Add(timeout)
	w.configured = true
	w.paused = false
	w.timer = time.AfterFunc(timeout, func() { w.expire(generation) })
	deadline := w.deadline
	w.mu.Unlock()
	_ = conn.SetDeadline(deadline)
}

func (w *InteractiveWait) expire(generation uint64) {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.configured || w.paused || w.generation != generation {
		w.mu.Unlock()
		return
	}
	w.configured = false
	w.timer = nil
	cancel := w.cancel
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *InteractiveWait) Begin() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	if !w.configured {
		w.mu.Unlock()
		return false
	}
	if w.paused {
		w.mu.Unlock()
		return true
	}
	w.remaining = time.Until(w.deadline)
	if w.remaining <= 0 {
		w.configured = false
		w.generation++
		cancel := w.cancel
		w.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return false
	}
	w.paused = true
	if w.timer != nil {
		w.timer.Stop()
	}

	w.generation++
	conn := w.conn
	w.mu.Unlock()
	if conn != nil {
		_ = conn.SetDeadline(time.Time{})
	}
	return true
}

func (w *InteractiveWait) End() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if !w.configured || !w.paused {
		w.mu.Unlock()
		return
	}
	if w.remaining <= 0 {
		w.configured = false
		w.generation++
		cancel := w.cancel
		w.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return
	}
	w.paused = false
	w.deadline = time.Now().Add(w.remaining)
	deadline := w.deadline
	if w.timer != nil {
		w.timer.Stop()
	}
	w.generation++
	generation := w.generation
	w.timer = time.AfterFunc(w.remaining, func() { w.expire(generation) })
	conn := w.conn
	w.mu.Unlock()
	if conn != nil {
		_ = conn.SetDeadline(deadline)
	}
}

func (w *InteractiveWait) clear() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.timer != nil {
		w.timer.Stop()
	}
	w.generation++
	conn := w.conn
	w.conn = nil
	w.cancel = nil
	w.timer = nil
	w.configured = false
	w.paused = false
	w.mu.Unlock()
	if conn != nil {
		_ = conn.SetDeadline(time.Time{})
	}
}

func NewConnectorWithDialer(hostKey ssh.HostKeyCallback, dial DialerFunc) *Connector {
	return newConnector(dial, hostKey, defaultConnectTimeout)
}

var hostKeyAlgorithms = []string{
	ssh.CertAlgoRSASHA256v01,
	ssh.CertAlgoRSASHA512v01,
	ssh.CertAlgoECDSA256v01,
	ssh.CertAlgoECDSA384v01,
	ssh.CertAlgoECDSA521v01,
	ssh.CertAlgoED25519v01,
	ssh.KeyAlgoED25519,
	ssh.KeyAlgoECDSA256,
	ssh.KeyAlgoECDSA384,
	ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA512,
	ssh.KeyAlgoRSASHA256,
	ssh.KeyAlgoRSA,
}

var keyExchanges = []string{
	ssh.KeyExchangeMLKEM768X25519,
	ssh.KeyExchangeCurve25519,
	"curve25519-sha256@libssh.org",
	ssh.KeyExchangeECDHP256,
	ssh.KeyExchangeECDHP384,
	ssh.KeyExchangeECDHP521,
	ssh.KeyExchangeDH14SHA256,
	ssh.KeyExchangeDH16SHA512,
	ssh.KeyExchangeDHGEXSHA256,
	ssh.InsecureKeyExchangeDH14SHA1,
}

func handshakeAlgorithms(candidates, fallback []string) []string {
	if len(candidates) == 0 {
		return append([]string(nil), fallback...)
	}
	return append([]string(nil), candidates...)
}

func (c *Connector) connectOver(
	ctx context.Context,
	target Target,
	auth ssh.AuthMethod,
	dial DialerFunc,
) (*Connection, error) {
	return c.connectOverMethods(ctx, target, []ssh.AuthMethod{auth}, false, dial)
}

func tcpFailureDetail(ctx context.Context, address string, budget time.Duration, err error) string {
	detail := connectFailureDetail(ctx, err)
	if strings.TrimSpace(detail) == "" {
		detail = "未知错误"
	}
	if address != "" && !strings.Contains(detail, address) {
		detail = address + "：" + detail
	}
	if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		detail += "（拨号 " + budget.String() + " 内未建立 TCP 连接）"
	}
	return detail
}

func (c *Connector) connectOverMethods(
	ctx context.Context,
	target Target,
	authMethods []ssh.AuthMethod,
	interactive bool,
	dial DialerFunc,
) (*Connection, error) {
	if ctx == nil {
		return nil, &ConnectError{Stage: StageValidation, Err: errors.New("SSH context is nil")}
	}
	address, username, err := normalizeTarget(target)
	if err != nil {
		return nil, &ConnectError{Stage: StageValidation, Err: err}
	}
	if c == nil || dial == nil || c.timeout <= 0 {
		return nil, &ConnectError{Stage: StageValidation, Err: ErrInvalidTarget}
	}
	if c.hostKey == nil {
		return nil, &ConnectError{Stage: StageValidation, Err: ErrHostKeyVerifierRequired}
	}
	filteredAuth := make([]ssh.AuthMethod, 0, len(authMethods))
	for _, auth := range authMethods {
		if auth != nil {
			filteredAuth = append(filteredAuth, auth)
		}
	}
	if len(filteredAuth) == 0 {
		return nil, &ConnectError{Stage: StageValidation, Err: ErrInvalidAuthentication}
	}

	timeout := c.timeout
	if target.Timeout > 0 {
		timeout = target.Timeout
	}
	connectCtx := ctx
	var cancel context.CancelFunc
	if interactive {
		connectCtx, cancel = context.WithCancel(ctx)
	} else {
		connectCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	dialCtx := connectCtx
	dialBudget := timeout
	if interactive || timeout > tcpProbeTimeout {
		var cancelDial context.CancelFunc
		dialBudget = tcpProbeTimeout
		if timeout < dialBudget {
			dialBudget = timeout
		}
		dialCtx, cancelDial = context.WithTimeout(ctx, dialBudget)
		defer cancelDial()
	}

	hop := connecttrace.HopFrom(ctx)

	recordTCP := hop.Index > 0
	var tcpStep connecttrace.Step
	if recordTCP {
		tcpStep = connecttrace.BeginWith(ctx, connecttrace.StageTCP, hop.Index, hop.Label, "拨号 "+address)
	}
	netConn, err := dial(dialCtx, "tcp", address)
	if err != nil {
		if !recordTCP {
			tcpStep = connecttrace.BeginWith(ctx, connecttrace.StageTCP, hop.Index, hop.Label, "拨号 "+address)
		}
		tcpStep.Failed(tcpFailureDetail(dialCtx, address, dialBudget, err))
		return nil, connectError(dialCtx, StageTCP, err)
	}
	if recordTCP {
		tcpStep.OK("")
	}

	authStep := connecttrace.BeginWith(ctx, connecttrace.StageAuth, hop.Index, hop.Label, "")
	owned := false
	defer func() {
		if !owned {
			_ = netConn.Close()
		}
	}()
	interactiveWait := InteractiveWaitFromContext(ctx)
	if interactive {
		if interactiveWait == nil {
			interactiveWait = &InteractiveWait{}
		}
		interactiveWait.configure(netConn, timeout, cancel)
		defer interactiveWait.clear()
	}

	if deadline, ok := connectCtx.Deadline(); ok && !interactive {

		_ = netConn.SetDeadline(deadline)
	}

	stopCancellation := context.AfterFunc(connectCtx, func() { _ = netConn.Close() })
	config := &ssh.ClientConfig{
		User:            username,
		Auth:            filteredAuth,
		HostKeyCallback: c.hostKey,

		HostKeyAlgorithms: effectiveHostKeyAlgorithms(target.HostKeyAlgorithms),
	}

	config.KeyExchanges = effectiveKeyExchanges(target.KeyExchanges)

	if ciphers := effectiveCiphers(target.Ciphers); ciphers != nil {
		config.Ciphers = ciphers
	}
	if macs := effectiveMACs(target.MACs); macs != nil {
		config.MACs = macs
	}

	type dialGuardReleaser interface{ ReleaseDialGuard() }

	capture := newKexCaptureConn(netConn)
	clientConn, channels, requests, err := ssh.NewClientConn(capture, address, config)
	if !stopCancellation() {
		if contextErr := connectCtx.Err(); contextErr != nil {
			authStep.Failed(connectFailureDetail(connectCtx, contextErr))
			return nil, &ConnectError{Stage: StageHandshake, Err: contextErr}
		}
	}
	if err != nil {
		detail := connectFailureDetail(connectCtx, err)
		if mismatch := describeKexMismatch(config.KeyExchanges, serverKexAlgorithms(capture.captured())); mismatch != "" {

			detail = mismatch
			err = &kexMismatchError{mismatch: mismatch, original: err}
		}
		authStep.Failed(detail)
		capture.stop()
		return nil, connectError(connectCtx, StageHandshake, err)
	}
	capture.stop()
	if releaser, ok := netConn.(dialGuardReleaser); ok {
		releaser.ReleaseDialGuard()
	}

	_ = netConn.SetDeadline(time.Time{})
	if err := connectCtx.Err(); err != nil {
		_ = clientConn.Close()
		authStep.Failed(connectFailureDetail(connectCtx, err))
		return nil, &ConnectError{Stage: StageHandshake, Err: err}
	}

	authStep.OK("")
	owned = true
	connection := &Connection{client: ssh.NewClient(clientConn, channels, requests)}
	connection.startKeepalive()
	return connection, nil
}

func (c *Connector) connect(
	ctx context.Context,
	target Target,
	auth ssh.AuthMethod,
) (*Connection, error) {
	return c.connectOver(ctx, target, auth, c.dialContext)
}

func (c *Connector) ConnectAuthMethods(
	ctx context.Context,
	target Target,
	authMethods []ssh.AuthMethod,
	interactive bool,
) (*Connection, error) {
	return c.connectOverMethods(ctx, target, authMethods, interactive, c.dialContext)
}
