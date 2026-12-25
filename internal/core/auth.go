package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/pquerna/otp/totp"
)

const (
	minPasswordLen     = 8
	maxUsernameLen     = 64
	sessionTTL         = 30 * 24 * time.Hour
	touchInterval      = 5 * time.Minute
	totpIssuer         = "MarkHub"
	apiTokenPrefixMark = "mh_"
)

// AuthStore is the storage seam required by Auth.
type AuthStore interface {
	CountAdminUsers(ctx context.Context) (int64, error)
	GetFirstAdminUser(ctx context.Context) (domain.AdminUser, error)
	GetAdminUserByUsername(ctx context.Context, username string) (domain.AdminUser, error)
	GetAdminUserByID(ctx context.Context, id string) (domain.AdminUser, error)
	CreateAdminUser(ctx context.Context, user domain.AdminUser) error
	UpdateAdminUsername(ctx context.Context, userID, username string, updatedAt time.Time) error
	UpdateAdminPassword(ctx context.Context, userID, passwordHash string, updatedAt time.Time) error
	SetAdminTOTPSecret(ctx context.Context, userID string, secretEnc []byte, updatedAt time.Time) error
	EnableAdminTOTP(ctx context.Context, userID string, updatedAt time.Time) error
	DisableAdminTOTP(ctx context.Context, userID string, updatedAt time.Time) error

	CreateSession(ctx context.Context, sess domain.Session) error
	GetSessionByID(ctx context.Context, id string) (domain.Session, error)
	TouchSession(ctx context.Context, id string, at time.Time) error
	DeleteSession(ctx context.Context, id string) error
	DeleteSessionsByUser(ctx context.Context, userID string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error

	CreateAPIToken(ctx context.Context, tok domain.APIToken) error
	ListAPITokens(ctx context.Context) ([]domain.APIToken, error)
	GetActiveAPITokenByHash(ctx context.Context, tokenHash string) (domain.APIToken, error)
	TouchAPIToken(ctx context.Context, id string, at time.Time) error
	RevokeAPIToken(ctx context.Context, id string, revokedAt time.Time) error
}

// SecretCipher encrypts/decrypts sensitive secrets stored in SQLite.
type SecretCipher interface {
	Encrypt(plaintext []byte) ([]byte, error)
	Decrypt(ciphertext []byte) ([]byte, error)
}

// AuthOptions configures Auth behavior (mainly for deterministic testing).
type AuthOptions struct {
	Now               func() time.Time
	MaxLoginFailures  int
	RateLimitWindow   time.Duration
	RateLimitBaseLock time.Duration
	RateLimitMaxLock  time.Duration
	SessionTTL        time.Duration
}

// Auth is the deep module owning single-admin authentication, brute-force protection,
// Web sessions, optional TOTP 2FA, and scoped Bearer API tokens.
type Auth struct {
	store      AuthStore
	cipher     SecretCipher
	now        func() time.Time
	limiter    *loginRateLimiter
	sessionTTL time.Duration
}

func NewAuth(store AuthStore, cipher SecretCipher, opts AuthOptions) *Auth {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	maxFail := opts.MaxLoginFailures
	if maxFail <= 0 {
		maxFail = 5
	}
	window := opts.RateLimitWindow
	if window <= 0 {
		window = 15 * time.Minute
	}
	baseLock := opts.RateLimitBaseLock
	if baseLock <= 0 {
		baseLock = 5 * time.Minute
	}
	maxLock := opts.RateLimitMaxLock
	if maxLock <= 0 {
		maxLock = 60 * time.Minute
	}
	ttl := opts.SessionTTL
	if ttl <= 0 {
		ttl = sessionTTL
	}
	return &Auth{
		store:      store,
		cipher:     cipher,
		now:        nowFn,
		limiter:    newLoginRateLimiter(maxFail, window, baseLock, maxLock),
		sessionTTL: ttl,
	}
}

// EnsureInitialAdmin seeds the single admin account on first boot when no admin exists.
func (a *Auth) EnsureInitialAdmin(ctx context.Context, username, password string) (bool, error) {
	cnt, err := a.store.CountAdminUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("count admin users: %w", err)
	}
	if cnt > 0 {
		return false, nil
	}
	username, err = validateUsername(username)
	if err != nil {
		return false, err
	}
	if len(password) < minPasswordLen {
		return false, fmt.Errorf("%w: initial username required and password must be at least %d characters", domain.ErrInvalidInput, minPasswordLen)
	}
	hash, err := hashPassword(password)
	if err != nil {
		return false, err
	}
	now := a.now()
	user := domain.AdminUser{
		ID:           domain.NewID("adm"),
		Username:     username,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := a.store.CreateAdminUser(ctx, user); err != nil {
		return false, fmt.Errorf("create initial admin: %w", err)
	}
	return true, nil
}

// UpdateAdminAccountInput configures local CLI admin account updates (username and/or password).
type UpdateAdminAccountInput struct {
	CurrentUsername string
	NewUsername     string
	NewPassword     string
}

// UpdateAdminAccount updates the single admin username and/or password (intended for local CLI administration)
// and invalidates all active Web sessions.
func (a *Auth) UpdateAdminAccount(ctx context.Context, in UpdateAdminAccountInput) (domain.AdminUser, error) {
	hasNewUser := in.NewUsername != ""
	hasNewPass := in.NewPassword != ""
	if !hasNewUser && !hasNewPass {
		return domain.AdminUser{}, fmt.Errorf("%w: at least one of new username or new password is required", domain.ErrInvalidInput)
	}

	var normalizedNewUser string
	if hasNewUser {
		var err error
		normalizedNewUser, err = validateUsername(in.NewUsername)
		if err != nil {
			return domain.AdminUser{}, err
		}
	}
	if hasNewPass && len(in.NewPassword) < minPasswordLen {
		return domain.AdminUser{}, fmt.Errorf("%w: password must be at least %d characters", domain.ErrInvalidInput, minPasswordLen)
	}

	var (
		user domain.AdminUser
		err  error
	)
	if cur := strings.TrimSpace(in.CurrentUsername); cur != "" {
		user, err = a.store.GetAdminUserByUsername(ctx, cur)
	} else {
		user, err = a.store.GetFirstAdminUser(ctx)
	}
	if err != nil {
		return domain.AdminUser{}, err
	}

	oldUsername := user.Username
	usernameChanged := hasNewUser && normalizedNewUser != user.Username
	if hasNewUser && !usernameChanged && !hasNewPass {
		return domain.AdminUser{}, fmt.Errorf("%w: new username must be different from current username", domain.ErrInvalidInput)
	}

	now := a.now()
	if usernameChanged {
		if existing, lookupErr := a.store.GetAdminUserByUsername(ctx, normalizedNewUser); lookupErr == nil && existing.ID != user.ID {
			return domain.AdminUser{}, fmt.Errorf("%w: username already exists", domain.ErrConflict)
		} else if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
			return domain.AdminUser{}, lookupErr
		}
		if err := a.store.UpdateAdminUsername(ctx, user.ID, normalizedNewUser, now); err != nil {
			return domain.AdminUser{}, fmt.Errorf("update admin username: %w", err)
		}
		user.Username = normalizedNewUser
		user.UpdatedAt = now
	}

	if hasNewPass {
		hash, err := hashPassword(in.NewPassword)
		if err != nil {
			return domain.AdminUser{}, err
		}
		if err := a.store.UpdateAdminPassword(ctx, user.ID, hash, now); err != nil {
			return domain.AdminUser{}, fmt.Errorf("update admin password: %w", err)
		}
		user.PasswordHash = hash
		user.UpdatedAt = now
	}

	if err := a.store.DeleteSessionsByUser(ctx, user.ID); err != nil {
		return domain.AdminUser{}, fmt.Errorf("invalidate sessions: %w", err)
	}
	a.limiter.Reset("user:" + strings.ToLower(oldUsername))
	if usernameChanged {
		a.limiter.Reset("user:" + strings.ToLower(user.Username))
	}
	return user, nil
}

