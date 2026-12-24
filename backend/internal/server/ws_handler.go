package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"netops-bastion/internal/crypto"
	"netops-bastion/internal/db"
	"netops-bastion/internal/terminal"
)

const (
	maxTranscriptBytes = 10 * 1024 * 1024 // 10 MB per session
	maxSSHAuthRetries  = 3
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  32 * 1024,
	WriteBufferSize: 32 * 1024,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		return strings.EqualFold(u.Host, r.Host)
	},
}

type wsClientMsg struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	q := r.URL.Query()
	ticketID := strings.TrimSpace(q.Get("ticket"))
	if ticketID == "" {
		writeError(w, http.StatusBadRequest, "MISSING_TICKET", "Missing terminal ticket")
		return
	}

	ticket, err := s.tickets.Consume(ticketID, u.ID)
	if err != nil {
		status := http.StatusUnauthorized
		if errors.Is(err, terminal.ErrTicketForbidden) {
			status = http.StatusForbidden
		}
		writeError(w, status, "INVALID_TICKET", err.Error())
		return
	}

	cols, _ := strconv.Atoi(q.Get("cols"))
	rows, _ := strconv.Atoi(q.Get("rows"))
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}

	ws, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	var wsMu sync.Mutex
	sendJSON := func(payload any) error {
		wsMu.Lock()
		defer wsMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return ws.WriteJSON(payload)
	}
	sendBinary := func(data []byte) error {
		wsMu.Lock()
		defer wsMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return ws.WriteMessage(websocket.BinaryMessage, data)
	}
	sendPing := func() error {
		wsMu.Lock()
		defer wsMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return ws.WriteMessage(websocket.PingMessage, nil)
	}

	_ = sendJSON(map[string]string{
		"type":    "status",
		"state":   "connecting",
		"message": fmt.Sprintf("Connecting to %s...", ticket.Target),
	})

	var termConn terminal.TerminalConn
	var sshOutcome sshDialOutcome
	switch ticket.Spec.Protocol {
	case "ssh":
		termConn, cols, rows, sshOutcome, err = s.dialSSHInteractive(
			r, u, ticket, ws, sendJSON, sendBinary, cols, rows,
		)
	case "telnet":
		termConn, err = terminal.DialTelnet(ticket.Spec, cols, rows)
	default:
		err = fmt.Errorf("unsupported protocol: %s", ticket.Spec.Protocol)
	}
	if err != nil {
		_ = sendJSON(map[string]string{
			"type":    "error",
			"message": err.Error(),
		})
		_ = sendJSON(map[string]string{
			"type":    "status",
			"state":   "closed",
			"message": "Connection failed",
		})
		_, _ = s.store.CreateAuditLog(&db.AuditLog{
			UserID:   &u.ID,
			Username: u.Username,
			Action:   "terminal_connect",
			Target:   ticket.Target,
			ClientIP: s.clientIP(r),
			Detail:   "Failed: " + err.Error(),
		})
		return
	}
	defer termConn.Close()

	startedAt := time.Now().UTC()
	auditID, auditErr := s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "terminal_connect",
		Target:   ticket.Target,
		ClientIP: s.clientIP(r),
		Detail:   "Session connected",
	})
	if auditErr != nil {
		log.Printf("audit log create failed for %s: %v", ticket.Target, auditErr)
	}

	var transcriptFile *os.File
	var transcriptName string
	var transcriptWritten int64
	if auditErr == nil && auditID > 0 {
		transcriptName = fmt.Sprintf("session_%d.log", auditID)
		f, fErr := os.OpenFile(
			filepath.Join(s.cfg.DataDir, "transcripts", transcriptName),
			os.O_CREATE|os.O_WRONLY|os.O_TRUNC,
			0o600,
		)
		if fErr != nil {
			log.Printf("open transcript file %s failed: %v", transcriptName, fErr)
		} else {
			transcriptFile = f
		}
	}
	defer func() {
		if transcriptFile != nil {
			_ = transcriptFile.Close()
		}
		if auditID > 0 {
			durMs := time.Since(startedAt).Milliseconds()
			if uErr := s.store.UpdateAuditTranscript(auditID, transcriptName, durMs, fmt.Sprintf("Disconnected (%d ms, %d bytes output)", durMs, transcriptWritten)); uErr != nil {
				log.Printf("update audit transcript %d failed: %v", auditID, uErr)
			}
		}
	}()

	statusPayload := map[string]any{
		"type":    "status",
		"state":   "connected",
		"message": fmt.Sprintf("Connected to %s", ticket.Target),
	}
	if sshOutcome.legacyEnabled {
		statusPayload["legacy_ssh"] = true
	}
	_ = sendJSON(statusPayload)
	if sshOutcome.sessionUpdated {
		updateMsg := map[string]any{
			"type": "session_updated",
		}
		if sshOutcome.legacySaved {
			updateMsg["legacy_ssh"] = true
		}
		if sshOutcome.notice != "" {
			updateMsg["notice"] = sshOutcome.notice
		}
		_ = sendJSON(updateMsg)
	}

	done := make(chan struct{})
	var closeDone sync.Once
	signalDone := func() {
		closeDone.Do(func() { close(done) })
	}

	// Keepalive ping ticker
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := sendPing(); err != nil {
					signalDone()
					return
				}
			}
		}
	}()

	// Device -> WebSocket pump
	go func() {
		defer signalDone()
		buf := make([]byte, 32*1024)
		for {
			n, rErr := termConn.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				if transcriptFile != nil && transcriptWritten < maxTranscriptBytes {
					remaining := maxTranscriptBytes - transcriptWritten
					toWrite := chunk
					if int64(len(toWrite)) > remaining {
						toWrite = toWrite[:remaining]
					}
					if wn, _ := transcriptFile.Write(toWrite); wn > 0 {
						transcriptWritten += int64(wn)
					}
				}
				if wErr := sendBinary(chunk); wErr != nil {
					return
				}
			}
			if rErr != nil {
				_ = sendJSON(map[string]string{
					"type":    "status",
					"state":   "closed",
					"message": "Remote session closed",
				})
				return
			}
		}
	}()

	// WebSocket -> Device pump
	go func() {
		defer signalDone()
		_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
		ws.SetPongHandler(func(string) error {
			_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
			return nil
		})
		for {
			msgType, payload, rErr := ws.ReadMessage()
			if rErr != nil {
				return
			}
			_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))

			switch msgType {
			case websocket.BinaryMessage:
				if len(payload) > 0 {
					if _, wErr := termConn.Write(payload); wErr != nil {
						return
					}
				}
			case websocket.TextMessage:
				var ctrl wsClientMsg
				if jErr := json.Unmarshal(payload, &ctrl); jErr != nil {
					continue
				}
				switch ctrl.Type {
				case "resize":
					_ = termConn.Resize(ctrl.Cols, ctrl.Rows)
				case "ping":
					_ = sendJSON(map[string]string{"type": "pong"})
				}
			}
		}
	}()

	<-done
}

