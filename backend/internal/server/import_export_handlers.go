package server

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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
	TelnetAutoLogin *bool  `json:"telnet_auto_login,omitempty"`
	Notes           string `json:"notes"`
}

func resolveImportTelnetAutoLogin(protocol, authType string, raw *bool) bool {
	if protocol != "telnet" || authType == "interactive" {
		return false
	}
	if raw == nil {
		return true
	}
	return *raw
}

func exactSessionKey(host, protocol string, port int) string {
	return fmt.Sprintf("%s|%s|%d", strings.ToLower(strings.TrimSpace(host)), strings.ToLower(strings.TrimSpace(protocol)), port)
}

func (s *Server) handleImportSessions(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req struct {
		Mode         string              `json:"mode"`          // "upsert" (default) or "append"
		PruneMissing bool                `json:"prune_missing"` // when true (upsert only), delete existing sessions absent from items
		Items        []importSessionItem `json:"items"`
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

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "upsert"
	}
	if mode != "upsert" && mode != "append" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "mode must be 'upsert' or 'append'")
		return
	}
	if req.PruneMissing && mode != "upsert" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "prune_missing requires mode='upsert'")
		return
	}

	// Pre-validate all rows when prune_missing is enabled so a malformed row never triggers partial deletion.
	if req.PruneMissing {
		for idx, item := range req.Items {
			check := sessionPayload{
				Name:            item.Name,
				Protocol:        item.Protocol,
				Host:            item.Host,
				Port:            item.Port,
				Username:        item.Username,
				AuthType:        item.AuthType,
				Password:        item.Password,
				LegacySSH:       item.LegacySSH,
				Encoding:        item.Encoding,
				TelnetAutoLogin: item.TelnetAutoLogin != nil && *item.TelnetAutoLogin,
				Notes:           item.Notes,
			}
			if err := normalizeSessionPayload(&check); err != nil {
				writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("完全同步校验失败，第 %d 条 (%s): %s", idx+1, item.Host, err.Error()))
				return
			}
		}
	}

	// Load existing sessions for IP-based upsert matching.
	existingSessions, err := s.store.ListSessions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "Failed to load existing sessions")
		return
	}
	byID := make(map[int64]*db.DeviceSession, len(existingSessions))
	byExact := make(map[string]*db.DeviceSession, len(existingSessions))
	byHost := make(map[string][]*db.DeviceSession, len(existingSessions))
	rebuildIndices := func() {
		clear(byExact)
		clear(byHost)
		for _, sess := range byID {
			ek := exactSessionKey(sess.Host, sess.Protocol, sess.Port)
			if _, exists := byExact[ek]; !exists {
				byExact[ek] = sess
			}
			hl := strings.ToLower(strings.TrimSpace(sess.Host))
			byHost[hl] = append(byHost[hl], sess)
		}
	}
	for i := range existingSessions {
		sess := existingSessions[i]
		byID[sess.ID] = &sess
	}
	rebuildIndices()

	createdCount := 0
	updatedCount := 0
	deletedCount := int64(0)
	groupsCreated := 0
	errs := make([]string, 0)
	touchedIDs := make(map[int64]struct{}, len(req.Items))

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

	// Pre-count how many rows in this import batch share each host so multi-port rows
	// for the same IP (e.g. 10.50.2.1:2201 and 10.50.2.1:2202) never collapse via host-only fallback.
	batchHostCount := make(map[string]int, len(req.Items))
	for _, item := range req.Items {
		if hl := strings.ToLower(strings.TrimSpace(item.Host)); hl != "" {
			batchHostCount[hl]++
		}
	}

	findUpsertTarget := func(host, protocol string, port int) *db.DeviceSession {
		if m, ok := byExact[exactSessionKey(host, protocol, port)]; ok {
			return m
		}
		hl := strings.ToLower(strings.TrimSpace(host))
		if batchHostCount[hl] > 1 {
			return nil
		}
		candidates := byHost[hl]
		if len(candidates) == 1 {
			return candidates[0]
		}
		return nil
	}

	for idx, item := range req.Items {
		explicitAuthType := strings.TrimSpace(item.AuthType)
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
			TelnetAutoLogin: item.TelnetAutoLogin != nil && *item.TelnetAutoLogin,
			Notes:           item.Notes,
		}
		if err := normalizeSessionPayload(&payload); err != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): %s", idx+1, item.Host, err.Error()))
			continue
		}
		payload.TelnetAutoLogin = resolveImportTelnetAutoLogin(payload.Protocol, payload.AuthType, item.TelnetAutoLogin)
		gid, gErr := ensureGroupPath(item.GroupPath)
		if gErr != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 分组创建失败: %v", idx+1, item.Host, gErr))
			continue
		}

		var matched *db.DeviceSession
		if mode == "upsert" {
			matched = findUpsertTarget(payload.Host, payload.Protocol, payload.Port)
		}

		if matched != nil {
			pwEnc := matched.PasswordEnc
			if payload.Password != "" {
				enc, cErr := crypto.EncryptString(s.cfg.MasterKey, payload.Password)
				if cErr != nil {
					errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 加密失败", idx+1, item.Host))
					continue
				}
				pwEnc = enc
			}
			authType := payload.AuthType
			if explicitAuthType == "" && matched.AuthType != "" {
				authType = matched.AuthType
			}
			telnetAutoLogin := resolveImportTelnetAutoLogin(payload.Protocol, authType, item.TelnetAutoLogin)
			updated, uErr := s.store.UpdateSession(&db.DeviceSession{
				ID:              matched.ID,
				GroupID:         gid,
				Name:            payload.Name,
				Protocol:        payload.Protocol,
				Host:            payload.Host,
				Port:            payload.Port,
				Username:        payload.Username,
				AuthType:        authType,
				PasswordEnc:     pwEnc,
				PrivateKeyEnc:   matched.PrivateKeyEnc,
				PassphraseEnc:   matched.PassphraseEnc,
				LegacySSH:       payload.LegacySSH,
				Encoding:        payload.Encoding,
				TelnetAutoLogin: telnetAutoLogin,
				Notes:           payload.Notes,
			})
			if uErr != nil {
				errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 更新失败", idx+1, item.Host))
				continue
			}
			byID[updated.ID] = updated
			touchedIDs[updated.ID] = struct{}{}
			rebuildIndices()
			updatedCount++
			continue
		}

		pwEnc, cErr := crypto.EncryptString(s.cfg.MasterKey, payload.Password)
		if cErr != nil {
			errs = append(errs, fmt.Sprintf("第 %d 条 (%s): 加密失败", idx+1, item.Host))
			continue
		}
		created, sErr := s.store.CreateSession(&db.DeviceSession{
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
		byID[created.ID] = created
		touchedIDs[created.ID] = struct{}{}
		rebuildIndices()
		createdCount++
	}

	if req.PruneMissing && len(errs) == 0 {
		toDelete := make([]int64, 0)
		for _, orig := range existingSessions {
			if _, keep := touchedIDs[orig.ID]; !keep {
				toDelete = append(toDelete, orig.ID)
			}
		}
		if len(toDelete) > 0 {
			n, dErr := s.store.DeleteSessionsByIDs(toDelete)
			if dErr != nil {
				errs = append(errs, fmt.Sprintf("完全同步删除缺失设备失败: %v", dErr))
			} else {
				deletedCount = n
			}
		}
	}

	_, _ = s.store.CreateAuditLog(&db.AuditLog{
		UserID:   &u.ID,
		Username: u.Username,
		Action:   "session_import",
		ClientIP: s.clientIP(r),
		Detail:   fmt.Sprintf("Import(%s, prune=%v): %d created, %d updated, %d deleted, %d groups created, %d errors", mode, req.PruneMissing, createdCount, updatedCount, deletedCount, groupsCreated, len(errs)),
	})

	s.syncInventorySnapshots()

	writeJSON(w, http.StatusOK, map[string]any{
		"created":        createdCount,
		"updated":        updatedCount,
		"deleted":        deletedCount,
		"groups_created": groupsCreated,
		"errors":         errs,
	})
}

