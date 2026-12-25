package auth

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
)

type memRepo struct {
	mu             sync.Mutex
	users          map[uuid.UUID]UserRecord
	usersByName    map[string]uuid.UUID
	loginLimits    map[string]LoginLimitRecord
	webSessions    map[string]WebSessionRecord
	deviceSessions map[uuid.UUID]DeviceSessionRecord
	pushTokens     map[uuid.UUID]domain.PushToken
	apiTokens      map[uuid.UUID]APITokenRecord
	audits         []AuditEventInput
}

func newMemRepo() *memRepo {
	return &memRepo{
		users:          make(map[uuid.UUID]UserRecord),
		usersByName:    make(map[string]uuid.UUID),
		loginLimits:    make(map[string]LoginLimitRecord),
		webSessions:    make(map[string]WebSessionRecord),
		deviceSessions: make(map[uuid.UUID]DeviceSessionRecord),
		pushTokens:     make(map[uuid.UUID]domain.PushToken),
		apiTokens:      make(map[uuid.UUID]APITokenRecord),
	}
}

func (m *memRepo) CreateUser(_ context.Context, id uuid.UUID, username, passwordHash string, role domain.UserRole) (UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lower := strings.ToLower(username)
	if _, exists := m.usersByName[lower]; exists {
		return UserRecord{}, domain.NewError(domain.ErrConflict, "username already exists")
	}
	rec := UserRecord{ID: id, Username: username, PasswordHash: passwordHash, Role: role.Normalize(), CreatedAt: time.Now().UTC()}
	m.users[id] = rec
	m.usersByName[lower] = id
	return rec, nil
}

func (m *memRepo) DeleteUserByUsername(_ context.Context, username string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lower := strings.ToLower(username)
	id, ok := m.usersByName[lower]
	if !ok {
		return 0, nil
	}
	delete(m.usersByName, lower)
	delete(m.users, id)
	return 1, nil
}

func (m *memRepo) GetUserByUsername(_ context.Context, username string) (UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.usersByName[strings.ToLower(username)]
	if !ok {
		return UserRecord{}, ErrRecordNotFound
	}
	return m.users[id], nil
}

func (m *memRepo) GetLoginLimit(_ context.Context, bucket string) (LoginLimitRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.loginLimits[bucket]
	if !ok {
		return LoginLimitRecord{}, ErrRecordNotFound
	}
	return rec, nil
}

func (m *memRepo) UpsertLoginLimit(_ context.Context, bucket string, attempts int, windowStart time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loginLimits[bucket] = LoginLimitRecord{Bucket: bucket, Attempts: attempts, WindowStart: windowStart}
	return nil
}

func (m *memRepo) ResetLoginLimit(_ context.Context, bucket string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.loginLimits, bucket)
	return nil
}

func (m *memRepo) CreateWebSession(_ context.Context, tokenHash string, userID uuid.UUID, csrfToken string, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	m.webSessions[tokenHash] = WebSessionRecord{
		TokenHash: tokenHash,
		UserID:    userID,
		Username:  u.Username,
		Role:      u.Role.Normalize(),
		CSRFToken: csrfToken,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
	}
	return nil
}

func (m *memRepo) GetWebSessionByHash(_ context.Context, tokenHash string) (WebSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.webSessions[tokenHash]
	if !ok {
		return WebSessionRecord{}, ErrRecordNotFound
	}
	return rec, nil
}

func (m *memRepo) DeleteWebSession(_ context.Context, tokenHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.webSessions, tokenHash)
	return nil
}

func (m *memRepo) CreateDeviceSession(_ context.Context, rec DeviceSessionRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deviceSessions[rec.ID] = rec
	return nil
}

func (m *memRepo) GetDeviceSessionByID(_ context.Context, id uuid.UUID) (DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok {
		return DeviceSessionRecord{}, ErrRecordNotFound
	}
	return rec, nil
}

func (m *memRepo) GetDeviceSessionByRefreshHash(_ context.Context, refreshHash string) (DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.deviceSessions {
		if rec.RefreshTokenHash == refreshHash {
			return rec, nil
		}
	}
	return DeviceSessionRecord{}, ErrRecordNotFound
}

func (m *memRepo) GetDeviceSessionByPrevRefreshHash(_ context.Context, prevRefreshHash string) (DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.deviceSessions {
		if rec.PrevRefreshTokenHash != nil && *rec.PrevRefreshTokenHash == prevRefreshHash {
			return rec, nil
		}
	}
	return DeviceSessionRecord{}, ErrRecordNotFound
}

