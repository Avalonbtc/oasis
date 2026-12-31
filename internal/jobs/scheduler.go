package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
)

// JobTargetRef identifies a machine target when enqueuing a job.
type JobTargetRef struct {
	MachineID   string `json:"machine_id"`
	MachineName string `json:"machine_name"`
}

// EnqueueRequest specifies parameters for creating a new async job.
type EnqueueRequest struct {
	ActorID        string          `json:"-"`
	ActorName      string          `json:"-"`
	Kind           domain.JobKind  `json:"kind"`
	Action         json.RawMessage `json:"action"`
	IdempotencyKey string          `json:"idempotency_key"`
	Concurrency    int             `json:"concurrency"`
	Canary         bool            `json:"canary"`
	Targets        []JobTargetRef  `json:"targets"`
}

// TargetView is the API representation of a single machine target inside a job.
type TargetView struct {
	ID              string              `json:"id"`
	JobID           string              `json:"job_id"`
	MachineID       string              `json:"machine_id"`
	MachineName     string              `json:"machine_name"`
	Ordinal         int                 `json:"ordinal"`
	OperationID     string              `json:"operation_id"`
	Status          domain.TargetStatus `json:"status"`
	Output          string              `json:"output"`
	OutputTruncated bool                `json:"output_truncated"`
	Result          json.RawMessage     `json:"result,omitempty"`
	Error           *string             `json:"error,omitempty"`
	StartedAt       *time.Time          `json:"started_at,omitempty"`
	FinishedAt      *time.Time          `json:"finished_at,omitempty"`
}

// JobView is the API representation of a job and its targets.
type JobView struct {
	ID              string           `json:"id"`
	ActorID         string           `json:"actor_id"`
	ActorName       string           `json:"actor_name"`
	Kind            domain.JobKind   `json:"kind"`
	Action          json.RawMessage  `json:"action"`
	IdempotencyKey  string           `json:"idempotency_key"`
	Status          domain.JobStatus `json:"status"`
	Concurrency     int              `json:"concurrency"`
	Canary          bool             `json:"canary"`
	CancelRequested bool             `json:"cancel_requested"`
	CreatedAt       time.Time        `json:"created_at"`
	FinishedAt      *time.Time       `json:"finished_at,omitempty"`
	Targets         []TargetView     `json:"targets,omitempty"`
}

// TargetOutcome is returned by a TargetExecutor after attempting execution on one machine.
type TargetOutcome struct {
	Status    domain.TargetStatus
	Output    string
	Truncated bool
	Result    json.RawMessage
	Error     string
}

// TargetExecutor executes a single job target (e.g. via AgentHub or BMC).
type TargetExecutor interface {
	ExecuteTarget(ctx context.Context, job JobView, target TargetView) TargetOutcome
}

// JobEvent is emitted to SSE/subscribers whenever job status changes.
type JobEvent struct {
	JobID  string           `json:"job_id"`
	Status domain.JobStatus `json:"status"`
	At     time.Time        `json:"at"`
}

// Config configures the lock-free scheduler and independent lease reaper.
type Config struct {
	Workers            int
	LeaseTTL           time.Duration
	LeaseRenewInterval time.Duration
	LeaseReapInterval  time.Duration
	PollInterval       time.Duration
	ShutdownGrace      time.Duration
	TargetTimeout      time.Duration
	MaxBatchTargets    int
	Now                func() time.Time
	Logger             *slog.Logger
	OnJobUpdate        func(JobEvent)
}

type inFlightEntry struct {
	cancel     context.CancelFunc
	cancelSent bool
}

// Scheduler runs concurrent job targets with SKIP LOCKED + machine_locks,
// an independent lease reaper goroutine, canary auto-unblock on resolve,
// single-shot cancel propagation, and graceful SIGTERM draining.
type Scheduler struct {
	repo     Repository
	executor TargetExecutor
	cfg      Config
	logger   *slog.Logger

	mu       sync.Mutex
	inFlight map[uuid.UUID]map[uuid.UUID]*inFlightEntry
	wakeCh   chan struct{}
}

