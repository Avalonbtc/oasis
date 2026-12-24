package agent

import (
	"context"
	"testing"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func TestFeedNvidiaStreamLine(t *testing.T) {
	var batch []string

	// Empty lines are ignored.
	comp, batch := feedNvidiaStreamLine(batch, "   ", 2)
	if comp != nil || len(batch) != 0 {
		t.Fatalf("expected empty line ignored, got comp=%v batch=%v", comp, batch)
	}

	// Normal 2-GPU batch completes on second line.
	comp, batch = feedNvidiaStreamLine(batch, "0, 0000:01:00.0, RTX 3080", 2)
	if comp != nil || len(batch) != 1 {
		t.Fatalf("expected partial batch of 1, got comp=%v batch=%v", comp, batch)
	}
	comp, batch = feedNvidiaStreamLine(batch, "1, 0000:02:00.0, RTX 3080", 2)
	if len(comp) != 2 || len(batch) != 0 {
		t.Fatalf("expected completed batch of 2, got comp=%v batch=%v", comp, batch)
	}

	// Early cycle reset when index 0 repeats (e.g., GPU dropped from bus).
	comp, batch = feedNvidiaStreamLine(batch, "0, 0000:01:00.0, RTX 3080", 3)
	if comp != nil || len(batch) != 1 {
		t.Fatalf("expected batch=1, got comp=%v batch=%v", comp, batch)
	}
	comp, batch = feedNvidiaStreamLine(batch, "1, 0000:02:00.0, RTX 3080", 3)
	if comp != nil || len(batch) != 2 {
		t.Fatalf("expected batch=2, got comp=%v batch=%v", comp, batch)
	}
	comp, batch = feedNvidiaStreamLine(batch, "0, 0000:01:00.0, RTX 3080", 3)
	if len(comp) != 2 || len(batch) != 1 || batch[0] != "0, 0000:01:00.0, RTX 3080" {
		t.Fatalf("expected early flush of 2 and carry-over of index 0, got comp=%v batch=%v", comp, batch)
	}
}

func TestOCExecutor_AMDCardIDAndPWMMax(t *testing.T) {
	if got := amdCardName(protocol.GPUMetrics{ID: "amd-card2"}, 0); got != "card2" {
		t.Fatalf("expected card2, got %q", got)
	}
	if got := amdCardName(protocol.GPUMetrics{ID: "amd-cardbad/../x"}, 1); got != "card1" {
		t.Fatalf("expected fallback card1 for invalid id, got %q", got)
	}
	if got := amdCardName(protocol.GPUMetrics{ID: "amd0"}, 3); got != "card3" {
		t.Fatalf("expected fallback card3, got %q", got)
	}

	writes := make(map[string]string)
	exec := &OCExecutor{
		runCmd: func(context.Context, string, ...string) (string, error) { return "", nil },
		writeFile: func(p string, data []byte) error {
			writes[p] = string(data)
			return nil
		},
		readFile: func(p string) ([]byte, error) {
			if p == "/sys/class/drm/card2/device/hwmon/hwmon5/pwm1_max" {
				return []byte("1000\n"), nil
			}
			return nil, nil
		},
		glob: func(pattern string) ([]string, error) {
			if pattern == "/sys/class/drm/card2/device/hwmon/hwmon*" {
				return []string{"/sys/class/drm/card2/device/hwmon/hwmon5"}, nil
			}
			return nil, nil
		},
	}

	err := exec.SetFanPct(context.Background(), protocol.GPUMetrics{ID: "amd-card2", Vendor: "amd"}, 0, 50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if writes["/sys/class/drm/card2/device/hwmon/hwmon5/pwm1_enable"] != "1\n" {
		t.Fatalf("expected pwm1_enable=1 on card2, got %#v", writes)
	}
	if writes["/sys/class/drm/card2/device/hwmon/hwmon5/pwm1"] != "500\n" {
		t.Fatalf("expected pwm1=500 (50%% of 1000), got %#v", writes)
	}
}
