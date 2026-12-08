package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"netops-bastion/internal/db"
)

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 100
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	action := strings.TrimSpace(q.Get("action"))

	logs, total, err := s.store.ListAuditLogs(limit, offset, action)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load audit logs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logs":  logs,
		"total": total,
	})
}

func (s *Server) handleGetTranscript(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid audit log id")
		return
	}
	entry, err := s.store.GetAuditLog(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Audit log not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load audit log")
		return
	}
	if entry.TranscriptPath == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      entry.ID,
			"content": "",
		})
		return
	}

	safeName := filepath.Base(entry.TranscriptPath)
	fullPath := filepath.Join(s.cfg.DataDir, "transcripts", safeName)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, map[string]any{
				"id":      entry.ID,
				"content": "",
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "IO_ERROR", "Failed to read transcript")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      entry.ID,
		"content": string(data),
	})
}

