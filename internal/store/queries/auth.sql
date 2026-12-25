-- name: CountAdminUsers :one
SELECT COUNT(*) FROM admin_users;

-- name: GetFirstAdminUser :one
SELECT id, username, password_hash, totp_secret_enc, totp_enabled, created_at, updated_at
FROM admin_users
ORDER BY created_at ASC
LIMIT 1;

-- name: GetAdminUserByUsername :one
SELECT id, username, password_hash, totp_secret_enc, totp_enabled, created_at, updated_at
FROM admin_users
WHERE username = ?;

-- name: GetAdminUserByID :one
SELECT id, username, password_hash, totp_secret_enc, totp_enabled, created_at, updated_at
FROM admin_users
WHERE id = ?;

-- name: InsertAdminUser :exec
INSERT INTO admin_users (id, username, password_hash, totp_secret_enc, totp_enabled, created_at, updated_at)
VALUES (?, ?, ?, NULL, 0, ?, ?);

-- name: UpdateAdminUsername :exec
UPDATE admin_users
SET username = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateAdminPassword :exec
UPDATE admin_users
SET password_hash = ?, updated_at = ?
WHERE id = ?;

-- name: SetAdminTOTPSecret :exec
UPDATE admin_users
SET totp_secret_enc = ?, totp_enabled = 0, updated_at = ?
WHERE id = ?;

-- name: EnableAdminTOTP :exec
UPDATE admin_users
SET totp_enabled = 1, updated_at = ?
WHERE id = ?;

-- name: DisableAdminTOTP :exec
UPDATE admin_users
SET totp_secret_enc = NULL, totp_enabled = 0, updated_at = ?
WHERE id = ?;

-- name: InsertSession :exec
INSERT INTO sessions (id, user_id, user_agent, ip, expires_at, last_seen_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetSessionByID :one
SELECT id, user_id, user_agent, ip, expires_at, last_seen_at, created_at
FROM sessions
WHERE id = ?;

-- name: TouchSession :exec
UPDATE sessions
SET last_seen_at = ?
WHERE id = ?;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = ?;

-- name: DeleteSessionsByUser :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= ?;

-- name: InsertAPIToken :exec
INSERT INTO api_tokens (id, name, scope, token_prefix, token_hash, last_used_at, created_at, revoked_at)
VALUES (?, ?, ?, ?, ?, NULL, ?, NULL);

-- name: ListAPITokens :many
SELECT id, name, scope, token_prefix, last_used_at, created_at, revoked_at
FROM api_tokens
ORDER BY created_at DESC;

-- name: GetActiveAPITokenByHash :one
SELECT id, name, scope, token_prefix, token_hash, last_used_at, created_at, revoked_at
FROM api_tokens
WHERE token_hash = ? AND revoked_at IS NULL;

-- name: TouchAPIToken :exec
UPDATE api_tokens
SET last_used_at = ?
WHERE id = ?;

-- name: RevokeAPIToken :execrows
UPDATE api_tokens
SET revoked_at = ?
WHERE id = ? AND revoked_at IS NULL;

-- name: GetAppSetting :one
SELECT key, value_json, updated_at
FROM app_settings
WHERE key = ?;

-- name: UpsertAppSetting :exec
INSERT INTO app_settings (key, value_json, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
    value_json = excluded.value_json,
    updated_at = excluded.updated_at;
