package auth

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/store/db"
)

// ErrRecordNotFound is returned by Repository lookup methods when a row does not exist.
var ErrRecordNotFound = errors.New("record not found")

// UserRecord stores a user along with their Argon2id password hash and RBAC role.
type UserRecord struct {
	ID           uuid.UUID
	Username     string
	PasswordHash string
	Role         domain.UserRole
	CreatedAt    time.Time
}

// LoginLimitRecord tracks failed login attempts within a fixed window.
type LoginLimitRecord struct {
	Bucket      string
	Attempts    int
	WindowStart time.Time
}

// WebSessionRecord stores a server-side browser session with its username and role joined.
type WebSessionRecord struct {
	TokenHash string
	UserID    uuid.UUID
	Username  string
	Role      domain.UserRole
	CSRFToken string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// DeviceSessionRecord stores a mobile/PWA device session with its username and role joined.
type DeviceSessionRecord struct {
	ID                   uuid.UUID
	UserID               uuid.UUID
	Username             string
	Role                 domain.UserRole
	DeviceName           string
	Platform             domain.DevicePlatform
	RefreshTokenHash     string
	PrevRefreshTokenHash *string
	LastSeenAt           time.Time
	ExpiresAt            time.Time
	RevokedAt            *time.Time
	CreatedAt            time.Time
}

// APITokenRecord stores an API token with its owner username and role joined.
type APITokenRecord struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Username  string
	Role      domain.UserRole
	Name      string
	TokenHash string
	CreatedAt time.Time
	RevokedAt *time.Time
}

// AuditEventInput represents an audit log entry to persist.
type AuditEventInput struct {
	Actor  string
	Action string
	Target string
	Detail map[string]any
}

// Repository defines the narrow storage contract required by Service.
type Repository interface {
	CreateUser(ctx context.Context, id uuid.UUID, username, passwordHash string, role domain.UserRole) (UserRecord, error)
	GetUserByUsername(ctx context.Context, username string) (UserRecord, error)
	DeleteUserByUsername(ctx context.Context, username string) (int64, error)

	GetLoginLimit(ctx context.Context, bucket string) (LoginLimitRecord, error)
	UpsertLoginLimit(ctx context.Context, bucket string, attempts int, windowStart time.Time) error
	ResetLoginLimit(ctx context.Context, bucket string) error

	CreateWebSession(ctx context.Context, tokenHash string, userID uuid.UUID, csrfToken string, expiresAt time.Time) error
	GetWebSessionByHash(ctx context.Context, tokenHash string) (WebSessionRecord, error)
	DeleteWebSession(ctx context.Context, tokenHash string) error

	CreateDeviceSession(ctx context.Context, rec DeviceSessionRecord) error
	GetDeviceSessionByID(ctx context.Context, id uuid.UUID) (DeviceSessionRecord, error)
	GetDeviceSessionByRefreshHash(ctx context.Context, refreshHash string) (DeviceSessionRecord, error)
	GetDeviceSessionByPrevRefreshHash(ctx context.Context, prevRefreshHash string) (DeviceSessionRecord, error)
	RotateDeviceSession(ctx context.Context, id uuid.UUID, oldHash, newHash string, now, newExpiresAt time.Time) (int64, error)
	ListActiveDeviceSessionsByUser(ctx context.Context, userID uuid.UUID) ([]DeviceSessionRecord, error)
	RevokeDeviceSession(ctx context.Context, id, userID uuid.UUID, now time.Time) (int64, error)
	RevokeDeviceSessionByID(ctx context.Context, id uuid.UUID, now time.Time) (int64, error)

	UpsertDevicePushToken(ctx context.Context, id, deviceSessionID, userID uuid.UUID, platform domain.PushPlatform, pushToken string, apnsSandbox bool, now time.Time) error

	CreateAPIToken(ctx context.Context, id, userID uuid.UUID, name, tokenHash string) (APITokenRecord, error)
	GetAPITokenByHash(ctx context.Context, tokenHash string) (APITokenRecord, error)
	ListAPITokensByUser(ctx context.Context, userID uuid.UUID) ([]APITokenRecord, error)
	RevokeAPIToken(ctx context.Context, id, userID uuid.UUID, now time.Time) (int64, error)

	InsertAuditEvent(ctx context.Context, ev AuditEventInput) error
}

