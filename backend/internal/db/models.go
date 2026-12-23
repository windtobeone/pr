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