// ResetAdminPassword resets the single admin password (intended for local CLI recovery)
// and invalidates all active Web sessions.
func (a *Auth) ResetAdminPassword(ctx context.Context, username, newPassword string) error {
	if len(newPassword) < minPasswordLen {
		return fmt.Errorf("%w: password must be at least %d characters", domain.ErrInvalidInput, minPasswordLen)
	}
	_, err := a.UpdateAdminAccount(ctx, UpdateAdminAccountInput{
		CurrentUsername: username,
		NewPassword:     newPassword,
	})
	return err
}

type LoginInput struct {
	Username  string
	Password  string
	TOTPCode  string
	IP        string
	UserAgent string
}

type LoginResult struct {
	RawSessionToken string
	Session         domain.Session
	User            domain.AdminUser
}

// Login validates credentials (plus TOTP if enabled) under brute-force rate limiting
// and issues an opaque Web session token.
func (a *Auth) Login(ctx context.Context, in LoginInput) (LoginResult, error) {
	now := a.now()
	username := strings.TrimSpace(in.Username)
	ipKey := ""
	if in.IP != "" {
		ipKey = "ip:" + in.IP
	}
	userKey := ""
	if username != "" {
		userKey = "user:" + strings.ToLower(username)
	}

	if !a.limiter.Allow(ipKey, now) || !a.limiter.Allow(userKey, now) {
		return LoginResult{}, domain.ErrRateLimited
	}

	if username == "" || in.Password == "" {
		a.limiter.RecordFailure(ipKey, now)
		a.limiter.RecordFailure(userKey, now)
		return LoginResult{}, domain.ErrUnauthorized
	}

	user, err := a.store.GetAdminUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			a.limiter.RecordFailure(ipKey, now)
			a.limiter.RecordFailure(userKey, now)
			return LoginResult{}, domain.ErrUnauthorized
		}
		return LoginResult{}, err
	}

	ok, err := verifyPassword(in.Password, user.PasswordHash)
	if err != nil || !ok {
		a.limiter.RecordFailure(ipKey, now)
		a.limiter.RecordFailure(userKey, now)
		return LoginResult{}, domain.ErrUnauthorized
	}

	if user.TOTPEnabled {
		code := strings.TrimSpace(in.TOTPCode)
		if code == "" {
			return LoginResult{}, domain.ErrTOTPRequired
		}
		secretBytes, err := a.cipher.Decrypt(user.TOTPSecretEnc)
		if err != nil {
			return LoginResult{}, fmt.Errorf("decrypt totp secret: %w", err)
		}
		if !totp.Validate(code, string(secretBytes)) {
			a.limiter.RecordFailure(ipKey, now)
			a.limiter.RecordFailure(userKey, now)
			return LoginResult{}, domain.ErrInvalidTOTP
		}
	}

	a.limiter.Reset(ipKey)
	a.limiter.Reset(userKey)

	rawToken, err := randomURLToken(32)
	if err != nil {
		return LoginResult{}, err
	}
	sess := domain.Session{
		ID:         sha256Hex(rawToken),
		UserID:     user.ID,
		UserAgent:  truncateString(in.UserAgent, 256),
		IP:         truncateString(in.IP, 64),
		ExpiresAt:  now.Add(a.sessionTTL),
		LastSeenAt: now,
		CreatedAt:  now,
	}
	if err := a.store.CreateSession(ctx, sess); err != nil {
		return LoginResult{}, fmt.Errorf("create session: %w", err)
	}
	// Best-effort opportunistic cleanup of expired sessions.
	_ = a.store.DeleteExpiredSessions(ctx, now)

	return LoginResult{
		RawSessionToken: rawToken,
		Session:         sess,
		User:            user,
	}, nil
}

