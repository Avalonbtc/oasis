package fleet

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/store/db"
)

// ErrNotFound is returned when a machine record does not exist or is soft-deleted.
var ErrNotFound = errors.New("machine not found")

// DefaultFarmID is the seeded default farm UUID created by migration 0002_hive_core.sql.
var DefaultFarmID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// MachineRecord represents a persisted machines row.
type MachineRecord struct {
	ID             uuid.UUID
	FarmID         *uuid.UUID
	Name           string
	Host           string
	Port           int
	Username       string
	HostKey        string
	GroupName      string
	Tags           []string
	IsController   bool
	BMCConfig      json.RawMessage
	Policy         json.RawMessage
	OCTemplateID   *uuid.UUID
	OCProfile      json.RawMessage
	Autofan        json.RawMessage
	AgentTokenHash *string
	SSHSecretEnc   *string
	BMCSecretEnc   *string
	Version        int
	CreatedAt      time.Time
}

// MachineWithStatusRecord combines machine metadata with machine_status fields (never raw secrets).
type MachineWithStatusRecord struct {
	ID                uuid.UUID
	FarmID            *uuid.UUID
	Name              string
	Host              string
	Port              int
	Username          string
	HostKey           string
	GroupName         string
	Tags              []string
	IsController      bool
	BMCConfig         json.RawMessage
	Policy            json.RawMessage
	OCTemplateID      *uuid.UUID
	OCProfile         json.RawMessage
	Autofan           json.RawMessage
	HasAgentToken     bool
	HasSSHSecret      bool
	HasBMCSecret      bool
	Version           int
	CreatedAt         time.Time
	Online            bool
	LastOnlineAt      *time.Time
	OfflineSince      *time.Time
	OfflineReason     string
	LastHeartbeatAt   *time.Time
	AgentVersion      *string
	BootID            *string
	LastEventSeq      int64
	Hardware          json.RawMessage
	System            json.RawMessage
	Mining            json.RawMessage
	Power             json.RawMessage
	Sensors           json.RawMessage
	SensorCount       int
	SystemObservedAt  *time.Time
	MiningObservedAt  *time.Time
	PowerObservedAt   *time.Time
	SensorsObservedAt *time.Time
	LastError         *string
	LastErrorAt       *time.Time
	StatusUpdatedAt   *time.Time
}

// Repository defines the narrow storage contract required by Service.
type Repository interface {
	CreateMachine(ctx context.Context, m MachineRecord, now time.Time) (MachineRecord, error)
	GetMachineByID(ctx context.Context, id uuid.UUID) (MachineRecord, error)
	ListMachinesWithStatus(ctx context.Context) ([]MachineWithStatusRecord, error)
	GetMachineWithStatus(ctx context.Context, id uuid.UUID) (MachineWithStatusRecord, error)
	UpdateMachine(ctx context.Context, m MachineRecord) (MachineRecord, error)
	UpdateMachineAgentToken(ctx context.Context, id uuid.UUID, tokenHash string) (int64, error)
	HasActiveJobTargets(ctx context.Context, machineID uuid.UUID) (bool, error)
	SoftDeleteMachine(ctx context.Context, id uuid.UUID, now time.Time) (int64, error)
	InsertAuditEvent(ctx context.Context, actor, action, target string, detail map[string]any) error
}

// SummaryRepository is an optional extension that fetches a machine status row without TOASTed sensors JSONB.
type SummaryRepository interface {
	GetMachineSummaryWithStatus(ctx context.Context, id uuid.UUID) (MachineWithStatusRecord, error)
}

// TxBeginner abstracts pgxpool.Pool.Begin for atomic multi-statement writes.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PGStore adapts sqlc-generated db.Querier to Repository.
type PGStore struct {
	q  db.Querier
	tx TxBeginner
}

// NewPGStore constructs a PostgreSQL-backed fleet Repository.
func NewPGStore(q db.Querier, tx ...TxBeginner) *PGStore {
	var beginner TxBeginner
	if len(tx) > 0 {
		beginner = tx[0]
	}
	return &PGStore{q: q, tx: beginner}
}

