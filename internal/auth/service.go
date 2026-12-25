package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
)

const (
	// APITokenPrefix marks bearer tokens used by MCP clients and automation scripts.
	APITokenPrefix = "oat_"
	// RefreshTokenPrefix marks opaque rotating device refresh tokens.
	RefreshTokenPrefix = "oar_"
	jwtTypeDevice      = "device_access"
	minPasswordLength  = 8
)

// Config configures token lifetimes, rate limits, and signing secrets.
type Config struct {
	JWTSecret        []byte
	WebSessionTTL    time.Duration
	AccessTokenTTL   time.Duration
	RefreshTokenTTL  time.Duration
	LoginMaxAttempts int
	LoginWindow      time.Duration
	Now              func() time.Time
}

const (
	authCacheTTL        = 10 * time.Second
	authCacheMaxEntries = 1024
)

type cachedWebSession struct {
	principal domain.Principal
	csrfToken string
	expiresAt time.Time
	cachedAt  time.Time
}

type cachedDeviceSession struct {
	rec      DeviceSessionRecord
	cachedAt time.Time
}

type cachedAPIToken struct {
	principal domain.Principal
	tokenID   uuid.UUID
	cachedAt  time.Time
}

// Service implements dual-track authentication:
//   - Web cookie sessions with CSRF tokens
//   - Mobile/PWA device sessions with HS256 access JWT + rotating refresh token
//   - API tokens for MCP and automation scripts
type Service struct {
	repo Repository
	cfg  Config

	cacheMu     sync.RWMutex
	webCache    map[string]cachedWebSession
	deviceCache map[uuid.UUID]cachedDeviceSession
	apiCache    map[string]cachedAPIToken
}

// WebLoginResult contains the newly minted browser session credentials.
type WebLoginResult struct {
	User         domain.User
	SessionToken string
	CSRFToken    string
	ExpiresAt    time.Time
}

// DeviceTokensResult contains the newly minted or rotated mobile/PWA device credentials.
type DeviceTokensResult struct {
	User             domain.User
	DeviceSessionID  string
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

// APITokenCreated contains a newly created API token and its one-time plaintext value.
type APITokenCreated struct {
	Token     domain.APIToken
	Plaintext string
}

type accessClaims struct {
	SessionID string `json:"sid"`
	TokenType string `json:"typ"`
	jwt.RegisteredClaims
}

// NewService constructs a Service after normalizing default configuration values.
func NewService(repo Repository, cfg Config) (*Service, error) {
	if repo == nil {
		return nil, errors.New("auth repository is required")
	}
	if len(cfg.JWTSecret) < 16 {
		return nil, errors.New("JWT secret must be at least 16 bytes")
	}
	if cfg.WebSessionTTL <= 0 {
		cfg.WebSessionTTL = 7 * 24 * time.Hour
	}
	if cfg.AccessTokenTTL <= 0 {
		// Every request still checks device_sessions.revoked_at in DB, so logout/revoke is instant.
		cfg.AccessTokenTTL = 365 * 24 * time.Hour
	}
	if cfg.RefreshTokenTTL <= 0 {
		// Long-lived sliding device session (100 years) — stays signed in until explicitly revoked.
		cfg.RefreshTokenTTL = 100 * 365 * 24 * time.Hour
	}
	if cfg.LoginMaxAttempts <= 0 {
		cfg.LoginMaxAttempts = 10
	}
	if cfg.LoginWindow <= 0 {
		cfg.LoginWindow = 15 * time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	secretCopy := make([]byte, len(cfg.JWTSecret))
	copy(secretCopy, cfg.JWTSecret)
	cfg.JWTSecret = secretCopy
	return &Service{
		repo:        repo,
		cfg:         cfg,
		webCache:    make(map[string]cachedWebSession),
		deviceCache: make(map[uuid.UUID]cachedDeviceSession),
		apiCache:    make(map[string]cachedAPIToken),
	}, nil
}

// CreateAdmin creates a new administrator user with an Argon2id password hash.
func (s *Service) CreateAdmin(ctx context.Context, username, password string) (domain.User, error) {
	return s.CreateUser(ctx, username, password, domain.RoleAdmin)
}

// CreateViewer creates a new strictly read-only viewer user (e.g. App Store / TestFlight review).
func (s *Service) CreateViewer(ctx context.Context, username, password string) (domain.User, error) {
	return s.CreateUser(ctx, username, password, domain.RoleViewer)
}

// CreateUser creates a new user with the specified RBAC role and Argon2id password hash.
func (s *Service) CreateUser(ctx context.Context, username, password string, role domain.UserRole) (domain.User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return domain.User{}, domain.NewError(domain.ErrValidation, "username is required")
	}
	if !role.Valid() {
		return domain.User{}, domain.NewError(domain.ErrValidation, "role must be admin or viewer")
	}
	if len(password) < minPasswordLength {
		return domain.User{}, domain.NewError(domain.ErrValidation, fmt.Sprintf("password must be at least %d characters", minPasswordLength))
	}

	hash, err := vault.HashPassword(password)
	if err != nil {
		return domain.User{}, domain.WrapError(domain.ErrInternal, "failed to hash password", err)
	}
	rec, err := s.repo.CreateUser(ctx, uuid.New(), username, hash, role)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.User{}, domain.NewError(domain.ErrConflict, "username already exists")
		}
		if domain.IsCode(err, domain.ErrConflict) {
			return domain.User{}, err
		}
		return domain.User{}, domain.WrapError(domain.ErrInternal, "failed to create user", err)
	}
	return domain.User{
		ID:        rec.ID.String(),
		Username:  rec.Username,
		Role:      rec.Role.Normalize(),
		CreatedAt: rec.CreatedAt,
	}, nil
}

