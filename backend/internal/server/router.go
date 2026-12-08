package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"netops-bastion/internal/config"
	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
	"netops-bastion/internal/terminal"
)

const sessionCookieName = "netops_token"

type ctxKey int

const userCtxKey ctxKey = 1

type authUser struct {
	ID          int64
	Username    string
	TOTPEnabled bool
}

// Server ties HTTP/WebSocket handlers to configuration, DB, and terminal ticket store.
type Server struct {
	cfg     *config.Config
	store   *db.Store
	tickets *terminal.TicketStore
	limiter *loginRateLimiter
	handler http.Handler
}

// New constructs and configures the HTTP/WebSocket router.
func New(cfg *config.Config, store *db.Store) (*Server, error) {
	staticFS, err := getStaticFS()
	if err != nil {
		return nil, err
	}

	s := &Server{
		cfg:     cfg,
		store:   store,
		tickets: terminal.NewTicketStore(30 * time.Second),
		limiter: newLoginRateLimiter(5, 5*time.Minute),
	}

	mux := http.NewServeMux()
	// Public endpoints
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/v1/auth/setup", s.handleAuthSetup)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/login/totp", s.handleLoginTOTP)

	// Authenticated endpoints
	mux.Handle("POST /api/v1/auth/logout", s.requireAuth(http.HandlerFunc(s.handleLogout)))
	mux.Handle("POST /api/v1/auth/password", s.requireAuth(http.HandlerFunc(s.handleChangePassword)))
	mux.Handle("POST /api/v1/auth/2fa/setup", s.requireAuth(http.HandlerFunc(s.handle2FASetup)))
	mux.Handle("POST /api/v1/auth/2fa/enable", s.requireAuth(http.HandlerFunc(s.handle2FAEnable)))
	mux.Handle("POST /api/v1/auth/2fa/disable", s.requireAuth(http.HandlerFunc(s.handle2FADisable)))

	mux.Handle("GET /api/v1/groups", s.requireAuth(http.HandlerFunc(s.handleListGroups)))
	mux.Handle("POST /api/v1/groups", s.requireAuth(http.HandlerFunc(s.handleCreateGroup)))
	mux.Handle("PUT /api/v1/groups/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateGroup)))
	mux.Handle("PATCH /api/v1/groups/{id}/move", s.requireAuth(http.HandlerFunc(s.handleMoveGroup)))
	mux.Handle("DELETE /api/v1/groups/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteGroup)))

	mux.Handle("GET /api/v1/sessions", s.requireAuth(http.HandlerFunc(s.handleListSessions)))
	mux.Handle("POST /api/v1/sessions", s.requireAuth(http.HandlerFunc(s.handleCreateSession)))
	mux.Handle("GET /api/v1/sessions/export", s.requireAuth(http.HandlerFunc(s.handleExportSessions)))
	mux.Handle("POST /api/v1/sessions/import", s.requireAuth(http.HandlerFunc(s.handleImportSessions)))
	mux.Handle("PUT /api/v1/sessions/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateSession)))
	mux.Handle("PATCH /api/v1/sessions/{id}/move", s.requireAuth(http.HandlerFunc(s.handleMoveSession)))
	mux.Handle("DELETE /api/v1/sessions/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteSession)))

	mux.Handle("GET /api/v1/commands", s.requireAuth(http.HandlerFunc(s.handleListCommands)))
	mux.Handle("POST /api/v1/commands", s.requireAuth(http.HandlerFunc(s.handleCreateCommand)))
	mux.Handle("PUT /api/v1/commands/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateCommand)))
	mux.Handle("DELETE /api/v1/commands/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteCommand)))

	mux.Handle("POST /api/v1/terminal/tickets", s.requireAuth(http.HandlerFunc(s.handleCreateTicket)))
	mux.Handle("GET /api/v1/ws/terminal", s.requireAuth(http.HandlerFunc(s.handleTerminalWS)))

	mux.Handle("GET /api/v1/audit/logs", s.requireAuth(http.HandlerFunc(s.handleListAuditLogs)))
	mux.Handle("GET /api/v1/audit/logs/{id}/transcript", s.requireAuth(http.HandlerFunc(s.handleGetTranscript)))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "API endpoint not found")
	})

	mux.Handle("/", spaHandler(staticFS))

	s.handler = securityHeadersMiddleware(mux)
	return s, nil
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.authenticateRequest(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) authenticateRequest(r *http.Request) (*authUser, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, errors.New("missing cookie")
	}
	claims, err := crypto.ParseJWT(s.cfg.JWTSecret, cookie.Value, crypto.TokenTypeSession)
	if err != nil {
		return nil, err
	}
	u, err := s.store.GetUserByID(claims.UserID)
	if err != nil {
		return nil, err
	}
	return &authUser{
		ID:          u.ID,
		Username:    u.Username,
		TOTPEnabled: u.TOTPEnabled,
	}, nil
}

func currentUser(r *http.Request) *authUser {
	u, _ := r.Context().Value(userCtxKey).(*authUser)
	return u
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	secure := s.cfg.CookieSecure || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   86400,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	secure := s.cfg.CookieSecure || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	remoteIP := net.ParseIP(host)
	trusted := false
	if remoteIP != nil {
		for _, cidr := range s.cfg.TrustedProxies {
			if cidr.Contains(remoteIP) {
				trusted = true
				break
			}
		}
	}
	if trusted {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			if len(parts) > 0 {
				if p := strings.TrimSpace(parts[0]); p != "" {
					return p
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	return host
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
		"code":  code,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func spaHandler(staticFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" {
			clean = "index.html"
		}
		if f, err := staticFS.Open(clean); err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		// SPA fallback to index.html
		data, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}

type rateEntry struct {
	failures []time.Time
}

type loginRateLimiter struct {
	mu       sync.Mutex
	entries  map[string]*rateEntry
	maxFails int
	window   time.Duration
}

func newLoginRateLimiter(maxFails int, window time.Duration) *loginRateLimiter {
	return &loginRateLimiter{
		entries:  make(map[string]*rateEntry),
		maxFails: maxFails,
		window:   window,
	}
}

func (l *loginRateLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[ip]
	if !ok {
		return true
	}
	cutoff := time.Now().UTC().Add(-l.window)
	kept := e.failures[:0]
	for _, t := range e.failures {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	e.failures = kept
	if len(e.failures) == 0 {
		delete(l.entries, ip)
		return true
	}
	return len(e.failures) < l.maxFails
}

func (l *loginRateLimiter) recordFailure(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[ip]
	if !ok {
		e = &rateEntry{}
		l.entries[ip] = e
	}
	e.failures = append(e.failures, time.Now().UTC())
}

func (l *loginRateLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
}

