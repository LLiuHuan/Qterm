package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"changeme/internal/mcpserver"
)

func (c *client) cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	readOnly := fs.Bool("read-only", false, "only expose read-only tools")
	allowShell := fs.Bool("allow-shell", false, "expose persistent shell tools (requires allow-all access mode)")
	allowSudo := fs.Bool("allow-sudo", false, "expose passwordless sudo execution (requires --sudo-nopasswd and allow-all access mode)")
	sudoNoPassword := fs.Bool("sudo-nopasswd", false, "allow sudo -n execution; password prompts are never used")
	var help, helpShort bool
	fs.BoolVar(&help, "help", false, "show help")
	fs.BoolVar(&helpShort, "h", false, "show help")
	if err := fs.Parse(args); err != nil {
		return usageError(fmt.Sprintf("mcp: %v", err))
	}
	if help || helpShort {
		_, _ = io.WriteString(c.stdout, mcpserver.Usage)
		return nil
	}
	if fs.NArg() != 0 {
		return usageError("mcp: unexpected arguments")
	}
	stdin := c.stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	timeout := c.timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return mcpserver.RunStdio(context.Background(), mcpserver.Options{
		HandshakePath:  c.handshakePath,
		Timeout:        timeout,
		ReadOnly:       *readOnly,
		AllowShell:     *allowShell,
		AllowSudo:      *allowSudo,
		SudoNoPassword: *sudoNoPassword,
		Stdin:          stdin,
		Stdout:         c.stdout,
		Stderr:         c.stderr,
	})
}