// DeleteUser removes a user account (cascading sessions/tokens) and clears auth caches.
func (s *Service) DeleteUser(ctx context.Context, username string) (bool, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return false, domain.NewError(domain.ErrValidation, "username is required")
	}
	rows, err := s.repo.DeleteUserByUsername(ctx, username)
	if err != nil {
		return false, domain.WrapError(domain.ErrInternal, "failed to delete user", err)
	}
	s.cacheMu.Lock()
	clear(s.webCache)
	clear(s.deviceCache)
	clear(s.apiCache)
	s.cacheMu.Unlock()
	return rows > 0, nil
}

// WebLogin authenticates a browser user with login rate-limiting and constant-work unknown-user handling.
func (s *Service) WebLogin(ctx context.Context, sourceIP, username, password string) (WebLoginResult, error) {
	user, err := s.verifyCredentials(ctx, sourceIP, username, password)
	if err != nil {
		return WebLoginResult{}, err
	}

	sessionToken, err := vault.GenerateToken("", 32)
	if err != nil {
		return WebLoginResult{}, domain.WrapError(domain.ErrInternal, "failed to generate session token", err)
	}
	csrfToken, err := vault.GenerateToken("", 32)
	if err != nil {
		return WebLoginResult{}, domain.WrapError(domain.ErrInternal, "failed to generate csrf token", err)
	}
	expiresAt := s.cfg.Now().Add(s.cfg.WebSessionTTL)

	if err := s.repo.CreateWebSession(ctx, vault.HashToken(sessionToken), user.ID, csrfToken, expiresAt); err != nil {
		return WebLoginResult{}, domain.WrapError(domain.ErrInternal, "failed to create web session", err)
	}
	_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
		Actor:  user.Username,
		Action: "auth.web_login",
		Target: user.ID.String(),
		Detail: map[string]any{"source_ip": sourceIP},
	})

	return WebLoginResult{
		User: domain.User{
			ID:        user.ID.String(),
			Username:  user.Username,
			Role:      user.Role.Normalize(),
			CreatedAt: user.CreatedAt,
		},
		SessionToken: sessionToken,
		CSRFToken:    csrfToken,
		ExpiresAt:    expiresAt,
	}, nil
}

