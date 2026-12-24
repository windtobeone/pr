package server

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
	"netops-bastion/internal/config"
	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server, *http.Client) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("APP_MASTER_KEY", "test-master-key-0123456789abcdef")
	t.Setenv("JWT_SECRET", "test-jwt-secret-0123456789abcdef")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	store, err := db.Open(cfg.DataDir)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv, err := New(cfg, store)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	return srv, ts, client
}

func doJSON(t *testing.T, client *http.Client, method, endpoint string, body any, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, endpoint, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode response from %s %s (status %d): %v", method, endpoint, resp.StatusCode, err)
		}
	}
	return resp.StatusCode
}

func TestFullWorkflowAuth2FASessionsWSAndAudit(t *testing.T) {
	_, ts, client := newTestServer(t)

	// 1. Health & initial uninitialized status
	var statusResp struct {
		Initialized   bool `json:"initialized"`
		Authenticated bool `json:"authenticated"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/auth/status", nil, &statusResp); code != http.StatusOK {
		t.Fatalf("status code=%d", code)
	}
	if statusResp.Initialized || statusResp.Authenticated {
		t.Fatalf("expected uninitialized, got %+v", statusResp)
	}

	// 2. Setup admin account
	var setupResp struct {
		Status string      `json:"status"`
		User   authUserDTO `json:"user"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, &setupResp); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}
	if setupResp.Status != "authenticated" || setupResp.User.Username != "admin" {
		t.Fatalf("unexpected setupResp: %+v", setupResp)
	}

	// Second setup must be forbidden
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "attacker",
		"password": "Password123!",
	}, nil); code != http.StatusForbidden {
		t.Fatalf("expected 403 on second setup, got %d", code)
	}

	// 3. Setup and enable 2FA TOTP
	var totpSetup struct {
		Secret     string `json:"secret"`
		OTPAuthURL string `json:"otpauth_url"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/2fa/setup", nil, &totpSetup); code != http.StatusOK {
		t.Fatalf("2fa setup code=%d", code)
	}
	totpCode, err := crypto.GenerateTOTPCode(totpSetup.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/2fa/enable", map[string]string{
		"code": totpCode,
	}, nil); code != http.StatusOK {
		t.Fatalf("2fa enable code=%d", code)
	}

	// Logout and log back in via 2FA challenge
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/logout", nil, nil); code != http.StatusOK {
		t.Fatalf("logout code=%d", code)
	}
	var loginChallenge struct {
		Status         string `json:"status"`
		ChallengeToken string `json:"challenge_token"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, &loginChallenge); code != http.StatusOK {
		t.Fatalf("login code=%d", code)
	}
	if loginChallenge.Status != "totp_required" || loginChallenge.ChallengeToken == "" {
		t.Fatalf("expected totp_required, got %+v", loginChallenge)
	}
	totpCode2, _ := crypto.GenerateTOTPCode(totpSetup.Secret, time.Now().UTC())
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login/totp", map[string]string{
		"challenge_token": loginChallenge.ChallengeToken,
		"code":            totpCode2,
	}, nil); code != http.StatusOK {
		t.Fatalf("login/totp code=%d", code)
	}

	// 4. Create Group and Device Session pointing to mock Telnet server
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("CoreSwitch# "))
		buf := make([]byte, 256)
		for {
			n, rErr := conn.Read(buf)
			if n > 0 {
				if bytes.Contains(buf[:n], []byte("show ip int")) {
					_, _ = conn.Write([]byte("Vlan1 up up\r\n"))
					return
				}
			}
			if rErr != nil {
				return
			}
		}
	}()

	var group db.SessionGroup
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/groups", map[string]any{
		"name": "Core Switches",
	}, &group); code != http.StatusCreated {
		t.Fatalf("create group code=%d", code)
	}

	var sess db.DeviceSession
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", map[string]any{
		"group_id": group.ID,
		"name":     "SW-01",
		"protocol": "telnet",
		"host":     "127.0.0.1",
		"port":     ln.Addr().(*net.TCPAddr).Port,
		"username": "netops",
		"password": "DeviceSecret!99",
		"encoding": "utf-8",
	}, &sess); code != http.StatusCreated {
		t.Fatalf("create session code=%d", code)
	}
	if !sess.HasPassword {
		t.Fatalf("expected has_password=true")
	}

	// 5. Issue ticket and open WebSocket terminal session
	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/terminal/tickets", map[string]any{
		"session_id": sess.ID,
	}, &ticketResp); code != http.StatusCreated {
		t.Fatalf("create ticket code=%d", code)
	}

	u, _ := url.Parse(ts.URL)
	wsURL := fmt.Sprintf("ws://%s/api/v1/ws/terminal?ticket=%s&cols=120&rows=36", u.Host, ticketResp.Ticket)
	header := http.Header{}
	for _, c := range client.Jar.Cookies(u) {
		header.Add("Cookie", c.String())
	}
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}

	var sawPrompt, sawOutput bool
	sentCmd := false
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		mt, msg, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.BinaryMessage {
			txt := string(msg)
			if strings.Contains(txt, "CoreSwitch#") {
				sawPrompt = true
				if !sentCmd {
					sentCmd = true
					_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":140,"rows":40}`))
					_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"ping"}`))
					_ = ws.WriteMessage(websocket.BinaryMessage, []byte("show ip int\r\n"))
				}
			}
			if strings.Contains(txt, "Vlan1 up up") {
				sawOutput = true
				break
			}
		}
	}
	_ = ws.Close()
	if !sawPrompt || !sawOutput {
		t.Fatalf("expected prompt and output over WS, got sawPrompt=%v sawOutput=%v", sawPrompt, sawOutput)
	}

	// 6. Verify audit logs and transcript
	time.Sleep(100 * time.Millisecond)
	var auditResp struct {
		Logs  []db.AuditLog `json:"logs"`
		Total int           `json:"total"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/audit/logs?action=terminal_connect", nil, &auditResp); code != http.StatusOK {
		t.Fatalf("audit list code=%d", code)
	}
	if len(auditResp.Logs) == 0 || auditResp.Logs[0].TranscriptPath == "" {
		t.Fatalf("expected terminal_connect audit log with transcript, got %+v", auditResp.Logs)
	}

	var trResp struct {
		ID      int64  `json:"id"`
		Content string `json:"content"`
	}
	if code := doJSON(t, client, http.MethodGet, fmt.Sprintf("%s/api/v1/audit/logs/%d/transcript", ts.URL, auditResp.Logs[0].ID), nil, &trResp); code != http.StatusOK {
		t.Fatalf("transcript fetch code=%d", code)
	}
	if !strings.Contains(trResp.Content, "Vlan1 up up") {
		t.Fatalf("expected transcript content to include command output, got %q", trResp.Content)
	}

	// 7. Quick Commands CRUD (seeded defaults + create + update + delete)
	var cmdsResp struct {
		Commands []db.QuickCommand `json:"commands"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/commands", nil, &cmdsResp); code != http.StatusOK {
		t.Fatalf("list commands code=%d", code)
	}
	if len(cmdsResp.Commands) < 4 {
		t.Fatalf("expected seeded default quick commands, got %d", len(cmdsResp.Commands))
	}

	var createdCmd db.QuickCommand
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/commands", map[string]any{
		"name":           "Show Run",
		"command":        "show running-config",
		"append_newline": true,
		"category":       "思科",
	}, &createdCmd); code != http.StatusCreated {
		t.Fatalf("create command code=%d", code)
	}
	if code := doJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/v1/commands/%d", ts.URL, createdCmd.ID), map[string]any{
		"name":           "Show Run Updated",
		"command":        "show running-config | inc interface",
		"append_newline": false,
		"category":       "思科",
	}, &createdCmd); code != http.StatusOK {
		t.Fatalf("update command code=%d", code)
	}
	if createdCmd.AppendNewline {
		t.Fatalf("expected append_newline=false after update")
	}
	if code := doJSON(t, client, http.MethodDelete, fmt.Sprintf("%s/api/v1/commands/%d", ts.URL, createdCmd.ID), nil, nil); code != http.StatusOK {
		t.Fatalf("delete command code=%d", code)
	}

	// 8. Batch Import with nested group_path & Export verification
	var importResp struct {
		Created       int      `json:"created"`
		GroupsCreated int      `json:"groups_created"`
		Errors        []string `json:"errors"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"items": []map[string]any{
			{
				"group_path": "DC-East/Core",
				"name":       "Core-R1",
				"protocol":   "ssh",
				"host":       "10.10.1.1",
				"port":       22,
				"username":   "netops",
				"password":   "Imp0rtPass!",
				"legacy_ssh": true,
				"encoding":   "utf-8",
				"notes":      "Imported core router",
			},
			{
				"group_path": "DC-East/Core",
				"name":       "Invalid-NoHost",
				"protocol":   "ssh",
				"host":       "",
			},
		},
	}, &importResp); code != http.StatusOK {
		t.Fatalf("import sessions code=%d", code)
	}
	if importResp.Created != 1 || importResp.GroupsCreated != 2 || len(importResp.Errors) != 1 {
		t.Fatalf("unexpected importResp: %+v", importResp)
	}

	var exportResp struct {
		Version  int                `json:"version"`
		Groups   []db.SessionGroup  `json:"groups"`
		Sessions []db.DeviceSession `json:"sessions"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions/export", nil, &exportResp); code != http.StatusOK {
		t.Fatalf("export sessions code=%d", code)
	}
	if exportResp.Version != 1 || len(exportResp.Sessions) < 2 || len(exportResp.Groups) < 3 {
		t.Fatalf("unexpected exportResp counts: groups=%d sessions=%d", len(exportResp.Groups), len(exportResp.Sessions))
	}

	// 9. Move group hierarchy + cycle prevention + move session
	var parentG, childG db.SessionGroup
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/groups", map[string]any{"name": "ParentMove"}, &parentG); code != http.StatusCreated {
		t.Fatalf("create parentG code=%d", code)
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/groups", map[string]any{"name": "ChildMove", "parent_id": parentG.ID}, &childG); code != http.StatusCreated {
		t.Fatalf("create childG code=%d", code)
	}
	// Attempting to move parent into its own child must be rejected with 400
	if code := doJSON(t, client, http.MethodPatch, fmt.Sprintf("%s/api/v1/groups/%d/move", ts.URL, parentG.ID), map[string]any{"parent_id": childG.ID}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 on group cycle move, got %d", code)
	}
	// Promote childG to root (parent_id: null)
	if code := doJSON(t, client, http.MethodPatch, fmt.Sprintf("%s/api/v1/groups/%d/move", ts.URL, childG.ID), map[string]any{"parent_id": nil}, &childG); code != http.StatusOK {
		t.Fatalf("promote childG to root code=%d", code)
	}
	if childG.ParentID != nil {
		t.Fatalf("expected nil parent_id after promote, got %v", *childG.ParentID)
	}
	// Move session into childG, verify password preserved, then move to ungrouped
	var movedSess db.DeviceSession
	if code := doJSON(t, client, http.MethodPatch, fmt.Sprintf("%s/api/v1/sessions/%d/move", ts.URL, sess.ID), map[string]any{"group_id": childG.ID}, &movedSess); code != http.StatusOK {
		t.Fatalf("move session code=%d", code)
	}
	if movedSess.GroupID == nil || *movedSess.GroupID != childG.ID || !movedSess.HasPassword {
		t.Fatalf("unexpected movedSess: %+v", movedSess)
	}
	if code := doJSON(t, client, http.MethodPatch, fmt.Sprintf("%s/api/v1/sessions/%d/move", ts.URL, sess.ID), map[string]any{"group_id": nil}, &movedSess); code != http.StatusOK {
		t.Fatalf("move session to ungrouped code=%d", code)
	}
	if movedSess.GroupID != nil {
		t.Fatalf("expected nil group_id after ungrouping")
	}
}

func TestSecurityControlsAndStaticServing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("APP_MASTER_KEY", "test-master-key-0123456789abcdef")
	t.Setenv("JWT_SECRET", "test-jwt-secret-0123456789abcdef")
	t.Setenv("REQUIRE_2FA", "true")
	t.Setenv("TRUSTED_PROXIES", "127.0.0.1,::1,10.0.0.0/8")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	store, err := db.Open(cfg.DataDir)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	srv, err := New(cfg, store)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// 1. Setup user; verify REQUIRE_2FA blocks /api/v1/sessions until 2FA is enabled.
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "secadmin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, nil); code != http.StatusForbidden {
		t.Fatalf("expected 403 when REQUIRE_2FA=true and 2FA off, got %d", code)
	}

	// 2. Enable 2FA and verify repeated /2fa/setup returns 409 Conflict without clobbering active 2FA.
	var totpSetup struct {
		Secret string `json:"secret"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/2fa/setup", nil, &totpSetup); code != http.StatusOK {
		t.Fatalf("2fa setup code=%d", code)
	}
	totpCode, _ := crypto.GenerateTOTPCode(totpSetup.Secret, time.Now().UTC())
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/2fa/enable", map[string]string{"code": totpCode}, nil); code != http.StatusOK {
		t.Fatalf("2fa enable code=%d", code)
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/2fa/setup", nil, nil); code != http.StatusConflict {
		t.Fatalf("expected 409 on 2fa/setup while enabled, got %d", code)
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, nil); code != http.StatusOK {
		t.Fatalf("expected 200 after enabling 2FA, got %d", code)
	}

	// 3. Stale session cookie must be invalidated when password changes (token_version rotation).
	u, _ := url.Parse(ts.URL)
	oldCookies := client.Jar.Cookies(u)
	var staleCookie string
	for _, c := range oldCookies {
		if c.Name == sessionCookieName {
			staleCookie = c.String()
		}
	}
	if staleCookie == "" {
		t.Fatal("expected session cookie")
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/password", map[string]string{
		"current_password": "Password123!",
		"new_password":     "Password456!",
	}, nil); code != http.StatusOK {
		t.Fatalf("password change code=%d", code)
	}
	// Current client gets rotated cookie and remains authenticated.
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, nil); code != http.StatusOK {
		t.Fatalf("expected refreshed client to remain authenticated, got %d", code)
	}
	// Old cookie must be rejected with 401.
	staleReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/sessions", nil)
	staleReq.Header.Set("Cookie", staleCookie)
	staleResp, err := (&http.Client{}).Do(staleReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = staleResp.Body.Close()
	if staleResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected stale cookie to return 401 after password change, got %d", staleResp.StatusCode)
	}

	// 4. TOTP replay protection: same code cannot be used twice for login/totp.
	var loginChallenge struct {
		ChallengeToken string `json:"challenge_token"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login", map[string]string{
		"username": "secadmin",
		"password": "Password456!",
	}, &loginChallenge); code != http.StatusOK {
		t.Fatalf("login code=%d", code)
	}
	otp, _ := crypto.GenerateTOTPCode(totpSetup.Secret, time.Now().UTC())
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login/totp", map[string]string{
		"challenge_token": loginChallenge.ChallengeToken,
		"code":            otp,
	}, nil); code != http.StatusOK {
		t.Fatalf("first login/totp code=%d", code)
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/login/totp", map[string]string{
		"challenge_token": loginChallenge.ChallengeToken,
		"code":            otp,
	}, nil); code != http.StatusUnauthorized {
		t.Fatalf("expected replayed login/totp to fail with 401, got %d", code)
	}

	// 5. Right-to-left X-Forwarded-For proxy stripping & spoof protection.
	reqProxy := &http.Request{
		RemoteAddr: "127.0.0.1:43210",
		Header: http.Header{
			"X-Forwarded-For": []string{"evil-not-ip, 9.9.9.9, 203.0.113.42, 10.1.2.3"},
		},
	}
	if got := srv.clientIP(reqProxy); got != "203.0.113.42" {
		t.Fatalf("expected rightmost untrusted IP 203.0.113.42, got %q", got)
	}

	// 6. Static security headers, Cache-Control, and 404 on sensitive/missing asset paths.
	for _, blocked := range []string{"/.env", "/.git/HEAD", "/assets/nonexistent.js", "/backup.sql"} {
		resp, err := http.Get(ts.URL + blocked)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", blocked, resp.StatusCode)
		}
	}
	rootResp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = rootResp.Body.Close()
	if rootResp.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("expected Content-Security-Policy header on root response")
	}
	if !strings.Contains(rootResp.Header.Get("Cache-Control"), "no-cache") {
		t.Fatalf("expected no-cache Cache-Control on /, got %q", rootResp.Header.Get("Cache-Control"))
	}

	// 7. Known-host management endpoint.
	if err := store.PinKnownHost("192.168.10.1:22", "SHA256:testfp", "ssh-ed25519"); err != nil {
		t.Fatal(err)
	}
	var khResp struct {
		KnownHosts []db.SSHKnownHost `json:"known_hosts"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/ssh/known-hosts", nil, &khResp); code != http.StatusOK || len(khResp.KnownHosts) != 1 {
		t.Fatalf("unexpected known_hosts response code=%d len=%d", code, len(khResp.KnownHosts))
	}
	if code := doJSON(t, client, http.MethodDelete, ts.URL+"/api/v1/ssh/known-hosts?host_port=192.168.10.1:22", nil, nil); code != http.StatusOK {
		t.Fatalf("delete known host code=%d", code)
	}
}

