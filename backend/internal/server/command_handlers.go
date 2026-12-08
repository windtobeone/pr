package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"netops-bastion/internal/db"
)

type quickCommandPayload struct {
	Name          string `json:"name"`
	Command       string `json:"command"`
	AppendNewline *bool  `json:"append_newline"`
	Category      string `json:"category"`
	SortOrder     int    `json:"sort_order"`
}

func (s *Server) handleListCommands(w http.ResponseWriter, r *http.Request) {
	cmds, err := s.store.ListQuickCommands()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to list quick commands")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": cmds})
}

func (s *Server) handleCreateCommand(w http.ResponseWriter, r *http.Request) {
	var req quickCommandPayload
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Command = strings.TrimSpace(req.Command)
	req.Category = strings.TrimSpace(req.Category)
	if req.Name == "" || req.Command == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Command name and body are required")
		return
	}
	if req.Category == "" {
		req.Category = "通用"
	}
	appendNL := true
	if req.AppendNewline != nil {
		appendNL = *req.AppendNewline
	}

	cmd, err := s.store.CreateQuickCommand(req.Name, req.Command, appendNL, req.Category, req.SortOrder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to create quick command")
		return
	}
	writeJSON(w, http.StatusCreated, cmd)
}

func (s *Server) handleUpdateCommand(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid command id")
		return
	}
	var req quickCommandPayload
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Command = strings.TrimSpace(req.Command)
	req.Category = strings.TrimSpace(req.Category)
	if req.Name == "" || req.Command == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Command name and body are required")
		return
	}
	if req.Category == "" {
		req.Category = "通用"
	}
	appendNL := true
	if req.AppendNewline != nil {
		appendNL = *req.AppendNewline
	}

	cmd, err := s.store.UpdateQuickCommand(id, req.Name, req.Command, appendNL, req.Category, req.SortOrder)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Quick command not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to update quick command")
		return
	}
	writeJSON(w, http.StatusOK, cmd)
}

func (s *Server) handleDeleteCommand(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid command id")
		return
	}
	err = s.store.DeleteQuickCommand(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Quick command not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to delete quick command")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