// AuthenticateWeb resolves a raw browser session cookie token to its Principal and expected CSRF token.
func (s *Service) AuthenticateWeb(ctx context.Context, rawSessionToken string) (domain.Principal, string, error) {
	if rawSessionToken == "" {
		return domain.Principal{}, "", domain.NewError(domain.ErrUnauthorized, "missing session")
	}
	hash := vault.HashToken(rawSessionToken)
	now := s.cfg.Now()

	s.cacheMu.RLock()
	if ce, ok := s.webCache[hash]; ok && now.Sub(ce.cachedAt) < authCacheTTL && ce.expiresAt.After(now) {
		s.cacheMu.RUnlock()
		return ce.principal, ce.csrfToken, nil
	}
	s.cacheMu.RUnlock()

	rec, err := s.repo.GetWebSessionByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrRecordNotFound) {
			return domain.Principal{}, "", domain.NewError(domain.ErrUnauthorized, "invalid or expired session")
		}
		return domain.Principal{}, "", domain.WrapError(domain.ErrInternal, "failed to look up session", err)
	}
	if !rec.ExpiresAt.After(now) {
		return domain.Principal{}, "", domain.NewError(domain.ErrUnauthorized, "session expired")
	}
	p := domain.Principal{
		UserID:   rec.UserID.String(),
		Username: rec.Username,
		Role:     rec.Role.Normalize(),
		Kind:     domain.AuthKindWeb,
	}
	s.cacheMu.Lock()
	if len(s.webCache) >= authCacheMaxEntries {
		clear(s.webCache)
	}
	s.webCache[hash] = cachedWebSession{
		principal: p,
		csrfToken: rec.CSRFToken,
		expiresAt: rec.ExpiresAt,
		cachedAt:  now,
	}
	s.cacheMu.Unlock()
	return p, rec.CSRFToken, nil
}

// WebLogout deletes the browser session associated with rawSessionToken.
func (s *Service) WebLogout(ctx context.Context, rawSessionToken string) error {
	if rawSessionToken == "" {
		return nil
	}
	hash := vault.HashToken(rawSessionToken)
	s.cacheMu.Lock()
	delete(s.webCache, hash)
	s.cacheMu.Unlock()
	if err := s.repo.DeleteWebSession(ctx, hash); err != nil {
		return domain.WrapError(domain.ErrInternal, "failed to delete web session", err)
	}
	return nil
}

// DeviceLogin creates a device session and returns an access JWT plus a rotating refresh token.
func (s *Service) DeviceLogin(ctx context.Context, sourceIP, username, password, deviceName string, platform domain.DevicePlatform) (DeviceTokensResult, error) {
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		return DeviceTokensResult{}, domain.NewError(domain.ErrValidation, "device_name is required")
	}
	if !platform.Valid() {
		return DeviceTokensResult{}, domain.NewError(domain.ErrValidation, "platform must be ios, android, or pwa")
	}

	user, err := s.verifyCredentials(ctx, sourceIP, username, password)
	if err != nil {
		return DeviceTokensResult{}, err
	}

	refreshToken, err := vault.GenerateToken(RefreshTokenPrefix, 32)
	if err != nil {
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to generate refresh token", err)
	}

	now := s.cfg.Now()
	sessionID := uuid.New()
	refreshExpires := now.Add(s.cfg.RefreshTokenTTL)

	err = s.repo.CreateDeviceSession(ctx, DeviceSessionRecord{
		ID:               sessionID,
		UserID:           user.ID,
		Username:         user.Username,
		Role:             user.Role.Normalize(),
		DeviceName:       deviceName,
		Platform:         platform,
		RefreshTokenHash: vault.HashToken(refreshToken),
		LastSeenAt:       now,
		ExpiresAt:        refreshExpires,
		CreatedAt:        now,
	})
	if err != nil {
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to create device session", err)
	}

	accessToken, accessExpires, err := s.signAccessToken(user.ID, sessionID, now)
	if err != nil {
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to sign access token", err)
	}

	_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
		Actor:  user.Username,
		Action: "auth.device_login",
		Target: sessionID.String(),
		Detail: map[string]any{"device_name": deviceName, "platform": string(platform), "source_ip": sourceIP},
	})

	return DeviceTokensResult{
		User: domain.User{
			ID:        user.ID.String(),
			Username:  user.Username,
			Role:      user.Role.Normalize(),
			CreatedAt: user.CreatedAt,
		},
		DeviceSessionID:  sessionID.String(),
		AccessToken:      accessToken,
		AccessExpiresAt:  accessExpires,
		RefreshToken:     refreshToken,
		RefreshExpiresAt: refreshExpires,
	}, nil
}