type sshDialOutcome struct {
	sessionUpdated bool
	legacyEnabled  bool
	legacySaved    bool
	notice         string
}

func (s *Server) dialSSHInteractive(
	r *http.Request,
	u *authUser,
	ticket *terminal.Ticket,
	ws *websocket.Conn,
	sendJSON func(any) error,
	sendBinary func([]byte) error,
	cols, rows int,
) (terminal.TerminalConn, int, int, sshDialOutcome, error) {
	spec := ticket.Spec
	origPassword := spec.Password
	origPassphrase := spec.Passphrase
	prompter := newWSPrompter(ws, sendJSON, sendBinary, cols, rows)
	spec.HostKeyVerifier = &dbHostKeyVerifier{store: s.store}
	spec.InteractivePrompt = prompter.Prompt

	if spec.AuthType == "interactive" {
		spec.Password = ""
	}

	if strings.TrimSpace(spec.Username) == "" {
		for {
			uname, err := prompter.Prompt("login as: ", true)
			if err != nil {
				return nil, cols, rows, sshDialOutcome{}, err
			}
			uname = strings.TrimSpace(uname)
			if uname != "" {
				spec.Username = uname
				break
			}
		}
	}

	if spec.AuthType != "private_key" && spec.Password == "" {
		pwPrompt := fmt.Sprintf("%s@%s's password: ", spec.Username, spec.Host)
		pw, err := prompter.Prompt(pwPrompt, false)
		if err != nil {
			return nil, cols, rows, sshDialOutcome{}, err
		}
		spec.Password = pw
	}

	var termConn terminal.TerminalConn
	var dialErr error
	retried := false
	legacyFallbackUsed := false

	for attempt := 0; attempt <= maxSSHAuthRetries; attempt++ {
		termConn, dialErr = terminal.DialSSH(spec, prompter.cols, prompter.rows)
		if dialErr != nil && !spec.LegacySSH && terminal.IsSSHAlgoMismatchError(dialErr) {
			spec.LegacySSH = true
			legacyFallbackUsed = true
			_ = sendBinary([]byte(
				"\r\n\x1b[33m[NetOps] 检测到老旧设备 SSH 密钥交换/加密算法不兼容，正在自动启用 Legacy 兼容模式重试...\x1b[0m\r\n",
			))
			termConn, dialErr = terminal.DialSSH(spec, prompter.cols, prompter.rows)
		}
		if dialErr == nil {
			break
		}
		if !terminal.IsSSHAuthError(dialErr) || attempt >= maxSSHAuthRetries {
			return nil, prompter.cols, prompter.rows, sshDialOutcome{}, dialErr
		}

		retried = true
		_ = sendBinary([]byte(fmt.Sprintf(
			"\r\n\x1b[31m[NetOps] SSH 认证失败，账号或密码不正确 (%v)\x1b[0m\r\n"+
				"\x1b[33m[NetOps] 请在当前窗口重新输入（按 Ctrl+C 取消，剩余重试 %d/%d）：\x1b[0m\r\n",
			dialErr, maxSSHAuthRetries-attempt, maxSSHAuthRetries,
		)))

		userPrompt := fmt.Sprintf("username [%s]: ", spec.Username)
		if strings.TrimSpace(spec.Username) == "" {
			userPrompt = "login as: "
		}
		nextUser, pErr := prompter.Prompt(userPrompt, true)
		if pErr != nil {
			return nil, prompter.cols, prompter.rows, sshDialOutcome{}, pErr
		}
		if trimmed := strings.TrimSpace(nextUser); trimmed != "" {
			spec.Username = trimmed
		}
		if strings.TrimSpace(spec.Username) == "" {
			continue
		}

		if spec.AuthType == "private_key" {
			pp, ppErr := prompter.Prompt("Enter passphrase for private key: ", false)
			if ppErr != nil {
				return nil, prompter.cols, prompter.rows, sshDialOutcome{}, ppErr
			}
			spec.Passphrase = pp
		} else {
			pw, pwErr := prompter.Prompt(fmt.Sprintf("%s@%s's password: ", spec.Username, spec.Host), false)
			if pwErr != nil {
				return nil, prompter.cols, prompter.rows, sshDialOutcome{}, pwErr
			}
			spec.Password = pw
		}
	}

	outcome := sshDialOutcome{
		legacyEnabled: spec.LegacySSH,
	}
	savedCreds := false
	savedLegacy := false

	hasExistingSecret := origPassword != "" || origPassphrase != ""
	if retried && spec.SessionID != nil && spec.AuthType != "interactive" && hasExistingSecret {
		updatePW := spec.AuthType == "password" && spec.Password != ""
		updatePP := spec.AuthType == "private_key" && spec.Passphrase != ""
		var pwEnc, ppEnc string
		var encErr error
		if updatePW {
			pwEnc, encErr = crypto.EncryptString(s.cfg.MasterKey, spec.Password)
		}
		if encErr == nil && updatePP {
			ppEnc, encErr = crypto.EncryptString(s.cfg.MasterKey, spec.Passphrase)
		}
		if encErr == nil {
			if _, dbErr := s.store.UpdateSessionAuthCredentials(*spec.SessionID, spec.Username, updatePW, pwEnc, updatePP, ppEnc); dbErr == nil {
				savedCreds = true
				_ = sendBinary([]byte("\r\n\x1b[32m[NetOps] 登录成功，已自动将新凭据加密更新至该设备会话。\x1b[0m\r\n"))
				_, _ = s.store.CreateAuditLog(&db.AuditLog{
					UserID:   &u.ID,
					Username: u.Username,
					Action:   "session_update",
					Target:   ticket.Target,
					ClientIP: s.clientIP(r),
					Detail:   "Auto-updated saved session credentials after successful interactive SSH retry",
				})
			} else {
				log.Printf("auto-save credentials for session %d failed: %v", *spec.SessionID, dbErr)
			}
		} else {
			log.Printf("encrypt updated credentials for session %d failed: %v", *spec.SessionID, encErr)
		}
	}

	if legacyFallbackUsed {
		if spec.SessionID != nil {
			if _, dbErr := s.store.UpdateSessionLegacySSH(*spec.SessionID, true); dbErr == nil {
				savedLegacy = true
				_ = sendBinary([]byte("\r\n\x1b[32m[NetOps] 已自动为该设备启用并保存「Legacy 老旧算法兼容」，下次直连将自动生效。\x1b[0m\r\n"))
				_, _ = s.store.CreateAuditLog(&db.AuditLog{
					UserID:   &u.ID,
					Username: u.Username,
					Action:   "session_update",
					Target:   ticket.Target,
					ClientIP: s.clientIP(r),
					Detail:   "Auto-enabled legacy_ssh after successful SSH legacy algorithm fallback",
				})
			} else {
				log.Printf("auto-save legacy_ssh for session %d failed: %v", *spec.SessionID, dbErr)
			}
		} else {
			_ = sendBinary([]byte("\r\n\x1b[32m[NetOps] 已自动切换至 Legacy 兼容算法建立连接。\x1b[0m\r\n"))
		}
	}

	if savedCreds || savedLegacy {
		outcome.sessionUpdated = true
		outcome.legacySaved = savedLegacy
		switch {
		case savedCreds && savedLegacy:
			outcome.notice = "已自动保存更新后的凭据并开启 Legacy 老旧算法兼容"
		case savedLegacy:
			outcome.notice = "已自动为该设备开启并保存 Legacy 老旧算法兼容"
		default:
			outcome.notice = "已自动保存更新后的设备凭据"
		}
		s.syncInventorySnapshots()
	}

	return termConn, prompter.cols, prompter.rows, outcome, nil
}