func TestWSInteractiveSSHCredentialPrompt(t *testing.T) {
	_, ts, client := newTestServer(t)

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}

	// Start mock SSH switch requiring user=netops, password=SecretLogin!1
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatal(err)
	}
	srvCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "netops" && string(pass) == "SecretLogin!1" {
				return nil, nil
			}
			return nil, io.EOF
		},
	}
	srvCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, srvCfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for chReq := range chans {
					ch, chReqs, err := chReq.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for r := range in {
							if r.WantReply {
								_ = r.Reply(true, nil)
							}
							if r.Type == "shell" {
								_, _ = ch.Write([]byte("<H3C-Core>"))
							}
						}
					}(chReqs)
					_, _ = io.Copy(io.Discard, ch)
				}
			}(conn)
		}
	}()

	// Create session with empty username and empty password (like MobaXterm interactive flow).
	var sess db.DeviceSession
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", map[string]any{
		"name":      "H3C-NoCreds",
		"protocol":  "ssh",
		"host":      "127.0.0.1",
		"port":      ln.Addr().(*net.TCPAddr).Port,
		"username":  "",
		"auth_type": "password",
		"password":  "",
		"encoding":  "utf-8",
	}, &sess); code != http.StatusCreated {
		t.Fatalf("create session code=%d", code)
	}

	var ticketResp struct {
		Ticket string `json:"ticket"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/terminal/tickets", map[string]any{
		"session_id": sess.ID,
	}, &ticketResp); code != http.StatusCreated {
		t.Fatalf("create ticket code=%d", code)
	}

	u, _ := url.Parse(ts.URL)
	wsURL := fmt.Sprintf("ws://%s/api/v1/ws/terminal?ticket=%s&cols=120&rows=36", u.Host, ticketResp.Ticket)
	header := http.Header{}
	for _, c := range client.Jar.Cookies(u) {
		header.Add("Cookie", c.String())
	}
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}

	var collected strings.Builder
	sentUser := false
	sentPass := false
	sawShell := false
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))

	for {
		mt, msg, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.BinaryMessage {
			collected.Write(msg)
			out := collected.String()
			if !sentUser && strings.Contains(out, "login as: ") {
				sentUser = true
				// Type netopx, backspace, s, Enter
				_ = ws.WriteMessage(websocket.BinaryMessage, []byte("netopx\x7fs\r"))
			}
			if sentUser && !sentPass && strings.Contains(out, "netops@127.0.0.1's password: ") {
				sentPass = true
				_ = ws.WriteMessage(websocket.BinaryMessage, []byte("SecretLogin!1\r"))
			}
			if strings.Contains(out, "<H3C-Core>") {
				sawShell = true
				break
			}
		}
	}
	_ = ws.Close()

	if !sentUser || !sentPass || !sawShell {
		t.Fatalf("expected interactive login flow, got sentUser=%v sentPass=%v sawShell=%v output=%q", sentUser, sentPass, sawShell, collected.String())
	}
	if strings.Contains(collected.String(), "SecretLogin!1") {
		t.Fatal("password must never be echoed over WebSocket")
	}

	time.Sleep(100 * time.Millisecond)
	var auditResp struct {
		Logs []db.AuditLog `json:"logs"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/audit/logs?action=terminal_connect", nil, &auditResp); code != http.StatusOK || len(auditResp.Logs) == 0 {
		t.Fatalf("expected terminal_connect audit log, code=%d", code)
	}
	var trResp struct {
		Content string `json:"content"`
	}
	if code := doJSON(t, client, http.MethodGet, fmt.Sprintf("%s/api/v1/audit/logs/%d/transcript", ts.URL, auditResp.Logs[0].ID), nil, &trResp); code != http.StatusOK {
		t.Fatalf("transcript fetch code=%d", code)
	}
	if strings.Contains(trResp.Content, "SecretLogin!1") {
		t.Fatal("password must never appear in audit transcript")
	}
	if !strings.Contains(trResp.Content, "<H3C-Core>") {
		t.Fatalf("expected shell prompt in transcript, got %q", trResp.Content)
	}
}

