package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func TestAgentPathValidationAndNoFaultedRebootLoop(t *testing.T) {
	if isValidInstanceName("../etc") || isValidInstanceName("a/b") || isValidInstanceName("..") {
		t.Fatal("expected traversal instance names to be rejected")
	}
	if !isValidInstanceName("cpu-0") || !isValidInstanceName("gpu.rig_1") {
		t.Fatal("expected normal instance names to be accepted")
	}
	if isValidVersionName("../root") || isValidVersionName("v1/../v2") {
		t.Fatal("expected traversal version names to be rejected")
	}
	if !isValidVersionName("6.21.0+cuda12") {
		t.Fatal("expected normal version names to be accepted")
	}
	if isValidSHA256("abc") || isValidSHA256(strings.Repeat("g", 64)) {
		t.Fatal("expected invalid SHA256 values to be rejected")
	}
	if !isValidSHA256(strings.Repeat("a", 64)) {
		t.Fatal("expected valid 64-hex SHA256 to be accepted")
	}

	dir := t.TempDir()
	el, _ := NewEventLog(dir, "b-sec")
	wd := NewWatchdog(protocol.WatchdogPolicy{
		Enabled:             true,
		WarmupSec:           1,
		BadTimeoutSec:       1,
		CooldownSec:         1,
		RestartWindowSec:    60,
		MaxRestartsInWindow: 1,
		AllowHostReboot:     true,
		HostRebootCooldownS: 600,
	}, time.Now)
	sup := NewSupervisor(dir, "b-sec", &fakeRunner{}, el, wd, nil)
	defer sup.Close()

	// Traversal instance name must be rejected.
	err := sup.ApplyDeployment(context.Background(), ApplyPayload{
		SheetID: "s1",
		Tasks: []ApplyTaskSpec{{
			Instance:   "../../escape",
			Executable: "sh",
		}},
	})
	if err == nil {
		t.Fatal("expected path traversal instance name to fail")
	}

	// Traversal version name must be rejected.
	err = sup.ApplyDeployment(context.Background(), ApplyPayload{
		SheetID: "s1",
		Tasks: []ApplyTaskSpec{{
			Instance:   "cpu",
			Executable: "sh",
			Miner:      ApplyMinerSpec{Version: "../../etc"},
		}},
	})
	if err == nil {
		t.Fatal("expected path traversal miner version to fail")
	}

	// Pre-existing faulted phase must NOT trigger immediate host reboot loop.
	if act := wd.Evaluate(protocol.MinerInstanceMetrics{
		Instance:     "cpu",
		Desired:      "running",
		Phase:        "faulted",
		ProcessAlive: false,
	}); act != WatchdogNone {
		t.Fatalf("expected WatchdogNone for pre-existing faulted instance, got %s", act)
	}
}
