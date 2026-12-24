package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
	"netops-bastion/internal/terminal"
)

func (s *Server) handleMoveSession(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid session id")
		return
	}
	var req struct {
		GroupID *int64 `json:"group_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}

	if req.GroupID != nil {
		if _, err := s.store.GetGroup(*req.GroupID); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_GROUP", "Target group does not exist")
			return
		}
	}

	sess, err := s.store.MoveSession(id, req.GroupID)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to move session")
		return
	}
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, sess)
}

type sessionPayload struct {
	GroupID         *int64 `json:"group_id"`
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	AuthType        string `json:"auth_type"`
	Password        string `json:"password"`
	PrivateKey      string `json:"private_key"`
	Passphrase      string `json:"passphrase"`
	ClearPassword   bool   `json:"clear_password"`
	ClearPrivateKey bool   `json:"clear_private_key"`
	ClearPassphrase bool   `json:"clear_passphrase"`
	LegacySSH       bool   `json:"legacy_ssh"`
	Encoding        string `json:"encoding"`
	TelnetAutoLogin bool   `json:"telnet_auto_login"`
	Notes           string `json:"notes"`
}

func normalizeSessionPayload(req *sessionPayload) error {
	req.Name = strings.TrimSpace(req.Name)
	req.Host = strings.TrimSpace(req.Host)
	req.Protocol = strings.ToLower(strings.TrimSpace(req.Protocol))
	req.Username = strings.TrimSpace(req.Username)
	req.AuthType = strings.ToLower(strings.TrimSpace(req.AuthType))
	req.Encoding = terminal.NormalizeEncoding(req.Encoding)

	if req.Protocol != "ssh" && req.Protocol != "telnet" {
		return errors.New("protocol must be 'ssh' or 'telnet'")
	}
	if req.Host == "" {
		return errors.New("host is required")
	}
	if req.Name == "" {
		req.Name = req.Host
	}
	if req.Port <= 0 || req.Port > 65535 {
		if req.Protocol == "ssh" {
			req.Port = 22
		} else {
			req.Port = 23
		}
	}
	if req.AuthType == "" {
		req.AuthType = "password"
	}
	if req.AuthType != "password" && req.AuthType != "private_key" && req.AuthType != "interactive" {
		return errors.New("auth_type must be 'password', 'private_key', or 'interactive'")
	}
	if req.Protocol != "telnet" || req.AuthType == "interactive" {
		req.TelnetAutoLogin = false
	}
	return nil
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := s.store.ListSessions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to list sessions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req sessionPayload
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	if err := normalizeSessionPayload(&req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if req.GroupID != nil {
		if _, err := s.store.GetGroup(*req.GroupID); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_GROUP", "Target group does not exist")
			return
		}
	}

	pwEnc, err := crypto.EncryptString(s.cfg.MasterKey, req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt password")
		return
	}
	pkEnc, err := crypto.EncryptString(s.cfg.MasterKey, req.PrivateKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt private key")
		return
	}
	ppEnc, err := crypto.EncryptString(s.cfg.MasterKey, req.Passphrase)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt passphrase")
		return
	}

	created, err := s.store.CreateSession(&db.DeviceSession{
		GroupID:         req.GroupID,
		Name:            req.Name,
		Protocol:        req.Protocol,
		Host:            req.Host,
		Port:            req.Port,
		Username:        req.Username,
		AuthType:        req.AuthType,
		PasswordEnc:     pwEnc,
		PrivateKeyEnc:   pkEnc,
		PassphraseEnc:   ppEnc,
		LegacySSH:       req.LegacySSH,
		Encoding:        req.Encoding,
		TelnetAutoLogin: req.TelnetAutoLogin,
		Notes:           req.Notes,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to create session")
		return
	}

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_create",
		Target:   fmt.Sprintf("%s://%s:%d (%s)", created.Protocol, created.Host, created.Port, created.Name),
		ClientIP: s.clientIP(r),
	})

	s.syncInventorySnapshots()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateSession(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid session id")
		return
	}

	existing, err := s.store.GetSession(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load session")
		return
	}

	var req sessionPayload
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	if err := normalizeSessionPayload(&req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if req.GroupID != nil {
		if _, err := s.store.GetGroup(*req.GroupID); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_GROUP", "Target group does not exist")
			return
		}
	}

	pwEnc := existing.PasswordEnc
	if req.ClearPassword || req.Password == "__CLEAR__" {
		pwEnc = ""
	} else if req.Password != "" {
		pwEnc, err = crypto.EncryptString(s.cfg.MasterKey, req.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt password")
			return
		}
	}

	pkEnc := existing.PrivateKeyEnc
	if req.ClearPrivateKey || req.PrivateKey == "__CLEAR__" {
		pkEnc = ""
	} else if req.PrivateKey != "" {
		pkEnc, err = crypto.EncryptString(s.cfg.MasterKey, req.PrivateKey)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt private key")
			return
		}
	}

	ppEnc := existing.PassphraseEnc
	if req.ClearPassphrase || req.Passphrase == "__CLEAR__" {
		ppEnc = ""
	} else if req.Passphrase != "" {
		ppEnc, err = crypto.EncryptString(s.cfg.MasterKey, req.Passphrase)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt passphrase")
			return
		}
	}

	updated, err := s.store.UpdateSession(&db.DeviceSession{
		ID:              id,
		GroupID:         req.GroupID,
		Name:            req.Name,
		Protocol:        req.Protocol,
		Host:            req.Host,
		Port:            req.Port,
		Username:        req.Username,
		AuthType:        req.AuthType,
		PasswordEnc:     pwEnc,
		PrivateKeyEnc:   pkEnc,
		PassphraseEnc:   ppEnc,
		LegacySSH:       req.LegacySSH,
		Encoding:        req.Encoding,
		TelnetAutoLogin: req.TelnetAutoLogin,
		Notes:           req.Notes,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to update session")
		return
	}

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_update",
		Target:   fmt.Sprintf("%s://%s:%d (%s)", updated.Protocol, updated.Host, updated.Port, updated.Name),
		ClientIP: s.clientIP(r),
	})

	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "Invalid session id")
		return
	}
	existing, err := s.store.GetSession(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load session")
		return
	}
	if err := s.store.DeleteSession(id); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to delete session")
		return
	}

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_delete",
		Target:   fmt.Sprintf("%s://%s:%d (%s)", existing.Protocol, existing.Host, existing.Port, existing.Name),
		ClientIP: s.clientIP(r),
	})

	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleBatchDeleteSessions(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Select at least one session to delete")
		return
	}
	if len(req.IDs) > 500 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Maximum 500 sessions per batch delete")
		return
	}

	deleted, err := s.store.DeleteSessionsByIDs(req.IDs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to batch delete sessions")
		return
	}
	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_batch_delete",
		ClientIP: s.clientIP(r),
		Detail:   fmt.Sprintf("Batch deleted %d sessions (requested %d IDs)", deleted, len(req.IDs)),
	})
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

func (s *Server) handleBatchMoveSessions(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		IDs     []int64 `json:"ids"`
		GroupID *int64  `json:"group_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Select at least one session to move")
		return
	}
	if len(req.IDs) > 500 {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Maximum 500 sessions per batch move")
		return
	}

	updated, err := s.store.MoveSessionsByIDs(req.IDs, req.GroupID)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "INVALID_GROUP", "Target group does not exist")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to batch move sessions")
		return
	}
	targetDesc := "ungrouped"
	if req.GroupID != nil {
		targetDesc = fmt.Sprintf("group #%d", *req.GroupID)
	}
	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_batch_move",
		Target:   targetDesc,
		ClientIP: s.clientIP(r),
		Detail:   fmt.Sprintf("Batch moved %d sessions to %s", updated, targetDesc),
	})
	s.syncInventorySnapshots()
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated})
}

