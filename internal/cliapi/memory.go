package cliapi

import (
	"context"
	"encoding/json"
	"net/http"

	"changeme/internal/errno"
)

const CodeMemoryUnavailable errno.Code = "MEMORY_COLLECTION_UNAVAILABLE"

func (s *Server) handleMemoryCollect(w http.ResponseWriter, r *http.Request) {
	collector := s.deps.CollectMemory
	if collector == nil {
		writeError(w, http.StatusServiceUnavailable, CodeMemoryUnavailable, "memory collection is unavailable")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()

	payload, err := collector(ctx)
	if err != nil {

		writeAppError(w, err)
		return
	}
	if !json.Valid(payload) {

		writeError(w, http.StatusInternalServerError, errno.CodeUnknown, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, json.RawMessage(payload))
}