// NewScheduler constructs a Scheduler.
func NewScheduler(repo Repository, executor TargetExecutor, cfg Config) *Scheduler {
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.LeaseTTL <= 0 {
		cfg.LeaseTTL = 30 * time.Second
	}
	if cfg.LeaseRenewInterval <= 0 {
		cfg.LeaseRenewInterval = 10 * time.Second
	}
	if cfg.LeaseReapInterval <= 0 {
		cfg.LeaseReapInterval = 60 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 60 * time.Second
	}
	if cfg.ShutdownGrace <= 0 {
		cfg.ShutdownGrace = 20 * time.Second
	}
	if cfg.TargetTimeout <= 0 {
		cfg.TargetTimeout = 15 * time.Minute
	}
	if cfg.MaxBatchTargets <= 0 {
		cfg.MaxBatchTargets = 512
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		repo:     repo,
		executor: executor,
		cfg:      cfg,
		logger:   logger,
		inFlight: make(map[uuid.UUID]map[uuid.UUID]*inFlightEntry),
		wakeCh:   make(chan struct{}, cfg.Workers),
	}
}

func (s *Scheduler) signalWorkers() {
	for i := 0; i < s.cfg.Workers; i++ {
		select {
		case s.wakeCh <- struct{}{}:
		default:
			return
		}
	}
}

func (s *Scheduler) waitPoll(ctx context.Context) {
	timer := time.NewTimer(s.cfg.PollInterval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-s.wakeCh:
	case <-timer.C:
	}
}

// Enqueue validates and atomically creates a job + batch UNNEST targets (up to 512).
// Replaying the same idempotency_key with matching payload returns the existing job.
func (s *Scheduler) Enqueue(ctx context.Context, req EnqueueRequest) (JobView, bool, error) {
	if !req.Kind.Valid() {
		return JobView{}, false, domain.NewError(domain.ErrValidation, "invalid job kind")
	}
	if len(req.Targets) == 0 {
		return JobView{}, false, domain.NewError(domain.ErrValidation, "at least one target machine is required")
	}
	if len(req.Targets) > s.cfg.MaxBatchTargets {
		return JobView{}, false, domain.NewError(domain.ErrValidation, fmt.Sprintf("target count exceeds maximum of %d", s.cfg.MaxBatchTargets))
	}
	if req.Concurrency == 0 {
		req.Concurrency = 4
	}
	if req.Concurrency < 1 || req.Concurrency > 16 {
		return JobView{}, false, domain.NewError(domain.ErrValidation, "concurrency must be between 1 and 16")
	}
	actorID, err := uuid.Parse(req.ActorID)
	if err != nil {
		return JobView{}, false, domain.NewError(domain.ErrValidation, "invalid actor id")
	}
	if req.IdempotencyKey == "" {
		req.IdempotencyKey = uuid.NewString()
	}

	reqPayload, _ := json.Marshal(struct {
		Kind        domain.JobKind  `json:"kind"`
		Action      json.RawMessage `json:"action"`
		Concurrency int             `json:"concurrency"`
		Canary      bool            `json:"canary"`
		Targets     []JobTargetRef  `json:"targets"`
	}{
		Kind:        req.Kind,
		Action:      req.Action,
		Concurrency: req.Concurrency,
		Canary:      req.Canary,
		Targets:     req.Targets,
	})
	reqHash := vault.HashToken(string(reqPayload))

	// Check idempotency key first.
	existing, err := s.repo.GetJobByIdempotencyKey(ctx, actorID, req.IdempotencyKey)
	if err == nil {
		if existing.RequestHash != reqHash {
			return JobView{}, false, domain.NewError(domain.ErrConflict, "idempotency_key already used with different request payload")
		}
		jv, _ := s.GetJob(ctx, existing.ID.String())
		return jv, true, nil
	} else if !errors.Is(err, ErrNotFound) {
		return JobView{}, false, domain.WrapError(domain.ErrInternal, "check job idempotency", err)
	}

	now := s.cfg.Now()
	jobID := uuid.New()
	targets := make([]TargetRecord, 0, len(req.Targets))
	seenMachines := make(map[uuid.UUID]struct{}, len(req.Targets))
	for i, tr := range req.Targets {
		mid, err := uuid.Parse(tr.MachineID)
		if err != nil {
			return JobView{}, false, domain.NewError(domain.ErrValidation, "invalid machine_id: "+tr.MachineID)
		}
		if _, dup := seenMachines[mid]; dup {
			return JobView{}, false, domain.NewError(domain.ErrValidation, "duplicate target machine_id: "+tr.MachineID)
		}
		seenMachines[mid] = struct{}{}

		st := domain.TargetStatusQueued
		if req.Canary && len(req.Targets) > 1 && i > 0 {
			st = domain.TargetStatusBlocked
		}
		targets = append(targets, TargetRecord{
			ID:          uuid.New(),
			JobID:       jobID,
			MachineID:   mid,
			MachineName: tr.MachineName,
			Ordinal:     i,
			OperationID: uuid.New(),
			Status:      st,
		})
	}

	jr := JobRecord{
		ID:             jobID,
		ActorID:        actorID,
		ActorName:      req.ActorName,
		Kind:           req.Kind,
		Action:         req.Action,
		RequestHash:    reqHash,
		IdempotencyKey: req.IdempotencyKey,
		Status:         domain.JobStatusQueued,
		Concurrency:    req.Concurrency,
		Canary:         req.Canary,
		CreatedAt:      now,
	}
	created, err := s.repo.CreateJobWithTargets(ctx, jr, targets)
	if err != nil {
		return JobView{}, false, domain.WrapError(domain.ErrInternal, "enqueue job", err)
	}
	s.signalWorkers()
	s.emitJobUpdate(created.ID, created.Status)
	return toJobView(created, targets), false, nil
}

