package jobs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/bmc"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

type mockAgentClient struct {
	offline bool
	lastOp  protocol.OpDispatch
}

func (m *mockAgentClient) IsConnected(uuid.UUID) bool { return !m.offline }
func (m *mockAgentClient) DispatchOp(_ context.Context, _ uuid.UUID, op protocol.OpDispatch, _ func(protocol.OpProgress)) (protocol.OpResult, error) {
	if m.offline {
		return protocol.OpResult{}, agenthub.ErrMachineOffline
	}
	m.lastOp = op
	return protocol.OpResult{OperationID: op.OperationID, Status: "succeeded", Output: "agent-ok"}, nil
}

type mockFleetExec struct {
	creds fleet.MachineExecCredentials
}

func (m *mockFleetExec) GetMachineExecCredentials(context.Context, uuid.UUID) (fleet.MachineExecCredentials, error) {
	return m.creds, nil
}
func (m *mockFleetExec) BootstrapAgent(context.Context, string, string, fleet.BootstrapInput) (fleet.BootstrapResult, error) {
	return fleet.BootstrapResult{Arch: "amd64", Output: "bootstrapped"}, nil
}

type mockCompiler struct{}

func (mockCompiler) CompileSheetForMachine(context.Context, string, string) (json.RawMessage, error) {
	return json.RawMessage(`{"sheet_id":"s1","tasks":[]}`), nil
}

type mockDeployRec struct{ recorded int }

func (m *mockDeployRec) RecordDeployment(context.Context, uuid.UUID, uuid.UUID, *uuid.UUID, json.RawMessage) error {
	m.recorded++
	return nil
}

type mockBIOSStore struct {
	settings []bmc.BIOSSetting
	pending  map[string]string
	revision string
}

func (m *mockBIOSStore) GetBIOSSettings(context.Context, uuid.UUID) ([]bmc.BIOSSetting, error) {
	return m.settings, nil
}
func (m *mockBIOSStore) GetBIOSRevision(context.Context, uuid.UUID) (string, error) {
	return m.revision, nil
}
func (m *mockBIOSStore) SaveBIOSSnapshot(_ context.Context, _ uuid.UUID, rev *string, _ []string, _ []bmc.BIOSSetting, pending map[string]string, _ *uuid.UUID, _ time.Time) error {
	m.pending = pending
	if rev != nil {
		m.revision = *rev
	}
	return nil
}

func TestMultiExecutorAllJobKinds(t *testing.T) {
	mid := uuid.New()
	sheetID := uuid.NewString()
	agentMock := &mockAgentClient{}
	deployRec := &mockDeployRec{}
	biosStore := &mockBIOSStore{settings: []bmc.BIOSSetting{{Name: "Above 4G Decoding", Value: "Disabled"}}}
	fleetMock := &mockFleetExec{creds: fleet.MachineExecCredentials{
		ID:           mid,
		IsController: true,
		BMCConfig:    json.RawMessage(`{"provider":"redfish","url":"https://10.0.0.9"}`),
	}}

	ex := &MultiExecutor{
		Agent:     agentMock,
		Fleet:     fleetMock,
		Flights:   mockCompiler{},
		DeployRec: deployRec,
		BIOSStore: biosStore,
		PowerFn: func(_ context.Context, _ bmc.Config, action string) (string, error) {
			return "powered:" + action, nil
		},
	}

	target := TargetView{ID: uuid.NewString(), MachineID: mid.String(), MachineName: "rig-01", OperationID: uuid.NewString()}

	// 1. apply compiles & records deployment version.
	out := ex.ExecuteTarget(context.Background(), JobView{ID: uuid.NewString(), Kind: domain.JobKindApply, Action: json.RawMessage(`{"sheet_id":"` + sheetID + `"}`)}, target)
	if out.Status != domain.TargetStatusSucceeded || deployRec.recorded != 1 {
		t.Fatalf("apply failed: %+v recorded=%d", out, deployRec.recorded)
	}

	// 2. command dispatches to agent; offline agent fails cleanly.
	agentMock.offline = true
	outOff := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindCommand, Action: json.RawMessage(`{"cmd":"uptime"}`)}, target)
	if outOff.Status != domain.TargetStatusFailed {
		t.Fatalf("expected failed when agent offline, got %s", outOff.Status)
	}
	agentMock.offline = false
	for _, k := range []domain.JobKind{domain.JobKindMiner, domain.JobKindCommand, domain.JobKindAdopt, domain.JobKindUpgradeAgent} {
		o := ex.ExecuteTarget(context.Background(), JobView{Kind: k, Action: json.RawMessage(`{}`)}, target)
		if o.Status != domain.TargetStatusSucceeded {
			t.Fatalf("kind %s failed: %+v", k, o)
		}
	}

	// 3. bootstrap via fleet.
	bOut := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindBootstrap, Action: json.RawMessage(`{"server_url":"https://x","download_base":"https://x/d"}`)}, target)
	if bOut.Status != domain.TargetStatusSucceeded {
		t.Fatalf("bootstrap failed: %+v", bOut)
	}

	// 4. power refuses controller host shutdown unless allow_controller=true.
	pRefused := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindPower, Action: json.RawMessage(`{"action":"off"}`)}, target)
	if pRefused.Status != domain.TargetStatusFailed {
		t.Fatalf("expected controller power off refused, got %+v", pRefused)
	}
	pAllowed := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindPower, Action: json.RawMessage(`{"action":"reset","allow_controller":true}`)}, target)
	if pAllowed.Status != domain.TargetStatusSucceeded || pAllowed.Output != "powered:reset" {
		t.Fatalf("expected allowed power reset succeeded, got %+v", pAllowed)
	}

	// 5. bios_read & bios_write.
	br := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindBIOSRead}, target)
	if br.Status != domain.TargetStatusSucceeded {
		t.Fatalf("bios_read failed: %+v", br)
	}
	bw := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindBIOSWrite, Action: json.RawMessage(`{"settings":{"Above 4G Decoding":"Enabled"}}`)}, target)
	if bw.Status != domain.TargetStatusSucceeded || biosStore.pending["Above 4G Decoding"] != "Enabled" {
		t.Fatalf("bios_write failed: %+v pending=%+v", bw, biosStore.pending)
	}

	// HiveOS v1 compatible "changes" + revision conflict check + discard_pending.
	biosStore.revision = "rev-2"
	bwConflict := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindBIOSWrite, Action: json.RawMessage(`{"revision":"rev-1","changes":{"Above 4G Decoding":"Disabled"}}`)}, target)
	if bwConflict.Status != domain.TargetStatusFailed {
		t.Fatalf("expected revision conflict failure, got %+v", bwConflict)
	}
	bwOK := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindBIOSWrite, Action: json.RawMessage(`{"revision":"rev-2","changes":{"Above 4G Decoding":"Enabled"}}`)}, target)
	if bwOK.Status != domain.TargetStatusSucceeded {
		t.Fatalf("expected revision-matched bios_write succeeded, got %+v", bwOK)
	}
	brClear := ex.ExecuteTarget(context.Background(), JobView{Kind: domain.JobKindBIOSRead, Action: json.RawMessage(`{"discard_pending":true}`)}, target)
	if brClear.Status != domain.TargetStatusSucceeded || len(biosStore.pending) != 0 {
		t.Fatalf("expected discard_pending to clear pending map, got status=%s pending=%+v", brClear.Status, biosStore.pending)
	}
}
