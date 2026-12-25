package domain

import "time"

// UserRole defines RBAC privileges for an Oasis user account.
type UserRole string

const (
	RoleAdmin  UserRole = "admin"
	RoleViewer UserRole = "viewer"
)

// Valid reports whether r is a supported role value.
func (r UserRole) Valid() bool {
	return r == RoleAdmin || r == RoleViewer
}

// IsReadOnly reports whether r grants strictly read-only monitoring access.
func (r UserRole) IsReadOnly() bool {
	return r == RoleViewer
}

// Normalize returns r if valid, defaulting empty legacy records to RoleAdmin.
func (r UserRole) Normalize() UserRole {
	if r == RoleViewer {
		return RoleViewer
	}
	return RoleAdmin
}

// User represents an Oasis user account.
type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Role      UserRole  `json:"role,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// AuthKind identifies which authentication mechanism authenticated the request.
type AuthKind string

const (
	AuthKindWeb      AuthKind = "web"
	AuthKindDevice   AuthKind = "device"
	AuthKindAPIToken AuthKind = "api_token"
)

// Principal describes the authenticated caller on a request.
type Principal struct {
	UserID          string   `json:"user_id"`
	Username        string   `json:"username"`
	Role            UserRole `json:"role,omitempty"`
	Kind            AuthKind `json:"auth_kind"`
	DeviceSessionID string   `json:"device_session_id,omitempty"`
	APITokenID      string   `json:"api_token_id,omitempty"`
}

// DeviceSession represents a mobile/PWA authenticated device session with refresh rotation.
type DeviceSession struct {
	ID         string         `json:"id"`
	UserID     string         `json:"user_id"`
	DeviceName string         `json:"device_name"`
	Platform   DevicePlatform `json:"platform"`
	LastSeenAt time.Time      `json:"last_seen_at"`
	ExpiresAt  time.Time      `json:"expires_at"`
	RevokedAt  *time.Time     `json:"revoked_at,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
}

// PushToken binds an APNs or FCM device token to a device session.
type PushToken struct {
	ID              string       `json:"id"`
	DeviceSessionID string       `json:"device_session_id"`
	UserID          string       `json:"user_id"`
	Platform        PushPlatform `json:"platform"`
	PushToken       string       `json:"push_token"`
	APNSSandbox     bool         `json:"apns_sandbox"`
	Enabled         bool         `json:"enabled"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

// APIToken represents metadata for a non-secret MCP/script API token.
type APIToken struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

// AuditEvent records security-relevant actions performed by users or tokens.
type AuditEvent struct {
	ID        int64          `json:"id"`
	Actor     string         `json:"actor"`
	Action    string         `json:"action"`
	Target    string         `json:"target"`
	Detail    map[string]any `json:"detail"`
	CreatedAt time.Time      `json:"created_at"`
}