// AuthenticateSession validates a raw Web session cookie value.
func (a *Auth) AuthenticateSession(ctx context.Context, rawToken string) (domain.Principal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	sess, err := a.store.GetSessionByID(ctx, sha256Hex(rawToken))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.Principal{}, domain.ErrUnauthorized
		}
		return domain.Principal{}, err
	}
	now := a.now()
	if !now.Before(sess.ExpiresAt) {
		_ = a.store.DeleteSession(ctx, sess.ID)
		return domain.Principal{}, domain.ErrUnauthorized
	}
	user, err := a.store.GetAdminUserByID(ctx, sess.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.Principal{}, domain.ErrUnauthorized
		}
		return domain.Principal{}, err
	}
	if now.Sub(sess.LastSeenAt) >= touchInterval {
		_ = a.store.TouchSession(ctx, sess.ID, now)
	}
	return domain.Principal{
		Method:    domain.AuthMethodSession,
		Actor:     user.Username,
		UserID:    user.ID,
		SessionID: sess.ID,
	}, nil
}

// AuthenticateToken validates a Bearer API token.
func (a *Auth) AuthenticateToken(ctx context.Context, rawToken string) (domain.Principal, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return domain.Principal{}, domain.ErrUnauthorized
	}
	tok, err := a.store.GetActiveAPITokenByHash(ctx, sha256Hex(rawToken))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.Principal{}, domain.ErrUnauthorized
		}
		return domain.Principal{}, err
	}
	now := a.now()
	if tok.LastUsedAt == nil || now.Sub(*tok.LastUsedAt) >= touchInterval {
		_ = a.store.TouchAPIToken(ctx, tok.ID, now)
	}
	return domain.Principal{
		Method:     domain.AuthMethodToken,
		Actor:      tok.Name,
		TokenID:    tok.ID,
		TokenScope: tok.Scope,
	}, nil
}

