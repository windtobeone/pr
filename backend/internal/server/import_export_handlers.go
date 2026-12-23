package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
)

func (s *Server) handleExportSessions(w http.ResponseWriter, r *http.Request) {
	groups, err := s.store.ListGroups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to export groups")
		return
	}
	sessions, err := s.store.ListSessions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to export sessions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     1,
		"exported_at": time.Now().UTC(),
		"groups":      groups,
		"sessions":    sessions,
	})
}

type importSessionItem struct {
	GroupPath       string `json:"group_path"`
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	AuthType        string `json:"auth_type"`
	Password        string `json:"password"`
	LegacySSH       bool   `json:"legacy_ssh"`
	Encoding        string `json:"encoding"`
	TelnetAutoLogin bool   `json:"telnet_auto_login"`
	Notes           string `json:"notes"`
}

func (s *Server) handleImportSessions(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Items []importSessionItem `json:"items"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Import items list cannot be empty")
		return
	}
	if len(req.Items) > 500 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Maximum 500 sessions per import")
		return
	}

	createdCount := 0
	groupsCreated := 0
	errs := make([]string, 0)

	ensureGroupPath := func(rawPath string) (*int64, error) {
		trimmed := strings.Trim(strings.TrimSpace(rawPath), "/")
		if trimmed == "" {
			return nil, nil
		}
		var parentID *int64
		for _, seg := range strings.Split(trimmed, "/") {
			name := strings.TrimSpace(seg)
			if name == "" {
				continue
			}
			existing, err := s.store.FindGroupByNameAndParent(name, parentID)
			if err == nil {
				id := existing.ID
				parentID = &id
				continue
			}
			if !errors.Is(err, db.ErrNotFound) {
				return nil, err
			}
			created, err := s.store.CreateGroup(name, parentID, 0)
			if err != nil {
				return nil, err
			}
			groupsCreated++
			id := created.ID
			parentID = &id
		}
		return parentID, nil
	}

	for idx, item := range req.Items {
		payload := sessionPayload{
			Name:            item.Name,
			Protocol:        item.Protocol,
			Host:            item.Host,
			Port:            item.Port,
			Username:        item.Username,
			AuthType:        item.AuthType,
			Password:        item.Password,
			LegacySSH:       item.LegacySSH,
			Encoding:        item.Encoding,
			TelnetAutoLogin: item.TelnetAutoLogin,
			Notes:           item.Notes,
		}
		if err := normalizeSessionPayload(&payload); err != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): %s", idx+1, item.Host, err.Error()))
			continue
		}
		gid, gErr := ensureGroupPath(item.GroupPath)
		if gErr != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 分组创建失败: %v", idx+1, item.Host, gErr))
			continue
		}
		pwEnc, cErr := crypto.EncryptString(s.cfg.MasterKey, payload.Password)
		if cErr != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 加密失败", idx+1, item.Host))
			continue
		}
		_, sErr := s.store.CreateSession(&db.DeviceSession{
			GroupID:         gid,
			Name:            payload.Name,
			Protocol:        payload.Protocol,
			Host:            payload.Host,
			Port:            payload.Port,
			Username:        payload.Username,
			AuthType:        payload.AuthType,
			PasswordEnc:     pwEnc,
			LegacySSH:       payload.LegacySSH,
			Encoding:        payload.Encoding,
			TelnetAutoLogin: payload.TelnetAutoLogin,
			Notes:           payload.Notes,
		})
		if sErr != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 保存失败", idx+1, item.Host))
			continue
		}
		createdCount++
	}

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_import",
		ClientIP: s.clientIP(r),
		Detail:   fmt.Sprintf("Imported %d sessions (%d groups created, %d errors)", createdCount, groupsCreated, len(errs)),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"created":        createdCount,
		"groups_created": groupsCreated,
		"errors":         errs,
	})
}

