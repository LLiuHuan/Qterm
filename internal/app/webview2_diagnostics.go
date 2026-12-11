package app

import (
	"errors"
	"strconv"
	"strings"
)

const webview2DiagnosticPortEnv = "QTERM_WEBVIEW2_DEBUG_PORT"

var errInvalidWebview2DiagnosticPort = errors.New("invalid WebView2 diagnostic port")

func webview2DiagnosticBrowserArguments(goos, raw string) ([]string, error) {
	if goos != "windows" || raw == "" {
		return nil, nil
	}

	portText := strings.TrimSpace(raw)
	if portText == "" {
		return nil, errInvalidWebview2DiagnosticPort
	}
	for _, char := range portText {
		if char < '0' || char > '9' {
			return nil, errInvalidWebview2DiagnosticPort
		}
	}

	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port < 1024 || port > 65535 {
		return nil, errInvalidWebview2DiagnosticPort
	}

	return []string{
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=" + strconv.FormatUint(port, 10),
	}, nil
}