// DeviceRefresh atomically rotates a device refresh token and returns a new access/refresh pair.
// If a concurrent replay or reuse is detected (0 rows updated), the session is revoked immediately.
func (s *Service) DeviceRefresh(ctx context.Context, rawRefreshToken string) (DeviceTokensResult, error) {
	if rawRefreshToken == "" {
		return DeviceTokensResult{}, domain.NewError(domain.ErrUnauthorized, "missing refresh token")
	}

	oldHash := vault.HashToken(rawRefreshToken)
	now := s.cfg.Now()
	rec, err := s.repo.GetDeviceSessionByRefreshHash(ctx, oldHash)
	if err != nil {
		if errors.Is(err, ErrRecordNotFound) {
			if prev, prevErr := s.repo.GetDeviceSessionByPrevRefreshHash(ctx, oldHash); prevErr == nil {
				_, _ = s.repo.RevokeDeviceSessionByID(ctx, prev.ID, now)
				s.cacheMu.Lock()
				delete(s.deviceCache, prev.ID)
				s.cacheMu.Unlock()
				_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
					Actor:  prev.Username,
					Action: "auth.refresh_reuse",
					Target: prev.ID.String(),
				})
				return DeviceTokensResult{}, domain.NewError(domain.ErrRefreshReuse, "refresh token reuse detected; session revoked")
			}
			return DeviceTokensResult{}, domain.NewError(domain.ErrUnauthorized, "invalid refresh token")
		}
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to look up device session", err)
	}

	if rec.RevokedAt != nil {
		return DeviceTokensResult{}, domain.NewError(domain.ErrTokenRevoked, "device session has been revoked")
	}
	if !rec.ExpiresAt.After(now) {
		return DeviceTokensResult{}, domain.NewError(domain.ErrTokenExpired, "refresh token expired")
	}

	newRefresh, err := vault.GenerateToken(RefreshTokenPrefix, 32)
	if err != nil {
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to generate refresh token", err)
	}
	newHash := vault.HashToken(newRefresh)
	newExpires := now.Add(s.cfg.RefreshTokenTTL)

	rows, err := s.repo.RotateDeviceSession(ctx, rec.ID, oldHash, newHash, now, newExpires)
	if err != nil {
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to rotate device session", err)
	}
	if rows == 0 {
		// Concurrent reuse detected: revoke the session immediately.
		_, _ = s.repo.RevokeDeviceSessionByID(ctx, rec.ID, now)
		s.cacheMu.Lock()
		delete(s.deviceCache, rec.ID)
		s.cacheMu.Unlock()
		_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
			Actor:  rec.Username,
			Action: "auth.refresh_reuse",
			Target: rec.ID.String(),
		})
		return DeviceTokensResult{}, domain.NewError(domain.ErrRefreshReuse, "refresh token reuse detected; session revoked")
	}

	accessToken, accessExpires, err := s.signAccessToken(rec.UserID, rec.ID, now)
	if err != nil {
		return DeviceTokensResult{}, domain.WrapError(domain.ErrInternal, "failed to sign access token", err)
	}

	return DeviceTokensResult{
		User: domain.User{
			ID:       rec.UserID.String(),
			Username: rec.Username,
			Role:     rec.Role.Normalize(),
		},
		DeviceSessionID:  rec.ID.String(),
		AccessToken:      accessToken,
		AccessExpiresAt:  accessExpires,
		RefreshToken:     newRefresh,
		RefreshExpiresAt: newExpires,
	}, nil
}