type dbHostKeyVerifier struct {
	store *db.Store
}

func (v *dbHostKeyVerifier) VerifyHostKey(hostPort, keyType, fingerprint string) error {
	existing, err := v.store.GetKnownHost(hostPort)
	if errors.Is(err, db.ErrNotFound) {
		return v.store.PinKnownHost(hostPort, fingerprint, keyType)
	}
	if err != nil {
		return fmt.Errorf("verify ssh host key: %w", err)
	}
	if existing.Fingerprint != fingerprint {
		return fmt.Errorf("SSH 主机指纹变更 (%s: 期望 %s, 实际 %s)；如确认更换了设备，请在编辑会话中重置主机指纹后重试", hostPort, existing.Fingerprint, fingerprint)
	}
	_ = v.store.PinKnownHost(hostPort, fingerprint, keyType)
	return nil
}

type wsPrompter struct {
	ws         *websocket.Conn
	sendJSON   func(any) error
	sendBinary func([]byte) error
	cols       int
	rows       int
	pending    []byte
	lastWasCR  bool
}

func newWSPrompter(
	ws *websocket.Conn,
	sendJSON func(any) error,
	sendBinary func([]byte) error,
	cols, rows int,
) *wsPrompter {
	return &wsPrompter{
		ws:         ws,
		sendJSON:   sendJSON,
		sendBinary: sendBinary,
		cols:       cols,
		rows:       rows,
	}
}

