package domain

import "time"

type TokenScope string

const (
	ScopeReadOnly  TokenScope = "read_only"
	ScopeReadWrite TokenScope = "read_write"
)

func (s TokenScope) Valid() bool {
	return s == ScopeReadOnly || s == ScopeReadWrite
}

type AuthMethod string

const (
	AuthMethodSession AuthMethod = "session"
	AuthMethodToken   AuthMethod = "token"
)

// Principal represents the authenticated actor across HTTP, CLI, and MCP transports.
type Principal struct {
	Method     AuthMethod
	Actor      string     // admin username or token name
	UserID     string     // populated for Web Session
	SessionID  string     // hashed session ID (populated for Web Session)
	TokenID    string     // populated for API Token
	TokenScope TokenScope // populated for API Token
}

func (p Principal) IsWebSession() bool {
	return p.Method == AuthMethodSession
}

func (p Principal) CanRead() bool {
	return p.Method == AuthMethodSession || p.TokenScope == ScopeReadOnly || p.TokenScope == ScopeReadWrite
}

func (p Principal) CanWrite() bool {
	return p.Method == AuthMethodSession || p.TokenScope == ScopeReadWrite
}

type AdminUser struct {
	ID            string
	Username      string
	PasswordHash  string
	TOTPSecretEnc []byte
	TOTPEnabled   bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Session struct {
	ID         string
	UserID     string
	UserAgent  string
	IP         string
	ExpiresAt  time.Time
	LastSeenAt time.Time
	CreatedAt  time.Time
}

type APIToken struct {
	ID          string
	Name        string
	Scope       TokenScope
	TokenPrefix string
	TokenHash   string
	LastUsedAt  *time.Time
	CreatedAt   time.Time
	RevokedAt   *time.Time
}

type CreatedAPIToken struct {
	Token    APIToken
	RawToken string // returned once at creation time
}

type TOTPSetup struct {
	Secret     string
	OTPAuthURL string
}
