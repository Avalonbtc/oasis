package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/store/db"
)

// ErrNotFound indicates a missing schedule row.
var ErrNotFound = errors.New("schedule not found")

// Record mirrors a persisted schedules row.
type Record struct {
	ID               uuid.UUID
	FarmID           uuid.UUID
	Name             string
	Enabled          bool
	CronExpr         string
	ActionKind       string
	Action           json.RawMessage
	TargetMachineIDs []uuid.UUID
	LastRunAt        *time.Time
	LastJobID        *uuid.UUID
	LastStatus       *string
	LastError        *string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Repository defines storage operations for schedules.
type Repository interface {
	ListSchedules(ctx context.Context, farmID *uuid.UUID) ([]Record, error)
	ListEnabledSchedules(ctx context.Context) ([]Record, error)
	GetScheduleByID(ctx context.Context, id uuid.UUID) (Record, error)
	CreateSchedule(ctx context.Context, r Record) (Record, error)
	UpdateSchedule(ctx context.Context, r Record) (Record, error)
	RecordScheduleRun(ctx context.Context, id uuid.UUID, at time.Time, jobID *uuid.UUID, status, errMsg *string) error
	DeleteSchedule(ctx context.Context, id uuid.UUID) (int64, error)
}

// PGStore adapts sqlc-generated db.Querier to Repository.
type PGStore struct {
	q db.Querier
}

// NewPGStore creates a PostgreSQL-backed schedule Repository.
func NewPGStore(q db.Querier) *PGStore {
	return &PGStore{q: q}
}

func (s *PGStore) ListSchedules(ctx context.Context, farmID *uuid.UUID) ([]Record, error) {
	rows, err := s.q.ListSchedules(ctx, farmID)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRecord(r))
	}
	return out, nil
}

func (s *PGStore) ListEnabledSchedules(ctx context.Context) ([]Record, error) {
	rows, err := s.q.ListEnabledSchedules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRecord(r))
	}
	return out, nil
}

func (s *PGStore) GetScheduleByID(ctx context.Context, id uuid.UUID) (Record, error) {
	r, err := s.q.GetScheduleByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Record{}, ErrNotFound
		}
		return Record{}, err
	}
	return toRecord(r), nil
}

func (s *PGStore) CreateSchedule(ctx context.Context, r Record) (Record, error) {
	targets := r.TargetMachineIDs
	if targets == nil {
		targets = []uuid.UUID{}
	}
	act := r.Action
	if len(act) == 0 {
		act = json.RawMessage(`{}`)
	}
	row, err := s.q.CreateSchedule(ctx, db.CreateScheduleParams{
		ID:               r.ID,
		FarmID:           r.FarmID,
		Name:             r.Name,
		Enabled:          r.Enabled,
		CronExpr:         r.CronExpr,
		ActionKind:       r.ActionKind,
		Action:           act,
		TargetMachineIds: targets,
		CreatedAt:        r.CreatedAt,
	})
	if err != nil {
		return Record{}, err
	}
	return toRecord(row), nil
}

func (s *PGStore) UpdateSchedule(ctx context.Context, r Record) (Record, error) {
	targets := r.TargetMachineIDs
	if targets == nil {
		targets = []uuid.UUID{}
	}
	act := r.Action
	if len(act) == 0 {
		act = json.RawMessage(`{}`)
	}
	row, err := s.q.UpdateSchedule(ctx, db.UpdateScheduleParams{
		ID:               r.ID,
		Name:             r.Name,
		Enabled:          r.Enabled,
		CronExpr:         r.CronExpr,
		ActionKind:       r.ActionKind,
		Action:           act,
		TargetMachineIds: targets,
		UpdatedAt:        r.UpdatedAt,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Record{}, ErrNotFound
		}
		return Record{}, err
	}
	return toRecord(row), nil
}

func (s *PGStore) RecordScheduleRun(ctx context.Context, id uuid.UUID, at time.Time, jobID *uuid.UUID, status, errMsg *string) error {
	return s.q.RecordScheduleRun(ctx, db.RecordScheduleRunParams{
		ID:         id,
		LastRunAt:  &at,
		LastJobID:  jobID,
		LastStatus: status,
		LastError:  errMsg,
	})
}

func (s *PGStore) DeleteSchedule(ctx context.Context, id uuid.UUID) (int64, error) {
	return s.q.DeleteSchedule(ctx, id)
}

func toRecord(r db.Schedule) Record {
	return Record{
		ID:               r.ID,
		FarmID:           r.FarmID,
		Name:             r.Name,
		Enabled:          r.Enabled,
		CronExpr:         r.CronExpr,
		ActionKind:       r.ActionKind,
		Action:           r.Action,
		TargetMachineIDs: r.TargetMachineIds,
		LastRunAt:        r.LastRunAt,
		LastJobID:        r.LastJobID,
		LastStatus:       r.LastStatus,
		LastError:        r.LastError,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}
