package tunnel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type SFTPElevation struct {
	User        string
	ServerPath  string
	UsePassword func(context.Context, func([]byte) error) error
}

var (
	ErrSFTPElevationPasswordRequired = errors.New("sftp sudo password required")
	ErrSFTPElevationServerMissing    = errors.New("sftp sudo server missing")
	ErrSFTPElevationRequiresTTY      = errors.New("sftp sudo requires tty")
	ErrSFTPElevationUserDenied       = errors.New("sftp sudo user denied")
	ErrSFTPElevationPasswordRejected = errors.New("sftp sudo password rejected")
	ErrSFTPElevationFailed           = errors.New("sftp sudo failed")
)

const (
	sftpElevationPasswordPrompt = "[qterm-sftp-sudo-password]:"

	sftpElevationReadyMarker = "[qterm-sftp-sudo-ready]"

	sftpElevationStartTimeout = 45 * time.Second

	sftpElevationPasswordTimeout = 120 * time.Second

	sftpElevationStderrLimit = 8 * 1024

	sftpElevationProbeTimeout = 20 * time.Second
)

var sftpElevationHandshakeTimeout = 30 * time.Second

var sftpServerCandidates = []string{
	"/usr/lib/openssh/sftp-server",
	"/usr/libexec/openssh/sftp-server",
	"/usr/lib/sftp-server",
	"/usr/libexec/sftp-server",
	"/usr/lib/ssh/sftp-server",
	"/opt/local/libexec/sftp-server",
}

func (c *Connection) SFTPElevationUser() string {
	if c == nil {
		return ""
	}
	c.fsMu.Lock()
	group := c.fileSystems
	c.fsMu.Unlock()
	if group == nil {
		return ""
	}
	return group.elevationConfig().User
}

func (c *Connection) sftpElevationConfig() SFTPElevation {
	if c == nil {
		return SFTPElevation{}
	}
	c.fsMu.Lock()
	group := c.fileSystems
	c.fsMu.Unlock()
	if group == nil {
		return SFTPElevation{}
	}
	return group.elevationConfig()
}

func (c *Connection) SetSFTPElevation(elevation SFTPElevation) {
	if c == nil {
		return
	}
	c.fsMu.Lock()
	if c.fileSystems == nil {
		c.fileSystems = newFileSystemGroup(c.client, c.auxiliaryProvisioner, sftpParallelMaxWidth)
	}
	c.fileSystems.setElevation(elevation)
	if c.transferSystems != nil {
		c.transferSystems.setElevation(elevation)
	}
	c.fsMu.Unlock()
}

func (e SFTPElevation) enabled() bool {
	return strings.TrimSpace(e.User) != "" || strings.TrimSpace(e.ServerPath) != "" || e.UsePassword != nil
}

func (e SFTPElevation) normalized() (SFTPElevation, error) {
	e.User = strings.TrimSpace(e.User)
	if e.User == "" {
		e.User = "root"
	}
	if len(e.User) > 128 {
		return SFTPElevation{}, ErrSFTPElevationUserDenied
	}
	for _, r := range e.User {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			continue
		}
		return SFTPElevation{}, ErrSFTPElevationUserDenied
	}
	e.ServerPath = strings.TrimSpace(e.ServerPath)
	if e.ServerPath != "" && (!strings.HasPrefix(e.ServerPath, "/") || strings.ContainsAny(e.ServerPath, "\x00\r\n")) {
		return SFTPElevation{}, ErrSFTPElevationServerMissing
	}
	return e, nil
}

