package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/coder/websocket"
)

type shellInputFrame struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

type shellServerFrame struct {
	Type       string          `json:"type"`
	Data       string          `json:"data,omitempty"`
	Code       json.RawMessage `json:"code,omitempty"`
	MessageKey string          `json:"messageKey,omitempty"`
}

func (c *client) dialShell(ctx context.Context, sessionID string, columns, rows int) (*websocket.Conn, error) {
	query := url.Values{
		"cols": {strconv.Itoa(columns)},
		"rows": {strconv.Itoa(rows)},
	}
	target := strings.Replace(c.baseURL, "http://", "ws://", 1) +
		"/v1/sessions/" + url.PathEscape(sessionID) + "/shell?" + query.Encode()
	connection, response, err := websocket.Dial(ctx, target, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.token}},
	})
	if err == nil {
		return connection, nil
	}
	if response != nil {
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode == http.StatusUnauthorized {
			return nil, errAuth
		}
		if body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseSize)); readErr == nil {
			if apiErr := decodeAPIError(response.StatusCode, body); apiErr != nil {
				return nil, apiErr
			}
		}
	}
	return nil, fmt.Errorf("%w: %v", errConnect, err)
}

func decodeAPIError(status int, body []byte) error {
	var parsed struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) != nil || parsed.Error.Code == "" {
		return nil
	}
	return &apiError{status: status, code: parsed.Error.Code, message: parsed.Error.Message}
}