func (s *Server) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		SessionID *int64          `json:"session_id"`
		Quick     *sessionPayload `json:"quick"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}

	var spec terminal.ConnectionSpec
	var target string

	switch {
	case req.SessionID != nil:
		sess, err := s.store.GetSession(*req.SessionID)
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "Session not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load session")
			return
		}
		pw, err := crypto.DecryptString(s.cfg.MasterKey, sess.PasswordEnc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to decrypt session password")
			return
		}
		pk, err := crypto.DecryptString(s.cfg.MasterKey, sess.PrivateKeyEnc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to decrypt session private key")
			return
		}
		pp, err := crypto.DecryptString(s.cfg.MasterKey, sess.PassphraseEnc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to decrypt session passphrase")
			return
		}
		spec = terminal.ConnectionSpec{
			SessionID:       &sess.ID,
			Name:            sess.Name,
			Protocol:        sess.Protocol,
			Host:            sess.Host,
			Port:            sess.Port,
			Username:        sess.Username,
			AuthType:        sess.AuthType,
			Password:        pw,
			PrivateKey:      pk,
			Passphrase:      pp,
			LegacySSH:       sess.LegacySSH,
			Encoding:        sess.Encoding,
			TelnetAutoLogin: sess.TelnetAutoLogin,
		}
		target = fmt.Sprintf("%s://%s:%d (%s)", sess.Protocol, sess.Host, sess.Port, sess.Name)

	case req.Quick != nil:
		if err := normalizeSessionPayload(req.Quick); err != nil {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
			return
		}
		spec = terminal.ConnectionSpec{
			Name:            req.Quick.Name,
			Protocol:        req.Quick.Protocol,
			Host:            req.Quick.Host,
			Port:            req.Quick.Port,
			Username:        req.Quick.Username,
			AuthType:        req.Quick.AuthType,
			Password:        req.Quick.Password,
			PrivateKey:      req.Quick.PrivateKey,
			Passphrase:      req.Quick.Passphrase,
			LegacySSH:       req.Quick.LegacySSH,
			Encoding:        req.Quick.Encoding,
			TelnetAutoLogin: req.Quick.TelnetAutoLogin,
		}
		target = fmt.Sprintf("%s://%s:%d (Quick)", req.Quick.Protocol, req.Quick.Host, req.Quick.Port)

	default:
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Provide either session_id or quick payload")
		return
	}

	ticket := s.tickets.Issue(u.ID, u.Username, target, spec)
	writeJSON(w, http.StatusCreated, map[string]any{
		"ticket":     ticket.ID,
		"expires_in": 30,
	})
}

func (s *Server) handleListKnownHosts(w http.ResponseWriter, r *http.Request) {
	hosts, err := s.store.ListKnownHosts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to list SSH known hosts")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"known_hosts": hosts})
}

func (s *Server) handleDeleteKnownHost(w http.ResponseWriter, r *http.Request) {
	hostPort := strings.TrimSpace(r.URL.Query().Get("host_port"))
	if hostPort == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "host_port query parameter is required")
		return
	}
	err := s.store.DeleteKnownHost(hostPort)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Known host fingerprint not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to remove SSH known host")
		return
	}
	u := currentUser(r)
	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "ssh_host_key_reset",
		Target:   hostPort,
		ClientIP: s.clientIP(r),
		Detail:   "Cleared pinned SSH host key fingerprint",
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