// Run starts the independent lease reaper goroutine and worker pool.
// On ctx cancellation (SIGTERM), it stops claiming new work and waits up to ShutdownGrace
// for in-flight targets to persist their terminal database results.
func (s *Scheduler) Run(ctx context.Context) {
	var wg sync.WaitGroup

	// Independent Lease Reaper goroutine (never starved by saturated workers).
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.runLeaseReaper(ctx)
	}()

	// Single coordinator safety-sweep so idle workers sleep on wakeCh with 0 DB polls.
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.runCoordinatorSweep(ctx)
	}()

	for i := 0; i < s.cfg.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.runWorker(ctx)
		}()
	}

	<-ctx.Done()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(s.cfg.ShutdownGrace):
		s.logger.Warn("scheduler graceful shutdown grace period elapsed")
	}
}

// OrphanLockCleaner is an optional repository extension that removes stale locks for terminal targets.
type OrphanLockCleaner interface {
	ReleaseOrphanMachineLocks(ctx context.Context) (int64, error)
}

func (s *Scheduler) runCoordinatorSweep(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.PollInterval)
	defer ticker.Stop()
	// Kick one worker on startup to pick up any pre-existing queued targets.
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			select {
			case s.wakeCh <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Scheduler) runLeaseReaper(ctx context.Context) {
	reap := func() {
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		expired, err := s.repo.ExpireStaleLeases(rctx, s.cfg.Now())
		if err != nil {
			s.logger.Warn("expire stale leases failed", "err", err)
		} else {
			for _, ex := range expired {
				s.logger.Warn("expired stale job target lease", "job_id", ex.JobID, "target_id", ex.TargetID)
				s.recomputeJobStatus(context.Background(), ex.JobID)
			}
		}
		if cleaner, ok := s.repo.(OrphanLockCleaner); ok {
			if n, err := cleaner.ReleaseOrphanMachineLocks(rctx); err != nil {
				s.logger.Warn("release orphan machine locks failed", "err", err)
			} else if n > 0 {
				s.logger.Warn("released orphan machine locks", "count", n)
			}
		}
		cancel()
	}
	reap()
	ticker := time.NewTicker(s.cfg.LeaseReapInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reap()
		}
	}
}

func (s *Scheduler) runWorker(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		now := s.cfg.Now()
		leaseID := uuid.New()
		leaseUntil := now.Add(s.cfg.LeaseTTL)
		target, ok, err := s.repo.ClaimNextQueuedTarget(ctx, leaseID, leaseUntil, now)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.Warn("claim target failed", "err", err)
			sleepCtx(ctx, s.cfg.PollInterval)
			continue
		}
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-s.wakeCh:
			}
			continue
		}
		// Wake one sibling worker so remaining queued targets run concurrently.
		select {
		case s.wakeCh <- struct{}{}:
		default:
		}
		s.executeOne(target, leaseID)
	}
}

