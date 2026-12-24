package schedules

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/jobs"
)

func TestParseCronAndMatches(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.UTC
	}
	expr, err := ParseCron("*/15 8-18 * * 1-5")
	if err != nil {
		t.Fatalf("parse cron: %v", err)
	}

	// Wednesday 2026-01-07 09:30 Asia/Shanghai
	hit := time.Date(2026, 1, 7, 9, 30, 0, 0, loc)
	if !expr.Matches(hit, loc) {
		t.Fatalf("expected match at %v", hit)
	}
	// Wrong minute
	miss1 := time.Date(2026, 1, 7, 9, 31, 0, 0, loc)
	if expr.Matches(miss1, loc) {
		t.Fatalf("did not expect match at %v", miss1)
	}
	// Sunday
	miss2 := time.Date(2026, 1, 4, 9, 30, 0, 0, loc)
	if expr.Matches(miss2, loc) {
		t.Fatalf("did not expect match on Sunday %v", miss2)
	}
	if _, err := ParseCron("bad cron"); err == nil {
		t.Fatal("expected error for invalid cron expression")
	}
}

type memSchedRepo struct {
	recs map[uuid.UUID]Record
}

func (m *memSchedRepo) ListSchedules(context.Context, *uuid.UUID) ([]Record, error) {
	var out []Record
	for _, r := range m.recs {
		out = append(out, r)
	}
	return out, nil
}
func (m *memSchedRepo) ListEnabledSchedules(context.Context) ([]Record, error) {
	var out []Record
	for _, r := range m.recs {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *memSchedRepo) GetScheduleByID(_ context.Context, id uuid.UUID) (Record, error) {
	r, ok := m.recs[id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return r, nil
}
func (m *memSchedRepo) CreateSchedule(_ context.Context, r Record) (Record, error) {
	m.recs[r.ID] = r
	return r, nil
}
func (m *memSchedRepo) UpdateSchedule(_ context.Context, r Record) (Record, error) {
	m.recs[r.ID] = r
	return r, nil
}
func (m *memSchedRepo) RecordScheduleRun(_ context.Context, id uuid.UUID, at time.Time, jobID *uuid.UUID, status, errMsg *string) error {
	r := m.recs[id]
	r.LastRunAt = &at
	r.LastJobID = jobID
	r.LastStatus = status
	r.LastError = errMsg
	m.recs[id] = r
	return nil
}
func (m *memSchedRepo) DeleteSchedule(_ context.Context, id uuid.UUID) (int64, error) {
	delete(m.recs, id)
	return 1, nil
}

type fakeDisp struct {
	reqs []jobs.EnqueueRequest
}

func (f *fakeDisp) Enqueue(_ context.Context, req jobs.EnqueueRequest) (jobs.JobView, bool, error) {
	f.reqs = append(f.reqs, req)
	return jobs.JobView{ID: uuid.NewString(), Kind: req.Kind}, true, nil
}

func TestService_TickIdempotentWithinMinute(t *testing.T) {
	repo := &memSchedRepo{recs: make(map[uuid.UUID]Record)}
	disp := &fakeDisp{}
	svc := NewService(repo, disp, nil, nil)

	mid := uuid.New()
	_, err := svc.CreateSchedule(context.Background(), ScheduleInput{
		Name:             "Night OC",
		Enabled:          true,
		CronExpr:         "0 22 * * *",
		ActionKind:       "miner",
		Action:           json.RawMessage(`{"action":"restart"}`),
		TargetMachineIDs: []string{mid.String()},
	})
	if err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	loc, _ := time.LoadLocation("Asia/Shanghai")
	at := time.Date(2026, 1, 7, 22, 0, 10, 0, loc)
	svc.Tick(context.Background(), at)
	svc.Tick(context.Background(), at.Add(25*time.Second))
	if len(disp.reqs) != 1 {
		t.Fatalf("expected 1 dispatched job in same minute, got %d", len(disp.reqs))
	}
}
