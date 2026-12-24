package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

// MachinePolicyReader supplies machine snapshots for BMC 3-tier self-healing decisions.
type MachinePolicyReader interface {
	ListMachines(ctx context.Context) ([]fleet.MachineView, error)
	GetMachine(ctx context.Context, machineID string) (fleet.MachineView, error)
}

// JobEnqueuer enqueues recovery power-cycle jobs.
type JobEnqueuer interface {
	Enqueue(ctx context.Context, req EnqueueRequest) (JobView, bool, error)
}

// BMCHealer monitors hung/offline machines and triggers out-of-band BMC power cycle
// when Tier 1 (miner restart) and Tier 2 (OS reboot) cannot recover the host.
type BMCHealer struct {
	machines MachinePolicyReader
	jobs     JobEnqueuer
	logger   *slog.Logger
	now      func() time.Time

	mu           sync.Mutex
	lastAttempt  map[uuid.UUID]time.Time
	hasOfflineFn func() bool
	lastFullScan time.Time
}

// SetHasOfflineFn configures a cheap in-memory predicate so periodic checks skip DB queries
// when all machines are online (still performing a full safety sweep every 5 minutes).
func (h *BMCHealer) SetHasOfflineFn(fn func() bool) {
	h.mu.Lock()
	h.hasOfflineFn = fn
	h.mu.Unlock()
}

// NewBMCHealer constructs a BMCHealer.
func NewBMCHealer(machines MachinePolicyReader, jobs JobEnqueuer, logger *slog.Logger) *BMCHealer {
	if logger == nil {
		logger = slog.Default()
	}
	return &BMCHealer{
		machines:    machines,
		jobs:        jobs,
		logger:      logger,
		now:         func() time.Time { return time.Now().UTC() },
		lastAttempt: make(map[uuid.UUID]time.Time),
	}
}

// Run periodically checks offline machines eligible for Tier-3 BMC recovery.
func (h *BMCHealer) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			h.mu.Lock()
			fn := h.hasOfflineFn
			lastScan := h.lastFullScan
			h.mu.Unlock()
			now := h.now()
			if fn != nil && !fn() && !lastScan.IsZero() && now.Sub(lastScan) < 5*time.Minute {
				continue
			}
			h.HandleOfflineCheck(ctx)
			h.mu.Lock()
			h.lastFullScan = now
			h.mu.Unlock()
		}
	}
}

// HandleOfflineCheck scans all machines and enqueues BMC power cycles for eligible hung hosts.
func (h *BMCHealer) HandleOfflineCheck(ctx context.Context) {
	if h.machines == nil || h.jobs == nil {
		return
	}
	list, err := h.machines.ListMachines(ctx)
	if err != nil {
		h.logger.Warn("bmc healer list machines failed", "err", err)
		return
	}
	now := h.now()
	for _, m := range list {
		if m.Status.Online || m.Status.OfflineReason != string(domain.OfflineReasonHeartbeatTimeout) || m.Status.OfflineSince == nil {
			continue
		}
		h.maybeRecover(ctx, m, now, false, "heartbeat_timeout")
	}
}

// HandleAgentEvent reacts immediately to watchdog.host_reboot_failed events emitted by the agent.
func (h *BMCHealer) HandleAgentEvent(ctx context.Context, machineID uuid.UUID, code string) {
	if code != "watchdog.host_reboot_failed" || h.machines == nil || h.jobs == nil {
		return
	}
	m, err := h.machines.GetMachine(ctx, machineID.String())
	if err != nil {
		h.logger.Warn("bmc healer get machine failed", "machine_id", machineID, "err", err)
		return
	}
	h.maybeRecover(ctx, m, h.now(), true, code)
}

func (h *BMCHealer) maybeRecover(ctx context.Context, m fleet.MachineView, now time.Time, immediate bool, reason string) {
	if m.IsController {
		return
	}
	if len(m.BMCConfig) == 0 || string(m.BMCConfig) == "null" || string(m.BMCConfig) == "{}" {
		return
	}
	var pol protocol.WatchdogPolicy
	if len(m.Policy) > 0 && string(m.Policy) != "null" {
		if err := json.Unmarshal(m.Policy, &pol); err != nil {
			return
		}
	}
	if !pol.AllowBMCRecovery {
		return
	}

	if !immediate {
		minWait := pol.BadTimeoutSec
		if minWait < 120 {
			minWait = 120
		}
		if m.Status.OfflineSince == nil || now.Sub(*m.Status.OfflineSince) < time.Duration(minWait)*time.Second {
			return
		}
	}

	cooldownSec := pol.BMCRecoveryCooldownS
	if cooldownSec <= 0 {
		cooldownSec = 1800
	}
	id, err := uuid.Parse(m.ID)
	if err != nil {
		return
	}

	h.mu.Lock()
	if last, ok := h.lastAttempt[id]; ok && now.Sub(last) < time.Duration(cooldownSec)*time.Second {
		h.mu.Unlock()
		return
	}
	h.lastAttempt[id] = now
	h.mu.Unlock()

	bucket := now.Unix() / int64(cooldownSec)
	action, _ := json.Marshal(map[string]any{
		"action":           "cycle",
		"allow_controller": false,
	})
	_, _, err = h.jobs.Enqueue(ctx, EnqueueRequest{
		ActorID:        uuid.Nil.String(),
		ActorName:      "bmc-healer",
		Kind:           domain.JobKindPower,
		Action:         action,
		Canary:         false,
		Concurrency:    1,
		IdempotencyKey: fmt.Sprintf("bmc-heal:%s:%d", m.ID, bucket),
		Targets: []JobTargetRef{
			{MachineID: m.ID, MachineName: m.Name},
		},
	})
	if err != nil {
		h.logger.Warn("bmc healer enqueue power cycle failed", "machine_id", m.ID, "reason", reason, "err", err)
		return
	}
	h.logger.Info("bmc healer triggered out-of-band power cycle", "machine_id", m.ID, "name", m.Name, "reason", reason)
}
