package fleet

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/store/db"
	"github.com/oasis-ops/oasis/internal/vault"
)

// FarmView represents a HiveOS-style Farm grouping machines, pricing, timezone, and enrollment hash.
type FarmView struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name"`
	FarmHash            string    `json:"farm_hash"`
	Timezone            string    `json:"timezone"`
	ElectricityPriceKWh float64   `json:"electricity_price_kwh"`
	Currency            string    `json:"currency"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// CreateFarmInput specifies parameters for creating a farm.
type CreateFarmInput struct {
	Name                string  `json:"name"`
	Timezone            string  `json:"timezone,omitempty"`
	ElectricityPriceKWh float64 `json:"electricity_price_kwh,omitempty"`
	Currency            string  `json:"currency,omitempty"`
}

// UpdateFarmInput specifies parameters for updating a farm.
type UpdateFarmInput struct {
	Name                string  `json:"name"`
	Timezone            string  `json:"timezone,omitempty"`
	ElectricityPriceKWh float64 `json:"electricity_price_kwh,omitempty"`
	Currency            string  `json:"currency,omitempty"`
}

// EnrollInput is posted by Ubuntu hosts running the zero-touch /install.sh script.
type EnrollInput struct {
	FarmHash string          `json:"farm_hash"`
	Hostname string          `json:"hostname"`
	Host     string          `json:"host"`
	Arch     string          `json:"arch,omitempty"`
	Hardware json.RawMessage `json:"hardware,omitempty"`
}

// EnrollResult returns the newly minted machine identity and agent token.
type EnrollResult struct {
	MachineID   string `json:"machine_id"`
	MachineName string `json:"machine_name"`
	FarmID      string `json:"farm_id"`
	AgentToken  string `json:"agent_token"`
}

// HiveRepository provides persistence for farms, OC templates, and machine OC/Autofan settings.
type HiveRepository interface {
	ListFarms(ctx context.Context) ([]db.Farm, error)
	GetFarmByID(ctx context.Context, id uuid.UUID) (db.Farm, error)
	GetFarmByHash(ctx context.Context, hash string) (db.Farm, error)
	CreateFarm(ctx context.Context, id uuid.UUID, name, hash, tz string, price float64, currency string, now time.Time) (db.Farm, error)
	UpdateFarm(ctx context.Context, id uuid.UUID, name, tz string, price float64, currency string, now time.Time) (db.Farm, error)
	RotateFarmHash(ctx context.Context, id uuid.UUID, hash string, now time.Time) (db.Farm, error)
	DeleteFarm(ctx context.Context, id uuid.UUID) (int64, error)

	GetMachineByName(ctx context.Context, name string) (MachineRecord, error)
	UpdateMachineOC(ctx context.Context, id uuid.UUID, templateID *uuid.UUID, profile json.RawMessage) (MachineRecord, error)
	UpdateMachineAutofan(ctx context.Context, id uuid.UUID, autofan json.RawMessage) (MachineRecord, error)

	ListOCTemplates(ctx context.Context, farmID *uuid.UUID) ([]db.OcTemplate, error)
	GetOCTemplateByID(ctx context.Context, id uuid.UUID) (db.OcTemplate, error)
	CreateOCTemplate(ctx context.Context, id, farmID uuid.UUID, name, desc string, cfg json.RawMessage, now time.Time) (db.OcTemplate, error)
	UpdateOCTemplate(ctx context.Context, id uuid.UUID, version int, name, desc string, cfg json.RawMessage, now time.Time) (db.OcTemplate, error)
	DeleteOCTemplate(ctx context.Context, id uuid.UUID) (int64, error)
}

func (s *PGStore) ListFarms(ctx context.Context) ([]db.Farm, error) {
	return s.q.ListFarms(ctx)
}

func (s *PGStore) GetFarmByID(ctx context.Context, id uuid.UUID) (db.Farm, error) {
	row, err := s.q.GetFarmByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Farm{}, ErrNotFound
	}
	return row, err
}

func (s *PGStore) GetFarmByHash(ctx context.Context, hash string) (db.Farm, error) {
	row, err := s.q.GetFarmByHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Farm{}, ErrNotFound
	}
	return row, err
}

func (s *PGStore) CreateFarm(ctx context.Context, id uuid.UUID, name, hash, tz string, price float64, currency string, now time.Time) (db.Farm, error) {
	return s.q.CreateFarm(ctx, db.CreateFarmParams{
		ID:                  id,
		Name:                name,
		FarmHash:            hash,
		Timezone:            tz,
		ElectricityPriceKwh: price,
		Currency:            currency,
		CreatedAt:           now,
	})
}

func (s *PGStore) UpdateFarm(ctx context.Context, id uuid.UUID, name, tz string, price float64, currency string, now time.Time) (db.Farm, error) {
	row, err := s.q.UpdateFarm(ctx, db.UpdateFarmParams{
		ID:                  id,
		Name:                name,
		Timezone:            tz,
		ElectricityPriceKwh: price,
		Currency:            currency,
		UpdatedAt:           now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Farm{}, ErrNotFound
	}
	return row, err
}

func (s *PGStore) RotateFarmHash(ctx context.Context, id uuid.UUID, hash string, now time.Time) (db.Farm, error) {
	row, err := s.q.RotateFarmHash(ctx, db.RotateFarmHashParams{
		ID:        id,
		FarmHash:  hash,
		UpdatedAt: now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Farm{}, ErrNotFound
	}
	return row, err
}

func (s *PGStore) DeleteFarm(ctx context.Context, id uuid.UUID) (int64, error) {
	return s.q.DeleteFarm(ctx, id)
}

func (s *Service) hiveRepo() (HiveRepository, error) {
	hr, ok := s.repo.(HiveRepository)
	if !ok {
		return nil, domain.NewError(domain.ErrInternal, "hive repository unavailable")
	}
	return hr, nil
}

func generateRandomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func toFarmView(f db.Farm) FarmView {
	return FarmView{
		ID:                  f.ID.String(),
		Name:                f.Name,
		FarmHash:            f.FarmHash,
		Timezone:            f.Timezone,
		ElectricityPriceKWh: f.ElectricityPriceKwh,
		Currency:            f.Currency,
		CreatedAt:           f.CreatedAt,
		UpdatedAt:           f.UpdatedAt,
	}
}

// ListFarms returns all farms.
func (s *Service) ListFarms(ctx context.Context) ([]FarmView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return nil, err
	}
	rows, err := hr.ListFarms(ctx)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list farms", err)
	}
	out := make([]FarmView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toFarmView(r))
	}
	return out, nil
}

// CreateFarm creates a new farm with a fresh enrollment farm_hash.
func (s *Service) CreateFarm(ctx context.Context, actor string, in CreateFarmInput) (FarmView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return FarmView{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return FarmView{}, domain.NewError(domain.ErrValidation, "farm name is required")
	}
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "CNY"
	}
	price := in.ElectricityPriceKWh
	if price <= 0 {
		price = 0.56
	}
	hash, err := generateRandomHex(32)
	if err != nil {
		return FarmView{}, domain.WrapError(domain.ErrInternal, "generate farm hash", err)
	}
	id := uuid.New()
	row, err := hr.CreateFarm(ctx, id, name, hash, tz, price, currency, s.now())
	if err != nil {
		return FarmView{}, mapDBError(err, "farm name already exists")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "farm.create", id.String(), map[string]any{"name": name})
	return toFarmView(row), nil
}

// UpdateFarm updates farm metadata.
func (s *Service) UpdateFarm(ctx context.Context, actor, farmID string, in UpdateFarmInput) (FarmView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return FarmView{}, err
	}
	id, err := uuid.Parse(farmID)
	if err != nil {
		return FarmView{}, domain.NewError(domain.ErrNotFound, "farm not found")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return FarmView{}, domain.NewError(domain.ErrValidation, "farm name is required")
	}
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "CNY"
	}
	price := in.ElectricityPriceKWh
	if price < 0 {
		return FarmView{}, domain.NewError(domain.ErrValidation, "electricity_price_kwh must be >= 0")
	}
	row, err := hr.UpdateFarm(ctx, id, name, tz, price, currency, s.now())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return FarmView{}, domain.NewError(domain.ErrNotFound, "farm not found")
		}
		return FarmView{}, mapDBError(err, "farm name already exists")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "farm.update", id.String(), map[string]any{"name": name})
	return toFarmView(row), nil
}

// RotateFarmHash mints a new random enrollment hash for a farm.
func (s *Service) RotateFarmHash(ctx context.Context, actor, farmID string) (FarmView, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return FarmView{}, err
	}
	id, err := uuid.Parse(farmID)
	if err != nil {
		return FarmView{}, domain.NewError(domain.ErrNotFound, "farm not found")
	}
	hash, err := generateRandomHex(32)
	if err != nil {
		return FarmView{}, domain.WrapError(domain.ErrInternal, "generate farm hash", err)
	}
	row, err := hr.RotateFarmHash(ctx, id, hash, s.now())
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return FarmView{}, domain.NewError(domain.ErrNotFound, "farm not found")
		}
		return FarmView{}, domain.WrapError(domain.ErrInternal, "rotate farm hash", err)
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "farm.rotate_hash", id.String(), nil)
	return toFarmView(row), nil
}

// DeleteFarm removes a non-default farm.
func (s *Service) DeleteFarm(ctx context.Context, actor, farmID string) error {
	hr, err := s.hiveRepo()
	if err != nil {
		return err
	}
	id, err := uuid.Parse(farmID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "farm not found")
	}
	if id == DefaultFarmID {
		return domain.NewError(domain.ErrConflict, "default farm cannot be deleted")
	}
	rows, err := hr.DeleteFarm(ctx, id)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "delete farm", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "farm not found")
	}
	_ = s.repo.InsertAuditEvent(ctx, actor, "farm.delete", id.String(), nil)
	return nil
}

// EnrollAgent authenticates strictly via farm_hash and registers (or re-enrolls) an Ubuntu host without SSH.
func (s *Service) EnrollAgent(ctx context.Context, in EnrollInput) (EnrollResult, error) {
	hr, err := s.hiveRepo()
	if err != nil {
		return EnrollResult{}, err
	}
	hash := strings.TrimSpace(in.FarmHash)
	if hash == "" {
		return EnrollResult{}, domain.NewError(domain.ErrUnauthorized, "farm_hash is required")
	}
	farm, err := hr.GetFarmByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return EnrollResult{}, domain.NewError(domain.ErrUnauthorized, "invalid farm_hash")
		}
		return EnrollResult{}, domain.WrapError(domain.ErrInternal, "lookup farm by hash", err)
	}

	name := strings.TrimSpace(in.Hostname)
	if name == "" {
		return EnrollResult{}, domain.NewError(domain.ErrValidation, "hostname is required")
	}
	host := strings.TrimSpace(in.Host)
	if host == "" {
		host = name
	}

	rawToken, err := generateRandomHex(32)
	if err != nil {
		return EnrollResult{}, domain.WrapError(domain.ErrInternal, "generate agent token", err)
	}
	tokHash := vault.HashToken(rawToken)

	existing, err := hr.GetMachineByName(ctx, name)
	if err == nil {
		if existing.FarmID != nil && *existing.FarmID != farm.ID {
			return EnrollResult{}, domain.NewError(domain.ErrConflict, "machine name already registered in another farm")
		}
		if s.hub != nil && s.hub.IsConnected(existing.ID) {
			return EnrollResult{}, domain.NewError(domain.ErrConflict, "machine is already online; revoke or disconnect before re-enrolling")
		}
		if _, err := s.repo.UpdateMachineAgentToken(ctx, existing.ID, tokHash); err != nil {
			return EnrollResult{}, domain.WrapError(domain.ErrInternal, "rotate enrolled agent token", err)
		}
		_ = s.repo.InsertAuditEvent(ctx, "enroll:"+farm.Name, "machine.reenroll", existing.ID.String(), map[string]any{
			"name": name, "host": host, "arch": in.Arch, "farm_id": farm.ID.String(),
		})
		return EnrollResult{
			MachineID:   existing.ID.String(),
			MachineName: existing.Name,
			FarmID:      farm.ID.String(),
			AgentToken:  rawToken,
		}, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return EnrollResult{}, domain.WrapError(domain.ErrInternal, "lookup machine by name", err)
	}

	id := uuid.New()
	farmID := farm.ID
	_, err = s.repo.CreateMachine(ctx, MachineRecord{
		ID:             id,
		FarmID:         &farmID,
		Name:           name,
		Host:           host,
		Port:           22,
		Username:       "root",
		HostKey:        "enrolled-via-farm-hash",
		GroupName:      farm.Name,
		Tags:           []string{"ubuntu", "enrolled"},
		Policy:         json.RawMessage(`{}`),
		AgentTokenHash: &tokHash,
	}, s.now())
	if err != nil {
		return EnrollResult{}, mapDBError(err, "machine name already exists")
	}
	_ = s.repo.InsertAuditEvent(ctx, "enroll:"+farm.Name, "machine.enroll", id.String(), map[string]any{
		"name": name, "host": host, "arch": in.Arch, "farm_id": farm.ID.String(),
	})
	return EnrollResult{
		MachineID:   id.String(),
		MachineName: name,
		FarmID:      farm.ID.String(),
		AgentToken:  rawToken,
	}, nil
}