// AuthenticateAccessToken verifies an HS256 device access JWT and ensures its device session is still active.
func (s *Service) AuthenticateAccessToken(ctx context.Context, tokenString string) (domain.Principal, error) {
	if tokenString == "" {
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "missing access token")
	}
	claims := &accessClaims{}
	parsed, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(t *jwt.Token) (any, error) {
			if t.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return s.cfg.JWTSecret, nil
		},
		jwt.WithTimeFunc(s.cfg.Now),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	)
	if err != nil || !parsed.Valid {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return domain.Principal{}, domain.NewError(domain.ErrTokenExpired, "access token expired")
		}
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "invalid access token")
	}
	if claims.TokenType != jwtTypeDevice {
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "invalid token type")
	}

	sessionID, err := uuid.Parse(claims.SessionID)
	if err != nil {
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "invalid device session id")
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "invalid token subject")
	}

	now := s.cfg.Now()
	s.cacheMu.RLock()
	ce, ok := s.deviceCache[sessionID]
	s.cacheMu.RUnlock()
	var rec DeviceSessionRecord
	if ok && now.Sub(ce.cachedAt) < authCacheTTL {
		rec = ce.rec
	} else {
		var err error
		rec, err = s.repo.GetDeviceSessionByID(ctx, sessionID)
		if err != nil {
			if errors.Is(err, ErrRecordNotFound) {
				return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "device session not found")
			}
			return domain.Principal{}, domain.WrapError(domain.ErrInternal, "failed to verify device session", err)
		}
		if rec.RevokedAt == nil && rec.ExpiresAt.After(now) {
			s.cacheMu.Lock()
			if len(s.deviceCache) >= authCacheMaxEntries {
				clear(s.deviceCache)
			}
			s.deviceCache[sessionID] = cachedDeviceSession{rec: rec, cachedAt: now}
			s.cacheMu.Unlock()
		}
	}
	if rec.UserID != userID {
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "session owner mismatch")
	}
	if rec.RevokedAt != nil {
		return domain.Principal{}, domain.NewError(domain.ErrTokenRevoked, "device session revoked")
	}
	if !rec.ExpiresAt.After(now) {
		return domain.Principal{}, domain.NewError(domain.ErrTokenExpired, "device session expired")
	}

	return domain.Principal{
		UserID:          rec.UserID.String(),
		Username:        rec.Username,
		Role:            rec.Role.Normalize(),
		Kind:            domain.AuthKindDevice,
		DeviceSessionID: rec.ID.String(),
	}, nil
}

// ListDevices lists all active (non-revoked, non-expired) device sessions for userID.
func (s *Service) ListDevices(ctx context.Context, userID string) ([]domain.DeviceSession, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	recs, err := s.repo.ListActiveDeviceSessionsByUser(ctx, uid)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "failed to list devices", err)
	}
	out := make([]domain.DeviceSession, 0, len(recs))
	for _, r := range recs {
		out = append(out, domain.DeviceSession{
			ID:         r.ID.String(),
			UserID:     r.UserID.String(),
			DeviceName: r.DeviceName,
			Platform:   r.Platform,
			LastSeenAt: r.LastSeenAt,
			ExpiresAt:  r.ExpiresAt,
			RevokedAt:  r.RevokedAt,
			CreatedAt:  r.CreatedAt,
		})
	}
	return out, nil
}

// RevokeDevice revokes a single device session owned by userID.
// Returns ErrNotFound without writing an audit event if the device does not exist or is already revoked.
func (s *Service) RevokeDevice(ctx context.Context, userID, deviceID, actorName string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "invalid user id")
	}
	did, err := uuid.Parse(deviceID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "device session not found")
	}
	rows, err := s.repo.RevokeDeviceSession(ctx, did, uid, s.cfg.Now())
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "failed to revoke device session", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "device session not found")
	}
	s.cacheMu.Lock()
	delete(s.deviceCache, did)
	s.cacheMu.Unlock()
	_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
		Actor:  actorName,
		Action: "auth.device_revoke",
		Target: did.String(),
	})
	return nil
}