func TestWSSSHAuthFailureRetryAndAutoSave(t *testing.T) {
	_, ts, client := newTestServer(t)

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatal(err)
	}
	srvCfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "admin" && string(pass) == "RightPass!2026" {
				return nil, nil
			}
			return nil, io.EOF
		},
	}
	srvCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, srvCfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for chReq := range chans {
					ch, chReqs, err := chReq.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for r := range in {
							if r.WantReply {
								_ = r.Reply(true, nil)
							}
							if r.Type == "shell" {
								_, _ = ch.Write([]byte("<H3C-Saved>"))
							}
						}
					}(chReqs)
					_, _ = io.Copy(io.Discard, ch)
				}
			}(conn)
		}
	}()

	// Save session with wrong username ("adm") and wrong saved password ("WrongPass").
	var sess db.DeviceSession
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", map[string]any{
		"name":      "S5130-RetrySave",
		"protocol":  "ssh",
		"host":      "127.0.0.1",
		"port":      ln.Addr().(*net.TCPAddr).Port,
		"username":  "adm",
		"auth_type": "password",
		"password":  "WrongPass",
		"encoding":  "utf-8",
	}, &sess); code != http.StatusCreated {
		t.Fatalf("create session code=%d", code)
	}

	openWS := func() *websocket.Conn {
		var ticketResp struct {
			Ticket string `json:"ticket"`
		}
		if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/terminal/tickets", map[string]any{
			"session_id": sess.ID,
		}, &ticketResp); code != http.StatusCreated {
			t.Fatalf("create ticket code=%d", code)
		}
		u, _ := url.Parse(ts.URL)
		wsURL := fmt.Sprintf("ws://%s/api/v1/ws/terminal?ticket=%s&cols=120&rows=36", u.Host, ticketResp.Ticket)
		header := http.Header{}
		for _, c := range client.Jar.Cookies(u) {
			header.Add("Cookie", c.String())
		}
		ws, _, err := websocket.DefaultDialer.Dial(wsURL, header)
		if err != nil {
			t.Fatalf("ws dial failed: %v", err)
		}
		return ws
	}

	ws1 := openWS()
	var out1 strings.Builder
	sentRetryUser := false
	sentRetryPass := false
	sawUpdatedEvent := false
	sawShell1 := false
	_ = ws1.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		mt, msg, err := ws1.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.TextMessage {
			if strings.Contains(string(msg), `"session_updated"`) {
				sawUpdatedEvent = true
			}
			continue
		}
		if mt == websocket.BinaryMessage {
			out1.Write(msg)
			s := out1.String()
			if !sentRetryUser && strings.Contains(s, "username [adm]: ") {
				sentRetryUser = true
				_ = ws1.WriteMessage(websocket.BinaryMessage, []byte("admin\r"))
			}
			if sentRetryUser && !sentRetryPass && strings.Contains(s, "admin@127.0.0.1's password: ") {
				sentRetryPass = true
				_ = ws1.WriteMessage(websocket.BinaryMessage, []byte("RightPass!2026\r"))
			}
			if strings.Contains(s, "<H3C-Saved>") {
				sawShell1 = true
				break
			}
		}
	}
	_ = ws1.Close()

	if !sentRetryUser || !sentRetryPass || !sawUpdatedEvent || !sawShell1 {
		t.Fatalf("retry flow incomplete: user=%v pass=%v updatedEvent=%v shell=%v out=%q", sentRetryUser, sentRetryPass, sawUpdatedEvent, sawShell1, out1.String())
	}
	if strings.Contains(out1.String(), "RightPass!2026") {
		t.Fatal("retried password must not be echoed")
	}

	// Verify DB session username & password were automatically updated: second connect succeeds with zero prompts.
	var listResp struct {
		Sessions []db.DeviceSession `json:"sessions"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, &listResp); code != http.StatusOK {
		t.Fatalf("list sessions code=%d", code)
	}
	if len(listResp.Sessions) == 0 || listResp.Sessions[0].Username != "admin" {
		t.Fatalf("expected updated username 'admin' in DB, got %+v", listResp.Sessions)
	}

	ws2 := openWS()
	var out2 strings.Builder
	sawShell2 := false
	_ = ws2.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		mt, msg, err := ws2.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.BinaryMessage {
			out2.Write(msg)
			if strings.Contains(out2.String(), "<H3C-Saved>") {
				sawShell2 = true
				break
			}
		}
	}
	_ = ws2.Close()
	if !sawShell2 {
		t.Fatalf("expected second connect to authenticate directly with saved credentials, out=%q", out2.String())
	}
}

func TestImportUpsertBatchOpsAndInventoryMirror(t *testing.T) {
	srv, ts, client := newTestServer(t)

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}

	// 1. Initial import creates 3 devices (including two sharing same jump IP on different ports).
	var imp1 struct {
		Created       int      `json:"created"`
		Updated       int      `json:"updated"`
		GroupsCreated int      `json:"groups_created"`
		Errors        []string `json:"errors"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode": "upsert",
		"items": []map[string]any{
			{
				"group_path": "机房A/核心",
				"name":       "Old-SW-01",
				"protocol":   "telnet",
				"host":       "10.50.1.1",
				"port":       23,
				"username":   "netops",
				"password":   "KeepThisSecret!",
				"encoding":   "gbk",
				"notes":      "old note",
			},
			{
				"group_path": "跳板组",
				"name":       "Jump-2201",
				"protocol":   "ssh",
				"host":       "10.50.2.1",
				"port":       2201,
				"username":   "ops",
			},
			{
				"group_path": "跳板组",
				"name":       "Jump-2202",
				"protocol":   "ssh",
				"host":       "10.50.2.1",
				"port":       2202,
				"username":   "ops",
			},
		},
	}, &imp1); code != http.StatusOK {
		t.Fatalf("initial import code=%d", code)
	}
	if imp1.Created != 3 || imp1.Updated != 0 || len(imp1.Errors) != 0 {
		t.Fatalf("unexpected imp1: %+v", imp1)
	}

	// 2. Re-import with renamed 10.50.1.1 (switched telnet:23 -> ssh:22, empty password) + exact port update for 10.50.2.1:2202.
	var imp2 struct {
		Created int      `json:"created"`
		Updated int      `json:"updated"`
		Errors  []string `json:"errors"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode": "upsert",
		"items": []map[string]any{
			{
				"group_path": "机房B/核心新",
				"name":       "Renamed-Core-SW-01",
				"protocol":   "ssh",
				"host":       "10.50.1.1",
				"port":       22,
				"username":   "admin",
				"password":   "", // Empty password must preserve existing saved password!
				"legacy_ssh": true,
				"encoding":   "utf-8",
				"notes":      "upgraded to ssh",
			},
			{
				"group_path": "跳板组",
				"name":       "Jump-2202-Updated",
				"protocol":   "ssh",
				"host":       "10.50.2.1",
				"port":       2202,
				"username":   "ops2",
			},
		},
	}, &imp2); code != http.StatusOK {
		t.Fatalf("upsert import code=%d", code)
	}
	if imp2.Created != 0 || imp2.Updated != 2 || len(imp2.Errors) != 0 {
		t.Fatalf("expected 0 created & 2 updated, got %+v", imp2)
	}

	var listResp struct {
		Sessions []db.DeviceSession `json:"sessions"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, &listResp); code != http.StatusOK {
		t.Fatalf("list sessions code=%d", code)
	}
	if len(listResp.Sessions) != 3 {
		t.Fatalf("expected 3 total sessions (no duplicates), got %d", len(listResp.Sessions))
	}
	var idsToDelete []int64
	foundRenamed := false
	for _, s := range listResp.Sessions {
		if s.Host == "10.50.1.1" {
			foundRenamed = true
			if s.Name != "Renamed-Core-SW-01" || s.Protocol != "ssh" || s.Port != 22 || !s.HasPassword || s.Notes != "upgraded to ssh" {
				t.Fatalf("unexpected upserted session: %+v", s)
			}
		} else {
			idsToDelete = append(idsToDelete, s.ID)
		}
	}
	if !foundRenamed {
		t.Fatal("missing upserted 10.50.1.1 session")
	}

	// Verify server-side mirror files exist, reflect the rename, and NEVER leak plaintext password.
	csvRaw, err := os.ReadFile(filepath.Join(srv.cfg.DataDir, "inventory.csv"))
	if err != nil {
		t.Fatalf("read inventory.csv: %v", err)
	}
	csvStr := string(csvRaw)
	if !strings.Contains(csvStr, "Renamed-Core-SW-01") || !strings.Contains(csvStr, "Jump-2202-Updated") || strings.Contains(csvStr, "KeepThisSecret!") {
		t.Fatalf("unexpected inventory.csv content: %s", csvStr)
	}
	jsonRaw, err := os.ReadFile(filepath.Join(srv.cfg.DataDir, "inventory.json"))
	if err != nil {
		t.Fatalf("read inventory.json: %v", err)
	}
	if !strings.Contains(string(jsonRaw), "Renamed-Core-SW-01") || strings.Contains(string(jsonRaw), "KeepThisSecret!") {
		t.Fatalf("unexpected inventory.json content")
	}

	// 3. Batch move + batch delete remaining sessions and confirm mirror updates.
	var moveRes struct {
		Updated int64 `json:"updated"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/batch-move", map[string]any{
		"ids":      idsToDelete,
		"group_id": nil,
	}, &moveRes); code != http.StatusOK || moveRes.Updated != 2 {
		t.Fatalf("batch-move code=%d res=%+v", code, moveRes)
	}

	var delRes struct {
		Deleted int64 `json:"deleted"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/batch-delete", map[string]any{
		"ids": idsToDelete,
	}, &delRes); code != http.StatusOK || delRes.Deleted != 2 {
		t.Fatalf("batch-delete code=%d res=%+v", code, delRes)
	}

	csvAfterDel, err := os.ReadFile(filepath.Join(srv.cfg.DataDir, "inventory.csv"))
	if err != nil {
		t.Fatalf("read inventory.csv after delete: %v", err)
	}
	if strings.Contains(string(csvAfterDel), "Jump-2201") || strings.Contains(string(csvAfterDel), "Jump-2202-Updated") {
		t.Fatalf("deleted sessions still present in inventory.csv: %s", string(csvAfterDel))
	}
}

