package db

import (
	"database/sql"
	"errors"
	"time"
)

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
