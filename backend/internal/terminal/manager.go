package terminal

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	ErrTicketNotFound = errors.New("terminal ticket not found or expired")
	ErrTicketForbidden = errors.New("terminal ticket does not belong to current user")
)

// HostKeyVerifier checks or pins a remote SSH host key fingerprint (TOFU).
type HostKeyVerifier interface {
	VerifyHostKey(hostPort string, keyType string, fingerprint string) error
}

// InteractivePromptFunc asks the connected terminal user for input during SSH auth.
type InteractivePromptFunc func(prompt string, echo bool) (string, error)

// ConnectionSpec describes all parameters required to open an SSH or Telnet session.
type ConnectionSpec struct {
	SessionID         *int64
	Name              string
	Protocol          string // "ssh" or "telnet"
	Host              string
	Port              int
	Username          string
	AuthType          string // "password", "private_key", "interactive"
	Password          string
	PrivateKey        string
	Passphrase        string
	LegacySSH         bool
	Encoding          string // "utf-8" or "gbk"
	TelnetAutoLogin   bool
	HostKeyVerifier   HostKeyVerifier
	InteractivePrompt InteractivePromptFunc
}

// TerminalConn is the unified interface for an active SSH or Telnet interactive stream.
type TerminalConn interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Resize(cols, rows int) error
	Close() error
}

// Ticket is a short-lived one-time WebSocket authorization token.
type Ticket struct {
	ID        string
	UserID    int64
	Username  string
	Spec      ConnectionSpec
	Target    string
	ExpiresAt time.Time
}

// TicketStore stores short-lived one-time WebSocket connection tickets in memory.
type TicketStore struct {
	mu      sync.Mutex
	tickets map[string]Ticket
	ttl     time.Duration
}

// NewTicketStore creates a TicketStore with the specified ticket lifetime.
func NewTicketStore(ttl time.Duration) *TicketStore {
	return &TicketStore{
		tickets: make(map[string]Ticket),
		ttl:     ttl,
	}
}

// Issue creates and stores a new one-time ticket for the specified user and target.
func (s *TicketStore) Issue(userID int64, username, target string, spec ConnectionSpec) Ticket {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	for k, v := range s.tickets {
		if now.After(v.ExpiresAt) {
			delete(s.tickets, k)
		}
	}

	t := Ticket{
		ID:        uuid.NewString(),
		UserID:    userID,
		Username:  username,
		Spec:      spec,
		Target:    target,
		ExpiresAt: now.Add(s.ttl),
	}
	s.tickets[t.ID] = t
	return t
}

// Consume validates and removes a ticket atomically.
func (s *TicketStore) Consume(id string, userID int64) (*Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tickets[id]
	if !ok {
		return nil, ErrTicketNotFound
	}
	if time.Now().UTC().After(t.ExpiresAt) {
		delete(s.tickets, id)
		return nil, ErrTicketNotFound
	}
	if t.UserID != userID {
		return nil, ErrTicketForbidden
	}
	delete(s.tickets, id)
	return &t, nil
}