func (s *Scheduler) executeOne(target TargetRecord, leaseID uuid.UUID) {
	// Detach from shutdown ctx so in-flight targets complete persistence gracefully,
	// while still enforcing a hard per-target timeout so hung executors cannot leak workers.
	execCtx, execCancel := context.WithTimeout(context.Background(), s.cfg.TargetTimeout)
	entry := &inFlightEntry{cancel: execCancel}
	s.mu.Lock()
	jobMap := s.inFlight[target.JobID]
	if jobMap == nil {
		jobMap = make(map[uuid.UUID]*inFlightEntry)
		s.inFlight[target.JobID] = jobMap
	}
	jobMap[target.ID] = entry
	s.mu.Unlock()
	defer func() {
		execCancel()
		s.mu.Lock()
		if jm, ok := s.inFlight[target.JobID]; ok {
			if cur, exists := jm[target.ID]; exists && cur == entry {
				delete(jm, target.ID)
			}
			if len(jm) == 0 {
				delete(s.inFlight, target.JobID)
			}
		}
		s.mu.Unlock()
	}()

	job, err := s.repo.GetJobByID(context.Background(), target.JobID)
	if err != nil {
		s.finishWithRetry(target.ID, target.MachineID, domain.TargetStatusFailed, "", false, nil, err.Error())
		return
	}
	if job.Status == domain.JobStatusQueued {
		_ = s.repo.UpdateJobStatus(context.Background(), job.ID, domain.JobStatusRunning, nil)
		s.emitJobUpdate(job.ID, domain.JobStatusRunning)
	}

	// Periodic lease renewal while target executes; losing the lease cancels execution immediately.
	var leaseLost atomic.Bool
	renewDone := make(chan struct{})
	go func() {
		t := time.NewTicker(s.cfg.LeaseRenewInterval)
		defer t.Stop()
		for {
			select {
			case <-renewDone:
				return
			case <-t.C:
				ok, rErr := s.repo.RenewTargetLease(context.Background(), target.ID, leaseID, s.cfg.Now().Add(s.cfg.LeaseTTL))
				if rErr == nil && !ok {
					s.logger.Warn("lost job target lease; cancelling execution", "job_id", target.JobID, "target_id", target.ID)
					leaseLost.Store(true)
					execCancel()
					return
				}
			}
		}
	}()

	var outcome TargetOutcome
	if job.CancelRequested {
		outcome = TargetOutcome{Status: domain.TargetStatusCancelled, Error: "cancelled before dispatch"}
	} else if s.executor != nil {
		outcome = s.executor.ExecuteTarget(execCtx, toJobView(job, nil), toTargetView(target))
	} else {
		outcome = TargetOutcome{Status: domain.TargetStatusFailed, Error: "no job executor configured"}
	}
	close(renewDone)

	if leaseLost.Load() && outcome.Status == domain.TargetStatusCancelled {
		outcome.Status = domain.TargetStatusReconciling
		if outcome.Error == "" {
			outcome.Error = "lease lost during execution"
		}
	}
	if outcome.Status == "" {
		outcome.Status = domain.TargetStatusUnknown
	}
	// Preserve the EXACT original terminal status in finishWithRetry (never downgrade succeeded/failed to unknown).
	s.finishWithRetry(target.ID, target.MachineID, outcome.Status, outcome.Output, outcome.Truncated, outcome.Result, outcome.Error)

	// Canary auto-unblock when ordinal 0 succeeds.
	if target.Ordinal == 0 && outcome.Status == domain.TargetStatusSucceeded && job.Canary {
		if n, _ := s.repo.UnblockCanaryTargets(context.Background(), job.ID); n > 0 {
			s.signalWorkers()
		}
	}
	s.recomputeJobStatus(context.Background(), job.ID)
}

const maxJobTargetOutputBytes = 64 * 1024 // 64 KiB server-side cap

