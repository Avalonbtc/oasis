package agent

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

// WatchdogAction instructs the supervisor what action to take for an instance.
type WatchdogAction string

const (
	WatchdogNone       WatchdogAction = ""
	WatchdogRestart    WatchdogAction = "restart"
	WatchdogFault      WatchdogAction = "fault"
	WatchdogHostReboot WatchdogAction = "host_reboot"
)

// Watchdog evaluates miner health using Go's monotonic clock (time.Time).
// bad_since is reset every time an instance starts.
type Watchdog struct {
	mu               sync.Mutex
	policy           protocol.WatchdogPolicy
	startedAt        map[string]time.Time
	badSince         map[string]time.Time
	lastRestart      map[string]time.Time
	restarts         map[string][]time.Time
	lastHostRebootAt time.Time
	rebootStatePath  string
	now              func() time.Time
}

// NewWatchdog constructs a monotonic Watchdog.
func NewWatchdog(policy protocol.WatchdogPolicy, nowFn func() time.Time) *Watchdog {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Watchdog{
		policy:      policy,
		startedAt:   make(map[string]time.Time),
		badSince:    make(map[string]time.Time),
		lastRestart: make(map[string]time.Time),
		restarts:    make(map[string][]time.Time),
		now:         nowFn,
	}
}

// SetRebootStatePath configures a persistent file storing the last host reboot unix timestamp
// so HostRebootCooldownS survives across host reboots and prevents infinite reboot loops.
func (w *Watchdog) SetRebootStatePath(path string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rebootStatePath = path
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if sec, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && sec > 0 {
		w.lastHostRebootAt = time.Unix(sec, 0)
	}
}

func (w *Watchdog) recordHostRebootLocked(now time.Time) {
	w.lastHostRebootAt = now
	if w.rebootStatePath != "" {
		_ = WriteFileAtomic(w.rebootStatePath, []byte(strconv.FormatInt(now.Unix(), 10)+"\n"), 0o600)
	}
}

// UpdatePolicy replaces the active WatchdogPolicy.
func (w *Watchdog) UpdatePolicy(p protocol.WatchdogPolicy) {
	w.mu.Lock()
	w.policy = p
	w.mu.Unlock()
}

// NotifyStart MUST be called every time an instance starts; resets bad_since.
func (w *Watchdog) NotifyStart(instance string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.startedAt[instance] = w.now()
	delete(w.badSince, instance)
}

// Evaluate inspects a miner instance's telemetry and returns a recommended WatchdogAction.
func (w *Watchdog) Evaluate(m protocol.MinerInstanceMetrics) WatchdogAction {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.policy.Enabled || m.Desired != "running" {
		return WatchdogNone
	}
	now := w.now()

	// Never trigger immediate host reboot from a pre-existing faulted state or mid-transition phase.
	// Host reboot is only allowed after exhausting the restart budget in the active boot.
	switch m.Phase {
	case "faulted", "starting", "stopping", "switching":
		return WatchdogNone
	}

	if start, ok := w.startedAt[m.Instance]; ok && w.policy.WarmupSec > 0 {
		if now.Sub(start) < time.Duration(w.policy.WarmupSec)*time.Second {
			return WatchdogNone
		}
	}

	bad := false
	if !m.ProcessAlive {
		bad = true
	} else if m.Stats == nil {
		bad = true
	} else if m.Stats.Connected != nil && !*m.Stats.Connected {
		bad = true
	} else if w.policy.MinHashrateHS != nil && (m.Stats.HashrateHS == nil || *m.Stats.HashrateHS < *w.policy.MinHashrateHS) {
		bad = true
	}

	if !bad {
		delete(w.badSince, m.Instance)
		return WatchdogNone
	}

	since, ok := w.badSince[m.Instance]
	if !ok {
		w.badSince[m.Instance] = now
		return WatchdogNone
	}

	timeout := time.Duration(w.policy.BadTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	if now.Sub(since) < timeout {
		return WatchdogNone
	}

	// Enforce cooldown between restart attempts.
	cooldown := time.Duration(w.policy.CooldownSec) * time.Second
	if last, ok := w.lastRestart[m.Instance]; ok && cooldown > 0 && now.Sub(last) < cooldown {
		return WatchdogNone
	}

	// Enforce restart budget within rolling window.
	window := time.Duration(w.policy.RestartWindowSec) * time.Second
	if window <= 0 {
		window = 30 * time.Minute
	}
	maxRestarts := w.policy.MaxRestartsInWindow
	if maxRestarts <= 0 {
		maxRestarts = 3
	}
	kept := w.pruneRestartsLocked(m.Instance, now, window)
	if len(kept) >= maxRestarts {
		delete(w.badSince, m.Instance)
		if w.canHostRebootLocked(now) {
			w.recordHostRebootLocked(now)
			return WatchdogHostReboot
		}
		return WatchdogFault
	}

	w.restarts[m.Instance] = append(kept, now)
	w.lastRestart[m.Instance] = now
	delete(w.badSince, m.Instance)
	return WatchdogRestart
}

func (w *Watchdog) pruneRestartsLocked(instance string, now time.Time, window time.Duration) []time.Time {
	var kept []time.Time
	for _, ts := range w.restarts[instance] {
		if now.Sub(ts) < window {
			kept = append(kept, ts)
		}
	}
	w.restarts[instance] = kept
	return kept
}

func (w *Watchdog) canHostRebootLocked(now time.Time) bool {
	if !w.policy.AllowHostReboot {
		return false
	}
	cd := time.Duration(w.policy.HostRebootCooldownS) * time.Second
	if cd <= 0 {
		cd = 30 * time.Minute
	}
	if !w.lastHostRebootAt.IsZero() && now.Sub(w.lastHostRebootAt) < cd {
		return false
	}
	return true
}