// PGStore adapts sqlc-generated *db.Queries to the Repository interface.
type PGStore struct {
	q db.Querier
}

// NewPGStore creates a PostgreSQL-backed auth Repository.
func NewPGStore(q db.Querier) *PGStore {
	return &PGStore{q: q}
}

func (s *PGStore) CreateUser(ctx context.Context, id uuid.UUID, username, passwordHash string, role domain.UserRole) (UserRecord, error) {
	role = role.Normalize()
	row, err := s.q.CreateUser(ctx, db.CreateUserParams{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
		Role:         string(role),
	})
	if err != nil {
		return UserRecord{}, err
	}
	return UserRecord{
		ID:           row.ID,
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		Role:         domain.UserRole(row.Role).Normalize(),
		CreatedAt:    row.CreatedAt,
	}, nil
}

func (s *PGStore) DeleteUserByUsername(ctx context.Context, username string) (int64, error) {
	return s.q.DeleteUserByUsername(ctx, username)
}

func (s *PGStore) GetUserByUsername(ctx context.Context, username string) (UserRecord, error) {
	row, err := s.q.GetUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return UserRecord{}, ErrRecordNotFound
		}
		return UserRecord{}, err
	}
	return UserRecord{
		ID:           row.ID,
		Username:     row.Username,
		PasswordHash: row.PasswordHash,
		Role:         domain.UserRole(row.Role).Normalize(),
		CreatedAt:    row.CreatedAt,
	}, nil
}

func (s *PGStore) GetLoginLimit(ctx context.Context, bucket string) (LoginLimitRecord, error) {
	row, err := s.q.GetLoginLimit(ctx, bucket)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LoginLimitRecord{}, ErrRecordNotFound
		}
		return LoginLimitRecord{}, err
	}
	return LoginLimitRecord{
		Bucket:      row.Bucket,
		Attempts:    int(row.Attempts),
		WindowStart: row.WindowStart,
	}, nil
}

func (s *PGStore) UpsertLoginLimit(ctx context.Context, bucket string, attempts int, windowStart time.Time) error {
	return s.q.UpsertLoginLimit(ctx, db.UpsertLoginLimitParams{
		Bucket:      bucket,
		Attempts:    int32(attempts),
		WindowStart: windowStart,
	})
}

func (s *PGStore) ResetLoginLimit(ctx context.Context, bucket string) error {
	return s.q.ResetLoginLimit(ctx, bucket)
}

func (s *PGStore) CreateWebSession(ctx context.Context, tokenHash string, userID uuid.UUID, csrfToken string, expiresAt time.Time) error {
	_, err := s.q.CreateWebSession(ctx, db.CreateWebSessionParams{
		TokenHash: tokenHash,
		UserID:    userID,
		CsrfToken: csrfToken,
		ExpiresAt: expiresAt,
	})
	return err
}

func (s *PGStore) GetWebSessionByHash(ctx context.Context, tokenHash string) (WebSessionRecord, error) {
	row, err := s.q.GetWebSessionByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WebSessionRecord{}, ErrRecordNotFound
		}
		return WebSessionRecord{}, err
	}
	return WebSessionRecord{
		TokenHash: row.TokenHash,
		UserID:    row.UserID,
		Username:  row.Username,
		Role:      domain.UserRole(row.Role).Normalize(),
		CSRFToken: row.CsrfToken,
		ExpiresAt: row.ExpiresAt,
		CreatedAt: row.CreatedAt,
	}, nil
}

func (s *PGStore) DeleteWebSession(ctx context.Context, tokenHash string) error {
	return s.q.DeleteWebSession(ctx, tokenHash)
}