func (s *PGStore) withTx(ctx context.Context, fn func(q db.Querier) error) error {
	base, ok := s.q.(*db.Queries)
	if s.tx == nil || !ok {
		return fn(s.q)
	}
	tx, err := s.tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(base.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) CreateMachine(ctx context.Context, m MachineRecord, now time.Time) (MachineRecord, error) {
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	policy := m.Policy
	if len(policy) == 0 {
		policy = json.RawMessage(`{}`)
	}
	farmID := m.FarmID
	if farmID == nil {
		df := DefaultFarmID
		farmID = &df
	}
	ocProfile := m.OCProfile
	if len(ocProfile) == 0 {
		ocProfile = json.RawMessage(`{}`)
	}
	autofan := m.Autofan
	if len(autofan) == 0 {
		autofan = json.RawMessage(`{}`)
	}
	var row db.Machine
	err := s.withTx(ctx, func(q db.Querier) error {
		var err error
		row, err = q.CreateMachine(ctx, db.CreateMachineParams{
			ID:             m.ID,
			FarmID:         farmID,
			Name:           m.Name,
			Host:           m.Host,
			Port:           int32(m.Port),
			Username:       m.Username,
			HostKey:        m.HostKey,
			GroupName:      m.GroupName,
			Tags:           tags,
			IsController:   m.IsController,
			BmcConfig:      m.BMCConfig,
			Policy:         policy,
			OcTemplateID:   m.OCTemplateID,
			OcProfile:      ocProfile,
			Autofan:        autofan,
			AgentTokenHash: m.AgentTokenHash,
			SshSecretEnc:   m.SSHSecretEnc,
			BmcSecretEnc:   m.BMCSecretEnc,
		})
		if err != nil {
			return err
		}
		return q.InitMachineStatus(ctx, db.InitMachineStatusParams{
			MachineID: row.ID,
			UpdatedAt: now,
		})
	})
	if err != nil {
		return MachineRecord{}, err
	}
	return toMachineRecord(row), nil
}

func (s *PGStore) GetMachineByID(ctx context.Context, id uuid.UUID) (MachineRecord, error) {
	row, err := s.q.GetMachineByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineRecord{}, ErrNotFound
		}
		return MachineRecord{}, err
	}
	return toMachineRecord(row), nil
}

func (s *PGStore) ListMachinesWithStatus(ctx context.Context) ([]MachineWithStatusRecord, error) {
	rows, err := s.q.ListMachinesWithStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MachineWithStatusRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, MachineWithStatusRecord{
			ID:                r.ID,
			FarmID:            r.FarmID,
			Name:              r.Name,
			Host:              r.Host,
			Port:              int(r.Port),
			Username:          r.Username,
			HostKey:           r.HostKey,
			GroupName:         r.GroupName,
			Tags:              r.Tags,
			IsController:      r.IsController,
			BMCConfig:         r.BmcConfig,
			Policy:            r.Policy,
			OCTemplateID:      r.OcTemplateID,
			OCProfile:         r.OcProfile,
			Autofan:           r.Autofan,
			HasAgentToken:     r.HasAgentToken,
			HasSSHSecret:      r.HasSshSecret,
			HasBMCSecret:      r.HasBmcSecret,
			Version:           int(r.Version),
			CreatedAt:         r.CreatedAt,
			Online:            r.Online,
			LastOnlineAt:      r.LastOnlineAt,
			OfflineSince:      r.OfflineSince,
			OfflineReason:     r.OfflineReason,
			LastHeartbeatAt:   r.LastHeartbeatAt,
			AgentVersion:      r.AgentVersion,
			BootID:            r.BootID,
			LastEventSeq:      r.LastEventSeq,
			Hardware:          r.Hardware,
			System:            r.System,
			Mining:            r.Mining,
			Power:             r.Power,
			SensorCount:       int(r.SensorCount),
			SystemObservedAt:  r.SystemObservedAt,
			MiningObservedAt:  r.MiningObservedAt,
			PowerObservedAt:   r.PowerObservedAt,
			SensorsObservedAt: r.SensorsObservedAt,
			LastError:         r.LastError,
			LastErrorAt:       r.LastErrorAt,
			StatusUpdatedAt:   r.StatusUpdatedAt,
		})
	}
	return out, nil
}