// syncInventorySnapshots writes desensitized JSON and CSV snapshots into DATA_DIR
// after any group/session mutation so the host always maintains live mirror files.
func (s *Server) syncInventorySnapshots() {
	if s.cfg == nil || strings.TrimSpace(s.cfg.DataDir) == "" {
		return
	}
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()

	groups, err := s.store.ListGroups()
	if err != nil {
		log.Printf("inventory snapshot: list groups failed: %v", err)
		return
	}
	sessions, err := s.store.ListSessions()
	if err != nil {
		log.Printf("inventory snapshot: list sessions failed: %v", err)
		return
	}

	jsonPayload := map[string]any{
		"version":     1,
		"exported_at": time.Now().UTC(),
		"groups":      groups,
		"sessions":    sessions,
	}
	jsonBytes, err := json.MarshalIndent(jsonPayload, "", "  ")
	if err != nil {
		log.Printf("inventory snapshot: marshal json failed: %v", err)
		return
	}
	jsonBytes = append(jsonBytes, '\n')
	if err := atomicWriteFile(filepath.Join(s.cfg.DataDir, "inventory.json"), jsonBytes, 0o600); err != nil {
		log.Printf("inventory snapshot: write inventory.json failed: %v", err)
	}

	csvBytes := renderSessionsCSV(groups, sessions)
	if err := atomicWriteFile(filepath.Join(s.cfg.DataDir, "inventory.csv"), csvBytes, 0o600); err != nil {
		log.Printf("inventory snapshot: write inventory.csv failed: %v", err)
	}
}