func openElevatedSFTPSubsystem(ctx context.Context, connection *ssh.Client, configured SFTPElevation) (*FileSystem, error) {
	if ctx == nil {
		return nil, errors.New("SFTP context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if connection == nil {
		return nil, ErrFileSystemNotReady
	}
	elevation, err := configured.normalized()
	if err != nil {
		return nil, err
	}
	serverPath := elevation.ServerPath
	if serverPath == "" {
		serverPath, err = resolveSFTPServerPath(ctx, connection)
		if err != nil {
			return nil, err
		}
	}
	elevation.ServerPath = serverPath

	process, events, err := startElevatedSFTPProcess(ctx, connection, elevation, false)
	if err != nil {
		return nil, err
	}

	deadline := time.NewTimer(sftpElevationStartTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			process.close()
			return nil, ctx.Err()
		case <-deadline.C:
			process.close()
			return nil, fmt.Errorf("%w: 提权通道在 %s 内没有就绪", ErrSFTPElevationFailed, sftpElevationStartTimeout)
		case event := <-events:
			switch event.kind {
			case elevatedStarted:
				return finishElevatedSFTPProcess(ctx, process)
			case elevatedPasswordRequired:
				process.close()
				if elevation.UsePassword == nil {
					return nil, ErrSFTPElevationPasswordRequired
				}
				return openElevatedSFTPWithPassword(ctx, connection, elevation)
			case elevatedExited:
				process.close()
				return nil, classifySFTPElevationFailure(event)
			}
		}
	}
}

func openElevatedSFTPWithPassword(ctx context.Context, connection *ssh.Client, elevation SFTPElevation) (*FileSystem, error) {
	process, events, err := startElevatedSFTPProcess(ctx, connection, elevation, true)
	if err != nil {
		return nil, err
	}

	deadline := time.NewTimer(sftpElevationPasswordTimeout)
	defer deadline.Stop()
	passwordSent := false
	for {
		select {
		case <-ctx.Done():
			process.close()
			return nil, ctx.Err()
		case <-deadline.C:
			process.close()
			return nil, fmt.Errorf("%w: 提权通道在 %s 内没有就绪", ErrSFTPElevationFailed, sftpElevationPasswordTimeout)
		case event := <-events:
			switch event.kind {
			case elevatedPasswordRequired:
				if passwordSent {
					process.close()
					return nil, ErrSFTPElevationPasswordRejected
				}
				passwordSent = true
				passwordErr := elevation.UsePassword(ctx, func(secret []byte) error {
					return writeSFTPElevationPassword(ctx, process, secret)
				})
				if passwordErr != nil {
					process.close()
					return nil, passwordErr
				}
			case elevatedStarted:
				return finishElevatedSFTPProcess(ctx, process)
			case elevatedExited:
				process.close()
				return nil, classifySFTPElevationFailure(event)
			}
		}
	}
}

type elevatedEventKind uint8

const (
	elevatedStarted elevatedEventKind = iota + 1
	elevatedPasswordRequired
	elevatedExited
)

type elevatedEvent struct {
	kind     elevatedEventKind
	stderr   string
	exitCode int
	waitErr  error
}

type elevatedSFTPProcess struct {
	session   *ssh.Session
	stdin     io.WriteCloser
	stdout    io.Reader
	done      <-chan struct{}
	closeOnce sync.Once
}

func (p *elevatedSFTPProcess) close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		if p.session != nil {
			_ = p.session.Close()
		}
		if p.stdin != nil {
			_ = p.stdin.Close()
		}
	})
}

func finishElevatedSFTPProcess(ctx context.Context, process *elevatedSFTPProcess) (*FileSystem, error) {
	type negotiateResult struct {
		client *sftp.Client
		err    error
	}
	settled := make(chan negotiateResult, 1)
	go func() {
		client, err := newSFTPClient(process.stdout, process.stdin)
		settled <- negotiateResult{client: client, err: err}
	}()
	drain := func() {

		select {
		case result := <-settled:
			if result.client != nil {
				_ = result.client.Close()
			}
		case <-time.After(time.Second):
		}
	}
	timer := time.NewTimer(sftpElevationHandshakeTimeout)
	defer timer.Stop()
	select {
	case result := <-settled:
		if result.err != nil {
			if result.client != nil {
				_ = result.client.Close()
			}
			process.close()
			return nil, fmt.Errorf("negotiate elevated SFTP subsystem: %w", result.err)
		}
		return &FileSystem{client: result.client, session: process.session}, nil
	case <-ctx.Done():
		process.close()
		drain()
		return nil, ctx.Err()
	case <-timer.C:
		process.close()
		drain()
		return nil, fmt.Errorf("%w: 提权通道在 %s 内没有完成 SFTP 握手", ErrSFTPElevationFailed, sftpElevationHandshakeTimeout)
	}
}