func (m *memRepo) RotateDeviceSession(_ context.Context, id uuid.UUID, oldHash, newHash string, now, newExpiresAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok || rec.RefreshTokenHash != oldHash || rec.RevokedAt != nil || !rec.ExpiresAt.After(now) {
		return 0, nil
	}
	prev := oldHash
	rec.PrevRefreshTokenHash = &prev
	rec.RefreshTokenHash = newHash
	rec.LastSeenAt = now
	rec.ExpiresAt = newExpiresAt
	m.deviceSessions[id] = rec
	return 1, nil
}

func (m *memRepo) ListActiveDeviceSessionsByUser(_ context.Context, userID uuid.UUID) ([]DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []DeviceSessionRecord
	for _, rec := range m.deviceSessions {
		if rec.UserID == userID && rec.RevokedAt == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (m *memRepo) RevokeDeviceSession(_ context.Context, id, userID uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok || rec.UserID != userID || rec.RevokedAt != nil {
		return 0, nil
	}
	rec.RevokedAt = &now
	m.deviceSessions[id] = rec
	return 1, nil
}

func (m *memRepo) RevokeDeviceSessionByID(_ context.Context, id uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok || rec.RevokedAt != nil {
		return 0, nil
	}
	rec.RevokedAt = &now
	m.deviceSessions[id] = rec
	return 1, nil
}

func (m *memRepo) UpsertDevicePushToken(_ context.Context, id, deviceSessionID, userID uuid.UUID, platform domain.PushPlatform, pushToken string, apnsSandbox bool, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pushTokens[deviceSessionID] = domain.PushToken{
		ID:              id.String(),
		DeviceSessionID: deviceSessionID.String(),
		UserID:          userID.String(),
		Platform:        platform,
		PushToken:       pushToken,
		APNSSandbox:     apnsSandbox,
		Enabled:         true,
		UpdatedAt:       now,
	}
	return nil
}

func (m *memRepo) CreateAPIToken(_ context.Context, id, userID uuid.UUID, name, tokenHash string) (APITokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	rec := APITokenRecord{ID: id, UserID: userID, Username: u.Username, Role: u.Role.Normalize(), Name: name, TokenHash: tokenHash, CreatedAt: time.Now().UTC()}
	m.apiTokens[id] = rec
	return rec, nil
}

func (m *memRepo) GetAPITokenByHash(_ context.Context, tokenHash string) (APITokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.apiTokens {
		if rec.TokenHash == tokenHash && rec.RevokedAt == nil {
			return rec, nil
		}
	}
	return APITokenRecord{}, ErrRecordNotFound
}

func (m *memRepo) ListAPITokensByUser(_ context.Context, userID uuid.UUID) ([]APITokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []APITokenRecord
	for _, rec := range m.apiTokens {
		if rec.UserID == userID && rec.RevokedAt == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (m *memRepo) RevokeAPIToken(_ context.Context, id, userID uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.apiTokens[id]
	if !ok || rec.UserID != userID || rec.RevokedAt != nil {
		return 0, nil
	}
	rec.RevokedAt = &now
	m.apiTokens[id] = rec
	return 1, nil
}

func (m *memRepo) InsertAuditEvent(_ context.Context, ev AuditEventInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audits = append(m.audits, ev)
	return nil
}

func TestWebLoginRateLimitAndLogout(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	repo := newMemRepo()
	svc, err := NewService(repo, Config{
		JWTSecret:        []byte("0123456789abcdef0123456789abcdef"),
		LoginMaxAttempts: 2,
		LoginWindow:      10 * time.Minute,
		Now:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.CreateAdmin(ctx, "admin", "strong-password-123"); err != nil {
		t.Fatalf("CreateAdmin failed: %v", err)
	}

	// Unknown user still returns ErrInvalidCredentials.
	if _, err := svc.WebLogin(ctx, "1.2.3.4", "nobody", "wrong"); !domain.IsCode(err, domain.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for unknown user, got %v", err)
	}

	// Failed password attempts hit rate limit.
	if _, err := svc.WebLogin(ctx, "1.2.3.4", "admin", "wrong1"); !domain.IsCode(err, domain.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if _, err := svc.WebLogin(ctx, "1.2.3.4", "admin", "wrong2"); !domain.IsCode(err, domain.ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if _, err := svc.WebLogin(ctx, "1.2.3.4", "admin", "strong-password-123"); !domain.IsCode(err, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited, got %v", err)
	}

	// Advance past window -> login succeeds.
	now = now.Add(11 * time.Minute)
	res, err := svc.WebLogin(ctx, "1.2.3.4", "admin", "strong-password-123")
	if err != nil {
		t.Fatalf("WebLogin failed after window reset: %v", err)
	}

	principal, csrf, err := svc.AuthenticateWeb(ctx, res.SessionToken)
	if err != nil {
		t.Fatalf("AuthenticateWeb failed: %v", err)
	}
	if principal.Kind != domain.AuthKindWeb || csrf != res.CSRFToken {
		t.Fatalf("unexpected web principal/csrf: %+v %q", principal, csrf)
	}

	if err := svc.WebLogout(ctx, res.SessionToken); err != nil {
		t.Fatalf("WebLogout failed: %v", err)
	}
	if _, _, err := svc.AuthenticateWeb(ctx, res.SessionToken); !domain.IsCode(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized after logout, got %v", err)
	}
}

func TestDeviceLifecycleRefreshRotationAndRevocation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	repo := newMemRepo()
	svc, err := NewService(repo, Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	user, err := svc.CreateAdmin(ctx, "ops", "very-strong-pass")
	if err != nil {
		t.Fatal(err)
	}

	tok1, err := svc.DeviceLogin(ctx, "10.0.0.1", "ops", "very-strong-pass", "iPhone 16 Pro", domain.DevicePlatformIOS)
	if err != nil {
		t.Fatalf("DeviceLogin failed: %v", err)
	}

	principal, err := svc.AuthenticateAccessToken(ctx, tok1.AccessToken)
	if err != nil || principal.Kind != domain.AuthKindDevice || principal.DeviceSessionID != tok1.DeviceSessionID {
		t.Fatalf("AuthenticateAccessToken failed: %+v %v", principal, err)
	}

	if err := svc.UpsertPushToken(ctx, user.ID, tok1.DeviceSessionID, domain.PushPlatformIOS, "apns-hex-token", false); err != nil {
		t.Fatalf("UpsertPushToken failed: %v", err)
	}

	// Rotate refresh token.
	tok2, err := svc.DeviceRefresh(ctx, tok1.RefreshToken)
	if err != nil {
		t.Fatalf("DeviceRefresh failed: %v", err)
	}
	if tok2.RefreshToken == tok1.RefreshToken {
		t.Fatal("expected refresh token to rotate")
	}

	// Old refresh token is rejected with ErrRefreshReuse and revokes the session.
	if _, err := svc.DeviceRefresh(ctx, tok1.RefreshToken); !domain.IsCode(err, domain.ErrRefreshReuse) {
		t.Fatalf("expected old refresh token to return ErrRefreshReuse, got %v", err)
	}

	// Revoking an already reuse-revoked device returns ErrNotFound.
	if err := svc.RevokeDevice(ctx, user.ID, tok1.DeviceSessionID, user.Username); !domain.IsCode(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after reuse revocation, got %v", err)
	}
	if _, err := svc.AuthenticateAccessToken(ctx, tok2.AccessToken); !domain.IsCode(err, domain.ErrTokenRevoked) {
		t.Fatalf("expected revoked JWT to return ErrTokenRevoked, got %v", err)
	}

	// Revoking non-existent device returns ErrNotFound without adding audit log.
	beforeAudits := len(repo.audits)
	if err := svc.RevokeDevice(ctx, user.ID, uuid.NewString(), user.Username); !domain.IsCode(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if len(repo.audits) != beforeAudits {
		t.Fatalf("expected no audit event on missing device revoke")
	}
}

func TestAPITokenLifecycleAndNoSpuriousAudit(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	svc, err := NewService(repo, Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}

	user, err := svc.CreateAdmin(ctx, "mcpuser", "very-strong-pass")
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc.CreateAPIToken(ctx, user.ID, user.Username, "claude-mcp")
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	if !strings.HasPrefix(created.Plaintext, APITokenPrefix) {
		t.Fatalf("expected %s prefix, got %q", APITokenPrefix, created.Plaintext)
	}

	principal, err := svc.AuthenticateAPIToken(ctx, created.Plaintext)
	if err != nil || principal.Kind != domain.AuthKindAPIToken || principal.APITokenID != created.Token.ID {
		t.Fatalf("AuthenticateAPIToken failed: %+v %v", principal, err)
	}

	list, err := svc.ListAPITokens(ctx, user.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 active token, got %d (err=%v)", len(list), err)
	}

	if err := svc.RevokeAPIToken(ctx, user.ID, user.Username, created.Token.ID); err != nil {
		t.Fatalf("RevokeAPIToken failed: %v", err)
	}
	if _, err := svc.AuthenticateAPIToken(ctx, created.Plaintext); !domain.IsCode(err, domain.ErrUnauthorized) {
		t.Fatalf("expected revoked token to fail auth, got %v", err)
	}

	// Repeating revoke or using unknown ID must return ErrNotFound and write ZERO audit events.
	beforeAudits := len(repo.audits)
	if err := svc.RevokeAPIToken(ctx, user.ID, user.Username, created.Token.ID); !domain.IsCode(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on repeat revoke, got %v", err)
	}
	if err := svc.RevokeAPIToken(ctx, user.ID, user.Username, uuid.NewString()); !domain.IsCode(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on unknown token id, got %v", err)
	}
	if len(repo.audits) != beforeAudits {
		t.Fatalf("expected no spurious audit events, got %d -> %d", beforeAudits, len(repo.audits))
	}
}

func TestDeviceSessionLongLivedUntilRevoked(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	repo := newMemRepo()
	svc, err := NewService(repo, Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	user, err := svc.CreateAdmin(ctx, "longlived", "very-strong-pass")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := svc.DeviceLogin(ctx, "127.0.0.1", "longlived", "very-strong-pass", "iPhone", domain.DevicePlatformIOS)
	if err != nil {
		t.Fatalf("DeviceLogin failed: %v", err)
	}

	// Still valid 180 days later without refresh.
	now = now.Add(180 * 24 * time.Hour)
	if _, err := svc.AuthenticateAccessToken(ctx, tok.AccessToken); err != nil {
		t.Fatalf("expected access token valid after 180d, got %v", err)
	}

	// After > 1 year, access JWT expires but refresh seamlessly slides another 100 years.
	now = now.Add(200 * 24 * time.Hour)
	if _, err := svc.AuthenticateAccessToken(ctx, tok.AccessToken); !domain.IsCode(err, domain.ErrTokenExpired) {
		t.Fatalf("expected access token expired after 380d, got %v", err)
	}
	rotated, err := svc.DeviceRefresh(ctx, tok.RefreshToken)
	if err != nil {
		t.Fatalf("expected long-lived refresh to succeed after 380d, got %v", err)
	}
	if rotated.RefreshExpiresAt.Sub(now) < 99*365*24*time.Hour {
		t.Fatalf("expected sliding refresh expiry ~100y, got %v", rotated.RefreshExpiresAt)
	}

	// Explicit revoke immediately invalidates the session.
	if err := svc.RevokeDevice(ctx, user.ID, rotated.DeviceSessionID, user.Username); err != nil {
		t.Fatalf("RevokeDevice failed: %v", err)
	}
	if _, err := svc.AuthenticateAccessToken(ctx, rotated.AccessToken); !domain.IsCode(err, domain.ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked immediately after logout, got %v", err)
	}
}

func TestRefreshTokenReuseRevokesSession(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	repo := newMemRepo()
	svc, err := NewService(repo, Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateAdmin(ctx, "reuseuser", "very-strong-pass"); err != nil {
		t.Fatal(err)
	}
	initial, err := svc.DeviceLogin(ctx, "127.0.0.1", "reuseuser", "very-strong-pass", "Phone", domain.DevicePlatformIOS)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := svc.DeviceRefresh(ctx, initial.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh failed: %v", err)
	}

	// Non-concurrent replay of the old refresh token must return ErrRefreshReuse and revoke the session.
	if _, err := svc.DeviceRefresh(ctx, initial.RefreshToken); !domain.IsCode(err, domain.ErrRefreshReuse) {
		t.Fatalf("expected ErrRefreshReuse on stale replay, got %v", err)
	}
	if _, err := svc.AuthenticateAccessToken(ctx, rotated.AccessToken); !domain.IsCode(err, domain.ErrTokenRevoked) {
		t.Fatalf("expected rotated access token revoked after reuse detection, got %v", err)
	}
}

func TestLoginPerIPRateLimit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	repo := newMemRepo()
	svc, err := NewService(repo, Config{
		JWTSecret:        []byte("0123456789abcdef0123456789abcdef"),
		LoginMaxAttempts: 2,
		Now:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	// Spraying 6 distinct usernames from the same IP should trip ipMaxAttempts (2*3 = 6).
	for i := 0; i < 6; i++ {
		_, err := svc.WebLogin(ctx, "203.0.113.10", "spray-"+string(rune('a'+i)), "wrong")
		if !domain.IsCode(err, domain.ErrInvalidCredentials) {
			t.Fatalf("attempt %d: expected ErrInvalidCredentials, got %v", i, err)
		}
	}
	if _, err := svc.WebLogin(ctx, "203.0.113.10", "fresh-user", "wrong"); !domain.IsCode(err, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 7th distinct username from same IP, got %v", err)
	}
}