func TestImportUpsertPruneMissing(t *testing.T) {
	srv, ts, client := newTestServer(t)

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}

	// Seed 2 devices.
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode": "upsert",
		"items": []map[string]any{
			{"name": "Keep-SW", "protocol": "ssh", "host": "10.60.1.1", "port": 22, "username": "ops", "password": "StaySecret!"},
			{"name": "Drop-SW", "protocol": "ssh", "host": "10.60.1.2", "port": 22, "username": "ops"},
		},
	}, nil); code != http.StatusOK {
		t.Fatalf("seed import code=%d", code)
	}

	// prune_missing + append must be rejected.
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode":          "append",
		"prune_missing": true,
		"items":         []map[string]any{{"name": "Keep-SW", "protocol": "ssh", "host": "10.60.1.1", "port": 22}},
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for prune_missing+append, got %d", code)
	}

	// prune_missing with an invalid row must reject before mutating or deleting anything.
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode":          "upsert",
		"prune_missing": true,
		"items": []map[string]any{
			{"name": "Keep-SW", "protocol": "ssh", "host": "10.60.1.1", "port": 22},
			{"name": "Bad-Row", "protocol": "ssh", "host": "", "port": 22},
		},
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid row under prune_missing, got %d", code)
	}

	// Valid full sync: rename Keep-SW, add New-SW, omit Drop-SW -> Drop-SW deleted.
	var res struct {
		Created int      `json:"created"`
		Updated int      `json:"updated"`
		Deleted int64    `json:"deleted"`
		Errors  []string `json:"errors"`
	}
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode":          "upsert",
		"prune_missing": true,
		"items": []map[string]any{
			{"name": "Keep-SW-Renamed", "protocol": "ssh", "host": "10.60.1.1", "port": 22, "username": "ops"},
			{"name": "New-SW", "protocol": "ssh", "host": "10.60.1.3", "port": 22, "username": "ops"},
		},
	}, &res); code != http.StatusOK {
		t.Fatalf("prune sync code=%d", code)
	}
	if res.Created != 1 || res.Updated != 1 || res.Deleted != 1 || len(res.Errors) != 0 {
		t.Fatalf("unexpected prune sync result: %+v", res)
	}

	var listResp struct {
		Sessions []db.DeviceSession `json:"sessions"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, &listResp); code != http.StatusOK {
		t.Fatalf("list sessions code=%d", code)
	}
	if len(listResp.Sessions) != 2 {
		t.Fatalf("expected 2 sessions after prune, got %d", len(listResp.Sessions))
	}
	for _, s := range listResp.Sessions {
		if s.Host == "10.60.1.2" {
			t.Fatal("Drop-SW should have been deleted by prune_missing")
		}
		if s.Host == "10.60.1.1" && (!s.HasPassword || s.Name != "Keep-SW-Renamed") {
			t.Fatalf("Keep-SW should keep password and update name: %+v", s)
		}
	}

	csvRaw, err := os.ReadFile(filepath.Join(srv.cfg.DataDir, "inventory.csv"))
	if err != nil {
		t.Fatalf("read inventory.csv: %v", err)
	}
	if strings.Contains(string(csvRaw), "Drop-SW") || !strings.Contains(string(csvRaw), "Keep-SW-Renamed") || !strings.Contains(string(csvRaw), "New-SW") {
		t.Fatalf("unexpected inventory.csv after prune: %s", string(csvRaw))
	}
}

func TestWSSSHLegacyAutoFallbackAndPersist(t *testing.T) {
	srv, ts, client := newTestServer(t)

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an old switch offering ONLY diffie-hellman-group1-sha1 KEX.
	srvCfg := &ssh.ServerConfig{
		Config: ssh.Config{
			KeyExchanges: []string{"diffie-hellman-group1-sha1"},
		},
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "adm" && string(pass) == "SwitchPass!1" {
				return nil, nil
			}
			return nil, io.EOF
		},
	}
	srvCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, srvCfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for chReq := range chans {
					ch, chReqs, err := chReq.Accept()
					if err != nil {
						continue
					}
					go func(in <-chan *ssh.Request) {
						for r := range in {
							if r.WantReply {
								_ = r.Reply(true, nil)
							}
							if r.Type == "shell" {
								_, _ = ch.Write([]byte("<Legacy-SW>"))
							}
						}
					}(chReqs)
					_, _ = io.Copy(io.Discard, ch)
				}
			}(conn)
		}
	}()

	// Save session with legacy_ssh=false initially.
	var sess db.DeviceSession
	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions", map[string]any{
		"name":       "Old-Switch-DH1",
		"protocol":   "ssh",
		"host":       "127.0.0.1",
		"port":       ln.Addr().(*net.TCPAddr).Port,
		"username":   "adm",
		"auth_type":  "password",
		"password":   "SwitchPass!1",
		"legacy_ssh": false,
		"encoding":   "utf-8",
	}, &sess); code != http.StatusCreated {
		t.Fatalf("create session code=%d", code)
	}

	openWS := func() *websocket.Conn {
		var ticketResp struct {
			Ticket string `json:"ticket"`
		}
		if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/terminal/tickets", map[string]any{
			"session_id": sess.ID,
		}, &ticketResp); code != http.StatusCreated {
			t.Fatalf("create ticket code=%d", code)
		}
		u, _ := url.Parse(ts.URL)
		wsURL := fmt.Sprintf("ws://%s/api/v1/ws/terminal?ticket=%s&cols=120&rows=36", u.Host, ticketResp.Ticket)
		header := http.Header{}
		for _, c := range client.Jar.Cookies(u) {
			header.Add("Cookie", c.String())
		}
		ws, _, err := websocket.DefaultDialer.Dial(wsURL, header)
		if err != nil {
			t.Fatalf("ws dial failed: %v", err)
		}
		return ws
	}

	// First connect should auto-fallback to Legacy, succeed, and persist legacy_ssh=true.
	ws1 := openWS()
	var out1 strings.Builder
	sawUpdatedEvent := false
	sawLegacyFlag := false
	sawShell1 := false
	_ = ws1.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		mt, msg, err := ws1.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.TextMessage {
			s := string(msg)
			if strings.Contains(s, `"session_updated"`) {
				sawUpdatedEvent = true
			}
			if strings.Contains(s, `"legacy_ssh":true`) {
				sawLegacyFlag = true
			}
			continue
		}
		if mt == websocket.BinaryMessage {
			out1.Write(msg)
			if strings.Contains(out1.String(), "<Legacy-SW>") {
				sawShell1 = true
				break
			}
		}
	}
	_ = ws1.Close()

	if !sawShell1 || !sawUpdatedEvent || !sawLegacyFlag {
		t.Fatalf("expected legacy fallback + persist, got shell=%v updated=%v legacyFlag=%v out=%q", sawShell1, sawUpdatedEvent, sawLegacyFlag, out1.String())
	}
	if !strings.Contains(out1.String(), "Legacy") {
		t.Fatalf("expected Legacy fallback hint in terminal output, got %q", out1.String())
	}

	var listResp struct {
		Sessions []db.DeviceSession `json:"sessions"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, &listResp); code != http.StatusOK {
		t.Fatalf("list sessions code=%d", code)
	}
	if len(listResp.Sessions) != 1 || !listResp.Sessions[0].LegacySSH {
		t.Fatalf("expected legacy_ssh=true persisted in DB, got %+v", listResp.Sessions)
	}

	csvRaw, err := os.ReadFile(filepath.Join(srv.cfg.DataDir, "inventory.csv"))
	if err != nil {
		t.Fatalf("read inventory.csv: %v", err)
	}
	if !strings.Contains(string(csvRaw), ",1,utf-8,") {
		t.Fatalf("expected legacy_ssh=1 reflected in inventory.csv, got: %s", string(csvRaw))
	}

	// Second connect must succeed directly using persisted legacy_ssh=true without fallback message.
	ws2 := openWS()
	var out2 strings.Builder
	sawShell2 := false
	_ = ws2.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		mt, msg, err := ws2.ReadMessage()
		if err != nil {
			break
		}
		if mt == websocket.BinaryMessage {
			out2.Write(msg)
			if strings.Contains(out2.String(), "<Legacy-SW>") {
				sawShell2 = true
				break
			}
		}
	}
	_ = ws2.Close()
	if !sawShell2 {
		t.Fatalf("expected direct reconnect with persisted legacy_ssh, out=%q", out2.String())
	}
	if strings.Contains(out2.String(), "自动启用 Legacy") {
		t.Fatalf("second connect should already have legacy_ssh=true without retrying, out=%q", out2.String())
	}
}