func (p *wsPrompter) Prompt(promptText string, echo bool) (string, error) {
	if err := p.sendBinary([]byte(promptText)); err != nil {
		return "", err
	}

	var buf []byte
	escState := 0 // 0=normal, 1=saw ESC, 2=inside CSI

	consumeChunk := func(chunk []byte) (done bool, line string, consumed int, err error) {
		for i := 0; i < len(chunk); i++ {
			b := chunk[i]
			if escState == 1 {
				if b == '[' {
					escState = 2
				} else {
					escState = 0
				}
				continue
			}
			if escState == 2 {
				if b >= 0x40 && b <= 0x7e {
					escState = 0
				}
				continue
			}

			switch b {
			case 0x1b:
				escState = 1
				p.lastWasCR = false
			case 0x03: // Ctrl+C
				_ = p.sendBinary([]byte("^C\r\n"))
				return true, "", i + 1, errors.New("connection cancelled by user")
			case '\r':
				p.lastWasCR = true
				_ = p.sendBinary([]byte("\r\n"))
				nextIdx := i + 1
				if nextIdx < len(chunk) && chunk[nextIdx] == '\n' {
					nextIdx++
					p.lastWasCR = false
				}
				return true, string(buf), nextIdx, nil
			case '\n':
				if p.lastWasCR {
					p.lastWasCR = false
					continue
				}
				_ = p.sendBinary([]byte("\r\n"))
				return true, string(buf), i + 1, nil
			case 0x7f, 0x08: // Backspace / DEL
				p.lastWasCR = false
				if len(buf) > 0 {
					_, size := utf8.DecodeLastRune(buf)
					if size <= 0 {
						size = 1
					}
					buf = buf[:len(buf)-size]
					if echo {
						_ = p.sendBinary([]byte("\b \b"))
					}
				}
			default:
				p.lastWasCR = false
				if b < 0x20 {
					continue
				}
				buf = append(buf, b)
				if echo {
					_ = p.sendBinary([]byte{b})
				}
			}
		}
		return false, "", len(chunk), nil
	}

	for {
		if len(p.pending) > 0 {
			done, line, used, err := consumeChunk(p.pending)
			p.pending = p.pending[used:]
			if err != nil {
				return "", err
			}
			if done {
				return line, nil
			}
		}

		_ = p.ws.SetReadDeadline(time.Now().Add(3 * time.Minute))
		msgType, payload, rErr := p.ws.ReadMessage()
		if rErr != nil {
			return "", rErr
		}
		switch msgType {
		case websocket.BinaryMessage:
			if len(payload) > 0 {
				p.pending = append(p.pending, payload...)
			}
		case websocket.TextMessage:
			var ctrl wsClientMsg
			if jErr := json.Unmarshal(payload, &ctrl); jErr != nil {
				continue
			}
			switch ctrl.Type {
			case "resize":
				if ctrl.Cols > 0 {
					p.cols = ctrl.Cols
				}
				if ctrl.Rows > 0 {
					p.rows = ctrl.Rows
				}
			case "ping":
				_ = p.sendJSON(map[string]string{"type": "pong"})
			}
		}
	}
}

