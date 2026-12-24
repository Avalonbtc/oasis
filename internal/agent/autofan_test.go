package agent

import (
	"context"
	"testing"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func floatPtr(v float64) *float64 { return &v }

func TestAutofanController_RampsFanAndTriggersCritical(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var lastFan int
	var critAction string
	var critEvents int

	af := NewAutofanController(
		protocol.AutofanPolicy{
			Enabled:         true,
			TargetCoreTempC: 65,
			MinFanPct:       30,
			MaxFanPct:       95,
			CriticalTempC:   85,
			CriticalAction:  "stop_miner",
		},
		func(_ context.Context, _ protocol.GPUMetrics, _ int, fanPct int) error {
			lastFan = fanPct
			return nil
		},
		func(_ context.Context, _ protocol.GPUMetrics, _ float64, action string) {
			critAction = action
		},
		func(_, code string, _ map[string]any) {
			if code == "gpu.critical_temp" {
				critEvents++
			}
		},
	)
	af.now = func() time.Time { return now }

	// Step 1: 75°C (delta +10) from 40% -> +15 => 55%.
	af.Step(context.Background(), []protocol.GPUMetrics{
		{ID: "gpu0", Vendor: "AMD", TempC: floatPtr(75), FanPct: floatPtr(40)},
	})
	if lastFan != 55 {
		t.Fatalf("expected fan ramped to 55%%, got %d%%", lastFan)
	}
	if critEvents != 0 {
		t.Fatalf("did not expect critical event at 75°C")
	}

	// Step 2: 88°C triggers critical protection once.
	af.Step(context.Background(), []protocol.GPUMetrics{
		{ID: "gpu0", Vendor: "AMD", TempC: floatPtr(88), FanPct: floatPtr(55)},
	})
	if critAction != "stop_miner" || critEvents != 1 {
		t.Fatalf("expected stop_miner critical trigger (events=%d action=%q)", critEvents, critAction)
	}
	if lastFan != 70 {
		t.Fatalf("expected fan ramped to 70%%, got %d%%", lastFan)
	}

	// Step 3: Within 2-min rate limit, critical event should not fire again.
	now = now.Add(30 * time.Second)
	af.Step(context.Background(), []protocol.GPUMetrics{
		{ID: "gpu0", Vendor: "AMD", TempC: floatPtr(90), FanPct: floatPtr(70)},
	})
	if critEvents != 1 {
		t.Fatalf("expected rate-limited critical events=1, got %d", critEvents)
	}

	// Step 4: After 2 min, critical fires again.
	now = now.Add(2 * time.Minute)
	af.Step(context.Background(), []protocol.GPUMetrics{
		{ID: "gpu0", Vendor: "AMD", TempC: floatPtr(90), FanPct: floatPtr(85)},
	})
	if critEvents != 2 {
		t.Fatalf("expected critical events=2 after cooldown, got %d", critEvents)
	}
	if lastFan != 95 {
		t.Fatalf("expected fan clamped to max 95%%, got %d%%", lastFan)
	}
}
