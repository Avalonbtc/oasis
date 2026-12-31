package jobs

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

// ErrNotFound indicates a missing job or target row.
var ErrNotFound = errors.New("not found")

// JobRecord mirrors the jobs table.
type JobRecord struct {
	ID              uuid.UUID
	ActorID         uuid.UUID
	ActorName       string
	Kind            domain.JobKind
	Action          json.RawMessage
	RequestHash     string
	IdempotencyKey  string
	Status          domain.JobStatus
	Concurrency     int
	Canary          bool
	CancelRequested bool
	CreatedAt       time.Time
	FinishedAt      *time.Time
}

// TargetRecord mirrors the job_targets table.
type TargetRecord struct {
	ID              uuid.UUID
	JobID           uuid.UUID
	MachineID       uuid.UUID
	MachineName     string
	Ordinal         int
	OperationID     uuid.UUID
	Status          domain.TargetStatus
	LeaseID         *uuid.UUID
	LeaseUntil      *time.Time
	Output          string
	OutputTruncated bool
	Result          json.RawMessage
	Error           *string
	StartedAt       *time.Time
	FinishedAt      *time.Time
}

// ExpiredLease identifies a target whose running lease expired and moved to reconciling.
type ExpiredLease struct {
	TargetID    uuid.UUID
	JobID       uuid.UUID
	MachineID   uuid.UUID
	OperationID uuid.UUID
}

// Repository defines the narrow storage contract required by Scheduler.
type Repository interface {
	CreateJobWithTargets(ctx context.Context, job JobRecord, targets []TargetRecord) (JobRecord, error)
	GetJobByID(ctx context.Context, id uuid.UUID) (JobRecord, error)
	GetJobByIdempotencyKey(ctx context.Context, actorID uuid.UUID, key string) (JobRecord, error)
	ListJobs(ctx context.Context, limit, offset int) ([]JobRecord, error)
	ListJobTargetsByJob(ctx context.Context, jobID uuid.UUID) ([]TargetRecord, error)
	GetJobTargetByID(ctx context.Context, targetID uuid.UUID) (TargetRecord, error)
	RequestCancelJob(ctx context.Context, jobID uuid.UUID) (JobRecord, error)
	CancelPendingTargets(ctx context.Context, jobID uuid.UUID, now time.Time) error
	UpdateJobStatus(ctx context.Context, jobID uuid.UUID, status domain.JobStatus, finishedAt *time.Time) error

	ClaimNextQueuedTarget(ctx context.Context, leaseID uuid.UUID, leaseUntil, now time.Time) (TargetRecord, bool, error)
	RenewTargetLease(ctx context.Context, targetID, leaseID uuid.UUID, leaseUntil time.Time) (bool, error)
	FinishJobTarget(ctx context.Context, targetID uuid.UUID, machineID uuid.UUID, status domain.TargetStatus, output string, truncated bool, result json.RawMessage, errMsg *string, finishedAt time.Time) error
	ExpireStaleLeases(ctx context.Context, now time.Time) ([]ExpiredLease, error)
	UnblockCanaryTargets(ctx context.Context, jobID uuid.UUID) (int64, error)
	ReleaseMachineLockByTarget(ctx context.Context, targetID uuid.UUID) error
}

// TxBeginner abstracts pgxpool.Pool.Begin so multi-step store operations execute atomically.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PGStore adapts sqlc-generated db.Querier to Repository using UNNEST batch inserts
// and transactional FOR UPDATE SKIP LOCKED + machine_locks (no global advisory lock).
type PGStore struct {
	q  db.Querier
	tx TxBeginner
}

// NewPGStore constructs a PostgreSQL-backed jobs Repository.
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