func startElevatedSFTPProcess(
	ctx context.Context,
	connection *ssh.Client,
	elevation SFTPElevation,
	withPassword bool,
) (*elevatedSFTPProcess, <-chan elevatedEvent, error) {
	command, err := buildSFTPSudoCommand(elevation, withPassword)
	if err != nil {
		return nil, nil, err
	}
	return startSFTPElevationProcess(ctx, connection, command, true)
}

func startSFTPElevationProcess(
	ctx context.Context,
	connection *ssh.Client,
	command string,
	expectReady bool,
) (*elevatedSFTPProcess, <-chan elevatedEvent, error) {
	session, err := openCommandChannel(ctx, connection)
	if err != nil {
		return nil, nil, err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		_ = stdin.Close()
		return nil, nil, err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		_ = session.Close()
		_ = stdin.Close()
		return nil, nil, err
	}

	stopClose := context.AfterFunc(ctx, func() { _ = session.Close() })
	startErr := session.Start(command)
	stopClose()
	if startErr != nil {
		_ = session.Close()
		_ = stdin.Close()
		return nil, nil, classifySFTPElevationFailure(elevatedEvent{stderr: startErr.Error(), waitErr: startErr})
	}

	if err := ctx.Err(); err != nil {
		_ = session.Close()
		_ = stdin.Close()
		return nil, nil, err
	}
	events := make(chan elevatedEvent, 8)
	done := make(chan struct{})
	process := &elevatedSFTPProcess{session: session, stdin: stdin, stdout: stdout, done: done}
	go monitorElevatedSFTPProcess(session, stderr, expectReady, events, done)
	return process, events, nil
}

type elevatedWaiter interface {
	Wait() error
}

func monitorElevatedSFTPProcess(
	session elevatedWaiter,
	stderr io.Reader,
	expectReady bool,
	events chan<- elevatedEvent,
	done chan<- struct{},
) {
	defer close(done)
	var captured boundedStderr
	captured.limit = sftpElevationStderrLimit
	pending := make([]byte, 0, 256)
	started := false
	terminal := false
	buffer := make([]byte, 4096)
	startMarker := []byte(nil)
	if expectReady {
		startMarker = []byte(sftpElevationReadyMarker)
	}
	promptMarker := []byte(sftpElevationPasswordPrompt)
	for !terminal {
		count, readErr := stderr.Read(buffer)
		if count > 0 {
			chunk := buffer[:count]
			_, _ = captured.Write(chunk)
			pending = append(pending, chunk...)
			if !started && len(startMarker) > 0 {
				if readyIndex := bytes.Index(pending, startMarker); readyIndex >= 0 {
					started = true
					pending = append([]byte(nil), pending[readyIndex+len(startMarker):]...)
					emitElevatedEvent(events, elevatedEvent{kind: elevatedStarted, stderr: captured.String()})
				}
			}
			if !started {
				for {
					promptIndex := bytes.Index(pending, promptMarker)
					if promptIndex < 0 {
						break
					}
					emitElevatedEvent(events, elevatedEvent{kind: elevatedPasswordRequired, stderr: captured.String()})
					pending = append([]byte(nil), pending[promptIndex+len(promptMarker):]...)
				}
				if hasSudoPasswordRequiredLine(pending) {
					emitElevatedEvent(events, elevatedEvent{kind: elevatedPasswordRequired, stderr: captured.String()})
					pending = pending[:0]
				}
			}
			maxPending := len(promptMarker) + len(startMarker) + 128
			if len(pending) > maxPending {
				pending = append([]byte(nil), pending[len(pending)-maxPending:]...)
			}
		}
		if readErr != nil {
			break
		}
	}
	waitErr := session.Wait()
	if !started {

		exitCode := 0
		var exitErr *ssh.ExitError
		switch {
		case errors.As(waitErr, &exitErr):
			exitCode = exitErr.ExitStatus()
		case waitErr != nil:
			exitCode = -1
		}
		emitElevatedEvent(events, elevatedEvent{kind: elevatedExited, stderr: captured.String(), exitCode: exitCode, waitErr: waitErr})
	}
}

