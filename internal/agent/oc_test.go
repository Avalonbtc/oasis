package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func intPtr(v int) *int { return &v }

func TestOCExecutor_NVIDIAAndCPU(t *testing.T) {
	var cmds []string
	writes := make(map[string]string)

	exec := &OCExecutor{
		runCmd: func(_ context.Context, name string, args ...string) (string, error) {
			cmds = append(cmds, name+" "+strings.Join(args, " "))
			return "ok", nil
		},
		writeFile: func(path string, data []byte) error {
			writes[path] = string(data)
			return nil
		},
		glob: func(pattern string) ([]string, error) {
			if strings.Contains(pattern, "scaling_governor") {
				return []string{"/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"}, nil
			}
			return nil, nil
		},
	}

	profile := protocol.OCProfile{
		Enabled: true,
		CPU: &protocol.CPUOC{
			Governor:  "performance",
			HugePages: intPtr(128),
		},
		NVIDIA: &protocol.NVIDIAOC{
			PowerLimitW: intPtr(200),
			LockCoreMHz: intPtr(1450),
			LockMemMHz:  intPtr(810),
		},
		PerGPU: map[string]protocol.GPUOCOverride{
			"nvidia:0": {PowerLimitW: intPtr(180)},
		},
	}

	gpus := []protocol.GPUMetrics{{ID: "gpu0", Vendor: "NVIDIA", Model: "RTX 3080"}}
	out, err := exec.Apply(context.Background(), profile, gpus)
	if err != nil {
		t.Fatalf("unexpected error: %v (%s)", err, out)
	}
	if writes["/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"] != "performance\n" {
		t.Fatalf("expected performance governor write, got %q", writes["/sys/devices/system/cpu/cpu0/cpufreq/scaling_governor"])
	}
	if writes["/proc/sys/vm/nr_hugepages"] != "128\n" {
		t.Fatalf("expected hugepages=128, got %q", writes["/proc/sys/vm/nr_hugepages"])
	}
	joined := strings.Join(cmds, "\n")
	if !strings.Contains(joined, "nvidia-smi -i 0 -pl 180") {
		t.Fatalf("expected per-GPU override power limit 180W, got:\n%s", joined)
	}
	if !strings.Contains(joined, "nvidia-smi -i 0 -lgc 1450") {
		t.Fatalf("expected lock core 1450MHz, got:\n%s", joined)
	}
}

func TestOCExecutor_InvalidGovernorRejected(t *testing.T) {
	exec := &OCExecutor{
		runCmd:    func(context.Context, string, ...string) (string, error) { return "", nil },
		writeFile: func(string, []byte) error { return nil },
		glob:      func(string) ([]string, error) { return nil, nil },
	}
	_, err := exec.Apply(context.Background(), protocol.OCProfile{
		Enabled: true,
		CPU:     &protocol.CPUOC{Governor: "bogus;rm -rf /"},
	}, nil)
	if err == nil {
		t.Fatal("expected error for invalid governor")
	}
}

func TestOCExecutor_AMD(t *testing.T) {
	writes := make(map[string]string)
	exec := &OCExecutor{
		runCmd: func(context.Context, string, ...string) (string, error) { return "", nil },
		writeFile: func(path string, data []byte) error {
			writes[path] = string(data)
			return nil
		},
		glob: func(pattern string) ([]string, error) {
			if strings.Contains(pattern, "hwmon") {
				return []string{"/sys/class/drm/card0/device/hwmon/hwmon1"}, nil
			}
			return nil, nil
		},
	}

	profile := protocol.OCProfile{
		Enabled: true,
		AMD: &protocol.AMDOC{
			PowerLimitW:  intPtr(120),
			FanPct:       intPtr(60),
			CoreClockMHz: intPtr(1300),
		},
	}
	_, err := exec.Apply(context.Background(), profile, []protocol.GPUMetrics{{ID: "amd0", Vendor: "AMD"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if writes["/sys/class/drm/card0/device/hwmon/hwmon1/power1_cap"] != "120000000\n" {
		t.Fatalf("unexpected power1_cap: %#v", writes)
	}
	if writes["/sys/class/drm/card0/device/hwmon/hwmon1/pwm1"] != "153\n" {
		t.Fatalf("unexpected pwm1: %#v", writes)
	}
	if writes["/sys/class/drm/card0/device/pp_od_clk_voltage"] != "c\n" {
		t.Fatalf("expected commit 'c', got %#v", writes)
	}
}