func (s *PGStore) CreateJobWithTargets(ctx context.Context, job JobRecord, targets []TargetRecord) (JobRecord, error) {
	action := job.Action
	if len(action) == 0 {
		action = json.RawMessage(`{}`)
	}
	var jr db.Job
	err := s.withTx(ctx, func(q db.Querier) error {
		var err error
		jr, err = q.CreateJob(ctx, db.CreateJobParams{
			ID:             job.ID,
			ActorID:        job.ActorID,
			ActorName:      job.ActorName,
			Kind:           string(job.Kind),
			Action:         action,
			RequestHash:    job.RequestHash,
			IdempotencyKey: job.IdempotencyKey,
			Status:         string(job.Status),
			Concurrency:    int32(job.Concurrency),
			Canary:         job.Canary,
			CreatedAt:      job.CreatedAt,
		})
		if err != nil {
			return err
		}

		n := len(targets)
		ids := make([]uuid.UUID, n)
		mids := make([]uuid.UUID, n)
		mnames := make([]string, n)
		ords := make([]int32, n)
		opIDs := make([]uuid.UUID, n)
		statuses := make([]string, n)
		for i, t := range targets {
			ids[i] = t.ID
			mids[i] = t.MachineID
			mnames[i] = t.MachineName
			ords[i] = int32(t.Ordinal)
			opIDs[i] = t.OperationID
			statuses[i] = string(t.Status)
		}
		return q.InsertJobTargetsBatch(ctx, db.InsertJobTargetsBatchParams{
			Ids:          ids,
			JobID:        jr.ID,
			MachineIds:   mids,
			MachineNames: mnames,
			Ordinals:     ords,
			OperationIds: opIDs,
			Statuses:     statuses,
		})
	})
	if err != nil {
		return JobRecord{}, err
	}
	return toJobRecord(jr), nil
}

func (s *PGStore) GetJobByID(ctx context.Context, id uuid.UUID) (JobRecord, error) {
	r, err := s.q.GetJobByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobRecord{}, ErrNotFound
		}
		return JobRecord{}, err
	}
	return toJobRecord(r), nil
}

func (s *PGStore) GetJobByIdempotencyKey(ctx context.Context, actorID uuid.UUID, key string) (JobRecord, error) {
	r, err := s.q.GetJobByIdempotencyKey(ctx, db.GetJobByIdempotencyKeyParams{
		ActorID:        actorID,
		IdempotencyKey: key,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobRecord{}, ErrNotFound
		}
		return JobRecord{}, err
	}
	return toJobRecord(r), nil
}

func (s *PGStore) ListJobs(ctx context.Context, limit, offset int) ([]JobRecord, error) {
	rows, err := s.q.ListJobs(ctx, db.ListJobsParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	out := make([]JobRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobRecord(r))
	}
	return out, nil
}

func (s *PGStore) ListJobTargetsByJob(ctx context.Context, jobID uuid.UUID) ([]TargetRecord, error) {
	rows, err := s.q.ListJobTargetsByJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	out := make([]TargetRecord, 0, len(rows))
	for _, r := range rows {
		out = append(out, toTargetRecord(r))
	}
	return out, nil
}

func (s *PGStore) GetJobTargetByID(ctx context.Context, targetID uuid.UUID) (TargetRecord, error) {
	r, err := s.q.GetJobTargetByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TargetRecord{}, ErrNotFound
		}
		return TargetRecord{}, err
	}
	return toTargetRecord(r), nil
}

func (s *PGStore) RequestCancelJob(ctx context.Context, jobID uuid.UUID) (JobRecord, error) {
	r, err := s.q.RequestCancelJob(ctx, jobID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return JobRecord{}, ErrNotFound
		}
		return JobRecord{}, err
	}
	return toJobRecord(r), nil
}

func (s *PGStore) CancelPendingTargets(ctx context.Context, jobID uuid.UUID, now time.Time) error {
	return s.q.CancelPendingTargets(ctx, db.CancelPendingTargetsParams{
		JobID:      jobID,
		FinishedAt: &now,
	})
}

func (s *PGStore) UpdateJobStatus(ctx context.Context, jobID uuid.UUID, status domain.JobStatus, finishedAt *time.Time) error {
	return s.q.UpdateJobStatus(ctx, db.UpdateJobStatusParams{
		ID:         jobID,
		Status:     string(status),
		FinishedAt: finishedAt,
	})
}

