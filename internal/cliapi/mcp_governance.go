package cliapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"changeme/internal/errno"
	"changeme/internal/mcpaccess"
)

const mcpAuthorizeTimeout = mcpaccess.ApprovalTimeout + 15*time.Second

type MCPAccess interface {
	Policy(ctx context.Context) (mcpaccess.Settings, error)
	Authorize(ctx context.Context, request mcpaccess.Authorization) (mcpaccess.Decision, error)
	Complete(ctx context.Context, auditID string, ok bool, errorCode string) error
}

func (s *Server) handleMCPPolicy(w http.ResponseWriter, r *http.Request) {
	if s.deps.MCPAccess == nil {
		writeError(w, http.StatusNotFound, CodeRouteNotFound, "MCP access policy is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	policy, err := s.deps.MCPAccess.Policy(ctx)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

func (s *Server) handleMCPAuthorize(w http.ResponseWriter, r *http.Request) {
	if s.deps.MCPAccess == nil {
		writeError(w, http.StatusNotFound, CodeRouteNotFound, "MCP access policy is unavailable")
		return
	}
	var request mcpaccess.Authorization
	if !decodeJSONBody(w, r, &request) {
		return
	}
	request.Tool = strings.TrimSpace(request.Tool)
	request.HostID = strings.TrimSpace(request.HostID)
	request.SessionID = strings.TrimSpace(request.SessionID)
	if request.Tool == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "tool is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), mcpAuthorizeTimeout)
	defer cancel()
	if request.HostID == "" && request.SessionID != "" {
		if session, err := s.deps.Sessions.GetSession(ctx, request.SessionID); err == nil {
			request.HostID = session.HostID
		}
	}
	decision, err := s.deps.MCPAccess.Authorize(ctx, request)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) handleMCPAuditComplete(w http.ResponseWriter, r *http.Request) {
	if s.deps.MCPAccess == nil {
		writeError(w, http.StatusNotFound, CodeRouteNotFound, "MCP access policy is unavailable")
		return
	}
	var payload struct {
		AuditID   string `json:"auditId"`
		OK        bool   `json:"ok"`
		ErrorCode string `json:"errorCode"`
	}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	auditID := strings.TrimSpace(payload.AuditID)
	if auditID == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "auditId is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	if err := s.deps.MCPAccess.Complete(ctx, auditID, payload.OK, strings.TrimSpace(payload.ErrorCode)); err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
}