func (s *PGStore) GetMachineWithStatus(ctx context.Context, id uuid.UUID) (MachineWithStatusRecord, error) {
	r, err := s.q.GetMachineWithStatus(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineWithStatusRecord{}, ErrNotFound
		}
		return MachineWithStatusRecord{}, err
	}
	return MachineWithStatusRecord{
		ID:                r.ID,
		FarmID:            r.FarmID,
		Name:              r.Name,
		Host:              r.Host,
		Port:              int(r.Port),
		Username:          r.Username,
		HostKey:           r.HostKey,
		GroupName:         r.GroupName,
		Tags:              r.Tags,
		IsController:      r.IsController,
		BMCConfig:         r.BmcConfig,
		Policy:            r.Policy,
		OCTemplateID:      r.OcTemplateID,
		OCProfile:         r.OcProfile,
		Autofan:           r.Autofan,
		HasAgentToken:     r.HasAgentToken,
		HasSSHSecret:      r.HasSshSecret,
		HasBMCSecret:      r.HasBmcSecret,
		Version:           int(r.Version),
		CreatedAt:         r.CreatedAt,
		Online:            r.Online,
		LastOnlineAt:      r.LastOnlineAt,
		OfflineSince:      r.OfflineSince,
		OfflineReason:     r.OfflineReason,
		LastHeartbeatAt:   r.LastHeartbeatAt,
		AgentVersion:      r.AgentVersion,
		BootID:            r.BootID,
		LastEventSeq:      r.LastEventSeq,
		Hardware:          r.Hardware,
		System:            r.System,
		Mining:            r.Mining,
		Power:             r.Power,
		Sensors:           r.Sensors,
		SensorCount:       int(r.SensorCount),
		SystemObservedAt:  r.SystemObservedAt,
		MiningObservedAt:  r.MiningObservedAt,
		PowerObservedAt:   r.PowerObservedAt,
		SensorsObservedAt: r.SensorsObservedAt,
		LastError:         r.LastError,
		LastErrorAt:       r.LastErrorAt,
		StatusUpdatedAt:   r.StatusUpdatedAt,
	}, nil
}

func (s *PGStore) GetMachineSummaryWithStatus(ctx context.Context, id uuid.UUID) (MachineWithStatusRecord, error) {
	r, err := s.q.GetMachineSummaryWithStatus(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineWithStatusRecord{}, ErrNotFound
		}
		return MachineWithStatusRecord{}, err
	}
	return MachineWithStatusRecord{
		ID:                r.ID,
		FarmID:            r.FarmID,
		Name:              r.Name,
		Host:              r.Host,
		Port:              int(r.Port),
		Username:          r.Username,
		HostKey:           r.HostKey,
		GroupName:         r.GroupName,
		Tags:              r.Tags,
		IsController:      r.IsController,
		BMCConfig:         r.BmcConfig,
		Policy:            r.Policy,
		OCTemplateID:      r.OcTemplateID,
		OCProfile:         r.OcProfile,
		Autofan:           r.Autofan,
		HasAgentToken:     r.HasAgentToken,
		HasSSHSecret:      r.HasSshSecret,
		HasBMCSecret:      r.HasBmcSecret,
		Version:           int(r.Version),
		CreatedAt:         r.CreatedAt,
		Online:            r.Online,
		LastOnlineAt:      r.LastOnlineAt,
		OfflineSince:      r.OfflineSince,
		OfflineReason:     r.OfflineReason,
		LastHeartbeatAt:   r.LastHeartbeatAt,
		AgentVersion:      r.AgentVersion,
		BootID:            r.BootID,
		LastEventSeq:      r.LastEventSeq,
		Hardware:          r.Hardware,
		System:            r.System,
		Mining:            r.Mining,
		Power:             r.Power,
		SensorCount:       int(r.SensorCount),
		SystemObservedAt:  r.SystemObservedAt,
		MiningObservedAt:  r.MiningObservedAt,
		PowerObservedAt:   r.PowerObservedAt,
		SensorsObservedAt: r.SensorsObservedAt,
		LastError:         r.LastError,
		LastErrorAt:       r.LastErrorAt,
		StatusUpdatedAt:   r.StatusUpdatedAt,
	}, nil
}

