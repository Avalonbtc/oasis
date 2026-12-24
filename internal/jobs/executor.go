package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/bmc"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

// AgentClient is the narrow contract satisfied by *agenthub.Hub.
type AgentClient interface {
	IsConnected(machineID uuid.UUID) bool
	DispatchOp(ctx context.Context, machineID uuid.UUID, op protocol.OpDispatch, onProgress func(protocol.OpProgress)) (protocol.OpResult, error)
}

// FleetExecClient is the narrow contract satisfied by *fleet.Service.
type FleetExecClient interface {
	GetMachineExecCredentials(ctx context.Context, machineID uuid.UUID) (fleet.MachineExecCredentials, error)
	BootstrapAgent(ctx context.Context, actor, machineID string, in fleet.BootstrapInput) (fleet.BootstrapResult, error)
}

// FlightCompiler is the narrow contract satisfied by *flights.Service.
type FlightCompiler interface {
	CompileSheetForMachine(ctx context.Context, sheetIDStr, workerName string) (json.RawMessage, error)
}

// DeploymentRecorder persists successful flight-sheet deployments.
type DeploymentRecorder interface {
	RecordDeployment(ctx context.Context, jobID, machineID uuid.UUID, sheetID *uuid.UUID, snapshot json.RawMessage) error
}

// BIOSSnapshotStore persists and reads BIOS snapshots for bios_read / bios_write jobs.
type BIOSSnapshotStore interface {
	GetBIOSSettings(ctx context.Context, machineID uuid.UUID) ([]bmc.BIOSSetting, error)
	SaveBIOSSnapshot(ctx context.Context, machineID uuid.UUID, revision *string, licenses []string, settings []bmc.BIOSSetting, pending map[string]string, opID *uuid.UUID, at time.Time) error
}

// MultiExecutor routes all 9 Oasis job kinds to AgentHub, fleet SSH, flights compiler, BMC, and Supermicro SUM.
type MultiExecutor struct {
	Agent      AgentClient
	Fleet      FleetExecClient
	Flights    FlightCompiler
	DeployRec  DeploymentRecorder
	BIOSStore  BIOSSnapshotStore
	TLSCache   *bmc.TLSClientCache
	SUMPath    string
	SUMWorkDir string
	PowerFn    func(ctx context.Context, cfg bmc.Config, action string) (string, error)
	Now        func() time.Time
}

// ExecuteTarget dispatches a single job target according to job.Kind.
func (e *MultiExecutor) ExecuteTarget(ctx context.Context, job JobView, target TargetView) TargetOutcome {
	machineID, err := uuid.Parse(target.MachineID)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "invalid machine_id"}
	}

	switch job.Kind {
	case domain.JobKindApply:
		return e.execApply(ctx, job, target, machineID)
	case domain.JobKindMiner, domain.JobKindCommand, domain.JobKindAdopt, domain.JobKindUpgradeAgent,
		domain.JobKindOC, domain.JobKindAutofan:
		return e.execAgentOp(ctx, machineID, target.OperationID, string(job.Kind), job.Action)
	case domain.JobKindBootstrap:
		return e.execBootstrap(ctx, job, target)
	case domain.JobKindPower:
		return e.execPower(ctx, job, machineID)
	case domain.JobKindBIOSRead:
		return e.execBIOSRead(ctx, job, target, machineID)
	case domain.JobKindBIOSWrite:
		return e.execBIOSWrite(ctx, job, target, machineID)
	default:
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "unsupported job kind: " + string(job.Kind)}
	}
}

func (e *MultiExecutor) execApply(ctx context.Context, job JobView, target TargetView, machineID uuid.UUID) TargetOutcome {
	if e.Flights == nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "flight compiler unavailable"}
	}
	var action struct {
		SheetID string `json:"sheet_id"`
	}
	if err := json.Unmarshal(job.Action, &action); err != nil || action.SheetID == "" {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "apply job requires action.sheet_id"}
	}
	compiled, err := e.Flights.CompileSheetForMachine(ctx, action.SheetID, target.MachineName)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
	}
	outcome := e.execAgentOp(ctx, machineID, target.OperationID, string(domain.JobKindApply), compiled)
	if outcome.Status == domain.TargetStatusSucceeded && e.DeployRec != nil {
		jid, _ := uuid.Parse(job.ID)
		sid, err := uuid.Parse(action.SheetID)
		var sidPtr *uuid.UUID
		if err == nil {
			sidPtr = &sid
		}
		_ = e.DeployRec.RecordDeployment(ctx, jid, machineID, sidPtr, compiled)
	}
	return outcome
}

