package jobs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
)

type fakePolicyReader struct {
	machines []fleet.MachineView
}

func (f *fakePolicyReader) ListMachines(context.Context) ([]fleet.MachineView, error) {
	return f.machines, nil
}
func (f *fakePolicyReader) GetMachine(_ context.Context, id string) (fleet.MachineView, error) {
	for _, m := range f.machines {
		if m.ID == id {
			return m, nil
		}
	}
	return fleet.MachineView{}, domain.NewError(domain.ErrNotFound, "not found")
}

type fakeJobEnqueuer struct {
	reqs []EnqueueRequest
}

func (f *fakeJobEnqueuer) Enqueue(_ context.Context, req EnqueueRequest) (JobView, bool, error) {
	f.reqs = append(f.reqs, req)
	return JobView{ID: uuid.NewString(), Kind: req.Kind}, true, nil
}

func TestBMCHealer_OfflineCycleAndCooldownAndControllerGuard(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	old := now.Add(-5 * time.Minute)
	rigID := uuid.NewString()
	ctrlID := uuid.NewString()

	reader := &fakePolicyReader{
		machines: []fleet.MachineView{
			{
				ID:        rigID,
				Name:      "gpu-rig-01",
				BMCConfig: json.RawMessage(`{"provider":"redfish","url":"https://10.0.0.10"}`),
				Policy:    json.RawMessage(`{"enabled":true,"bad_timeout_sec":120,"allow_bmc_recovery":true,"bmc_recovery_cooldown_s":1800}`),
				Status: fleet.MachineStatusView{
					Online:        false,
					OfflineReason: string(domain.OfflineReasonHeartbeatTimeout),
					OfflineSince:  &old,
				},
			},
			{
				ID:           ctrlID,
				Name:         "controller-01",
				IsController: true,
				BMCConfig:    json.RawMessage(`{"provider":"ipmi","host":"10.0.0.1"}`),
				Policy:       json.RawMessage(`{"enabled":true,"allow_bmc_recovery":true}`),
				Status: fleet.MachineStatusView{
					Online:        false,
					OfflineReason: string(domain.OfflineReasonHeartbeatTimeout),
					OfflineSince:  &old,
				},
			},
		},
	}

	enq := &fakeJobEnqueuer{}
	healer := NewBMCHealer(reader, enq, nil)
	healer.now = func() time.Time { return now }

	// First check triggers power cycle ONLY for gpu-rig-01 (controller guarded).
	healer.HandleOfflineCheck(context.Background())
	if len(enq.reqs) != 1 {
		t.Fatalf("expected 1 BMC recovery job, got %d", len(enq.reqs))
	}
	if enq.reqs[0].Kind != domain.JobKindPower || enq.reqs[0].Targets[0].MachineID != rigID {
		t.Fatalf("unexpected recovery request: %+v", enq.reqs[0])
	}

	// Second check within cooldown does not duplicate.
	now = now.Add(5 * time.Minute)
	healer.HandleOfflineCheck(context.Background())
	if len(enq.reqs) != 1 {
		t.Fatalf("expected cooldown to suppress duplicate recovery, got %d", len(enq.reqs))
	}

	// Immediate event after cooldown triggers again.
	now = now.Add(30 * time.Minute)
	id, _ := uuid.Parse(rigID)
	healer.HandleAgentEvent(context.Background(), id, "watchdog.host_reboot_failed")
	if len(enq.reqs) != 2 {
		t.Fatalf("expected 2nd recovery job after cooldown, got %d", len(enq.reqs))
	}
}