func emitElevatedEvent(events chan<- elevatedEvent, event elevatedEvent) {
	select {
	case events <- event:
	default:
	}
}

func sudoRequiresTTY(lowered string) bool {
	for _, hint := range []string{
		"must be run from a terminal",
		"must have a tty",
		"a terminal is required",
		"no tty",
		"requiretty",
	} {
		if strings.Contains(lowered, hint) {
			return true
		}
	}
	return false
}

func hasSudoPasswordRequiredLine(value []byte) bool {
	for _, line := range bytes.Split(value, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(bytes.ToLower(line))
		if bytes.Equal(trimmed, []byte("sudo: a password is required")) ||
			bytes.Equal(trimmed, []byte("sudo: password is required")) {
			return true
		}
	}
	return false
}

func classifyServerProbeError(err error) error {
	var exitErr *ssh.ExitError
	if errors.As(err, &exitErr) {
		return ErrSFTPElevationServerMissing
	}
	return fmt.Errorf("%w: 无法探测 sftp-server 路径", ErrSFTPElevationFailed)
}

func resolveSFTPServerPath(ctx context.Context, connection *ssh.Client) (string, error) {
	const probe = "sh -c 'for p in /usr/lib/openssh/sftp-server /usr/libexec/openssh/sftp-server /usr/lib/sftp-server /usr/libexec/sftp-server /usr/lib/ssh/sftp-server /opt/local/libexec/sftp-server; do [ -x \"$p\" ] && { printf \"%s\" \"$p\"; exit 0; }; done; exit 127'"
	probeCtx, cancel := context.WithTimeout(ctx, sftpElevationProbeTimeout)
	defer cancel()
	session, err := openCommandChannel(probeCtx, connection)
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }()
	var stdout boundedStderr
	stdout.limit = 2048
	session.Stdout = &stdout
	session.Stderr = io.Discard
	stop := context.AfterFunc(probeCtx, func() { _ = session.Close() })
	err = session.Run(probe)
	stop()
	if ctxErr := probeCtx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		return "", classifyServerProbeError(err)
	}
	path := strings.TrimSpace(stdout.String())
	for _, candidate := range sftpServerCandidates {
		if path == candidate {
			return path, nil
		}
	}
	return "", ErrSFTPElevationServerMissing
}

func buildSFTPSudoCommand(elevation SFTPElevation, withPassword bool) (string, error) {
	elevation, err := elevation.normalized()
	if err != nil {
		return "", err
	}
	prefix := "LC_ALL=C sudo -n"
	if withPassword {
		prefix = "LC_ALL=C sudo -S -p " + quotePOSIXShellArgument(sftpElevationPasswordPrompt)
	}
	inner := "printf %s " + quotePOSIXShellArgument(sftpElevationReadyMarker) +
		" >&2; exec " + quotePOSIXShellArgument(elevation.ServerPath)
	return prefix + " -u " + quotePOSIXShellArgument(elevation.User) +
		" -- sh -c " + quotePOSIXShellArgument(inner), nil
}

func buildSudoWrappedCommand(elevation SFTPElevation, command string, withPassword bool) (string, error) {
	elevation, err := elevation.normalized()
	if err != nil {
		return "", err
	}

	prefix := "LC_ALL=C sudo -n"
	if withPassword {
		prefix = "LC_ALL=C sudo -S -p " + quotePOSIXShellArgument(sftpElevationPasswordPrompt)
	}
	return prefix + " -u " + quotePOSIXShellArgument(elevation.User) + " -- " + command, nil
}

