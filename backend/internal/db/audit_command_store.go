package db

import (
	"database/sql"
	"errors"
	"time"
)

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