func (s *PGStore) CreateDeviceSession(ctx context.Context, rec DeviceSessionRecord) error {
	_, err := s.q.CreateDeviceSession(ctx, db.CreateDeviceSessionParams{
		ID:               rec.ID,
		UserID:           rec.UserID,
		DeviceName:       rec.DeviceName,
		Platform:         string(rec.Platform),
		RefreshTokenHash: rec.RefreshTokenHash,
		LastSeenAt:       rec.LastSeenAt,
		ExpiresAt:        rec.ExpiresAt,
	})
	return err
}

func (s *PGStore) GetDeviceSessionByID(ctx context.Context, id uuid.UUID) (DeviceSessionRecord, error) {
	row, err := s.q.GetDeviceSessionByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeviceSessionRecord{}, ErrRecordNotFound
		}
		return DeviceSessionRecord{}, err
	}
	return DeviceSessionRecord{
		ID:               row.ID,
		UserID:           row.UserID,
		Username:         row.Username,
		Role:             domain.UserRole(row.Role).Normalize(),
		DeviceName:       row.DeviceName,
		Platform:         domain.DevicePlatform(row.Platform),
		RefreshTokenHash: row.RefreshTokenHash,
		LastSeenAt:       row.LastSeenAt,
		ExpiresAt:        row.ExpiresAt,
		RevokedAt:        row.RevokedAt,
		CreatedAt:        row.CreatedAt,
	}, nil
}

func (s *PGStore) GetDeviceSessionByRefreshHash(ctx context.Context, refreshHash string) (DeviceSessionRecord, error) {
	row, err := s.q.GetDeviceSessionByRefreshHash(ctx, refreshHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeviceSessionRecord{}, ErrRecordNotFound
		}
		return DeviceSessionRecord{}, err
	}
	return DeviceSessionRecord{
		ID:               row.ID,
		UserID:           row.UserID,
		Username:         row.Username,
		Role:             domain.UserRole(row.Role).Normalize(),
		DeviceName:       row.DeviceName,
		Platform:         domain.DevicePlatform(row.Platform),
		RefreshTokenHash: row.RefreshTokenHash,
		LastSeenAt:       row.LastSeenAt,
		ExpiresAt:        row.ExpiresAt,
		RevokedAt:        row.RevokedAt,
		CreatedAt:        row.CreatedAt,
	}, nil
}

func (s *PGStore) GetDeviceSessionByPrevRefreshHash(ctx context.Context, prevRefreshHash string) (DeviceSessionRecord, error) {
	row, err := s.q.GetDeviceSessionByPrevRefreshHash(ctx, &prevRefreshHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeviceSessionRecord{}, ErrRecordNotFound
		}
		return DeviceSessionRecord{}, err
	}
	return DeviceSessionRecord{
		ID:               row.ID,
		UserID:           row.UserID,
		Username:         row.Username,
		Role:             domain.UserRole(row.Role).Normalize(),
		DeviceName:       row.DeviceName,
		Platform:         domain.DevicePlatform(row.Platform),
		RefreshTokenHash: row.RefreshTokenHash,
		LastSeenAt:       row.LastSeenAt,
		ExpiresAt:        row.ExpiresAt,
		RevokedAt:        row.RevokedAt,
		CreatedAt:        row.CreatedAt,
	}, nil
}

func (s *PGStore) RotateDeviceSession(ctx context.Context, id uuid.UUID, oldHash, newHash string, now, newExpiresAt time.Time) (int64, error) {
	return s.q.RotateDeviceSession(ctx, db.RotateDeviceSessionParams{
		ID:                 id,
		RefreshTokenHash:   oldHash,
		RefreshTokenHash_2: newHash,
		LastSeenAt:         now,
		ExpiresAt:          newExpiresAt,
	})
}

func (s *PGStore) ListActiveDeviceSessionsByUser(ctx context.Context, userID uuid.UUID) ([]DeviceSessionRecord, error) {
	rows, err := s.q.ListActiveDeviceSessionsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceSessionRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, DeviceSessionRecord{
			ID:               row.ID,
			UserID:           row.UserID,
			DeviceName:       row.DeviceName,
			Platform:         domain.DevicePlatform(row.Platform),
			RefreshTokenHash: row.RefreshTokenHash,
			LastSeenAt:       row.LastSeenAt,
			ExpiresAt:        row.ExpiresAt,
			RevokedAt:        row.RevokedAt,
			CreatedAt:        row.CreatedAt,
		})
	}
	return out, nil
}

