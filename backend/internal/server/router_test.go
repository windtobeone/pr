package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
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