// UpsertPushToken registers or updates the APNs/FCM token bound to the caller's device session.
func (s *Service) UpsertPushToken(ctx context.Context, userID, deviceSessionID string, platform domain.PushPlatform, pushToken string, apnsSandbox bool) error {
	if !platform.Valid() {
		return domain.NewError(domain.ErrValidation, "platform must be ios or android")
	}
	pushToken = strings.TrimSpace(pushToken)
	if pushToken == "" {
		return domain.NewError(domain.ErrValidation, "push_token is required")
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "invalid user id")
	}
	did, err := uuid.Parse(deviceSessionID)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "invalid device session id")
	}
	if err := s.repo.UpsertDevicePushToken(ctx, uuid.New(), did, uid, platform, pushToken, apnsSandbox, s.cfg.Now()); err != nil {
		return domain.WrapError(domain.ErrInternal, "failed to save push token", err)
	}
	return nil
}

// CreateAPIToken mints a new oat_-prefixed bearer token for MCP and automation scripts.
func (s *Service) CreateAPIToken(ctx context.Context, userID, actorName, name string) (APITokenCreated, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return APITokenCreated{}, domain.NewError(domain.ErrValidation, "token name is required")
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return APITokenCreated{}, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	plaintext, err := vault.GenerateToken(APITokenPrefix, 32)
	if err != nil {
		return APITokenCreated{}, domain.WrapError(domain.ErrInternal, "failed to generate api token", err)
	}
	rec, err := s.repo.CreateAPIToken(ctx, uuid.New(), uid, name, vault.HashToken(plaintext))
	if err != nil {
		return APITokenCreated{}, domain.WrapError(domain.ErrInternal, "failed to store api token", err)
	}
	_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
		Actor:  actorName,
		Action: "auth.api_token_create",
		Target: rec.ID.String(),
		Detail: map[string]any{"name": name},
	})
	return APITokenCreated{
		Token: domain.APIToken{
			ID:        rec.ID.String(),
			UserID:    rec.UserID.String(),
			Name:      rec.Name,
			CreatedAt: rec.CreatedAt,
			RevokedAt: rec.RevokedAt,
		},
		Plaintext: plaintext,
	}, nil
}

// ListAPITokens lists all active API tokens owned by userID.
func (s *Service) ListAPITokens(ctx context.Context, userID string) ([]domain.APIToken, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, domain.NewError(domain.ErrValidation, "invalid user id")
	}
	recs, err := s.repo.ListAPITokensByUser(ctx, uid)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "failed to list api tokens", err)
	}
	out := make([]domain.APIToken, 0, len(recs))
	for _, r := range recs {
		out = append(out, domain.APIToken{
			ID:        r.ID.String(),
			UserID:    r.UserID.String(),
			Name:      r.Name,
			CreatedAt: r.CreatedAt,
			RevokedAt: r.RevokedAt,
		})
	}
	return out, nil
}

// RevokeAPIToken revokes an API token owned by userID.
// Returns ErrNotFound without emitting a spurious audit event when the token does not exist or is already revoked.
func (s *Service) RevokeAPIToken(ctx context.Context, userID, actorName, tokenID string) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return domain.NewError(domain.ErrValidation, "invalid user id")
	}
	tid, err := uuid.Parse(tokenID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "api token not found")
	}
	rows, err := s.repo.RevokeAPIToken(ctx, tid, uid, s.cfg.Now())
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "failed to revoke api token", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "api token not found")
	}
	s.cacheMu.Lock()
	for h, ce := range s.apiCache {
		if ce.tokenID == tid {
			delete(s.apiCache, h)
		}
	}
	s.cacheMu.Unlock()
	_ = s.repo.InsertAuditEvent(ctx, AuditEventInput{
		Actor:  actorName,
		Action: "auth.api_token_revoke",
		Target: tid.String(),
	})
	return nil
}