func (s *Scheduler) finishWithRetry(targetID, machineID uuid.UUID, status domain.TargetStatus, output string, truncated bool, result json.RawMessage, errMsg string) {
	if len(output) > maxJobTargetOutputBytes {
		output = output[:maxJobTargetOutputBytes]
		truncated = true
	}
	var errPtr *string
	if errMsg != "" {
		errPtr = &errMsg
	}
	for attempt := 0; attempt < 5; attempt++ {
		fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := s.repo.FinishJobTarget(fctx, targetID, machineID, status, output, truncated, result, errPtr, s.cfg.Now())
		cancel()
		if err == nil {
			return
		}
		s.logger.Warn("finish job target retry", "target_id", targetID, "status", status, "attempt", attempt+1, "err", err)
		time.Sleep(time.Duration(attempt+1) * 100 * time.Millisecond)
	}
	s.logger.Error("exhausted retries persisting terminal target status", "target_id", targetID, "status", status)
}

func (s *Scheduler) recomputeJobStatus(ctx context.Context, jobID uuid.UUID) {
	targets, err := s.repo.ListJobTargetsByJob(ctx, jobID)
	if err != nil || len(targets) == 0 {
		return
	}
	var allTerminal = true
	var anyRunning, anyFailed, anyUnknown, anyCancelled bool
	for _, t := range targets {
		if !t.Status.Terminal() && t.Status != domain.TargetStatusBlocked {
			allTerminal = false
		}
		switch t.Status {
		case domain.TargetStatusRunning, domain.TargetStatusReconciling:
			anyRunning = true
		case domain.TargetStatusFailed:
			anyFailed = true
		case domain.TargetStatusUnknown:
			anyUnknown = true
		case domain.TargetStatusCancelled:
			anyCancelled = true
		}
	}

	// If canary ordinal=0 reached a terminal non-success, keep remaining blocked or mark job terminal.
	var nextStatus domain.JobStatus
	var finishedAt *time.Time
	now := s.cfg.Now()

	switch {
	case anyRunning:
		nextStatus = domain.JobStatusRunning
	case !allTerminal:
		nextStatus = domain.JobStatusQueued
	case anyUnknown:
		nextStatus = domain.JobStatusUnknown
		finishedAt = &now
	case anyFailed:
		nextStatus = domain.JobStatusFailed
		finishedAt = &now
	case anyCancelled:
		nextStatus = domain.JobStatusCancelled
		finishedAt = &now
	default:
		nextStatus = domain.JobStatusSucceeded
		finishedAt = &now
	}

	_ = s.repo.UpdateJobStatus(ctx, jobID, nextStatus, finishedAt)
	s.emitJobUpdate(jobID, nextStatus)
}

// CancelJob requests cancellation of queued/blocked targets and sends cancel to in-flight targets AT MOST ONCE.
func (s *Scheduler) CancelJob(ctx context.Context, jobIDStr string) (JobView, error) {
	id, err := uuid.Parse(jobIDStr)
	if err != nil {
		return JobView{}, domain.NewError(domain.ErrNotFound, "job not found")
	}
	if _, err := s.repo.RequestCancelJob(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return JobView{}, domain.NewError(domain.ErrNotFound, "job not found or already terminal")
		}
		return JobView{}, domain.WrapError(domain.ErrInternal, "cancel job", err)
	}
	_ = s.repo.CancelPendingTargets(ctx, id, s.cfg.Now())

	// Single-shot cancel signal to all active in-flight targets of this job.
	var cancels []context.CancelFunc
	s.mu.Lock()
	if jm, ok := s.inFlight[id]; ok {
		for _, entry := range jm {
			if !entry.cancelSent {
				entry.cancelSent = true
				cancels = append(cancels, entry.cancel)
			}
		}
	}
	s.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}

	s.recomputeJobStatus(ctx, id)
	return s.GetJob(ctx, jobIDStr)
}