func (e *MultiExecutor) execAgentOp(ctx context.Context, machineID uuid.UUID, opID, kind string, payload json.RawMessage) TargetOutcome {
	if e.Agent == nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "agent hub unavailable"}
	}
	res, err := e.Agent.DispatchOp(ctx, machineID, protocol.OpDispatch{
		OperationID: opID,
		Kind:        kind,
		Payload:     payload,
	}, nil)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return TargetOutcome{Status: domain.TargetStatusCancelled, Error: err.Error()}
		}
		if errors.Is(err, agenthub.ErrMachineOffline) {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: "machine agent is offline"}
		}
		return TargetOutcome{Status: domain.TargetStatusUnknown, Error: err.Error()}
	}

	status := domain.TargetStatus(res.Status)
	if !status.Terminal() {
		status = domain.TargetStatusUnknown
	}
	return TargetOutcome{
		Status:    status,
		Output:    res.Output,
		Truncated: res.Truncated,
		Result:    res.Result,
		Error:     res.Error,
	}
}

func (e *MultiExecutor) execBootstrap(ctx context.Context, job JobView, target TargetView) TargetOutcome {
	if e.Fleet == nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "fleet service unavailable"}
	}
	var in fleet.BootstrapInput
	if err := json.Unmarshal(job.Action, &in); err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "invalid bootstrap action payload"}
	}
	res, err := e.Fleet.BootstrapAgent(ctx, job.ActorName, target.MachineID, in)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Output: res.Output, Error: err.Error()}
	}
	raw, _ := json.Marshal(res)
	return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: res.Output, Result: raw}
}

func (e *MultiExecutor) execPower(ctx context.Context, job JobView, machineID uuid.UUID) TargetOutcome {
	if e.Fleet == nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "fleet service unavailable"}
	}
	var action struct {
		Action          string `json:"action"` // "on" | "off" | "cycle" | "reset" | "soft" | "ForceRestart" | "ForceOff"
		AllowController bool   `json:"allow_controller"`
	}
	if err := json.Unmarshal(job.Action, &action); err != nil || action.Action == "" {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "power job requires action.action"}
	}

	creds, err := e.Fleet.GetMachineExecCredentials(ctx, machineID)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
	}
	// Safety guard: never power-off/reboot the control-plane host unless explicitly overridden.
	if creds.IsController && !action.AllowController && action.Action != "on" {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "refusing destructive power action on controller host without allow_controller=true"}
	}
	if len(creds.BMCConfig) == 0 || string(creds.BMCConfig) == "null" {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "machine has no BMC configuration"}
	}
	var cfg bmc.Config
	if err := json.Unmarshal(creds.BMCConfig, &cfg); err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "invalid machine bmc_config"}
	}
	cfg.Password = creds.BMCSecret

	if e.PowerFn != nil {
		out, err := e.PowerFn(ctx, cfg, action.Action)
		if err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Output: out, Error: err.Error()}
		}
		return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: out}
	}

	switch cfg.Provider {
	case "redfish":
		resetType := mapRedfishReset(action.Action)
		if err := bmc.RedfishPowerAction(ctx, e.TLSCache, cfg, resetType); err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
		return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: "redfish reset dispatched: " + resetType}
	case "ipmi":
		out, err := bmc.RunIPMIPower(ctx, cfg, action.Action)
		if err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Output: out, Error: err.Error()}
		}
		return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: out}
	default:
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "unsupported BMC provider: " + cfg.Provider}
	}
}