// AuthenticateAPIToken resolves a raw oat_-prefixed bearer token to its Principal.
func (s *Service) AuthenticateAPIToken(ctx context.Context, rawToken string) (domain.Principal, error) {
	if rawToken == "" {
		return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "missing api token")
	}
	hash := vault.HashToken(rawToken)
	now := s.cfg.Now()

	s.cacheMu.RLock()
	if ce, ok := s.apiCache[hash]; ok && now.Sub(ce.cachedAt) < authCacheTTL {
		s.cacheMu.RUnlock()
		return ce.principal, nil
	}
	s.cacheMu.RUnlock()

	rec, err := s.repo.GetAPITokenByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrRecordNotFound) {
			return domain.Principal{}, domain.NewError(domain.ErrUnauthorized, "invalid api token")
		}
		return domain.Principal{}, domain.WrapError(domain.ErrInternal, "failed to verify api token", err)
	}
	p := domain.Principal{
		UserID:     rec.UserID.String(),
		Username:   rec.Username,
		Role:       rec.Role.Normalize(),
		Kind:       domain.AuthKindAPIToken,
		APITokenID: rec.ID.String(),
	}
	s.cacheMu.Lock()
	if len(s.apiCache) >= authCacheMaxEntries {
		clear(s.apiCache)
	}
	s.apiCache[hash] = cachedAPIToken{
		principal: p,
		tokenID:   rec.ID,
		cachedAt:  now,
	}
	s.cacheMu.Unlock()
	return p, nil
}

func (s *Service) verifyCredentials(ctx context.Context, sourceIP, username, password string) (UserRecord, error) {
	username = strings.TrimSpace(username)
	now := s.cfg.Now()
	bucket := vault.HashToken(sourceIP + ":" + strings.ToLower(username))
	ipBucket := vault.HashToken("ip:" + sourceIP)
	ipMaxAttempts := s.cfg.LoginMaxAttempts * 3

	attempts := 0
	windowStart := now
	lim, err := s.repo.GetLoginLimit(ctx, bucket)
	if err == nil {
		if now.Sub(lim.WindowStart) < s.cfg.LoginWindow {
			if lim.Attempts >= s.cfg.LoginMaxAttempts {
				return UserRecord{}, domain.NewError(domain.ErrRateLimited, "too many login attempts; please try again later")
			}
			attempts = lim.Attempts
			windowStart = lim.WindowStart
		}
	} else if !errors.Is(err, ErrRecordNotFound) {
		return UserRecord{}, domain.WrapError(domain.ErrInternal, "failed to check login rate limit", err)
	}

	ipAttempts := 0
	ipWindowStart := now
	ipLim, err := s.repo.GetLoginLimit(ctx, ipBucket)
	if err == nil {
		if now.Sub(ipLim.WindowStart) < s.cfg.LoginWindow {
			if ipLim.Attempts >= ipMaxAttempts {
				return UserRecord{}, domain.NewError(domain.ErrRateLimited, "too many login attempts; please try again later")
			}
			ipAttempts = ipLim.Attempts
			ipWindowStart = ipLim.WindowStart
		}
	} else if !errors.Is(err, ErrRecordNotFound) {
		return UserRecord{}, domain.WrapError(domain.ErrInternal, "failed to check login rate limit", err)
	}

	user, err := s.repo.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, ErrRecordNotFound) {
			vault.DummyVerify(password)
			_ = s.repo.UpsertLoginLimit(ctx, bucket, attempts+1, windowStart)
			_ = s.repo.UpsertLoginLimit(ctx, ipBucket, ipAttempts+1, ipWindowStart)
			return UserRecord{}, domain.NewError(domain.ErrInvalidCredentials, "invalid username or password")
		}
		return UserRecord{}, domain.WrapError(domain.ErrInternal, "failed to load user", err)
	}

	ok, err := vault.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		_ = s.repo.UpsertLoginLimit(ctx, bucket, attempts+1, windowStart)
		_ = s.repo.UpsertLoginLimit(ctx, ipBucket, ipAttempts+1, ipWindowStart)
		return UserRecord{}, domain.NewError(domain.ErrInvalidCredentials, "invalid username or password")
	}

	_ = s.repo.ResetLoginLimit(ctx, bucket)
	return user, nil
}

func (s *Service) signAccessToken(userID, sessionID uuid.UUID, now time.Time) (string, time.Time, error) {
	expires := now.Add(s.cfg.AccessTokenTTL)
	claims := accessClaims{
		SessionID: sessionID.String(),
		TokenType: jwtTypeDevice,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(s.cfg.JWTSecret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, expires, nil
}