func (s *PGStore) ClaimNextQueuedTarget(ctx context.Context, leaseID uuid.UUID, leaseUntil, now time.Time) (TargetRecord, bool, error) {
	var (
		rec     TargetRecord
		claimed bool
	)
	const maxAttempts = 4
	base, canTx := s.q.(*db.Queries)
	for attempt := 0; attempt < maxAttempts; attempt++ {
		retry := false
		var err error
		if s.tx != nil && canTx {
			var tx pgx.Tx
			tx, err = s.tx.Begin(ctx)
			if err != nil {
				return TargetRecord{}, false, err
			}
			q := base.WithTx(tx)
			err = func() error {
				defer func() { _ = tx.Rollback(ctx) }()
				row, err := q.ClaimNextQueuedTarget(ctx)
				if err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return nil
					}
					return err
				}
				// Serialize concurrency accounting per job under READ COMMITTED.
				if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1::text))", row.JobID.String()); err != nil {
					return err
				}
				var runningCount, maxConc int32
				if err := tx.QueryRow(ctx, `
					SELECT
						(SELECT count(*)::int FROM job_targets r WHERE r.job_id = j.id AND r.status IN ('running', 'reconciling')),
						j.concurrency
					FROM jobs j
					WHERE j.id = $1`, row.JobID).Scan(&runningCount, &maxConc); err != nil {
					return err
				}
				if runningCount >= maxConc {
					retry = true
					return nil
				}
				locked, err := q.AcquireMachineLock(ctx, db.AcquireMachineLockParams{
					MachineID:  row.MachineID,
					TargetID:   row.ID,
					AcquiredAt: now,
				})
				if err != nil {
					return err
				}
				if locked == 0 {
					retry = true
					return nil
				}
				updated, err := q.MarkTargetRunning(ctx, db.MarkTargetRunningParams{
					ID:         row.ID,
					LeaseID:    &leaseID,
					LeaseUntil: &leaseUntil,
					StartedAt:  &now,
				})
				if err != nil {
					return err
				}
				if updated == 0 {
					_ = q.ReleaseMachineLock(ctx, db.ReleaseMachineLockParams{
						MachineID: row.MachineID,
						TargetID:  row.ID,
					})
					retry = true
					return nil
				}
				if err := tx.Commit(ctx); err != nil {
					return err
				}
				claimed = true
				rec = TargetRecord{
					ID:          row.ID,
					JobID:       row.JobID,
					MachineID:   row.MachineID,
					MachineName: row.MachineName,
					Ordinal:     int(row.Ordinal),
					OperationID: row.OperationID,
					Status:      domain.TargetStatusRunning,
					LeaseID:     &leaseID,
					LeaseUntil:  &leaseUntil,
					StartedAt:   &now,
				}
				return nil
			}()
		} else {
			err = s.withTx(ctx, func(q db.Querier) error {
				row, err := q.ClaimNextQueuedTarget(ctx)
				if err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return nil
					}
					return err
				}
				locked, err := q.AcquireMachineLock(ctx, db.AcquireMachineLockParams{
					MachineID:  row.MachineID,
					TargetID:   row.ID,
					AcquiredAt: now,
				})
				if err != nil {
					return err
				}
				if locked == 0 {
					retry = true
					return nil
				}
				updated, err := q.MarkTargetRunning(ctx, db.MarkTargetRunningParams{
					ID:         row.ID,
					LeaseID:    &leaseID,
					LeaseUntil: &leaseUntil,
					StartedAt:  &now,
				})
				if err != nil {
					return err
				}
				if updated == 0 {
					_ = q.ReleaseMachineLock(ctx, db.ReleaseMachineLockParams{
						MachineID: row.MachineID,
						TargetID:  row.ID,
					})
					retry = true
					return nil
				}
				claimed = true
				rec = TargetRecord{
					ID:          row.ID,
					JobID:       row.JobID,
					MachineID:   row.MachineID,
					MachineName: row.MachineName,
					Ordinal:     int(row.Ordinal),
					OperationID: row.OperationID,
					Status:      domain.TargetStatusRunning,
					LeaseID:     &leaseID,
					LeaseUntil:  &leaseUntil,
					StartedAt:   &now,
				}
				return nil
			})
		}
		if err != nil {
			return TargetRecord{}, false, err
		}
		if claimed {
			return rec, true, nil
		}
		if !retry {
			return TargetRecord{}, false, nil
		}
	}
	return TargetRecord{}, false, nil
}

