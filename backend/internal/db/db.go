package db

import (
	"database/sql"
	"fmt"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database connection.
type Store struct {
	DB *sql.DB
}

// Open initializes the SQLite database in WAL mode with foreign keys enabled and runs schema migrations.
func Open(dataDir string) (*Store, error) {
	dbPath := filepath.Join(dataDir, "netops.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := sqlDB.Ping(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{DB: sqlDB}
	if err := s.migrate(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

// Close closes the underlying database handle.
func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT UNIQUE NOT NULL,
	password_hash TEXT NOT NULL,
	totp_secret_enc TEXT NOT NULL DEFAULT '',
	pending_totp_secret_enc TEXT NOT NULL DEFAULT '',
	totp_enabled INTEGER NOT NULL DEFAULT 0,
	last_totp_step INTEGER NOT NULL DEFAULT 0,
	token_version INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS ssh_known_hosts (
	host_port TEXT PRIMARY KEY,
	fingerprint TEXT NOT NULL,
	key_type TEXT NOT NULL,
	first_seen DATETIME NOT NULL,
	last_seen DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS session_groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	parent_id INTEGER REFERENCES session_groups(id) ON DELETE CASCADE,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS device_sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	group_id INTEGER REFERENCES session_groups(id) ON DELETE SET NULL,
	name TEXT NOT NULL,
	protocol TEXT NOT NULL,
	host TEXT NOT NULL,
	port INTEGER NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	auth_type TEXT NOT NULL DEFAULT 'password',
	password_enc TEXT NOT NULL DEFAULT '',
	private_key_enc TEXT NOT NULL DEFAULT '',
	passphrase_enc TEXT NOT NULL DEFAULT '',
	legacy_ssh INTEGER NOT NULL DEFAULT 0,
	encoding TEXT NOT NULL DEFAULT 'utf-8',
	telnet_auto_login INTEGER NOT NULL DEFAULT 0,
	notes TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER,
	username TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	transcript_path TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs(action);

CREATE TABLE IF NOT EXISTS quick_commands (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	command TEXT NOT NULL,
	append_newline INTEGER NOT NULL DEFAULT 1,
	category TEXT NOT NULL DEFAULT '通用',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS app_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	if _, err := s.DB.Exec(schema); err != nil {
		return err
	}
	if err := s.ensureUserColumn("pending_totp_secret_enc", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureUserColumn("last_totp_step", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureUserColumn("token_version", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	return s.seedDefaultQuickCommands()
}

func (s *Store) ensureUserColumn(name, decl string) error {
	rows, err := s.DB.Query(`PRAGMA table_info(users)`)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var colName, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if colName == name {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.DB.Exec(fmt.Sprintf(`ALTER TABLE users ADD COLUMN %s %s`, name, decl))
	return err
}

func (s *Store) seedDefaultQuickCommands() error {
	var exists int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM app_meta WHERE key = 'seeded_quick_commands'`).Scan(&exists)
	if err != nil || exists > 0 {
		return err
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	defaults := []struct {
		name, cmd, cat string
		order          int
	}{
		{"华为/H3C 取消分页", "screen-length 0 temporary", "华为/H3C", 10},
		{"思科关闭分页", "terminal length 0", "思科", 20},
		{"华为查看接口摘要", "display ip interface brief", "华为/H3C", 30},
		{"Linux 路由表", "ip route", "Linux", 40},
	}
	for _, d := range defaults {
		if _, err := tx.Exec(
			`INSERT INTO quick_commands (name, command, append_newline, category, sort_order, created_at) VALUES (?, ?, 1, ?, ?, CURRENT_TIMESTAMP)`,
			d.name, d.cmd, d.cat, d.order,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO app_meta (key, value) VALUES ('seeded_quick_commands', '1')`); err != nil {
		return err
	}
	return tx.Commit()
}