func runElevatedRemoteCommand(
	ctx context.Context,
	connection *ssh.Client,
	elevation SFTPElevation,
	command string,
	timeout time.Duration,
	operation string,
	availability remoteCommandAvailability,
) error {
	if ctx == nil {
		return errors.New("remote command context is nil")
	}
	elevation, err := elevation.normalized()
	if err != nil {
		return err
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := func(withPassword bool) (*elevatedSFTPProcess, <-chan elevatedEvent, error) {
		wrapped, buildErr := buildSudoWrappedCommand(elevation, command, withPassword)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		process, events, startErr := startSFTPElevationProcess(commandCtx, connection, wrapped, false)
		if startErr == nil {
			go func() { _, _ = io.Copy(io.Discard, process.stdout) }()
		}
		return process, events, startErr
	}
	process, events, err := start(false)
	if err != nil {
		return err
	}
	passwordMode := false
	passwordSent := false
	for {
		select {
		case <-commandCtx.Done():
			process.close()
			return commandCtx.Err()
		case event := <-events:
			switch event.kind {
			case elevatedPasswordRequired:
				if !passwordMode {
					process.close()
					if elevation.UsePassword == nil {
						return ErrSFTPElevationPasswordRequired
					}
					passwordMode = true
					process, events, err = start(true)
					if err != nil {
						return err
					}
					continue
				}
				if passwordSent {
					process.close()
					return ErrSFTPElevationPasswordRejected
				}
			case elevatedExited:
				process.close()
				return classifyElevatedRemoteCommand(event, operation, availability)
			}
			if passwordMode && !passwordSent && event.kind == elevatedPasswordRequired {
				passwordSent = true
				passwordErr := elevation.UsePassword(commandCtx, func(secret []byte) error {
					return writeSFTPElevationPassword(commandCtx, process, secret)
				})
				if passwordErr != nil {
					process.close()
					return passwordErr
				}
			}
		}
	}
}

func writeSFTPElevationPassword(ctx context.Context, process *elevatedSFTPProcess, secret []byte) error {
	if process == nil || process.stdin == nil {
		return ErrSFTPElevationFailed
	}
	if len(secret) == 0 {
		return ErrSFTPElevationPasswordRequired
	}
	if bytes.IndexAny(secret, "\r\n") >= 0 {
		return ErrSFTPElevationPasswordRequired
	}
	payload := append([]byte(nil), secret...)
	payload = append(payload, '\n')
	writeDone := make(chan error, 1)
	go func() {
		_, err := process.stdin.Write(payload)
		writeDone <- err
	}()
	stop := context.AfterFunc(ctx, process.close)
	var err error
	select {
	case err = <-writeDone:
	case <-ctx.Done():
		process.close()
		err = ctx.Err()
		<-writeDone
	}
	stop()
	clear(payload)
	return err
}

func classifyElevatedRemoteCommand(event elevatedEvent, operation string, availability remoteCommandAvailability) error {
	if event.exitCode == 0 && event.waitErr == nil {
		return nil
	}
	lowered := strings.ToLower(event.stderr)
	switch {
	case sudoRequiresTTY(lowered):
		return ErrSFTPElevationRequiresTTY
	case strings.Contains(lowered, "unknown user"), strings.Contains(lowered, "does not exist"):
		return ErrSFTPElevationUserDenied
	case event.exitCode != 0 && hasSudoPasswordRequiredLine([]byte(event.stderr)):
		return ErrSFTPElevationPasswordRequired
	case strings.Contains(lowered, "incorrect password"), strings.Contains(lowered, "sorry, try again"):
		return ErrSFTPElevationPasswordRejected
	case event.exitCode == 127 || (availability.notFound != nil && availability.notFound(event.stderr)):
		return availability.unavailable
	default:
		return &RemoteCommandError{Operation: operation, ExitCode: event.exitCode}
	}
}

func classifySFTPElevationFailure(event elevatedEvent) error {
	lowered := strings.ToLower(event.stderr)
	switch {
	case strings.Contains(lowered, "unknown user"), strings.Contains(lowered, "does not exist"):
		return ErrSFTPElevationUserDenied
	case sudoRequiresTTY(lowered):
		return ErrSFTPElevationRequiresTTY
	case strings.Contains(lowered, "no such file or directory"), event.exitCode == 127:
		return ErrSFTPElevationServerMissing
	case event.exitCode != 0 && hasSudoPasswordRequiredLine([]byte(event.stderr)):
		return ErrSFTPElevationPasswordRequired
	case strings.Contains(lowered, "incorrect password"), strings.Contains(lowered, "sorry, try again"):
		return ErrSFTPElevationPasswordRejected
	default:
		if event.waitErr != nil {
			return fmt.Errorf("%w: exit %d", ErrSFTPElevationFailed, event.exitCode)
		}
		return ErrSFTPElevationFailed
	}
}
