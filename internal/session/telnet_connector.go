package session

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"changeme/internal/connecttrace"
	"changeme/internal/errno"
	"changeme/internal/model"
	sshclient "changeme/internal/tunnel"
)

type TelnetConnector struct {
	hosts SessionHostSource

	mu sync.RWMutex

	failures map[string]connectionFailure
}

func NewTelnetConnector(hosts SessionHostSource) *TelnetConnector {
	return &TelnetConnector{hosts: hosts, failures: make(map[string]connectionFailure)}
}

func (c *TelnetConnector) SessionKind() model.SessionKind {
	return model.SessionKindTelnet
}

func (c *TelnetConnector) Connect(
	ctx context.Context,
	sessionID string,
	hostID string,
	_ func(model.SessionState) error,
) (SessionConnection, error) {
	if c == nil || c.hosts == nil {
		return nil, errno.New(errno.CodeSessionClosed, "session.not_ready", "")
	}
	if ctx == nil {
		return nil, errors.New("telnet connect context is nil")
	}
	host, err := c.hosts.SessionHost(ctx, hostID)
	if err != nil {
		c.rememberFailure(sessionID, "session.host_unavailable", err)
		return nil, err
	}
	if host.Protocol != model.ProtocolTelnet {

		c.rememberFailure(sessionID, "session.protocol_unsupported")
		return nil, errno.New(errno.CodeInvalidArg, "session.protocol_unsupported", "")
	}

	target := sshclient.TelnetTarget{
		Address:      host.Address,
		Port:         host.Port,
		TerminalType: host.TerminalType,

		Timeout: time.Duration(host.ConnectTimeoutSeconds) * time.Second,
		Columns: telnetSessionDefaultColumns,
		Rows:    telnetSessionDefaultRows,
	}

	connecttrace.Mark(ctx, connecttrace.StageRoute, connecttrace.StatusOK, 0, "", "直连目标（Telnet 不支持跳板/代理）")
	dialAddress := net.JoinHostPort(host.Address, strconv.Itoa(effectiveTelnetPort(host.Port)))
	tcpStep := connecttrace.BeginWith(ctx, connecttrace.StageTCP, 0, "", "拨号 "+dialAddress)
	terminal, err := sshclient.DialTelnet(ctx, target)
	if err != nil {
		tcpStep.Failed(describeFailureCause(err))

		key := SessionConnectionFailureKey(err)
		var connectErr *sshclient.ConnectError
		if errors.As(err, &connectErr) && connectErr.Stage == sshclient.StageTCP {
			key = "session.telnet_unreachable"
		}
		c.rememberFailure(sessionID, key, err)
		return nil, err
	}
	tcpStep.OK("")

	connecttrace.Mark(ctx, connecttrace.StageAuth, connecttrace.StatusSkipped, 0, "",
		"Telnet 无认证阶段，登录在终端内完成")
	return &telnetConnection{terminal: terminal, encoding: host.Encoding}, nil
}

func (c *TelnetConnector) Failure(sessionID string) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	record, ok := c.failures[sessionID]
	return record.messageKey, ok
}

func (c *TelnetConnector) FailureDetail(sessionID string) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	record, ok := c.failures[sessionID]
	if !ok {
		return "", false
	}
	return record.detail, true
}

func (c *TelnetConnector) Forget(sessionID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.failures, sessionID)
}

func (c *TelnetConnector) rememberFailure(sessionID string, message string, cause ...error) {
	if c == nil || sessionID == "" || message == "" {
		return
	}
	record := connectionFailure{messageKey: message}
	if len(cause) > 0 {
		record.detail = describeFailureCause(cause[0])
	}
	c.mu.Lock()
	c.failures[sessionID] = record
	c.mu.Unlock()
	logConnectFailure("telnet", sessionID, record)
}

const (
	telnetSessionDefaultColumns = 80
	telnetSessionDefaultRows    = 24
)

type telnetConnection struct {
	terminal *sshclient.TelnetTerminal

	encoding string
}

func (c *telnetConnection) terminalPhaseDetails(columns int, rows int) (string, string) {
	return "建立 Telnet 终端 " + strconv.Itoa(columns) + "x" + strconv.Itoa(rows), "Telnet 终端已就绪"
}

func (c *telnetConnection) terminalNegotiationSummary() string {
	if c == nil || c.terminal == nil {
		return ""
	}
	return c.terminal.NegotiationSummary()
}

func (c *telnetConnection) Wait() error {
	if c == nil || c.terminal == nil {
		return nil
	}
	return c.terminal.Wait()
}

func (c *telnetConnection) Close() error {
	if c == nil || c.terminal == nil {
		return nil
	}
	return c.terminal.Close()
}

func (c *telnetConnection) OpenTerminal(
	ctx context.Context,
	columns int,
	rows int,
) (SessionTerminal, error) {
	if ctx == nil {
		return nil, errors.New("terminal context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil || c.terminal == nil || c.terminal.Closed() {
		return nil, ErrSessionNotConnected
	}

	if err := c.terminal.Resize(columns, rows); err != nil {
		return nil, err
	}
	return c.terminal, nil
}

func (c *telnetConnection) terminalCharacterEncoding() string {
	if c == nil {
		return ""
	}
	return c.encoding
}

var (
	_ SessionConnector          = (*TelnetConnector)(nil)
	_ sessionKindProvider       = (*TelnetConnector)(nil)
	_ failureSource             = (*TelnetConnector)(nil)
	_ SessionConnection         = (*telnetConnection)(nil)
	_ terminalCapableConnection = (*telnetConnection)(nil)
	_ terminalEncodingProvider  = (*telnetConnection)(nil)
)

func effectiveTelnetPort(port int) int {
	if port <= 0 || port > 65535 {
		return 23
	}
	return port
}
