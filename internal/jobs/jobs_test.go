package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
)

type memJobsRepo struct {
	mu      sync.Mutex
	jobs    map[uuid.UUID]JobRecord
	targets map[uuid.UUID]TargetRecord
	locks   map[uuid.UUID]uuid.UUID // machineID -> targetID
}

func newMemJobsRepo() *memJobsRepo {
	return &memJobsRepo{
		jobs:    make(map[uuid.UUID]JobRecord),
		targets: make(map[uuid.UUID]TargetRecord),
		locks:   make(map[uuid.UUID]uuid.UUID),
	}
}

func (m *memJobsRepo) CreateJobWithTargets(_ context.Context, job JobRecord, targets []TargetRecord) (JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs[job.ID] = job
	for _, t := range targets {
		m.targets[t.ID] = t
	}
	return job, nil
}
func (m *memJobsRepo) GetJobByID(_ context.Context, id uuid.UUID) (JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return JobRecord{}, ErrNotFound
	}
	return j, nil
}
func (m *memJobsRepo) GetJobByIdempotencyKey(_ context.Context, actorID uuid.UUID, key string) (JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ActorID == actorID && j.IdempotencyKey == key {
			return j, nil
		}
	}
	return JobRecord{}, ErrNotFound
}
func (m *memJobsRepo) ListJobs(_ context.Context, limit, offset int) ([]JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []JobRecord
	for _, j := range m.jobs {
		out = append(out, j)
	}
	if offset >= len(out) {
		return nil, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}
func (m *memJobsRepo) ListJobTargetsByJob(_ context.Context, jobID uuid.UUID) ([]TargetRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []TargetRecord
	for _, t := range m.targets {
		if t.JobID == jobID {
			out = append(out, t)
		}
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Ordinal < out[i].Ordinal {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out, nil
}
func (m *memJobsRepo) GetJobTargetByID(_ context.Context, targetID uuid.UUID) (TargetRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.targets[targetID]
	if !ok {
		return TargetRecord{}, ErrNotFound
	}
	return t, nil
}
func (m *memJobsRepo) RequestCancelJob(_ context.Context, jobID uuid.UUID) (JobRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	if !ok || j.Status.Terminal() {
		return JobRecord{}, ErrNotFound
	}
	j.CancelRequested = true
	m.jobs[jobID] = j
	return j, nil
}
func (m *memJobsRepo) CancelPendingTargets(_ context.Context, jobID uuid.UUID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.targets {
		if t.JobID == jobID && (t.Status == domain.TargetStatusQueued || t.Status == domain.TargetStatusBlocked) {
			t.Status = domain.TargetStatusCancelled
			t.FinishedAt = &now
			m.targets[id] = t
		}
	}
	return nil
}
func (m *memJobsRepo) UpdateJobStatus(_ context.Context, jobID uuid.UUID, status domain.JobStatus, finishedAt *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	if !ok {
		return ErrNotFound
	}
	j.Status = status
	j.FinishedAt = finishedAt
	m.jobs[jobID] = j
	return nil
}
func (m *memJobsRepo) ClaimNextQueuedTarget(_ context.Context, leaseID uuid.UUID, leaseUntil, now time.Time) (TargetRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var best *TargetRecord
	for id, t := range m.targets {
		if t.Status != domain.TargetStatusQueued {
			continue
		}
		if _, locked := m.locks[t.MachineID]; locked {
			continue
		}
		if best == nil || t.Ordinal < best.Ordinal {
			cp := m.targets[id]
			best = &cp
		}
	}
	if best == nil {
		return TargetRecord{}, false, nil
	}
	m.locks[best.MachineID] = best.ID
	best.Status = domain.TargetStatusRunning
	best.LeaseID = &leaseID
	best.LeaseUntil = &leaseUntil
	best.StartedAt = &now
	m.targets[best.ID] = *best
	return *best, true, nil
}
func (m *memJobsRepo) RenewTargetLease(_ context.Context, targetID, leaseID uuid.UUID, leaseUntil time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.targets[targetID]
	if !ok || t.Status != domain.TargetStatusRunning || t.LeaseID == nil || *t.LeaseID != leaseID {
		return false, nil
	}
	t.LeaseUntil = &leaseUntil
	m.targets[targetID] = t
	return true, nil
}
func (m *memJobsRepo) FinishJobTarget(_ context.Context, targetID, machineID uuid.UUID, status domain.TargetStatus, output string, truncated bool, result json.RawMessage, errMsg *string, finishedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.targets[targetID]
	t.Status = status
	t.LeaseID = nil
	t.LeaseUntil = nil
	t.Output = output
	t.OutputTruncated = truncated
	t.Result = result
	t.Error = errMsg
	t.FinishedAt = &finishedAt
	m.targets[targetID] = t
	if cur, ok := m.locks[machineID]; ok && cur == targetID {
		delete(m.locks, machineID)
	}
	return nil
}
func (m *memJobsRepo) ExpireStaleLeases(_ context.Context, now time.Time) ([]ExpiredLease, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []ExpiredLease
	for id, t := range m.targets {
		if t.Status == domain.TargetStatusRunning && t.LeaseUntil != nil && t.LeaseUntil.Before(now) {
			t.Status = domain.TargetStatusReconciling
			t.LeaseID = nil
			t.LeaseUntil = nil
			m.targets[id] = t
			delete(m.locks, t.MachineID)
			out = append(out, ExpiredLease{TargetID: id, JobID: t.JobID, MachineID: t.MachineID, OperationID: t.OperationID})
		}
	}
	return out, nil
}
func (m *memJobsRepo) UnblockCanaryTargets(_ context.Context, jobID uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for id, t := range m.targets {
		if t.JobID == jobID && t.Status == domain.TargetStatusBlocked {
			t.Status = domain.TargetStatusQueued
			m.targets[id] = t
			n++
		}
	}
	return n, nil
}
func (m *memJobsRepo) ReleaseMachineLockByTarget(_ context.Context, targetID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for mid, tid := range m.locks {
		if tid == targetID {
			delete(m.locks, mid)
		}
	}
	return nil
}

type funcExecutor struct {
	fn func(ctx context.Context, job JobView, target TargetView) TargetOutcome
}

func (f funcExecutor) ExecuteTarget(ctx context.Context, job JobView, target TargetView) TargetOutcome {
	return f.fn(ctx, job, target)
}

func TestCanaryResolveUnblocksAndCompletes(t *testing.T) {
	repo := newMemJobsRepo()
	var once sync.Once
	exec := funcExecutor{fn: func(_ context.Context, _ JobView, target TargetView) TargetOutcome {
		if target.Ordinal == 0 {
			var returnUnknown bool
			once.Do(func() { returnUnknown = true })
			if returnUnknown {
				return TargetOutcome{Status: domain.TargetStatusUnknown, Error: "network partition"}
			}
		}
		return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: "ok"}
	}}

	sched := NewScheduler(repo, exec, Config{
		Workers:            4,
		PollInterval:       15 * time.Millisecond,
		LeaseReapInterval:  50 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sched.Run(ctx)

	targets := make([]JobTargetRef, 4)
	for i := range targets {
		targets[i] = JobTargetRef{MachineID: uuid.NewString(), MachineName: fmt.Sprintf("rig-%02d", i)}
	}
	jv, _, err := sched.Enqueue(ctx, EnqueueRequest{
		ActorID:        uuid.NewString(),
		ActorName:      "admin",
		Kind:           domain.JobKindApply,
		IdempotencyKey: "canary-1",
		Canary:         true,
		Targets:        targets,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Wait until ordinal=0 hits unknown and rest stay blocked.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := sched.GetJob(ctx, jv.ID)
		if cur.Targets[0].Status == domain.TargetStatusUnknown {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cur, _ := sched.GetJob(ctx, jv.ID)
	if cur.Targets[0].Status != domain.TargetStatusUnknown {
		t.Fatalf("expected ordinal 0 unknown, got %s", cur.Targets[0].Status)
	}
	for i := 1; i < len(cur.Targets); i++ {
		if cur.Targets[i].Status != domain.TargetStatusBlocked {
			t.Fatalf("expected target %d blocked, got %s", i, cur.Targets[i].Status)
		}
	}

	// Manually resolve ordinal=0 to succeeded -> rest auto-unblock and complete!
	if err := sched.ResolveTarget(ctx, cur.Targets[0].ID, domain.TargetStatusSucceeded, "verified alive"); err != nil {
		t.Fatal(err)
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		final, _ := sched.GetJob(ctx, jv.ID)
		if final.Status == domain.JobStatusSucceeded {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	final, _ := sched.GetJob(ctx, jv.ID)
	t.Fatalf("expected job succeeded after canary resolve unblock, got %s", final.Status)
}

func TestBatch300IdempotencyAndIndependentLeaseReaper(t *testing.T) {
	repo := newMemJobsRepo()
	exec := funcExecutor{fn: func(_ context.Context, _ JobView, _ TargetView) TargetOutcome {
		return TargetOutcome{Status: domain.TargetStatusSucceeded}
	}}
	sched := NewScheduler(repo, exec, Config{
		Workers:           10,
		PollInterval:      10 * time.Millisecond,
		LeaseReapInterval: 30 * time.Millisecond,
	})

	actorID := uuid.NewString()
	targets := make([]JobTargetRef, 300)
	for i := range targets {
		targets[i] = JobTargetRef{MachineID: uuid.NewString(), MachineName: fmt.Sprintf("rig-%03d", i)}
	}
	req := EnqueueRequest{
		ActorID:        actorID,
		ActorName:      "admin",
		Kind:           domain.JobKindCommand,
		IdempotencyKey: "batch-300",
		Targets:        targets,
	}
	jv1, replayed, err := sched.Enqueue(context.Background(), req)
	if err != nil || replayed || len(jv1.Targets) != 300 {
		t.Fatalf("batch enqueue failed: err=%v replayed=%v len=%d", err, replayed, len(jv1.Targets))
	}
	jv2, replayed, err := sched.Enqueue(context.Background(), req)
	if err != nil || !replayed || jv2.ID != jv1.ID {
		t.Fatalf("expected idempotent replay, got err=%v replayed=%v id=%s", err, replayed, jv2.ID)
	}
	reqDiff := req
	reqDiff.Canary = true
	if _, _, err := sched.Enqueue(context.Background(), reqDiff); !domain.IsCode(err, domain.ErrConflict) {
		t.Fatalf("expected 409 conflict for mismatched idempotency payload, got %v", err)
	}

	// Verify independent lease reaper expires stale running lease even without workers running.
	staleID := uuid.New()
	staleMachine := uuid.New()
	past := time.Now().UTC().Add(-time.Minute)
	repo.targets[staleID] = TargetRecord{
		ID:          staleID,
		JobID:       uuid.MustParse(jv1.ID),
		MachineID:   staleMachine,
		OperationID: uuid.New(),
		Status:      domain.TargetStatusRunning,
		LeaseUntil:  &past,
	}
	repo.locks[staleMachine] = staleID

	rctx, rcancel := context.WithCancel(context.Background())
	go sched.runLeaseReaper(rctx)
	time.Sleep(80 * time.Millisecond)
	rcancel()

	repo.mu.Lock()
	gotSt := repo.targets[staleID].Status
	_, stillLocked := repo.locks[staleMachine]
	repo.mu.Unlock()
	if gotSt != domain.TargetStatusReconciling || stillLocked {
		t.Fatalf("expected expired lease reconciling and unlocked, got status=%s locked=%v", gotSt, stillLocked)
	}
}