// BIOSPendingGetter is optionally implemented by BIOSSnapshotStore to read pending BIOS changes.
type BIOSPendingGetter interface {
	GetBIOSPending(ctx context.Context, machineID uuid.UUID) (map[string]string, error)
}

func (e *MultiExecutor) nowTime() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *MultiExecutor) loadBMCConfig(ctx context.Context, machineID uuid.UUID) (bmc.Config, error) {
	creds, err := e.Fleet.GetMachineExecCredentials(ctx, machineID)
	if err != nil {
		return bmc.Config{}, err
	}
	if len(creds.BMCConfig) == 0 || string(creds.BMCConfig) == "null" {
		return bmc.Config{}, errors.New("machine has no BMC configuration")
	}
	var cfg bmc.Config
	if err := json.Unmarshal(creds.BMCConfig, &cfg); err != nil {
		return bmc.Config{}, errors.New("invalid machine bmc_config")
	}
	cfg.Password = creds.BMCSecret
	return cfg, nil
}

func (e *MultiExecutor) execBIOSRead(ctx context.Context, job JobView, target TargetView, machineID uuid.UUID) TargetOutcome {
	if e.BIOSStore == nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "BIOS snapshot store unavailable"}
	}
	var action struct {
		DiscardPending bool `json:"discard_pending"`
	}
	_ = json.Unmarshal(job.Action, &action)

	// Real hardware read via Supermicro SUM when configured on controller.
	if e.SUMPath != "" && e.Fleet != nil {
		cfg, err := e.loadBMCConfig(ctx, machineID)
		if err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
		workDir := e.SUMWorkDir
		if workDir == "" {
			workDir = "/var/lib/oasis/sum"
		}
		res, err := bmc.RunSUMReadBIOS(ctx, e.SUMPath, workDir, machineID.String(), target.OperationID, cfg)
		if err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: bmc.RedactSecret(err.Error(), cfg.Password)}
		}
		pending := map[string]string{}
		if !action.DiscardPending {
			if pg, ok := e.BIOSStore.(BIOSPendingGetter); ok {
				if p, perr := pg.GetBIOSPending(ctx, machineID); perr == nil && len(p) > 0 {
					vals := make(map[string]string, len(res.Settings))
					for _, s := range res.Settings {
						if s.ID != "" {
							vals[s.ID] = s.Value
						}
						vals[s.Name] = s.Value
					}
					allMatch := true
					for k, want := range p {
						if vals[k] != want {
							allMatch = false
							break
						}
					}
					if !allMatch {
						pending = p
					}
				}
			}
		}
		rev := bmc.ComputeBIOSRevision(res.Settings, pending)
		opID, _ := uuid.Parse(target.OperationID)
		if err := e.BIOSStore.SaveBIOSSnapshot(ctx, machineID, &rev, res.Licenses, res.Settings, pending, &opID, e.nowTime()); err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
		raw, _ := json.Marshal(map[string]any{
			"count":             len(res.Settings),
			"licenses":          res.Licenses,
			"revision":          rev,
			"pending":           pending,
			"discarded_pending": action.DiscardPending,
		})
		return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: res.Output, Result: raw}
	}

	settings, err := e.BIOSStore.GetBIOSSettings(ctx, machineID)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
	}
	if action.DiscardPending {
		opID, _ := uuid.Parse(target.OperationID)
		if err := e.BIOSStore.SaveBIOSSnapshot(ctx, machineID, nil, nil, settings, map[string]string{}, &opID, e.nowTime()); err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
	}
	raw, _ := json.Marshal(map[string]any{"settings": settings, "count": len(settings), "discarded_pending": action.DiscardPending})
	return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: fmt.Sprintf("read %d BIOS settings", len(settings)), Result: raw}
}

// BIOSRevisionGetter is optionally implemented by BIOSSnapshotStore to enforce optimistic revision checks on bios_write.
type BIOSRevisionGetter interface {
	GetBIOSRevision(ctx context.Context, machineID uuid.UUID) (string, error)
}