func TestImportTelnetAutoLoginDefaults(t *testing.T) {
	_, ts, client := newTestServer(t)

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/auth/setup", map[string]string{
		"username": "admin",
		"password": "Password123!",
	}, nil); code != http.StatusCreated {
		t.Fatalf("setup code=%d", code)
	}

	if code := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/sessions/import", map[string]any{
		"mode": "upsert",
		"items": []map[string]any{
			{
				"name":     "Telnet-Default-On",
				"protocol": "telnet",
				"host":     "10.70.1.1",
				"port":     23,
				"username": "adm",
				"password": "secret",
			},
			{
				"name":              "Telnet-Explicit-Off",
				"protocol":          "telnet",
				"host":              "10.70.1.2",
				"port":              23,
				"username":          "adm",
				"telnet_auto_login": false,
			},
			{
				"name":      "Telnet-Interactive-Off",
				"protocol":  "telnet",
				"host":      "10.70.1.3",
				"port":      23,
				"username":  "adm",
				"auth_type": "interactive",
			},
		},
	}, nil); code != http.StatusOK {
		t.Fatalf("import code=%d", code)
	}

	var listResp struct {
		Sessions []db.DeviceSession `json:"sessions"`
	}
	if code := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/sessions", nil, &listResp); code != http.StatusOK {
		t.Fatalf("list sessions code=%d", code)
	}
	byHost := make(map[string]db.DeviceSession, len(listResp.Sessions))
	for _, s := range listResp.Sessions {
		byHost[s.Host] = s
	}
	if !byHost["10.70.1.1"].TelnetAutoLogin {
		t.Fatalf("expected Telnet session omitting telnet_auto_login to default to true, got %+v", byHost["10.70.1.1"])
	}
	if byHost["10.70.1.2"].TelnetAutoLogin {
		t.Fatalf("expected explicit telnet_auto_login=false to be preserved, got %+v", byHost["10.70.1.2"])
	}
	if byHost["10.70.1.3"].TelnetAutoLogin {
		t.Fatalf("expected interactive Telnet session to disable telnet_auto_login, got %+v", byHost["10.70.1.3"])
	}
}

