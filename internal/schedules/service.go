package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/jobs"
)

var defaultFarmID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

var validActionKinds = map[string]domain.JobKind{
	"apply":   domain.JobKindApply,
	"oc":      domain.JobKindOC,
	"miner":   domain.JobKindMiner,
	"power":   domain.JobKindPower,
	"command": domain.JobKindCommand,
}

// MachineNameResolver resolves machine names for target UUIDs.
type MachineNameResolver interface {
	ResolveMachineName(ctx context.Context, machineID uuid.UUID) string
}

// JobDispatcher enqueues scheduled jobs.
type JobDispatcher interface {
	Enqueue(ctx context.Context, req jobs.EnqueueRequest) (jobs.JobView, bool, error)
}

// ScheduleView is the API representation of a cron schedule.
type ScheduleView struct {
	ID               string          `json:"id"`
	FarmID           string          `json:"farm_id"`
	Name             string          `json:"name"`
	Enabled          bool            `json:"enabled"`
	CronExpr         string          `json:"cron_expr"`
	ActionKind       string          `json:"action_kind"`
	Action           json.RawMessage `json:"action"`
	TargetMachineIDs []string        `json:"target_machine_ids"`
	LastRunAt        *time.Time      `json:"last_run_at,omitempty"`
	LastJobID        *string         `json:"last_job_id,omitempty"`
	LastStatus       *string         `json:"last_status,omitempty"`
	LastError        *string         `json:"last_error,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// ScheduleInput defines create/update payload for cron schedules.
type ScheduleInput struct {
	FarmID           string          `json:"farm_id,omitempty"`
	Name             string          `json:"name"`
	Enabled          bool            `json:"enabled"`
	CronExpr         string          `json:"cron_expr"`
	ActionKind       string          `json:"action_kind"`
	Action           json.RawMessage `json:"action"`
	TargetMachineIDs []string        `json:"target_machine_ids"`
}

// Service manages HiveOS-style cron schedules and ticks every 30s to dispatch jobs.
type Service struct {
	repo     Repository
	jobs     JobDispatcher
	resolver MachineNameResolver
	logger   *slog.Logger
	loc      *time.Location
	now      func() time.Time

	cacheMu       sync.Mutex
	cachedEnabled []Record
	cacheLoaded   bool
	cacheAt       time.Time
}

const enabledSchedulesCacheTTL = 5 * time.Minute

func (s *Service) invalidateCache() {
	s.cacheMu.Lock()
	s.cacheLoaded = false
	s.cachedEnabled = nil
	s.cacheMu.Unlock()
}

func (s *Service) loadEnabledSchedules(ctx context.Context, now time.Time) ([]Record, error) {
	s.cacheMu.Lock()
	if s.cacheLoaded && now.Sub(s.cacheAt) < enabledSchedulesCacheTTL {
		out := s.cachedEnabled
		s.cacheMu.Unlock()
		return out, nil
	}
	s.cacheMu.Unlock()

	list, err := s.repo.ListEnabledSchedules(ctx)
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	s.cachedEnabled = list
	s.cacheLoaded = true
	s.cacheAt = now
	s.cacheMu.Unlock()
	return list, nil
}

// NewService constructs a schedule Service.
func NewService(repo Repository, dispatcher JobDispatcher, resolver MachineNameResolver, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.UTC
	}
	return &Service{
		repo:     repo,
		jobs:     dispatcher,
		resolver: resolver,
		logger:   logger,
		loc:      loc,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// Run polls enabled schedules every 30s and fires due schedules with minute-level idempotency keys.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Tick(ctx, s.now())
		}
	}
}

// Tick evaluates all enabled schedules at instant now and dispatches matching ones.
func (s *Service) Tick(ctx context.Context, now time.Time) {
	if s.jobs == nil {
		return
	}
	list, err := s.loadEnabledSchedules(ctx, now)
	if err != nil {
		s.logger.Warn("list enabled schedules failed", "err", err)
		return
	}
	minuteKey := now.In(s.loc).Format("200601021504")
	for _, r := range list {
		expr, err := ParseCron(r.CronExpr)
		if err != nil {
			continue
		}
		if !expr.Matches(now, s.loc) {
			continue
		}
		if r.LastRunAt != nil && r.LastRunAt.In(s.loc).Format("200601021504") == minuteKey {
			continue
		}
		if _, err := s.dispatch(ctx, r, now, fmt.Sprintf("schedule:%s:%s", r.ID, minuteKey), "scheduler"); err != nil {
			s.logger.Warn("scheduled job dispatch failed", "schedule_id", r.ID, "name", r.Name, "err", err)
		}
	}
}

// RunNow triggers a schedule immediately on demand.
func (s *Service) RunNow(ctx context.Context, actor, idStr string) (ScheduleView, string, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return ScheduleView{}, "", domain.NewError(domain.ErrNotFound, "schedule not found")
	}
	r, err := s.repo.GetScheduleByID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ScheduleView{}, "", domain.NewError(domain.ErrNotFound, "schedule not found")
		}
		return ScheduleView{}, "", domain.WrapError(domain.ErrInternal, "get schedule", err)
	}
	now := s.now()
	jobID, err := s.dispatch(ctx, r, now, fmt.Sprintf("schedule-manual:%s:%d", r.ID, now.UnixNano()), actor)
	if err != nil {
		return ScheduleView{}, "", err
	}
	updated, err := s.repo.GetScheduleByID(ctx, id)
	if err != nil {
		return toView(r), jobID, nil
	}
	return toView(updated), jobID, nil
}

func (s *Service) dispatch(ctx context.Context, r Record, now time.Time, idempKey, actor string) (string, error) {
	kind, ok := validActionKinds[r.ActionKind]
	if !ok {
		errMsg := "invalid action kind: " + r.ActionKind
		st := "failed"
		_ = s.repo.RecordScheduleRun(ctx, r.ID, now, nil, &st, &errMsg)
		return "", domain.NewError(domain.ErrValidation, errMsg)
	}
	if len(r.TargetMachineIDs) == 0 {
		errMsg := "no target machines configured"
		st := "failed"
		_ = s.repo.RecordScheduleRun(ctx, r.ID, now, nil, &st, &errMsg)
		return "", domain.NewError(domain.ErrValidation, errMsg)
	}

	targets := make([]jobs.JobTargetRef, 0, len(r.TargetMachineIDs))
	for _, mid := range r.TargetMachineIDs {
		name := mid.String()[:8]
		if s.resolver != nil {
			if resolved := s.resolver.ResolveMachineName(ctx, mid); resolved != "" {
				name = resolved
			}
		}
		targets = append(targets, jobs.JobTargetRef{MachineID: mid.String(), MachineName: name})
	}

	jv, _, err := s.jobs.Enqueue(ctx, jobs.EnqueueRequest{
		ActorID:        uuid.Nil.String(),
		ActorName:      actor,
		Kind:           kind,
		Action:         r.Action,
		Canary:         false,
		Concurrency:    min(8, len(targets)),
		IdempotencyKey: idempKey,
		Targets:        targets,
	})
	if err != nil {
		st := "failed"
		msg := err.Error()
		_ = s.repo.RecordScheduleRun(ctx, r.ID, now, nil, &st, &msg)
		return "", err
	}
	jid, err := uuid.Parse(jv.ID)
	var jidPtr *uuid.UUID
	if err == nil {
		jidPtr = &jid
	}
	st := "dispatched"
	_ = s.repo.RecordScheduleRun(ctx, r.ID, now, jidPtr, &st, nil)
	s.invalidateCache()
	return jv.ID, nil
}

// ListSchedules lists schedules optionally scoped by farm_id.
func (s *Service) ListSchedules(ctx context.Context, farmIDStr string) ([]ScheduleView, error) {
	var farmID *uuid.UUID
	if strings.TrimSpace(farmIDStr) != "" {
		id, err := uuid.Parse(strings.TrimSpace(farmIDStr))
		if err != nil {
			return nil, domain.NewError(domain.ErrValidation, "invalid farm_id")
		}
		farmID = &id
	}
	rows, err := s.repo.ListSchedules(ctx, farmID)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list schedules", err)
	}
	out := make([]ScheduleView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toView(r))
	}
	return out, nil
}

// CreateSchedule validates and inserts a new schedule.
func (s *Service) CreateSchedule(ctx context.Context, in ScheduleInput) (ScheduleView, error) {
	rec, err := s.buildRecord(uuid.New(), in, s.now())
	if err != nil {
		return ScheduleView{}, err
	}
	created, err := s.repo.CreateSchedule(ctx, rec)
	if err != nil {
		return ScheduleView{}, domain.WrapError(domain.ErrInternal, "create schedule", err)
	}
	s.invalidateCache()
	return toView(created), nil
}

// UpdateSchedule validates and updates an existing schedule.
func (s *Service) UpdateSchedule(ctx context.Context, idStr string, in ScheduleInput) (ScheduleView, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return ScheduleView{}, domain.NewError(domain.ErrNotFound, "schedule not found")
	}
	rec, err := s.buildRecord(id, in, s.now())
	if err != nil {
		return ScheduleView{}, err
	}
	updated, err := s.repo.UpdateSchedule(ctx, rec)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ScheduleView{}, domain.NewError(domain.ErrNotFound, "schedule not found")
		}
		return ScheduleView{}, domain.WrapError(domain.ErrInternal, "update schedule", err)
	}
	s.invalidateCache()
	return toView(updated), nil
}

// DeleteSchedule deletes a schedule by ID.
func (s *Service) DeleteSchedule(ctx context.Context, idStr string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "schedule not found")
	}
	rows, err := s.repo.DeleteSchedule(ctx, id)
	if err != nil {
		return domain.WrapError(domain.ErrInternal, "delete schedule", err)
	}
	if rows == 0 {
		return domain.NewError(domain.ErrNotFound, "schedule not found")
	}
	s.invalidateCache()
	return nil
}

func (s *Service) buildRecord(id uuid.UUID, in ScheduleInput, now time.Time) (Record, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Record{}, domain.NewError(domain.ErrValidation, "schedule name is required")
	}
	if _, err := ParseCron(in.CronExpr); err != nil {
		return Record{}, domain.NewError(domain.ErrValidation, "invalid cron_expr: "+err.Error())
	}
	if _, ok := validActionKinds[in.ActionKind]; !ok {
		return Record{}, domain.NewError(domain.ErrValidation, "invalid action_kind: "+in.ActionKind)
	}
	farmID := defaultFarmID
	if strings.TrimSpace(in.FarmID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(in.FarmID))
		if err != nil {
			return Record{}, domain.NewError(domain.ErrValidation, "invalid farm_id")
		}
		farmID = parsed
	}
	targetIDs := make([]uuid.UUID, 0, len(in.TargetMachineIDs))
	for _, s := range in.TargetMachineIDs {
		mid, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			return Record{}, domain.NewError(domain.ErrValidation, "invalid target machine id: "+s)
		}
		targetIDs = append(targetIDs, mid)
	}
	act := in.Action
	if len(act) == 0 {
		act = json.RawMessage(`{}`)
	}
	return Record{
		ID:               id,
		FarmID:           farmID,
		Name:             name,
		Enabled:          in.Enabled,
		CronExpr:         strings.TrimSpace(in.CronExpr),
		ActionKind:       in.ActionKind,
		Action:           act,
		TargetMachineIDs: targetIDs,
		CreatedAt:        now,
		UpdatedAt:        now,
	}, nil
}

func toView(r Record) ScheduleView {
	targets := make([]string, 0, len(r.TargetMachineIDs))
	for _, id := range r.TargetMachineIDs {
		targets = append(targets, id.String())
	}
	var lastJob *string
	if r.LastJobID != nil {
		s := r.LastJobID.String()
		lastJob = &s
	}
	act := r.Action
	if len(act) == 0 {
		act = json.RawMessage(`{}`)
	}
	return ScheduleView{
		ID:               r.ID.String(),
		FarmID:           r.FarmID.String(),
		Name:             r.Name,
		Enabled:          r.Enabled,
		CronExpr:         r.CronExpr,
		ActionKind:       r.ActionKind,
		Action:           act,
		TargetMachineIDs: targets,
		LastRunAt:        r.LastRunAt,
		LastJobID:        lastJob,
		LastStatus:       r.LastStatus,
		LastError:        r.LastError,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}
