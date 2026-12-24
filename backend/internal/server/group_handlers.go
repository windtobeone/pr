package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

import "netops-bastion/internal/db"

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.store.ListGroups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to list groups")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		ParentID  *int64 `json:"parent_id"`
		SortOrder int    `json:"sort_order"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "Group name is required")
		return
	}
	if req.ParentID != nil {
		if _, err := s.store.GetGroup(*req.ParentID); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_PARENT", "Parent group does not exist")
			return
		}
	}

	g, err := s.store.CreateGroup(req.Name, req.ParentID, req.SortOrder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to create group")
		return
	}
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid group id")
		return
	}
	var req struct {
		Name      string `json:"name"`
		ParentID  *int64 `json:"parent_id"`
		SortOrder int    `json:"sort_order"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "INVALID_NAME", "Group name is required")
		return
	}
	if req.ParentID != nil && *req.ParentID == id {
		writeError(w, http.StatusBadRequest, "INVALID_PARENT", "Group cannot be its own parent")
		return
	}

	g, err := s.store.UpdateGroup(id, req.Name, req.ParentID, req.SortOrder)
	if errors.Is(err, db.ErrGroupCycle) {
		writeError(w, http.StatusBadRequest, "GROUP_CYCLE", "Cannot move group into itself or its descendant")
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Group not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to update group")
		return
	}
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleMoveGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid group id")
		return
	}
	var req struct {
		ParentID *int64 `json:"parent_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}

	g, err := s.store.MoveGroup(id, req.ParentID)
	if errors.Is(err, db.ErrGroupCycle) {
		writeError(w, http.StatusBadRequest, "GROUP_CYCLE", "Cannot move group into itself or its descendant")
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Group or target parent not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to move group")
		return
	}
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid group id")
		return
	}
	err = s.store.DeleteGroup(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Group not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to delete group")
		return
	}
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

