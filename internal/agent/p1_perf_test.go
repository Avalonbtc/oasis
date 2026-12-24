package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

func TestEventLogInMemoryRingAndNoPerEventSeqFile(t *testing.T) {
	dir := t.TempDir()
	el, err := NewEventLog(dir, "boot-p1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if _, err := el.Emit("info", "test.ev", "cpu", map[string]any{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	// Normal emits must NOT fsync event_seq on every single event.
	if _, err := os.Stat(filepath.Join(dir, "event_seq")); !os.IsNotExist(err) {
		t.Fatal("expected event_seq not to be written on every single Emit")
	}

	pending := el.PendingSince(7)
	if len(pending) != 3 || pending[0].Seq != 8 || pending[2].Seq != 10 {
		t.Fatalf("expected seq 8..10 from in-memory ring, got %+v", pending)
	}

	// Reopen from JSONL and confirm sequence continues monotonically.
	el2, err := NewEventLog(dir, "boot-p1")
	if err != nil {
		t.Fatal(err)
	}
	next, err := el2.Emit("info", "test.ev", "cpu", nil)
	if err != nil {
		t.Fatal(err)
	}
	if next.Seq != 11 {
		t.Fatalf("expected reopened seq 11, got %d", next.Seq)
	}
}

func TestRingLogCopyWrapAndBufferedFlush(t *testing.T) {
	dir := t.TempDir()
	rl, err := NewRingLog(dir, 16, 1024)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = rl.Write([]byte("0123456789"))
	_, _ = rl.Write([]byte("abcdefghij")) // wraps around 16-byte ring
	if got := rl.Snapshot(); got != "456789abcdefghij" {
		t.Fatalf("unexpected wrapped ring snapshot: %q", got)
	}
	// Larger than cap keeps trailing cap bytes.
	_, _ = rl.Write([]byte("ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
	if got := rl.Snapshot(); got != "KLMNOPQRSTUVWXYZ" {
		t.Fatalf("unexpected over-cap ring snapshot: %q", got)
	}
	if err := rl.Close(); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(filepath.Join(dir, "current.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(disk), "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		t.Fatalf("expected buffered data flushed on Close, got %q", string(disk))
	}
}

func TestWriteHiveGPUStatsToCustomRunDir(t *testing.T) {
	runDir := t.TempDir()
	path := filepath.Join(runDir, "gpu-stats.json")
	temp := 65.0
	fan := 70.0
	pwr := 180.0
	if err := WriteHiveGPUStatsFile(path, []protocol.GPUMetrics{{
		ID:     "nv-0",
		BusID:  "01:00.0",
		Vendor: "NVIDIA",
		TempC:  &temp,
		FanPct: &fan,
		PowerW: &pwr,
	}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"temp":[65]`) || !strings.Contains(string(raw), `"busids":["01:00.0"]`) {
		t.Fatalf("unexpected gpu-stats.json: %s", string(raw))
	}
}
