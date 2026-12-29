package cliapi

import (
	"context"
	"net/http"
	"strings"

	"changeme/internal/errno"
)

type TransferManager interface {
	UploadLocalFile(ctx context.Context, sessionID, localPath, remotePath string) (int64, error)
	DownloadRemoteFile(ctx context.Context, sessionID, remotePath, localPath string) (int64, error)
}

type SftpTransferResponse struct {
	Bytes int64 `json:"bytes"`
}

func transferUnavailable(w http.ResponseWriter) bool {
	writeError(w, http.StatusServiceUnavailable, CodeCapabilityUnavailable, "file transfer is unavailable")
	return true
}

func (s *Server) handleSftpUpload(w http.ResponseWriter, r *http.Request) {
	if s.deps.Transfer == nil {
		transferUnavailable(w)
		return
	}
	var payload struct {
		SessionID  string `json:"sessionId"`
		LocalPath  string `json:"localPath"`
		RemotePath string `json:"remotePath"`
	}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	payload.SessionID = strings.TrimSpace(payload.SessionID)
	payload.LocalPath = strings.TrimSpace(payload.LocalPath)
	payload.RemotePath = strings.TrimSpace(payload.RemotePath)
	if payload.SessionID == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "sessionId is required")
		return
	}
	if payload.LocalPath == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "localPath is required")
		return
	}
	if payload.RemotePath == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "remotePath is required")
		return
	}

	written, err := s.deps.Transfer.UploadLocalFile(r.Context(), payload.SessionID, payload.LocalPath, payload.RemotePath)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, SftpTransferResponse{Bytes: written})
}

func (s *Server) handleSftpDownload(w http.ResponseWriter, r *http.Request) {
	if s.deps.Transfer == nil {
		transferUnavailable(w)
		return
	}
	var payload struct {
		SessionID  string `json:"sessionId"`
		RemotePath string `json:"remotePath"`
		LocalPath  string `json:"localPath"`
	}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	payload.SessionID = strings.TrimSpace(payload.SessionID)
	payload.RemotePath = strings.TrimSpace(payload.RemotePath)
	payload.LocalPath = strings.TrimSpace(payload.LocalPath)
	if payload.SessionID == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "sessionId is required")
		return
	}
	if payload.RemotePath == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "remotePath is required")
		return
	}
	if payload.LocalPath == "" {
		writeError(w, http.StatusBadRequest, errno.CodeInvalidArg, "localPath is required")
		return
	}
	written, err := s.deps.Transfer.DownloadRemoteFile(r.Context(), payload.SessionID, payload.RemotePath, payload.LocalPath)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, SftpTransferResponse{Bytes: written})
}