// Logout deletes the current Web session.
func (a *Auth) Logout(ctx context.Context, principal domain.Principal) error {
	if !principal.IsWebSession() {
		return domain.ErrForbidden
	}
	return a.store.DeleteSession(ctx, principal.SessionID)
}

// GetMe returns identity metadata for the current authenticated principal.
type Identity struct {
	Actor       string
	AuthMethod  domain.AuthMethod
	Scope       string // "admin" for Web session, or "read_only" / "read_write" for API tokens
	TOTPEnabled bool
}

func (a *Auth) GetMe(ctx context.Context, principal domain.Principal) (Identity, error) {
	if principal.IsWebSession() {
		user, err := a.store.GetAdminUserByID(ctx, principal.UserID)
		if err != nil {
			return Identity{}, err
		}
		return Identity{
			Actor:       user.Username,
			AuthMethod:  domain.AuthMethodSession,
			Scope:       "admin",
			TOTPEnabled: user.TOTPEnabled,
		}, nil
	}
	return Identity{
		Actor:      principal.Actor,
		AuthMethod: domain.AuthMethodToken,
		Scope:      string(principal.TokenScope),
	}, nil
}

// ChangeUsername updates the admin username (Web Session only) after verifying
// the current password. Active sessions remain bound to user_id and immediately
// resolve the new username; rate-limit state for old and new usernames is reset.
func (a *Auth) ChangeUsername(ctx context.Context, principal domain.Principal, currentPassword, newUsername string) (Identity, error) {
	if !principal.IsWebSession() {
		return Identity{}, domain.ErrForbidden
	}
	normalized, err := validateUsername(newUsername)
	if err != nil {
		return Identity{}, err
	}
	user, err := a.store.GetAdminUserByID(ctx, principal.UserID)
	if err != nil {
		return Identity{}, err
	}
	ok, err := verifyPassword(currentPassword, user.PasswordHash)
	if err != nil || !ok {
		return Identity{}, domain.ErrUnauthorized
	}
	if normalized == user.Username {
		return Identity{}, fmt.Errorf("%w: new username must be different from current username", domain.ErrInvalidInput)
	}
	if existing, lookupErr := a.store.GetAdminUserByUsername(ctx, normalized); lookupErr == nil && existing.ID != user.ID {
		return Identity{}, fmt.Errorf("%w: username already exists", domain.ErrConflict)
	} else if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
		return Identity{}, lookupErr
	}

	oldUsername := user.Username
	if err := a.store.UpdateAdminUsername(ctx, user.ID, normalized, a.now()); err != nil {
		return Identity{}, fmt.Errorf("update username: %w", err)
	}
	a.limiter.Reset("user:" + strings.ToLower(oldUsername))
	a.limiter.Reset("user:" + strings.ToLower(normalized))
	return Identity{
		Actor:       normalized,
		AuthMethod:  domain.AuthMethodSession,
		Scope:       "admin",
		TOTPEnabled: user.TOTPEnabled,
	}, nil
}

