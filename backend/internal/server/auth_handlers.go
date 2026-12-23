package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
)

type authUserDTO struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	TOTPEnabled bool   `json:"totp_enabled"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	count, err := s.store.CountUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to query initialization state")
		return
	}
	initialized := count > 0
	resp := map[string]any{
		"initialized":   initialized,
		"authenticated": false,
		"require_2fa":   s.cfg.Require2FA,
	}
	if initialized {
		if u, err := s.authenticateRequest(r); err == nil {
			resp["authenticated"] = true
			resp["user"] = authUserDTO{
				ID:          u.ID,
				Username:    u.Username,
				TOTPEnabled: u.TOTPEnabled,
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	count, err := s.store.CountUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Database error")
		return
	}
	if count > 0 {
		writeError(w, http.StatusForbidden, "ALREADY_INITIALIZED", "System has already been initialized")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 2 || len(req.Username) > 64 {
		writeError(w, http.StatusBadRequest, "INVALID_USERNAME", "Username must be 2 to 64 characters")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "Password must be at least 8 characters")
		return
	}

	hash, err := crypto.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "Failed to hash password")
		return
	}
	u, err := s.store.CreateUser(req.Username, hash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to create admin user")
		return
	}

	token, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeSession, u.TokenVersion, 24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to issue session token")
		return
	}
	s.setSessionCookie(w, r, token)

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "auth_setup",
		ClientIP: s.clientIP(r),
		Detail:   "Initial admin account created",
	})

	writeJSON(w, http.StatusCreated, map[string]any{
		"status": "authenticated",
		"user": authUserDTO{
			ID:          u.ID,
			Username:    u.Username,
			TOTPEnabled: u.TOTPEnabled,
		},
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many failed login attempts, please try again later")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)

	u, err := s.store.GetUserByUsername(req.Username)
	if err != nil || !crypto.VerifyPassword(u.PasswordHash, req.Password) {
		s.limiter.recordFailure(ip)
		_, _ = s.store.CreateAuditLog(&db.AuditLog{
			Username: req.Username,
			Action:   "auth_login_failed",
			ClientIP: ip,
			Detail:   "Invalid username or password",
		})
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid username or password")
		return
	}

	if u.TOTPEnabled {
		challenge, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeChallenge, u.TokenVersion, 5*time.Minute)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to issue 2FA challenge")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"status":          "totp_required",
			"challenge_token": challenge,
		})
		return
	}

	s.limiter.reset(ip)
	token, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeSession, u.TokenVersion, 24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to issue session token")
		return
	}
	s.setSessionCookie(w, r, token)

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "auth_login",
		ClientIP: ip,
		Detail:   "Password login succeeded (2FA not enabled)",
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "authenticated",
		"user": authUserDTO{
			ID:          u.ID,
			Username:    u.Username,
			TOTPEnabled: u.TOTPEnabled,
		},
	})
}

func (s *Server) handleLoginTOTP(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many failed attempts, please try again later")
		return
	}

	var req struct {
		ChallengeToken string `json:"challenge_token"`
		Code           string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}

	claims, err := crypto.ParseJWT(s.cfg.JWTSecret, req.ChallengeToken, crypto.TokenTypeChallenge)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "INVALID_CHALLENGE", "Challenge token expired or invalid")
		return
	}
	u, err := s.store.GetUserByID(claims.UserID)
	if err != nil || !u.TOTPEnabled || claims.TokenVersion != u.TokenVersion {
		writeError(w, http.StatusUnauthorized, "INVALID_CHALLENGE", "User or 2FA state invalid")
		return
	}

	secret, err := crypto.DecryptString(s.cfg.MasterKey, u.TOTPSecretEnc)
	step, ok := crypto.VerifyTOTPWithStep(secret, req.Code, time.Now().UTC())
	if err != nil || !ok || step <= u.LastTOTPStep {
		s.limiter.recordFailure(ip)
		_, _ = s.store.CreateAuditLog(&db.AuditLog{
			UserID:   &u.ID,
			Username: u.Username,
			Action:   "auth_login_failed",
			ClientIP: ip,
			Detail:   "Invalid or replayed TOTP code",
		})
		writeError(w, http.StatusUnauthorized, "INVALID_TOTP", "Invalid or already used 2FA verification code")
		return
	}

	_ = s.store.UpdateUserLastTOTPStep(u.ID, step)
	s.limiter.reset(ip)
	token, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeSession, u.TokenVersion, 24*time.Hour)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TOKEN_ERROR", "Failed to issue session token")
		return
	}
	s.setSessionCookie(w, r, token)

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "auth_login",
		ClientIP: ip,
		Detail:   "2FA login succeeded",
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "authenticated",
		"user": authUserDTO{
			ID:          u.ID,
			Username:    u.Username,
			TOTPEnabled: u.TOTPEnabled,
		},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	s.clearSessionCookie(w, r)
	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "auth_logout",
		ClientIP: s.clientIP(r),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}
	if len(req.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "INVALID_PASSWORD", "New password must be at least 8 characters")
		return
	}

	dbUser, err := s.store.GetUserByID(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load user")
		return
	}
	if !crypto.VerifyPassword(dbUser.PasswordHash, req.CurrentPassword) {
		writeError(w, http.StatusUnauthorized, "INVALID_PASSWORD", "Current password is incorrect")
		return
	}

	newHash, err := crypto.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "HASH_ERROR", "Failed to hash new password")
		return
	}
	newVer, err := s.store.UpdateUserPassword(u.ID, newHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to update password")
		return
	}

	if token, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeSession, newVer, 24*time.Hour); err == nil {
		s.setSessionCookie(w, r, token)
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handle2FASetup(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	dbUser, err := s.store.GetUserByID(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load user")
		return
	}
	if dbUser.TOTPEnabled {
		writeError(w, http.StatusConflict, "TWO_FA_ALREADY_ENABLED", "2FA is already enabled; disable it before generating a new secret")
		return
	}

	secret, err := crypto.GenerateTOTPSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "TOTP_ERROR", "Failed to generate TOTP secret")
		return
	}
	enc, err := crypto.EncryptString(s.cfg.MasterKey, secret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to encrypt TOTP secret")
		return
	}
	if err := s.store.SetUserPendingTOTPSecret(u.ID, enc); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to save pending TOTP secret")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"secret":      secret,
		"otpauth_url": crypto.BuildTOTPURL("NetOpsBastion", u.Username, secret),
	})
}

func (s *Server) handle2FAEnable(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}

	dbUser, err := s.store.GetUserByID(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load user")
		return
	}
	if dbUser.TOTPEnabled {
		writeError(w, http.StatusConflict, "TWO_FA_ALREADY_ENABLED", "2FA is already enabled")
		return
	}
	if dbUser.PendingTOTPSecretEnc == "" {
		writeError(w, http.StatusBadRequest, "TOTP_NOT_SETUP", "Call 2FA setup first")
		return
	}
	secret, err := crypto.DecryptString(s.cfg.MasterKey, dbUser.PendingTOTPSecretEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "CRYPTO_ERROR", "Failed to decrypt TOTP secret")
		return
	}
	if !crypto.VerifyTOTP(secret, req.Code, time.Now().UTC()) {
		writeError(w, http.StatusBadRequest, "INVALID_TOTP", "Verification code is invalid")
		return
	}

	newVer, err := s.store.EnableUser2FA(u.ID, dbUser.PendingTOTPSecretEnc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to enable 2FA")
		return
	}
	if token, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeSession, newVer, 24*time.Hour); err == nil {
		s.setSessionCookie(w, r, token)
	}
	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "auth_2fa_enabled",
		ClientIP: s.clientIP(r),
	})

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "totp_enabled": true})
}

func (s *Server) handle2FADisable(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid request body")
		return
	}

	dbUser, err := s.store.GetUserByID(u.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "User not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load user")
		return
	}
	if !crypto.VerifyPassword(dbUser.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "INVALID_PASSWORD", "Password is incorrect")
		return
	}
	if dbUser.TOTPEnabled {
		secret, err := crypto.DecryptString(s.cfg.MasterKey, dbUser.TOTPSecretEnc)
		step, ok := crypto.VerifyTOTPWithStep(secret, req.Code, time.Now().UTC())
		if err != nil || !ok || step <= dbUser.LastTOTPStep {
			writeError(w, http.StatusBadRequest, "INVALID_TOTP", "Verification code is invalid or already used")
			return
		}
	}

	newVer, err := s.store.DisableUser2FA(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to disable 2FA")
		return
	}
	if token, err := crypto.IssueJWT(s.cfg.JWTSecret, u.ID, u.Username, crypto.TokenTypeSession, newVer, 24*time.Hour); err == nil {
		s.setSessionCookie(w, r, token)
	}
	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "auth_2fa_disabled",
		ClientIP: s.clientIP(r),
	})

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "totp_enabled": false})
}

