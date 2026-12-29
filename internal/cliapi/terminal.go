package cliapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"changeme/internal/errno"
	"changeme/internal/model"
)

const (
	defaultTerminalOutputBytes = 16 << 10
	maxTerminalOutputBytes     = 64 << 10
	maxTerminalInputBytes      = 64 << 10
)

type TerminalOutput struct {
	Output     string `json:"output"`
	BaseOffset uint64 `json:"baseOffset"`
	NextOffset uint64 `json:"nextOffset"`
	TotalBytes uint64 `json:"totalBytes"`
	Lost       bool   `json:"lost"`
	Truncated  bool   `json:"truncated"`
}

type TerminalJob struct {
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Command    string `json:"command,omitempty"`
	State      string `json:"state"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
}

type TerminalJobPoll struct {
	Job        TerminalJob `json:"job"`
	Output     string      `json:"output"`
	BaseOffset int64       `json:"baseOffset"`
	NextOffset int64       `json:"nextOffset"`
	TotalBytes int64       `json:"totalBytes"`
	Lost       bool        `json:"lost"`
	Truncated  bool        `json:"truncated"`
}

type TerminalJobList struct {
	Jobs []TerminalJob `json:"jobs"`
}

type TerminalManager interface {
	ReadTerminalOutput(ctx context.Context, sessionID string, after uint64, maxBytes int) (TerminalOutput, error)
	WriteTerminalInput(ctx context.Context, sessionID string, data []byte) error
	StartTerminalJob(ctx context.Context, sessionID, command string) (TerminalJob, error)
	ListTerminalJobs(ctx context.Context) ([]TerminalJob, error)
	TerminalJobPoll(ctx context.Context, jobID string, after int64, maxBytes int) (TerminalJobPoll, error)
	StopTerminalJob(ctx context.Context, jobID string) (TerminalJob, error)
}

func terminalUnavailable(w http.ResponseWriter) bool {

	writeError(w, http.StatusServiceUnavailable, CodeCapabilityUnavailable, "terminal tools are unavailable")
	return true
}

func (s *Server) handleTerminalOutput(w http.ResponseWriter, r *http.Request) {
	if s.deps.Terminal == nil {
		terminalUnavailable(w)
		return
	}
	query := r.URL.Query()
	sessionID := strings.TrimSpace(query.Get("sessionId"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "sessionId is required")
		return
	}
	after, ok := parseQueryUint64(w, query.Get("after"), "after")
	if !ok {
		return
	}
	maxBytes, ok := parseQueryNonNegativeInt(w, query.Get("maxBytes"), "maxBytes")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	output, err := s.deps.Terminal.ReadTerminalOutput(ctx, sessionID, after, maxBytes)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, output)
}

func (s *Server) handleTerminalInput(w http.ResponseWriter, r *http.Request) {
	if s.deps.Terminal == nil {
		terminalUnavailable(w)
		return
	}
	var payload struct {
		SessionID string `json:"sessionId"`
		Data      string `json:"data"`
	}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	sessionID := strings.TrimSpace(payload.SessionID)
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "sessionId is required")
		return
	}
	if len(payload.Data) == 0 {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "data is required")
		return
	}
	if len(payload.Data) > maxTerminalInputBytes {
		writeError(w, http.StatusRequestEntityTooLarge, CodeBodyTooLarge, "data is too large (max 64 KiB)")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	if err := s.deps.Terminal.WriteTerminalInput(ctx, sessionID, []byte(payload.Data)); err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"written": true})
}

func (s *Server) handleTerminalStart(w http.ResponseWriter, r *http.Request) {
	if s.deps.Terminal == nil {
		terminalUnavailable(w)
		return
	}
	var payload struct {
		SessionID string `json:"sessionId"`
		Command   string `json:"command"`
	}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	sessionID := strings.TrimSpace(payload.SessionID)
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "sessionId is required")
		return
	}
	command := strings.TrimSpace(payload.Command)
	if command == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "command is required")
		return
	}

	if s.deps.CommandGate != nil {
		if err := s.deps.CommandGate(command); err != nil {
			writeAppError(w, err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	current, err := s.deps.Sessions.GetSession(ctx, sessionID)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if current.Kind != model.SessionKindSSH {
		writeError(w, http.StatusConflict, CodeCapabilityUnavailable, "terminal start is only available for SSH sessions")
		return
	}
	job, err := s.deps.Terminal.StartTerminalJob(ctx, sessionID, command)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleTerminalJobs(w http.ResponseWriter, r *http.Request) {
	if s.deps.Terminal == nil {
		terminalUnavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	jobs, err := s.deps.Terminal.ListTerminalJobs(ctx)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if jobs == nil {
		jobs = []TerminalJob{}
	}
	writeJSON(w, http.StatusOK, TerminalJobList{Jobs: jobs})
}

func (s *Server) handleTerminalJobPoll(w http.ResponseWriter, r *http.Request, jobID string) {
	query := r.URL.Query()
	after, ok := parseQueryNonNegativeInt64(w, query.Get("after"), "after")
	if !ok {
		return
	}
	maxBytes, ok := parseQueryNonNegativeInt(w, query.Get("maxBytes"), "maxBytes")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	poll, err := s.deps.Terminal.TerminalJobPoll(ctx, jobID, after, maxBytes)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, poll)
}

func (s *Server) handleTerminalJobStop(w http.ResponseWriter, r *http.Request, jobID string) {
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	job, err := s.deps.Terminal.StopTerminalJob(ctx, jobID)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func parseQueryUint64(w http.ResponseWriter, raw, name string) (uint64, bool) {
	if raw == "" {
		return 0, true
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "invalid "+name)
		return 0, false
	}
	return value, true
}

func parseQueryNonNegativeInt(w http.ResponseWriter, raw, name string) (int, bool) {
	if raw == "" {
		return 0, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "invalid "+name)
		return 0, false
	}
	return value, true
}

func parseQueryNonNegativeInt64(w http.ResponseWriter, raw, name string) (int64, bool) {
	if raw == "" {
		return 0, true
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "invalid "+name)
		return 0, false
	}
	return value, true
}

func terminalJobRoute(path string) (jobID string, stop bool, ok bool) {
	const prefix = "/v1/terminal/jobs/"
	if !strings.HasPrefix(path, prefix) {
		return "", false, false
	}
	rest := strings.TrimPrefix(path, prefix)
	if strings.HasSuffix(rest, "/stop") {
		rest = strings.TrimSuffix(rest, "/stop")
		stop = true
	}
	if rest == "" || strings.Contains(rest, "/") {
		return "", false, false
	}
	return rest, stop, true
}