// ChangePassword updates the admin password (Web Session only) and invalidates all other sessions.
func (a *Auth) ChangePassword(ctx context.Context, principal domain.Principal, currentPassword, newPassword string) error {
	if !principal.IsWebSession() {
		return domain.ErrForbidden
	}
	if len(newPassword) < minPasswordLen {
		return fmt.Errorf("%w: password must be at least %d characters", domain.ErrInvalidInput, minPasswordLen)
	}
	user, err := a.store.GetAdminUserByID(ctx, principal.UserID)
	if err != nil {
		return err
	}
	ok, err := verifyPassword(currentPassword, user.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthorized
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	now := a.now()
	if err := a.store.UpdateAdminPassword(ctx, user.ID, hash, now); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	// Invalidate all sessions; caller can stay logged in or re-authenticate cleanly.
	if err := a.store.DeleteSessionsByUser(ctx, user.ID); err != nil {
		return fmt.Errorf("clear sessions: %w", err)
	}
	a.limiter.Reset("user:" + strings.ToLower(user.Username))
	return nil
}

// BeginTOTPSetup generates and encrypts a pending TOTP secret (Web Session only).
func (a *Auth) BeginTOTPSetup(ctx context.Context, principal domain.Principal) (domain.TOTPSetup, error) {
	if !principal.IsWebSession() {
		return domain.TOTPSetup{}, domain.ErrForbidden
	}
	user, err := a.store.GetAdminUserByID(ctx, principal.UserID)
	if err != nil {
		return domain.TOTPSetup{}, err
	}
	if user.TOTPEnabled {
		return domain.TOTPSetup{}, fmt.Errorf("%w: totp already enabled", domain.ErrConflict)
	}
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      totpIssuer,
		AccountName: user.Username,
	})
	if err != nil {
		return domain.TOTPSetup{}, fmt.Errorf("generate totp key: %w", err)
	}
	enc, err := a.cipher.Encrypt([]byte(key.Secret()))
	if err != nil {
		return domain.TOTPSetup{}, fmt.Errorf("encrypt totp secret: %w", err)
	}
	if err := a.store.SetAdminTOTPSecret(ctx, user.ID, enc, a.now()); err != nil {
		return domain.TOTPSetup{}, fmt.Errorf("store totp secret: %w", err)
	}
	return domain.TOTPSetup{
		Secret:     key.Secret(),
		OTPAuthURL: key.URL(),
	}, nil
}

// VerifyAndEnableTOTP confirms the pending TOTP secret with a valid code (Web Session only).
func (a *Auth) VerifyAndEnableTOTP(ctx context.Context, principal domain.Principal, code string) error {
	if !principal.IsWebSession() {
		return domain.ErrForbidden
	}
	user, err := a.store.GetAdminUserByID(ctx, principal.UserID)
	if err != nil {
		return err
	}
	if len(user.TOTPSecretEnc) == 0 {
		return fmt.Errorf("%w: totp setup not initiated", domain.ErrInvalidInput)
	}
	secretBytes, err := a.cipher.Decrypt(user.TOTPSecretEnc)
	if err != nil {
		return fmt.Errorf("decrypt totp secret: %w", err)
	}
	if !totp.Validate(strings.TrimSpace(code), string(secretBytes)) {
		return domain.ErrInvalidTOTP
	}
	return a.store.EnableAdminTOTP(ctx, user.ID, a.now())
}