func buildGroupPathLookup(groups []db.SessionGroup) map[int64]string {
	byID := make(map[int64]db.SessionGroup, len(groups))
	for _, g := range groups {
		byID[g.ID] = g
	}
	cache := make(map[int64]string, len(groups))
	var resolve func(id int64, seen map[int64]struct{}) string
	resolve = func(id int64, seen map[int64]struct{}) string {
		if p, ok := cache[id]; ok {
			return p
		}
		g, ok := byID[id]
		if !ok {
			return ""
		}
		if _, cycle := seen[id]; cycle {
			return ""
		}
		seen[id] = struct{}{}
		parentPath := ""
		if g.ParentID != nil {
			parentPath = resolve(*g.ParentID, seen)
		}
		full := g.Name
		if parentPath != "" {
			full = parentPath + "/" + g.Name
		}
		cache[id] = full
		return full
	}
	for _, g := range groups {
		resolve(g.ID, make(map[int64]struct{}))
	}
	return cache
}

func neutralizeCSVFormulaCell(val string) string {
	if len(val) > 0 {
		switch val[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + val
		}
	}
	return val
}

func renderSessionsCSV(groups []db.SessionGroup, sessions []db.DeviceSession) []byte {
	pathMap := buildGroupPathLookup(groups)
	var buf bytes.Buffer
	buf.WriteString("\uFEFF")
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	_ = w.Write([]string{
		"group_path", "name", "protocol", "host", "port",
		"username", "legacy_ssh", "encoding", "telnet_auto_login", "notes",
	})
	for _, sess := range sessions {
		gp := ""
		if sess.GroupID != nil {
			gp = pathMap[*sess.GroupID]
		}
		legacy := "0"
		if sess.LegacySSH {
			legacy = "1"
		}
		autoLogin := "0"
		if sess.TelnetAutoLogin {
			autoLogin = "1"
		}
		_ = w.Write([]string{
			neutralizeCSVFormulaCell(gp),
			neutralizeCSVFormulaCell(sess.Name),
			sess.Protocol,
			neutralizeCSVFormulaCell(sess.Host),
			strconv.Itoa(sess.Port),
			neutralizeCSVFormulaCell(sess.Username),
			legacy,
			sess.Encoding,
			autoLogin,
			neutralizeCSVFormulaCell(sess.Notes),
		})
	}
	w.Flush()
	return buf.Bytes()
}

func atomicWriteFile(dest string, data []byte, perm os.FileMode) error {
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}
