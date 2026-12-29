package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"changeme/internal/cliapi"
)

var (
	errConnect   = errors.New("cannot reach the Qterm app")
	errAuth      = errors.New("unauthorized")
	errHandshake = errors.New("handshake file is missing or invalid")
)

type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string {
	if e.message != "" {
		return fmt.Sprintf("%s: %s (HTTP %d)", e.code, e.message, e.status)
	}
	return fmt.Sprintf("%s (HTTP %d)", e.code, e.status)
}

type client struct {
	baseURL string
	token   string
	http    *http.Client
	jsonOut bool

	handshakePath string
	timeout       time.Duration
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer
}

const maxResponseSize = 2 << 20

func filterHosts(hosts []cliapi.HostView, query string) []cliapi.HostView {
	keyword := strings.ToLower(strings.TrimSpace(query))
	if keyword == "" {
		return hosts
	}
	filtered := make([]cliapi.HostView, 0, len(hosts))
	for _, host := range hosts {
		fields := []string{host.ID, host.Name, host.Address, host.Group}
		fields = append(fields, host.Tags...)
		for _, field := range fields {
			if strings.Contains(strings.ToLower(field), keyword) {
				filtered = append(filtered, host)
				break
			}
		}
	}
	return filtered
}

func (c *client) callContext(ctx context.Context, method, path string, payload any) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errConnect, err)
	}
	defer func() { _ = response.Body.Close() }()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseSize))
	if readErr != nil {
		return nil, fmt.Errorf("%w: %v", errConnect, readErr)
	}
	if response.StatusCode == http.StatusUnauthorized {
		return nil, errAuth
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var parsed struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Error.Code != "" {
			return nil, &apiError{status: response.StatusCode, code: parsed.Error.Code, message: parsed.Error.Message}
		}
		return nil, &apiError{status: response.StatusCode, code: "HTTP_ERROR"}
	}
	return data, nil
}
