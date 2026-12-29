package mcpserver

import (
	"context"
	"io"
	"os"
	"time"

	"changeme/internal/mcpaccess"
)

type Options struct {
	HandshakePath string
	Timeout       time.Duration

	Transport      string
	ReadOnly       bool
	AllowShell     bool
	AllowSudo      bool
	SudoNoPassword bool
	Stdin          io.Reader
	Stdout         io.Writer
	Stderr         io.Writer
}

const defaultTimeout = 130 * time.Second

func newServer(opts Options) *mcpServer {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	return &mcpServer{
		handshakePath:  opts.HandshakePath,
		timeout:        timeout,
		transport:      mcpaccess.NormalizeTransport(opts.Transport),
		readOnly:       opts.ReadOnly,
		allowShell:     opts.AllowShell,
		allowSudo:      opts.AllowSudo,
		sudoNoPassword: opts.SudoNoPassword,
		stdin:          stdin,
		stdout:         stdout,
		stderr:         stderr,
		pending:        make(map[string]context.CancelFunc),
		shells:         make(map[string]*persistentShell),
	}
}

func RunStdio(ctx context.Context, opts Options) error {
	opts.Transport = mcpaccess.TransportStdio
	return newServer(opts).serve(ctx)
}