func (s *PGStore) RevokeDeviceSession(ctx context.Context, id, userID uuid.UUID, now time.Time) (int64, error) {
	return s.q.RevokeDeviceSession(ctx, db.RevokeDeviceSessionParams{
		ID:        id,
		UserID:    userID,
		RevokedAt: &now,
	})
}

func (s *PGStore) RevokeDeviceSessionByID(ctx context.Context, id uuid.UUID, now time.Time) (int64, error) {
	return s.q.RevokeDeviceSessionByID(ctx, db.RevokeDeviceSessionByIDParams{
		ID:        id,
		RevokedAt: &now,
	})
}

func (s *PGStore) UpsertDevicePushToken(ctx context.Context, id, deviceSessionID, userID uuid.UUID, platform domain.PushPlatform, pushToken string, apnsSandbox bool, now time.Time) error {
	_, err := s.q.UpsertDevicePushToken(ctx, db.UpsertDevicePushTokenParams{
		ID:              id,
		DeviceSessionID: deviceSessionID,
		UserID:          userID,
		Platform:        string(platform),
		PushToken:       pushToken,
		ApnsSandbox:     apnsSandbox,
		UpdatedAt:       now,
	})
	return err
}

func (s *PGStore) CreateAPIToken(ctx context.Context, id, userID uuid.UUID, name, tokenHash string) (APITokenRecord, error) {
	row, err := s.q.CreateAPIToken(ctx, db.CreateAPITokenParams{
		ID:        id,
		UserID:    userID,
		Name:      name,
		TokenHash: tokenHash,
	})
	if err != nil {
		return APITokenRecord{}, err
	}
	return APITokenRecord{
		ID:        row.ID,
		UserID:    row.UserID,
		Name:      row.Name,
		TokenHash: row.TokenHash,
		CreatedAt: row.CreatedAt,
		RevokedAt: row.RevokedAt,
	}, nil
}

func (s *PGStore) GetAPITokenByHash(ctx context.Context, tokenHash string) (APITokenRecord, error) {
	row, err := s.q.GetAPITokenByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return APITokenRecord{}, ErrRecordNotFound
		}
		return APITokenRecord{}, err
	}
	return APITokenRecord{
		ID:        row.ID,
		UserID:    row.UserID,
		Username:  row.Username,
		Role:      domain.UserRole(row.Role).Normalize(),
		Name:      row.Name,
		TokenHash: row.TokenHash,
		CreatedAt: row.CreatedAt,
		RevokedAt: row.RevokedAt,
	}, nil
}

func (s *PGStore) ListAPITokensByUser(ctx context.Context, userID uuid.UUID) ([]APITokenRecord, error) {
	rows, err := s.q.ListAPITokensByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]APITokenRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, APITokenRecord{
			ID:        row.ID,
			UserID:    row.UserID,
			Name:      row.Name,
			TokenHash: row.TokenHash,
			CreatedAt: row.CreatedAt,
			RevokedAt: row.RevokedAt,
		})
	}
	return out, nil
}

func (s *PGStore) RevokeAPIToken(ctx context.Context, id, userID uuid.UUID, now time.Time) (int64, error) {
	return s.q.RevokeAPIToken(ctx, db.RevokeAPITokenParams{
		ID:        id,
		UserID:    userID,
		RevokedAt: &now,
	})
}

func (s *PGStore) InsertAuditEvent(ctx context.Context, ev AuditEventInput) error {
	detail := ev.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = s.q.InsertAuditEvent(ctx, db.InsertAuditEventParams{
		Actor:  ev.Actor,
		Action: ev.Action,
		Target: ev.Target,
		Detail: raw,
	})
	return err
}