func (s *PGStore) RenewTargetLease(ctx context.Context, targetID, leaseID uuid.UUID, leaseUntil time.Time) (bool, error) {
	rows, err := s.q.RenewTargetLease(ctx, db.RenewTargetLeaseParams{
		ID:         targetID,
		LeaseID:    &leaseID,
		LeaseUntil: &leaseUntil,
	})
	return rows > 0, err
}

func (s *PGStore) FinishJobTarget(ctx context.Context, targetID, machineID uuid.UUID, status domain.TargetStatus, output string, truncated bool, result json.RawMessage, errMsg *string, finishedAt time.Time) error {
	if err := s.q.FinishJobTarget(ctx, db.FinishJobTargetParams{
		ID:              targetID,
		Status:          string(status),
		Output:          output,
		OutputTruncated: truncated,
		Result:          result,
		Error:           errMsg,
		FinishedAt:      &finishedAt,
	}); err != nil {
		return err
	}
	// Preserve machine_locks while a target is reconciling or unknown pending manual resolution.
	if !status.Terminal() || status == domain.TargetStatusUnknown {
		return nil
	}
	return s.q.ReleaseMachineLock(ctx, db.ReleaseMachineLockParams{
		MachineID: machineID,
		TargetID:  targetID,
	})
}

func (s *PGStore) ExpireStaleLeases(ctx context.Context, now time.Time) ([]ExpiredLease, error) {
	rows, err := s.q.ExpireStaleLeases(ctx, &now)
	if err != nil {
		return nil, err
	}
	out := make([]ExpiredLease, 0, len(rows))
	for _, r := range rows {
		// Keep machine_locks held until the reconciling/unknown target is explicitly resolved.
		out = append(out, ExpiredLease{
			TargetID:    r.ID,
			JobID:       r.JobID,
			MachineID:   r.MachineID,
			OperationID: r.OperationID,
		})
	}
	return out, nil
}

func (s *PGStore) UnblockCanaryTargets(ctx context.Context, jobID uuid.UUID) (int64, error) {
	return s.q.UnblockCanaryTargets(ctx, jobID)
}

func (s *PGStore) ReleaseMachineLockByTarget(ctx context.Context, targetID uuid.UUID) error {
	return s.q.ReleaseMachineLockByTarget(ctx, targetID)
}

func (s *PGStore) ReleaseOrphanMachineLocks(ctx context.Context) (int64, error) {
	return s.q.ReleaseOrphanMachineLocks(ctx)
}

func toJobRecord(r db.Job) JobRecord {
	return JobRecord{
		ID:              r.ID,
		ActorID:         r.ActorID,
		ActorName:       r.ActorName,
		Kind:            domain.JobKind(r.Kind),
		Action:          r.Action,
		RequestHash:     r.RequestHash,
		IdempotencyKey:  r.IdempotencyKey,
		Status:          domain.JobStatus(r.Status),
		Concurrency:     int(r.Concurrency),
		Canary:          r.Canary,
		CancelRequested: r.CancelRequested,
		CreatedAt:       r.CreatedAt,
		FinishedAt:      r.FinishedAt,
	}
}

func toTargetRecord(r db.JobTarget) TargetRecord {
	return TargetRecord{
		ID:              r.ID,
		JobID:           r.JobID,
		MachineID:       r.MachineID,
		MachineName:     r.MachineName,
		Ordinal:         int(r.Ordinal),
		OperationID:     r.OperationID,
		Status:          domain.TargetStatus(r.Status),
		LeaseID:         r.LeaseID,
		LeaseUntil:      r.LeaseUntil,
		Output:          r.Output,
		OutputTruncated: r.OutputTruncated,
		Result:          r.Result,
		Error:           r.Error,
		StartedAt:       r.StartedAt,
		FinishedAt:      r.FinishedAt,
	}
}
