package db

import (
	"database/sql"
	"errors"
	"time"
)

var (
	ErrNotFound   = errors.New("record not found")
	ErrGroupCycle = errors.New("group hierarchy cycle detected")
)

// User represents an operator account.
type User struct {
	ID                   int64     `json:"id"`
	Username             string    `json:"username"`
	PasswordHash         string    `json:"-"`
	TOTPSecretEnc        string    `json:"-"`
	PendingTOTPSecretEnc string    `json:"-"`
	TOTPEnabled          bool      `json:"totp_enabled"`
	LastTOTPStep         int64     `json:"-"`
	TokenVersion         int       `json:"-"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// SSHKnownHost stores pinned TOFU SSH host key fingerprints by host:port.
type SSHKnownHost struct {
	HostPort    string    `json:"host_port"`
	Fingerprint string    `json:"fingerprint"`
	KeyType     string    `json:"key_type"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
}

// SessionGroup represents a folder in the left session tree.
type SessionGroup struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	ParentID  *int64    `json:"parent_id"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
}

// DeviceSession represents a saved SSH or Telnet network device session.
// Sensitive encrypted fields are never serialized to JSON.
type DeviceSession struct {
	ID              int64     `json:"id"`
	GroupID         *int64    `json:"group_id"`
	Name            string    `json:"name"`
	Protocol        string    `json:"protocol"`
	Host            string    `json:"host"`
	Port            int       `json:"port"`
	Username        string    `json:"username"`
	AuthType        string    `json:"auth_type"`
	PasswordEnc     string    `json:"-"`
	PrivateKeyEnc   string    `json:"-"`
	PassphraseEnc   string    `json:"-"`
	HasPassword     bool      `json:"has_password"`
	HasPrivateKey   bool      `json:"has_private_key"`
	HasPassphrase   bool      `json:"has_passphrase"`
	LegacySSH       bool      `json:"legacy_ssh"`
	Encoding        string    `json:"encoding"`
	TelnetAutoLogin bool      `json:"telnet_auto_login"`
	Notes           string    `json:"notes"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// AuditLog represents an auditable security or terminal session event.
type AuditLog struct {
	ID             int64     `json:"id"`
	UserID         *int64    `json:"user_id"`
	Username       string    `json:"username"`
	Action         string    `json:"action"`
	Target         string    `json:"target"`
	ClientIP       string    `json:"client_ip"`
	Detail         string    `json:"detail"`
	TranscriptPath string    `json:"transcript_path"`
	DurationMs     int64     `json:"duration_ms"`
	CreatedAt      time.Time `json:"created_at"`
}

// QuickCommand represents a reusable operator command snippet.
type QuickCommand struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Command       string    `json:"command"`
	AppendNewline bool      `json:"append_newline"`
	Category      string    `json:"category"`
	SortOrder     int       `json:"sort_order"`
	CreatedAt     time.Time `json:"created_at"`
}

// CountUsers returns the number of registered users.
func (s *Store) CountUsers() (int, error) {
	var count int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count)
	return count, err
}

