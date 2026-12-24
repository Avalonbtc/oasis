package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

// AutofanController implements closed-loop GPU thermal fan regulation and critical-temp protection.
type AutofanController struct {
	mu           sync.Mutex
	policy       protocol.AutofanPolicy
	lastFan      map[string]int
	lastCritical map[string]time.Time
	now          func() time.Time
	setFanFn     func(ctx context.Context, gpu protocol.GPUMetrics, idx int, fanPct int) error
	onCritical   func(ctx context.Context, gpu protocol.GPUMetrics, tempC float64, action string)
	onEvent      func(level, code string, params map[string]any)
}

// NewAutofanController creates a new closed-loop autofan controller.
func NewAutofanController(
	policy protocol.AutofanPolicy,
	setFanFn func(ctx context.Context, gpu protocol.GPUMetrics, idx int, fanPct int) error,
	onCritical func(ctx context.Context, gpu protocol.GPUMetrics, tempC float64, action string),
	onEvent func(level, code string, params map[string]any),
) *AutofanController {
	return &AutofanController{
		policy:       normalizeAutofanPolicy(policy),
		lastFan:      make(map[string]int),
		lastCritical: make(map[string]time.Time),
		now:          time.Now,
		setFanFn:     setFanFn,
		onCritical:   onCritical,
		onEvent:      onEvent,
	}
}

func normalizeAutofanPolicy(p protocol.AutofanPolicy) protocol.AutofanPolicy {
	if p.TargetCoreTempC <= 0 {
		p.TargetCoreTempC = 65
	}
	if p.MinFanPct <= 0 {
		p.MinFanPct = 30
	}
	if p.MaxFanPct <= 0 || p.MaxFanPct > 100 {
		p.MaxFanPct = 100
	}
	if p.MinFanPct > p.MaxFanPct {
		p.MinFanPct = p.MaxFanPct
	}
	return p
}

// UpdatePolicy replaces the active autofan policy atomically.
func (a *AutofanController) UpdatePolicy(p protocol.AutofanPolicy) {
	a.mu.Lock()
	a.policy = normalizeAutofanPolicy(p)
	a.mu.Unlock()
}

// Policy returns a copy of the current autofan policy.
func (a *AutofanController) Policy() protocol.AutofanPolicy {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.policy
}

// Step evaluates one control iteration across all reported GPUs.
func (a *AutofanController) Step(ctx context.Context, gpus []protocol.GPUMetrics) {
	a.mu.Lock()
	pol := a.policy
	a.mu.Unlock()

	if !pol.Enabled || len(gpus) == 0 {
		return
	}

	now := a.now()
	for i, g := range gpus {
		if g.TempC == nil && g.MemTempC == nil {
			continue
		}

		// Check critical temperature protection first (2-minute per-GPU rate limit).
		maxTemp := 0.0
		if g.TempC != nil {
			maxTemp = *g.TempC
		}
		if g.MemTempC != nil && *g.MemTempC > maxTemp {
			maxTemp = *g.MemTempC
		}
		if pol.CriticalTempC > 0 && maxTemp >= float64(pol.CriticalTempC) {
			a.mu.Lock()
			last, seen := a.lastCritical[g.ID]
			shouldFire := !seen || now.Sub(last) >= 2*time.Minute
			if shouldFire {
				a.lastCritical[g.ID] = now
			}
			a.mu.Unlock()

			if shouldFire {
				if a.onEvent != nil {
					a.onEvent("error", "gpu.critical_temp", map[string]any{
						"gpu_id":          g.ID,
						"temp_c":          maxTemp,
						"critical_temp_c": pol.CriticalTempC,
						"action":          pol.CriticalAction,
					})
				}
				if a.onCritical != nil && pol.CriticalAction != "" {
					a.onCritical(ctx, g, maxTemp, pol.CriticalAction)
				}
			}
		}

		// Compute target fan percentage from core and memory temp deltas.
		a.mu.Lock()
		curFan := a.lastFan[g.ID]
		if curFan == 0 {
			if g.FanPct != nil {
				curFan = int(*g.FanPct)
			} else {
				curFan = pol.MinFanPct
			}
		}
		a.mu.Unlock()

		delta := 0.0
		if g.TempC != nil {
			delta = *g.TempC - float64(pol.TargetCoreTempC)
		}
		if pol.TargetMemTempC > 0 && g.MemTempC != nil {
			memDelta := *g.MemTempC - float64(pol.TargetMemTempC)
			if memDelta > delta {
				delta = memDelta
			}
		}

		step := 0
		switch {
		case delta >= 8:
			step = 15
		case delta >= 4:
			step = 8
		case delta >= 2:
			step = 4
		case delta <= -8:
			step = -10
		case delta <= -4:
			step = -5
		case delta <= -2:
			step = -2
		}

		target := clampInt(curFan+step, pol.MinFanPct, pol.MaxFanPct)
		if target != curFan || !a.hasFan(g.ID) {
			if a.setFanFn != nil {
				_ = a.setFanFn(ctx, g, i, target)
			}
			a.mu.Lock()
			a.lastFan[g.ID] = target
			a.mu.Unlock()
		}
	}
}

func (a *AutofanController) hasFan(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.lastFan[id]
	return ok
}

// RunLoop executes closed-loop autofan regulation on the specified interval until ctx is canceled.
func (a *AutofanController) RunLoop(ctx context.Context, interval time.Duration, collect func() []protocol.GPUMetrics) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if collect != nil && a.Policy().Enabled {
				a.Step(ctx, collect())
			}
		}
	}
}

func formatAutofanSummary(p protocol.AutofanPolicy) string {
	if !p.Enabled {
		return "autofan disabled"
	}
	return fmt.Sprintf("autofan enabled: target=%d°C (mem=%d°C) fan=[%d%%,%d%%] crit=%d°C (%s)",
		p.TargetCoreTempC, p.TargetMemTempC, p.MinFanPct, p.MaxFanPct, p.CriticalTempC, p.CriticalAction)
}