func (s *PGStore) UpdateMachine(ctx context.Context, m MachineRecord) (MachineRecord, error) {
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	policy := m.Policy
	if len(policy) == 0 {
		policy = json.RawMessage(`{}`)
	}
	row, err := s.q.UpdateMachine(ctx, db.UpdateMachineParams{
		ID:           m.ID,
		Version:      int32(m.Version),
		FarmID:       m.FarmID,
		Name:         m.Name,
		Host:         m.Host,
		Port:         int32(m.Port),
		Username:     m.Username,
		HostKey:      m.HostKey,
		GroupName:    m.GroupName,
		Tags:         tags,
		IsController: m.IsController,
		BmcConfig:    m.BMCConfig,
		Policy:       policy,
		SshSecretEnc: m.SSHSecretEnc,
		BmcSecretEnc: m.BMCSecretEnc,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineRecord{}, ErrNotFound
		}
		return MachineRecord{}, err
	}
	return toMachineRecord(row), nil
}

func (s *PGStore) UpdateMachineAgentToken(ctx context.Context, id uuid.UUID, tokenHash string) (int64, error) {
	return s.q.UpdateMachineAgentToken(ctx, db.UpdateMachineAgentTokenParams{
		ID:             id,
		AgentTokenHash: &tokenHash,
	})
}

func (s *PGStore) HasActiveJobTargets(ctx context.Context, machineID uuid.UUID) (bool, error) {
	return s.q.HasActiveJobTargetsForMachine(ctx, machineID)
}

func (s *PGStore) SoftDeleteMachine(ctx context.Context, id uuid.UUID, now time.Time) (int64, error) {
	return s.q.SoftDeleteMachine(ctx, db.SoftDeleteMachineParams{
		ID:        id,
		DeletedAt: &now,
	})
}

func (s *PGStore) InsertAuditEvent(ctx context.Context, actor, action, target string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = s.q.InsertAuditEvent(ctx, db.InsertAuditEventParams{
		Actor:  actor,
		Action: action,
		Target: target,
		Detail: raw,
	})
	return err
}

func (s *PGStore) GetMachineByName(ctx context.Context, name string) (MachineRecord, error) {
	row, err := s.q.GetMachineByName(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineRecord{}, ErrNotFound
		}
		return MachineRecord{}, err
	}
	return toMachineRecord(row), nil
}

func (s *PGStore) UpdateMachineOC(ctx context.Context, id uuid.UUID, templateID *uuid.UUID, profile json.RawMessage) (MachineRecord, error) {
	if len(profile) == 0 {
		profile = json.RawMessage(`{}`)
	}
	row, err := s.q.UpdateMachineOC(ctx, db.UpdateMachineOCParams{
		ID:           id,
		OcTemplateID: templateID,
		OcProfile:    profile,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineRecord{}, ErrNotFound
		}
		return MachineRecord{}, err
	}
	return toMachineRecord(row), nil
}

func (s *PGStore) UpdateMachineAutofan(ctx context.Context, id uuid.UUID, autofan json.RawMessage) (MachineRecord, error) {
	if len(autofan) == 0 {
		autofan = json.RawMessage(`{}`)
	}
	row, err := s.q.UpdateMachineAutofan(ctx, db.UpdateMachineAutofanParams{
		ID:      id,
		Autofan: autofan,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineRecord{}, ErrNotFound
		}
		return MachineRecord{}, err
	}
	return toMachineRecord(row), nil
}

func toMachineRecord(r db.Machine) MachineRecord {
	return MachineRecord{
		ID:             r.ID,
		FarmID:         r.FarmID,
		Name:           r.Name,
		Host:           r.Host,
		Port:           int(r.Port),
		Username:       r.Username,
		HostKey:        r.HostKey,
		GroupName:      r.GroupName,
		Tags:           r.Tags,
		IsController:   r.IsController,
		BMCConfig:      r.BmcConfig,
		Policy:         r.Policy,
		OCTemplateID:   r.OcTemplateID,
		OCProfile:      r.OcProfile,
		Autofan:        r.Autofan,
		AgentTokenHash: r.AgentTokenHash,
		SSHSecretEnc:   r.SshSecretEnc,
		BMCSecretEnc:   r.BmcSecretEnc,
		Version:        int(r.Version),
		CreatedAt:      r.CreatedAt,
	}
}