// CreateUser inserts a new user and returns the created record.
func (s *Store) CreateUser(username, passwordHash string) (*User, error) {
	now := time.Now().UTC()
	res, err := s.DB.Exec(
		`INSERT INTO users (username, password_hash, totp_secret_enc, pending_totp_secret_enc, totp_enabled, last_totp_step, token_version, created_at, updated_at) VALUES (?, ?, '', '', 0, 0, 1, ?, ?)`,
		username, passwordHash, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetUserByID(id)
}

// GetUserByUsername fetches a user by username.
func (s *Store) GetUserByUsername(username string) (*User, error) {
	return s.scanUser(s.DB.QueryRow(
		`SELECT id, username, password_hash, totp_secret_enc, pending_totp_secret_enc, totp_enabled, last_totp_step, token_version, created_at, updated_at FROM users WHERE username = ?`,
		username,
	))
}

// GetUserByID fetches a user by ID.
func (s *Store) GetUserByID(id int64) (*User, error) {
	return s.scanUser(s.DB.QueryRow(
		`SELECT id, username, password_hash, totp_secret_enc, pending_totp_secret_enc, totp_enabled, last_totp_step, token_version, created_at, updated_at FROM users WHERE id = ?`,
		id,
	))
}

func (s *Store) scanUser(row *sql.Row) (*User, error) {
	var u User
	var totpEnabled int
	err := row.Scan(
		&u.ID,
		&u.Username,
		&u.PasswordHash,
		&u.TOTPSecretEnc,
		&u.PendingTOTPSecretEnc,
		&totpEnabled,
		&u.LastTOTPStep,
		&u.TokenVersion,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.TOTPEnabled = totpEnabled != 0
	if u.TokenVersion <= 0 {
		u.TokenVersion = 1
	}
	return &u, nil
}

// UpdateUserPassword updates a user's password hash and bumps token_version to invalidate old sessions.
func (s *Store) UpdateUserPassword(userID int64, passwordHash string) (int, error) {
	if _, err := s.DB.Exec(
		`UPDATE users SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ?`,
		passwordHash, time.Now().UTC(), userID,
	); err != nil {
		return 0, err
	}
	var ver int
	if err := s.DB.QueryRow(`SELECT token_version FROM users WHERE id = ?`, userID).Scan(&ver); err != nil {
		return 0, err
	}
	return ver, nil
}

// SetUserPendingTOTPSecret stores an encrypted pending TOTP secret without affecting any active 2FA secret.
func (s *Store) SetUserPendingTOTPSecret(userID int64, secretEnc string) error {
	_, err := s.DB.Exec(
		`UPDATE users SET pending_totp_secret_enc = ?, updated_at = ? WHERE id = ?`,
		secretEnc, time.Now().UTC(), userID,
	)
	return err
}

// EnableUser2FA promotes the verified pending TOTP secret and rotates token_version.
func (s *Store) EnableUser2FA(userID int64, secretEnc string) (int, error) {
	if _, err := s.DB.Exec(
		`UPDATE users SET totp_secret_enc = ?, pending_totp_secret_enc = '', totp_enabled = 1, last_totp_step = 0, token_version = token_version + 1, updated_at = ? WHERE id = ?`,
		secretEnc, time.Now().UTC(), userID,
	); err != nil {
		return 0, err
	}
	var ver int
	if err := s.DB.QueryRow(`SELECT token_version FROM users WHERE id = ?`, userID).Scan(&ver); err != nil {
		return 0, err
	}
	return ver, nil
}

// DisableUser2FA clears TOTP secrets and rotates token_version.
func (s *Store) DisableUser2FA(userID int64) (int, error) {
	if _, err := s.DB.Exec(
		`UPDATE users SET totp_enabled = 0, totp_secret_enc = '', pending_totp_secret_enc = '', last_totp_step = 0, token_version = token_version + 1, updated_at = ? WHERE id = ?`,
		time.Now().UTC(), userID,
	); err != nil {
		return 0, err
	}
	var ver int
	if err := s.DB.QueryRow(`SELECT token_version FROM users WHERE id = ?`, userID).Scan(&ver); err != nil {
		return 0, err
	}
	return ver, nil
}

// UpdateUserLastTOTPStep records the latest accepted TOTP time step to prevent code replay.
func (s *Store) UpdateUserLastTOTPStep(userID int64, step int64) error {
	_, err := s.DB.Exec(
		`UPDATE users SET last_totp_step = ?, updated_at = ? WHERE id = ?`,
		step, time.Now().UTC(), userID,
	)
	return err
}

// GetKnownHost looks up a pinned SSH host key fingerprint for hostPort.
func (s *Store) GetKnownHost(hostPort string) (*SSHKnownHost, error) {
	var kh SSHKnownHost
	err := s.DB.QueryRow(
		`SELECT host_port, fingerprint, key_type, first_seen, last_seen FROM ssh_known_hosts WHERE host_port = ?`,
		hostPort,
	).Scan(&kh.HostPort, &kh.Fingerprint, &kh.KeyType, &kh.FirstSeen, &kh.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &kh, nil
}

// PinKnownHost inserts or refreshes the last_seen timestamp of a trusted SSH host key.
func (s *Store) PinKnownHost(hostPort, fingerprint, keyType string) error {
	now := time.Now().UTC()
	_, err := s.DB.Exec(
		`INSERT INTO ssh_known_hosts (host_port, fingerprint, key_type, first_seen, last_seen)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(host_port) DO UPDATE SET key_type = excluded.key_type, last_seen = excluded.last_seen`,
		hostPort, fingerprint, keyType, now, now,
	)
	return err
}

// ListKnownHosts returns all pinned SSH host fingerprints.
func (s *Store) ListKnownHosts() ([]SSHKnownHost, error) {
	rows, err := s.DB.Query(`SELECT host_port, fingerprint, key_type, first_seen, last_seen FROM ssh_known_hosts ORDER BY host_port ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SSHKnownHost, 0)
	for rows.Next() {
		var kh SSHKnownHost
		if err := rows.Scan(&kh.HostPort, &kh.Fingerprint, &kh.KeyType, &kh.FirstSeen, &kh.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, kh)
	}
	return out, rows.Err()
}

// DeleteKnownHost removes a pinned SSH host fingerprint (for re-pinning after device replacement).
func (s *Store) DeleteKnownHost(hostPort string) error {
	res, err := s.DB.Exec(`DELETE FROM ssh_known_hosts WHERE host_port = ?`, hostPort)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListGroups returns all session groups ordered by sort_order then name.
func (s *Store) ListGroups() ([]SessionGroup, error) {
	rows, err := s.DB.Query(`SELECT id, name, parent_id, sort_order, created_at FROM session_groups ORDER BY sort_order ASC, name ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groups := make([]SessionGroup, 0)
	for rows.Next() {
		var g SessionGroup
		var parentID sql.NullInt64
		if err := rows.Scan(&g.ID, &g.Name, &parentID, &g.SortOrder, &g.CreatedAt); err != nil {
			return nil, err
		}
		if parentID.Valid {
			v := parentID.Int64
			g.ParentID = &v
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

// GetGroup fetches a group by ID.
func (s *Store) GetGroup(id int64) (*SessionGroup, error) {
	var g SessionGroup
	var parentID sql.NullInt64
	err := s.DB.QueryRow(`SELECT id, name, parent_id, sort_order, created_at FROM session_groups WHERE id = ?`, id).
		Scan(&g.ID, &g.Name, &parentID, &g.SortOrder, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if parentID.Valid {
		v := parentID.Int64
		g.ParentID = &v
	}
	return &g, nil
}

// CreateGroup creates a new session group.
func (s *Store) CreateGroup(name string, parentID *int64, sortOrder int) (*SessionGroup, error) {
	now := time.Now().UTC()
	res, err := s.DB.Exec(
		`INSERT INTO session_groups (name, parent_id, sort_order, created_at) VALUES (?, ?, ?, ?)`,
		name, nullableInt64(parentID), sortOrder, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetGroup(id)
}

// UpdateGroup updates a session group after verifying parent hierarchy has no cycles.
func (s *Store) UpdateGroup(id int64, name string, parentID *int64, sortOrder int) (*SessionGroup, error) {
	if err := s.checkGroupParentValid(id, parentID); err != nil {
		return nil, err
	}
	res, err := s.DB.Exec(
		`UPDATE session_groups SET name = ?, parent_id = ?, sort_order = ? WHERE id = ?`,
		name, nullableInt64(parentID), sortOrder, id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.GetGroup(id)
}

// MoveGroup changes a group's parent_id while rejecting self-parenting or ancestor cycles.
func (s *Store) MoveGroup(id int64, parentID *int64) (*SessionGroup, error) {
	if _, err := s.GetGroup(id); err != nil {
		return nil, err
	}
	if err := s.checkGroupParentValid(id, parentID); err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec(`UPDATE session_groups SET parent_id = ? WHERE id = ?`, nullableInt64(parentID), id); err != nil {
		return nil, err
	}
	return s.GetGroup(id)
}

func (s *Store) checkGroupParentValid(id int64, parentID *int64) error {
	if parentID == nil {
		return nil
	}
	cur := *parentID
	seen := make(map[int64]struct{})
	for {
		if cur == id {
			return ErrGroupCycle
		}
		if _, ok := seen[cur]; ok {
			return ErrGroupCycle
		}
		seen[cur] = struct{}{}

		var next sql.NullInt64
		err := s.DB.QueryRow(`SELECT parent_id FROM session_groups WHERE id = ?`, cur).Scan(&next)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !next.Valid {
			return nil
		}
		cur = next.Int64
	}
}

// MoveSession updates only the group_id of an existing device session.
func (s *Store) MoveSession(id int64, groupID *int64) (*DeviceSession, error) {
	if groupID != nil {
		if _, err := s.GetGroup(*groupID); err != nil {
			return nil, err
		}
	}
	res, err := s.DB.Exec(`UPDATE device_sessions SET group_id = ?, updated_at = ? WHERE id = ?`, nullableInt64(groupID), time.Now().UTC(), id)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.GetSession(id)
}

// DeleteGroup removes a session group; child sessions become ungrouped via ON DELETE SET NULL.
func (s *Store) DeleteGroup(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM session_groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSessions returns all saved device sessions.
func (s *Store) ListSessions() ([]DeviceSession, error) {
	rows, err := s.DB.Query(`
SELECT id, group_id, name, protocol, host, port, username, auth_type,
       password_enc, private_key_enc, passphrase_enc,
       legacy_ssh, encoding, telnet_auto_login, notes, created_at, updated_at
FROM device_sessions
ORDER BY name ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sessions := make([]DeviceSession, 0)
	for rows.Next() {
		sess, err := scanDeviceSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *sess)
	}
	return sessions, rows.Err()
}

// GetSession fetches a single device session by ID.
func (s *Store) GetSession(id int64) (*DeviceSession, error) {
	row := s.DB.QueryRow(`
SELECT id, group_id, name, protocol, host, port, username, auth_type,
       password_enc, private_key_enc, passphrase_enc,
       legacy_ssh, encoding, telnet_auto_login, notes, created_at, updated_at
FROM device_sessions
WHERE id = ?`, id)
	sess, err := scanDeviceSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sess, err
}

// CreateSession inserts a new device session.
func (s *Store) CreateSession(in *DeviceSession) (*DeviceSession, error) {
	now := time.Now().UTC()
	res, err := s.DB.Exec(`
INSERT INTO device_sessions (
	group_id, name, protocol, host, port, username, auth_type,
	password_enc, private_key_enc, passphrase_enc,
	legacy_ssh, encoding, telnet_auto_login, notes, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullableInt64(in.GroupID), in.Name, in.Protocol, in.Host, in.Port, in.Username, in.AuthType,
		in.PasswordEnc, in.PrivateKeyEnc, in.PassphraseEnc,
		boolToInt(in.LegacySSH), in.Encoding, boolToInt(in.TelnetAutoLogin), in.Notes, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetSession(id)
}

// UpdateSession updates an existing device session.
func (s *Store) UpdateSession(in *DeviceSession) (*DeviceSession, error) {
	now := time.Now().UTC()
	res, err := s.DB.Exec(`
UPDATE device_sessions SET
	group_id = ?, name = ?, protocol = ?, host = ?, port = ?, username = ?, auth_type = ?,
	password_enc = ?, private_key_enc = ?, passphrase_enc = ?,
	legacy_ssh = ?, encoding = ?, telnet_auto_login = ?, notes = ?, updated_at = ?
WHERE id = ?`,
		nullableInt64(in.GroupID), in.Name, in.Protocol, in.Host, in.Port, in.Username, in.AuthType,
		in.PasswordEnc, in.PrivateKeyEnc, in.PassphraseEnc,
		boolToInt(in.LegacySSH), in.Encoding, boolToInt(in.TelnetAutoLogin), in.Notes, now, in.ID,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.GetSession(in.ID)
}

// DeleteSession removes a device session by ID.
func (s *Store) DeleteSession(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM device_sessions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateAuditLog inserts an audit log row and returns its ID.
func (s *Store) CreateAuditLog(entry *AuditLog) (int64, error) {
	now := time.Now().UTC()
	res, err := s.DB.Exec(`
INSERT INTO audit_logs (user_id, username, action, target, client_ip, detail, transcript_path, duration_ms, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		nullableInt64(entry.UserID), entry.Username, entry.Action, entry.Target,
		entry.ClientIP, entry.Detail, entry.TranscriptPath, entry.DurationMs, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateAuditTranscript updates transcript path and duration on an existing audit log row.
func (s *Store) UpdateAuditTranscript(id int64, transcriptPath string, durationMs int64, detail string) error {
	_, err := s.DB.Exec(
		`UPDATE audit_logs SET transcript_path = ?, duration_ms = ?, detail = ? WHERE id = ?`,
		transcriptPath, durationMs, detail, id,
	)
	return err
}

// ListAuditLogs returns paginated audit logs and total count.
func (s *Store) ListAuditLogs(limit, offset int, action string) ([]AuditLog, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	var err error
	if action != "" {
		err = s.DB.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action = ?`, action).Scan(&total)
	} else {
		err = s.DB.QueryRow(`SELECT COUNT(*) FROM audit_logs`).Scan(&total)
	}
	if err != nil {
		return nil, 0, err
	}

	var rows *sql.Rows
	if action != "" {
		rows, err = s.DB.Query(`
SELECT id, user_id, username, action, target, client_ip, detail, transcript_path, duration_ms, created_at
FROM audit_logs WHERE action = ?
ORDER BY id DESC LIMIT ? OFFSET ?`, action, limit, offset)
	} else {
		rows, err = s.DB.Query(`
SELECT id, user_id, username, action, target, client_ip, detail, transcript_path, duration_ms, created_at
FROM audit_logs
ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	}
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	logs := make([]AuditLog, 0)
	for rows.Next() {
		var a AuditLog
		var uid sql.NullInt64
		if err := rows.Scan(&a.ID, &uid, &a.Username, &a.Action, &a.Target, &a.ClientIP, &a.Detail, &a.TranscriptPath, &a.DurationMs, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		if uid.Valid {
			v := uid.Int64
			a.UserID = &v
		}
		logs = append(logs, a)
	}
	return logs, total, rows.Err()
}

// GetAuditLog returns a single audit log entry by ID.
func (s *Store) GetAuditLog(id int64) (*AuditLog, error) {
	var a AuditLog
	var uid sql.NullInt64
	err := s.DB.QueryRow(`
SELECT id, user_id, username, action, target, client_ip, detail, transcript_path, duration_ms, created_at
FROM audit_logs WHERE id = ?`, id).
		Scan(&a.ID, &uid, &a.Username, &a.Action, &a.Target, &a.ClientIP, &a.Detail, &a.TranscriptPath, &a.DurationMs, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if uid.Valid {
		v := uid.Int64
		a.UserID = &v
	}
	return &a, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDeviceSession(row rowScanner) (*DeviceSession, error) {
	var d DeviceSession
	var gid sql.NullInt64
	var legacySSH, autoLogin int
	err := row.Scan(
		&d.ID, &gid, &d.Name, &d.Protocol, &d.Host, &d.Port, &d.Username, &d.AuthType,
		&d.PasswordEnc, &d.PrivateKeyEnc, &d.PassphraseEnc,
		&legacySSH, &d.Encoding, &autoLogin, &d.Notes, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if gid.Valid {
		v := gid.Int64
		d.GroupID = &v
	}
	d.HasPassword = d.PasswordEnc != ""
	d.HasPrivateKey = d.PrivateKeyEnc != ""
	d.HasPassphrase = d.PassphraseEnc != ""
	d.LegacySSH = legacySSH != 0
	d.TelnetAutoLogin = autoLogin != 0
	return &d, nil
}

func nullableInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ListQuickCommands returns all quick commands ordered by sort_order then id.
func (s *Store) ListQuickCommands() ([]QuickCommand, error) {
	rows, err := s.DB.Query(`
SELECT id, name, command, append_newline, category, sort_order, created_at
FROM quick_commands
ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cmds := make([]QuickCommand, 0)
	for rows.Next() {
		var c QuickCommand
		var nl int
		if err := rows.Scan(&c.ID, &c.Name, &c.Command, &nl, &c.Category, &c.SortOrder, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.AppendNewline = nl != 0
		cmds = append(cmds, c)
	}
	return cmds, rows.Err()
}

// GetQuickCommand returns a quick command by ID.
func (s *Store) GetQuickCommand(id int64) (*QuickCommand, error) {
	var c QuickCommand
	var nl int
	err := s.DB.QueryRow(`
SELECT id, name, command, append_newline, category, sort_order, created_at
FROM quick_commands WHERE id = ?`, id).
		Scan(&c.ID, &c.Name, &c.Command, &nl, &c.Category, &c.SortOrder, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.AppendNewline = nl != 0
	return &c, nil
}

// CreateQuickCommand inserts a new quick command.
func (s *Store) CreateQuickCommand(name, command string, appendNewline bool, category string, sortOrder int) (*QuickCommand, error) {
	now := time.Now().UTC()
	res, err := s.DB.Exec(
		`INSERT INTO quick_commands (name, command, append_newline, category, sort_order, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		name, command, boolToInt(appendNewline), category, sortOrder, now,
	)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return s.GetQuickCommand(id)
}

// UpdateQuickCommand updates an existing quick command.
func (s *Store) UpdateQuickCommand(id int64, name, command string, appendNewline bool, category string, sortOrder int) (*QuickCommand, error) {
	res, err := s.DB.Exec(
		`UPDATE quick_commands SET name = ?, command = ?, append_newline = ?, category = ?, sort_order = ? WHERE id = ?`,
		name, command, boolToInt(appendNewline), category, sortOrder, id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.GetQuickCommand(id)
}

// DeleteQuickCommand removes a quick command by ID.
func (s *Store) DeleteQuickCommand(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM quick_commands WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// FindGroupByNameAndParent finds an existing group under parentID (or root if parentID is nil).
func (s *Store) FindGroupByNameAndParent(name string, parentID *int64) (*SessionGroup, error) {
	var row *sql.Row
	if parentID == nil {
		row = s.DB.QueryRow(`SELECT id, name, parent_id, sort_order, created_at FROM session_groups WHERE name = ? AND parent_id IS NULL LIMIT 1`, name)
	} else {
		row = s.DB.QueryRow(`SELECT id, name, parent_id, sort_order, created_at FROM session_groups WHERE name = ? AND parent_id = ? LIMIT 1`, name, *parentID)
	}
	var g SessionGroup
	var pid sql.NullInt64
	err := row.Scan(&g.ID, &g.Name, &pid, &g.SortOrder, &g.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if pid.Valid {
		v := pid.Int64
		g.ParentID = &v
	}
	return &g, nil
}