func (e *MultiExecutor) execBIOSWrite(ctx context.Context, job JobView, target TargetView, machineID uuid.UUID) TargetOutcome {
	if e.BIOSStore == nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "BIOS snapshot store unavailable"}
	}
	var action struct {
		Revision string            `json:"revision"`
		Changes  map[string]string `json:"changes"`
		Settings map[string]string `json:"settings"`
	}
	if err := json.Unmarshal(job.Action, &action); err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "invalid bios_write action payload"}
	}
	desired := action.Changes
	if len(desired) == 0 {
		desired = action.Settings
	}
	if len(desired) == 0 {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: "bios_write requires non-empty action.changes or action.settings map"}
	}
	if action.Revision != "" {
		if revStore, ok := e.BIOSStore.(BIOSRevisionGetter); ok {
			curRev, err := revStore.GetBIOSRevision(ctx, machineID)
			if err != nil {
				return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
			}
			if curRev != "" && curRev != action.Revision {
				return TargetOutcome{Status: domain.TargetStatusFailed, Error: fmt.Sprintf("bios revision conflict: expected %q, got %q", action.Revision, curRev)}
			}
		}
	}
	current, err := e.BIOSStore.GetBIOSSettings(ctx, machineID)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
	}
	opID, _ := uuid.Parse(target.OperationID)
	now := e.nowTime()

	// Real hardware write via Supermicro SUM when configured on controller.
	if e.SUMPath != "" && e.Fleet != nil {
		if pg, ok := e.BIOSStore.(BIOSPendingGetter); ok {
			if p, perr := pg.GetBIOSPending(ctx, machineID); perr == nil && len(p) > 0 {
				return TargetOutcome{Status: domain.TargetStatusFailed, Error: "existing pending BIOS changes detected; reboot and read back first"}
			}
		}
		cfg, err := e.loadBMCConfig(ctx, machineID)
		if err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
		// Validate & persist pending intent BEFORE invoking SUM so uncertain failures always expose pending state.
		if _, _, err := bmc.BuildChangeAndRollbackXML(current, desired); err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
		pendingRev := bmc.ComputeBIOSRevision(current, desired)
		if err := e.BIOSStore.SaveBIOSSnapshot(ctx, machineID, &pendingRev, nil, current, desired, &opID, now); err != nil {
			return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
		}
		workDir := e.SUMWorkDir
		if workDir == "" {
			workDir = "/var/lib/oasis/sum"
		}
		res, err := bmc.RunSUMWriteBIOS(ctx, e.SUMPath, workDir, machineID.String(), target.OperationID, cfg, current, desired)
		if err != nil {
			return TargetOutcome{Status: domain.TargetStatusUnknown, Error: bmc.RedactSecret(err.Error(), cfg.Password)}
		}
		_ = e.BIOSStore.SaveBIOSSnapshot(ctx, machineID, &pendingRev, res.Licenses, current, desired, &opID, now)
		raw, _ := json.Marshal(map[string]any{
			"change_xml":   string(res.ChangeXML),
			"rollback_xml": string(res.RollbackXML),
			"licenses":     res.Licenses,
			"pending":      desired,
		})
		return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: res.Output, Result: raw}
	}

	changeXML, rollbackXML, err := bmc.BuildChangeAndRollbackXML(current, desired)
	if err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
	}
	var revPtr *string
	if action.Revision != "" {
		revPtr = &action.Revision
	}
	if err := e.BIOSStore.SaveBIOSSnapshot(ctx, machineID, revPtr, nil, current, desired, &opID, now); err != nil {
		return TargetOutcome{Status: domain.TargetStatusFailed, Error: err.Error()}
	}
	raw, _ := json.Marshal(map[string]string{
		"change_xml":   string(changeXML),
		"rollback_xml": string(rollbackXML),
	})
	return TargetOutcome{Status: domain.TargetStatusSucceeded, Output: "prepared BIOS change and rollback XML", Result: raw}
}

func mapRedfishReset(action string) string {
	switch action {
	case "on":
		return "On"
	case "off":
		return "ForceOff"
	case "soft":
		return "GracefulShutdown"
	case "cycle":
		return "PowerCycle"
	case "reset":
		return "ForceRestart"
	default:
		return action
	}
}
