package db

import (
	"database/sql"
	"errors"
	"time"
)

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

// UpdateSessionAuthCredentials updates username and encrypted password/passphrase after successful auth retry.
func (s *Store) UpdateSessionAuthCredentials(id int64, username string, updatePassword bool, passwordEnc string, updatePassphrase bool, passphraseEnc string) (*DeviceSession, error) {
	existing, err := s.GetSession(id)
	if err != nil {
		return nil, err
	}
	nextUser := existing.Username
	if username != "" {
		nextUser = username
	}
	nextPw := existing.PasswordEnc
	if updatePassword {
		nextPw = passwordEnc
	}
	nextPP := existing.PassphraseEnc
	if updatePassphrase {
		nextPP = passphraseEnc
	}
	if _, err := s.DB.Exec(
		`UPDATE device_sessions SET username = ?, password_enc = ?, passphrase_enc = ?, updated_at = ? WHERE id = ?`,
		nextUser, nextPw, nextPP, time.Now().UTC(), id,
	); err != nil {
		return nil, err
	}
	return s.GetSession(id)
}

// UpdateSessionLegacySSH updates the legacy_ssh compatibility flag on a saved device session.
func (s *Store) UpdateSessionLegacySSH(id int64, legacySSH bool) (*DeviceSession, error) {
	res, err := s.DB.Exec(
		`UPDATE device_sessions SET legacy_ssh = ?, updated_at = ? WHERE id = ?`,
		boolToInt(legacySSH), time.Now().UTC(), id,
	)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil, ErrNotFound
	}
	return s.GetSession(id)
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

// DeleteSessionsByIDs deletes multiple device sessions in a single transaction and returns deleted count.
func (s *Store) DeleteSessionsByIDs(ids []int64) (int64, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	seen := make(map[int64]struct{}, len(ids))
	var deleted int64
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		res, err := tx.Exec(`DELETE FROM device_sessions WHERE id = ?`, id)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		deleted += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

// MoveSessionsByIDs moves multiple device sessions to target groupID (or ungrouped if nil) in a transaction.
func (s *Store) MoveSessionsByIDs(ids []int64, groupID *int64) (int64, error) {
	if groupID != nil {
		if _, err := s.GetGroup(*groupID); err != nil {
			return 0, err
		}
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	seen := make(map[int64]struct{}, len(ids))
	var updated int64
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		res, err := tx.Exec(
			`UPDATE device_sessions SET group_id = ?, updated_at = ? WHERE id = ?`,
			nullableInt64(groupID), now, id,
		)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		updated += n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

// CreateAuditLog inserts an audit log row and returns its ID.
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

