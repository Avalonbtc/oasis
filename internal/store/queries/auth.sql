-- Users
-- name: CreateUser :one
INSERT INTO users (id, username, password_hash, role)
VALUES ($1, $2, $3, $4)
RETURNING id, username, password_hash, role, created_at;

-- name: GetUserByUsername :one
SELECT id, username, password_hash, role, created_at
FROM users
WHERE lower(username) = lower($1);

-- name: GetUserByID :one
SELECT id, username, password_hash, role, created_at
FROM users
WHERE id = $1;

-- name: DeleteUserByUsername :execrows
DELETE FROM users
WHERE lower(username) = lower($1);

-- name: CountUsers :one
SELECT count(*) FROM users;

-- Login limits
-- name: GetLoginLimit :one
SELECT bucket, attempts, window_start
FROM login_limits
WHERE bucket = $1;

-- name: UpsertLoginLimit :exec
INSERT INTO login_limits (bucket, attempts, window_start)
VALUES ($1, $2, $3)
ON CONFLICT (bucket) DO UPDATE
SET attempts = CASE
        WHEN login_limits.window_start < EXCLUDED.window_start THEN EXCLUDED.attempts
        ELSE login_limits.attempts + 1
    END,
    window_start = CASE
        WHEN login_limits.window_start < EXCLUDED.window_start THEN EXCLUDED.window_start
        ELSE login_limits.window_start
    END;

-- name: ResetLoginLimit :exec
DELETE FROM login_limits
WHERE bucket = $1;

-- name: PruneLoginLimits :exec
DELETE FROM login_limits
WHERE window_start < $1;

-- Web sessions
-- name: CreateWebSession :one
INSERT INTO web_sessions (token_hash, user_id, csrf_token, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING token_hash, user_id, csrf_token, expires_at, created_at;

-- name: GetWebSessionByHash :one
SELECT ws.token_hash, ws.user_id, ws.csrf_token, ws.expires_at, ws.created_at, u.username, u.role
FROM web_sessions ws
JOIN users u ON u.id = ws.user_id
WHERE ws.token_hash = $1 AND ws.expires_at > now();

-- name: DeleteWebSession :exec
DELETE FROM web_sessions
WHERE token_hash = $1;

-- name: DeleteExpiredWebSessions :exec
DELETE FROM web_sessions
WHERE expires_at <= now();

-- Device sessions
-- name: CreateDeviceSession :one
INSERT INTO device_sessions (id, user_id, device_name, platform, refresh_token_hash, last_seen_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, user_id, device_name, platform, refresh_token_hash, last_seen_at, expires_at, revoked_at, created_at;

-- name: GetDeviceSessionByID :one
SELECT ds.id, ds.user_id, ds.device_name, ds.platform, ds.refresh_token_hash,
       ds.last_seen_at, ds.expires_at, ds.revoked_at, ds.created_at, u.username, u.role
FROM device_sessions ds
JOIN users u ON u.id = ds.user_id
WHERE ds.id = $1;

-- name: GetDeviceSessionByRefreshHash :one
SELECT ds.id, ds.user_id, ds.device_name, ds.platform, ds.refresh_token_hash,
       ds.last_seen_at, ds.expires_at, ds.revoked_at, ds.created_at, u.username, u.role
FROM device_sessions ds
JOIN users u ON u.id = ds.user_id
WHERE ds.refresh_token_hash = $1;

-- name: GetDeviceSessionByPrevRefreshHash :one
SELECT ds.id, ds.user_id, ds.device_name, ds.platform, ds.refresh_token_hash,
       ds.last_seen_at, ds.expires_at, ds.revoked_at, ds.created_at, u.username, u.role
FROM device_sessions ds
JOIN users u ON u.id = ds.user_id
WHERE ds.prev_refresh_token_hash = $1;

-- name: RotateDeviceSession :execrows
UPDATE device_sessions
SET prev_refresh_token_hash = $2,
    refresh_token_hash = $3,
    last_seen_at = $4,
    expires_at = $5
WHERE id = $1
  AND refresh_token_hash = $2
  AND revoked_at IS NULL
  AND expires_at > $4;

-- name: ListActiveDeviceSessionsByUser :many
SELECT id, user_id, device_name, platform, refresh_token_hash, last_seen_at, expires_at, revoked_at, created_at
FROM device_sessions
WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()
ORDER BY last_seen_at DESC;

-- name: RevokeDeviceSession :execrows
UPDATE device_sessions
SET revoked_at = $3
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: RevokeDeviceSessionByID :execrows
UPDATE device_sessions
SET revoked_at = $2
WHERE id = $1 AND revoked_at IS NULL;

-- name: TouchDeviceSession :exec
UPDATE device_sessions
SET last_seen_at = $2
WHERE id = $1 AND revoked_at IS NULL;

-- Push tokens
-- name: UpsertDevicePushToken :one
INSERT INTO device_push_tokens (id, device_session_id, user_id, platform, push_token, apns_sandbox, enabled, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, true, $7)
ON CONFLICT (device_session_id) DO UPDATE
SET platform = EXCLUDED.platform,
    push_token = EXCLUDED.push_token,
    apns_sandbox = EXCLUDED.apns_sandbox,
    enabled = true,
    updated_at = EXCLUDED.updated_at
RETURNING id, device_session_id, user_id, platform, push_token, apns_sandbox, enabled, updated_at;

-- name: ListActivePushTokensByUser :many
SELECT dpt.id, dpt.device_session_id, dpt.user_id, dpt.platform, dpt.push_token,
       dpt.apns_sandbox, dpt.enabled, dpt.updated_at
FROM device_push_tokens dpt
JOIN device_sessions ds ON ds.id = dpt.device_session_id
WHERE dpt.user_id = $1
  AND dpt.enabled
  AND ds.revoked_at IS NULL
  AND ds.expires_at > now();

-- name: DisableDevicePushToken :execrows
UPDATE device_push_tokens
SET enabled = false,
    updated_at = $3
WHERE device_session_id = $1 AND push_token = $2 AND enabled = true;

-- API tokens
-- name: CreateAPIToken :one
INSERT INTO api_tokens (id, user_id, name, token_hash)
VALUES ($1, $2, $3, $4)
RETURNING id, user_id, name, token_hash, created_at, revoked_at;

-- name: GetAPITokenByHash :one
SELECT t.id, t.user_id, t.name, t.token_hash, t.created_at, t.revoked_at, u.username, u.role
FROM api_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.token_hash = $1 AND t.revoked_at IS NULL;

-- name: ListAPITokensByUser :many
SELECT id, user_id, name, token_hash, created_at, revoked_at
FROM api_tokens
WHERE user_id = $1 AND revoked_at IS NULL
ORDER BY created_at DESC;

-- name: RevokeAPIToken :execrows
UPDATE api_tokens
SET revoked_at = $3
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- Audit events
-- name: InsertAuditEvent :one
INSERT INTO audit_events (actor, action, target, detail)
VALUES ($1, $2, $3, $4)
RETURNING id, actor, action, target, detail, created_at;

-- name: ListAuditEvents :many
SELECT id, actor, action, target, detail, created_at
FROM audit_events
ORDER BY created_at DESC, id DESC
LIMIT $1 OFFSET $2;
