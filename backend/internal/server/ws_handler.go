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

	"github.com/gorilla/websocket"
	"netops-bastion/internal/db"
	"netops-bastion/internal/terminal"
)

const maxTranscriptBytes = 10 * 1024 * 1024 // 10 MB per session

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
	switch ticket.Spec.Protocol {
	case "ssh":
		spec := ticket.Spec
		spec.HostKeyVerifier = &dbHostKeyVerifier{store: s.store}
		termConn, err = terminal.DialSSH(spec, cols, rows)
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

	_ = sendJSON(map[string]string{
		"type":    "status",
		"state":   "connected",
		"message": fmt.Sprintf("Connected to %s", ticket.Target),
	})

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