// DisableTOTP disables 2FA after verifying current password and a valid TOTP code (Web Session only).
func (a *Auth) DisableTOTP(ctx context.Context, principal domain.Principal, currentPassword, code string) error {
	if !principal.IsWebSession() {
		return domain.ErrForbidden
	}
	user, err := a.store.GetAdminUserByID(ctx, principal.UserID)
	if err != nil {
		return err
	}
	if !user.TOTPEnabled {
		return fmt.Errorf("%w: totp not enabled", domain.ErrConflict)
	}
	ok, err := verifyPassword(currentPassword, user.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthorized
	}
	secretBytes, err := a.cipher.Decrypt(user.TOTPSecretEnc)
	if err != nil {
		return fmt.Errorf("decrypt totp secret: %w", err)
	}
	if !totp.Validate(strings.TrimSpace(code), string(secretBytes)) {
		return domain.ErrInvalidTOTP
	}
	return a.store.DisableAdminTOTP(ctx, user.ID, a.now())
}

// CreateAPIToken mints a named read_only or read_write Bearer token (Web Session only).
func (a *Auth) CreateAPIToken(ctx context.Context, principal domain.Principal, name string, scope domain.TokenScope) (domain.CreatedAPIToken, error) {
	if !principal.IsWebSession() {
		return domain.CreatedAPIToken{}, domain.ErrForbidden
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return domain.CreatedAPIToken{}, fmt.Errorf("%w: token name must be 1..64 characters", domain.ErrInvalidInput)
	}
	if !scope.Valid() {
		return domain.CreatedAPIToken{}, fmt.Errorf("%w: invalid token scope", domain.ErrInvalidInput)
	}

	rawSecret, err := randomURLToken(32)
	if err != nil {
		return domain.CreatedAPIToken{}, err
	}
	rawToken := apiTokenPrefixMark + rawSecret
	tok := domain.APIToken{
		ID:          domain.NewID("tok"),
		Name:        name,
		Scope:       scope,
		TokenPrefix: rawToken[:11], // "mh_" + 8 chars
		TokenHash:   sha256Hex(rawToken),
		CreatedAt:   a.now(),
	}
	if err := a.store.CreateAPIToken(ctx, tok); err != nil {
		return domain.CreatedAPIToken{}, fmt.Errorf("create api token: %w", err)
	}
	return domain.CreatedAPIToken{
		Token:    tok,
		RawToken: rawToken,
	}, nil
}

// ListAPITokens returns all issued API tokens (Web Session only).
func (a *Auth) ListAPITokens(ctx context.Context, principal domain.Principal) ([]domain.APIToken, error) {
	if !principal.IsWebSession() {
		return nil, domain.ErrForbidden
	}
	return a.store.ListAPITokens(ctx)
}

// RevokeAPIToken revokes an active API token immediately (Web Session only).
func (a *Auth) RevokeAPIToken(ctx context.Context, principal domain.Principal, tokenID string) error {
	if !principal.IsWebSession() {
		return domain.ErrForbidden
	}
	return a.store.RevokeAPIToken(ctx, strings.TrimSpace(tokenID), a.now())
}

func validateUsername(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" || utf8.RuneCountInString(u) > maxUsernameLen {
		return "", fmt.Errorf("%w: username must be 1..%d characters", domain.ErrInvalidInput, maxUsernameLen)
	}
	for _, r := range u {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", fmt.Errorf("%w: username must not contain whitespace or control characters", domain.ErrInvalidInput)
		}
	}
	return u, nil
}

func randomURLToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