// ResolveTarget manually resolves an unknown/reconciling target.
// If status is "reconcile", the target remains locked in reconciling state until manually confirmed.
// If canary ordinal=0 resolves to succeeded, blocked downstream targets automatically return to queued.
func (s *Scheduler) ResolveTarget(ctx context.Context, targetIDStr string, status domain.TargetStatus, note string) error {
	if status != domain.TargetStatusSucceeded && status != domain.TargetStatusFailed && status != domain.TargetStatusCancelled && status != "reconcile" {
		return domain.NewError(domain.ErrValidation, "resolve status must be succeeded, failed, cancelled, or reconcile")
	}
	tid, err := uuid.Parse(targetIDStr)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "job target not found")
	}
	tr, err := s.repo.GetJobTargetByID(ctx, tid)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return domain.NewError(domain.ErrNotFound, "job target not found")
		}
		return domain.WrapError(domain.ErrInternal, "load job target", err)
	}
	if tr.Status != domain.TargetStatusUnknown && tr.Status != domain.TargetStatusReconciling {
		return domain.NewError(domain.ErrConflict, "only unknown or reconciling targets can be resolved")
	}

	if status == "reconcile" {
		// Re-queue into reconciling without forcibly releasing machine_locks.
		msg := note
		if msg == "" {
			msg = "reconciliation requested"
		}
		_ = s.repo.FinishJobTarget(ctx, tr.ID, tr.MachineID, domain.TargetStatusReconciling, tr.Output, tr.OutputTruncated, tr.Result, &msg, s.cfg.Now())
		return nil
	}

	var errPtr *string
	if note != "" {
		errPtr = &note
	}
	if err := s.repo.FinishJobTarget(ctx, tr.ID, tr.MachineID, status, tr.Output, tr.OutputTruncated, tr.Result, errPtr, s.cfg.Now()); err != nil {
		return domain.WrapError(domain.ErrInternal, "resolve job target", err)
	}

	job, err := s.repo.GetJobByID(ctx, tr.JobID)
	if err == nil && job.Canary && tr.Ordinal == 0 && status == domain.TargetStatusSucceeded {
		if n, _ := s.repo.UnblockCanaryTargets(ctx, job.ID); n > 0 {
			s.signalWorkers()
		}
	}
	s.recomputeJobStatus(ctx, tr.JobID)
	return nil
}

// GetJob returns a job with all its targets.
func (s *Scheduler) GetJob(ctx context.Context, jobIDStr string) (JobView, error) {
	id, err := uuid.Parse(jobIDStr)
	if err != nil {
		return JobView{}, domain.NewError(domain.ErrNotFound, "job not found")
	}
	jr, err := s.repo.GetJobByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return JobView{}, domain.NewError(domain.ErrNotFound, "job not found")
		}
		return JobView{}, domain.WrapError(domain.ErrInternal, "get job", err)
	}
	targets, err := s.repo.ListJobTargetsByJob(ctx, id)
	if err != nil {
		return JobView{}, domain.WrapError(domain.ErrInternal, "list job targets", err)
	}
	return toJobView(jr, targets), nil
}

// ListJobs lists recent jobs.
func (s *Scheduler) ListJobs(ctx context.Context, limit, offset int) ([]JobView, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.repo.ListJobs(ctx, limit, offset)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list jobs", err)
	}
	out := make([]JobView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobView(r, nil))
	}
	return out, nil
}

func (s *Scheduler) emitJobUpdate(jobID uuid.UUID, status domain.JobStatus) {
	if s.cfg.OnJobUpdate != nil {
		s.cfg.OnJobUpdate(JobEvent{JobID: jobID.String(), Status: status, At: s.cfg.Now()})
	}
}

func toJobView(j JobRecord, targets []TargetRecord) JobView {
	jv := JobView{
		ID:              j.ID.String(),
		ActorID:         j.ActorID.String(),
		ActorName:       j.ActorName,
		Kind:            j.Kind,
		Action:          j.Action,
		IdempotencyKey:  j.IdempotencyKey,
		Status:          j.Status,
		Concurrency:     j.Concurrency,
		Canary:          j.Canary,
		CancelRequested: j.CancelRequested,
		CreatedAt:       j.CreatedAt,
		FinishedAt:      j.FinishedAt,
	}
	if targets != nil {
		jv.Targets = make([]TargetView, 0, len(targets))
		for _, t := range targets {
			jv.Targets = append(jv.Targets, toTargetView(t))
		}
	}
	return jv
}

func toTargetView(t TargetRecord) TargetView {
	return TargetView{
		ID:              t.ID.String(),
		JobID:           t.JobID.String(),
		MachineID:       t.MachineID.String(),
		MachineName:     t.MachineName,
		Ordinal:         t.Ordinal,
		OperationID:     t.OperationID.String(),
		Status:          t.Status,
		Output:          t.Output,
		OutputTruncated: t.OutputTruncated,
		Result:          t.Result,
		Error:           t.Error,
		StartedAt:       t.StartedAt,
		FinishedAt:      t.FinishedAt,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
