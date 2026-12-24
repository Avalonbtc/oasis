package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

func TestEventLogMonotonicAndReplay(t *testing.T) {
	dir := t.TempDir()
	el, err := NewEventLog(dir, "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	e1, err := el.Emit("info", "miner.started", "cpu", nil)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := el.Emit("error", "miner.exited", "cpu", map[string]any{"code": 1})
	if err != nil {
		t.Fatal(err)
	}
	if e1.Seq != 1 || e2.Seq != 2 {
		t.Fatalf("expected seq 1, 2; got %d, %d", e1.Seq, e2.Seq)
	}

	// Reopen from disk to prove persistence.
	el2, err := NewEventLog(dir, "boot-1")
	if err != nil {
		t.Fatal(err)
	}
	e3, err := el2.Emit("success", "miner.recovered", "cpu", nil)
	if err != nil {
		t.Fatal(err)
	}
	if e3.Seq != 3 {
		t.Fatalf("expected persisted seq 3, got %d", e3.Seq)
	}

	pending := el2.PendingSince(1)
	if len(pending) != 2 || pending[0].Seq != 2 || pending[1].Seq != 3 {
		t.Fatalf("unexpected pending replay: %+v", pending)
	}
}

func TestRingLogRotationAndTail(t *testing.T) {
	dir := t.TempDir()
	rl, err := NewRingLog(dir, 32, 50)
	if err != nil {
		t.Fatal(err)
	}
	defer rl.Close()

	_, _ = rl.Write([]byte("line1\nline2\nline3\nline4\n"))
	_, _ = rl.Write([]byte("line5\nline6\nline7\nline8\nline9\nline10\n"))

	if _, err := os.Stat(filepath.Join(dir, "prev.log")); err != nil {
		t.Fatalf("expected prev.log after rotation, got %v", err)
	}
	snap := rl.Snapshot()
	if len(snap) != 32 || !strings.HasSuffix(snap, "line10\n") {
		t.Fatalf("unexpected ring snapshot: %q", snap)
	}
	_ = rl.Close()

	// Reopen RingLog on same directory (simulating agent restart/upgrade) -> preloads persisted tail.
	rl2, err := NewRingLog(dir, 32, 50)
	if err != nil {
		t.Fatal(err)
	}
	defer rl2.Close()
	snap2 := rl2.Snapshot()
	if snap2 != snap {
		t.Fatalf("expected preloaded snapshot %q after reopen, got %q", snap, snap2)
	}
}

func TestReadJSONSafeCorruptOrEmpty(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.json")
	_ = os.WriteFile(empty, nil, 0o600)
	if _, ok, err := ReadJSONSafe[map[string]any](empty); err != nil || ok {
		t.Fatalf("expected empty file to report ok=false, err=nil; got ok=%v err=%v", ok, err)
	}

	corrupt := filepath.Join(dir, "corrupt.json")
	_ = os.WriteFile(corrupt, []byte("{bad"), 0o600)
	if _, ok, err := ReadJSONSafe[map[string]any](corrupt); err != nil || ok {
		t.Fatalf("expected corrupt file to report ok=false, err=nil; got ok=%v err=%v", ok, err)
	}
}

func buildTarGz(t *testing.T, entries []struct {
	name string
	body string
	kind byte
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0o644,
			Size:     int64(len(e.body)),
			Typeflag: e.kind,
		}
		if e.kind == tar.TypeSymlink {
			hdr.Linkname = "/etc/passwd"
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Size > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestDownloaderAndZipSlipProtection(t *testing.T) {
	goodArchive := buildTarGz(t, []struct {
		name string
		body string
		kind byte
	}{
		{name: "bin/miner", body: "echo ok", kind: tar.TypeReg},
	})
	sum := sha256.Sum256(goodArchive)
	wantSHA := hex.EncodeToString(sum[:])

	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		hits++
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write(goodArchive)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dl, err := NewDownloader(filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}

	// First download without pinned SHA populates ETag cache.
	p1, gotSHA, err := dl.Download(context.Background(), srv.URL+"/latest.tgz", "")
	if err != nil || gotSHA != wantSHA || hits != 1 {
		t.Fatalf("download 1 failed: err=%v sha=%s hits=%d", err, gotSHA, hits)
	}

	// Second download negotiates 304 Not Modified.
	p2, gotSHA2, err := dl.Download(context.Background(), srv.URL+"/latest.tgz", "")
	if err != nil || p2 != p1 || gotSHA2 != wantSHA || hits != 1 {
		t.Fatalf("expected 304 cache hit: err=%v sha=%s hits=%d", err, gotSHA2, hits)
	}

	// Extract safe archive.
	dest := filepath.Join(dir, "versions", "v1")
	if err := ExtractTarSafe(p1, dest); err != nil {
		t.Fatalf("ExtractTarSafe failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "bin", "miner")); err != nil {
		t.Fatalf("expected extracted file: %v", err)
	}

	// Reject Zip-Slip path traversal.
	evilPath := filepath.Join(dir, "evil.tgz")
	_ = os.WriteFile(evilPath, buildTarGz(t, []struct {
		name string
		body string
		kind byte
	}{{name: "../escape.txt", body: "x", kind: tar.TypeReg}}), 0o600)
	if err := ExtractTarSafe(evilPath, filepath.Join(dir, "bad1")); err == nil {
		t.Fatal("expected Zip-Slip traversal to be rejected")
	}

	// Reject symlink entry.
	symPath := filepath.Join(dir, "sym.tgz")
	_ = os.WriteFile(symPath, buildTarGz(t, []struct {
		name string
		body string
		kind byte
	}{{name: "link", kind: tar.TypeSymlink}}), 0o600)
	if err := ExtractTarSafe(symPath, filepath.Join(dir, "bad2")); err == nil {
		t.Fatal("expected symlink entry to be rejected")
	}
}

func TestSysInfoParsers(t *testing.T) {
	s1, ok := ParseProcStat("cpu  100 0 100 800 0 0 0 0 0 0\n", "boot-1")
	if !ok {
		t.Fatal("ParseProcStat failed")
	}
	s2, ok := ParseProcStat("cpu  200 0 100 900 0 0 0 0 0 0\n", "boot-1")
	if !ok {
		t.Fatal("ParseProcStat failed")
	}
	pct := ComputeCPUPercent(s1, s2)
	if pct == nil || *pct != 50.0 {
		t.Fatalf("expected 50%% CPU, got %v", pct)
	}
	// Boot ID change resets baseline -> nil.
	s3, _ := ParseProcStat("cpu  50 0 50 100 0 0 0 0 0 0\n", "boot-2")
	if ComputeCPUPercent(s2, s3) != nil {
		t.Fatal("expected nil CPU% across boot_id reset")
	}

	total, used := ParseMemInfo("MemTotal:       16384 kB\nMemAvailable:   4096 kB\n")
	if total == nil || *total != 16384*1024 || used == nil || *used != 12288*1024 {
		t.Fatalf("unexpected meminfo: total=%v used=%v", total, used)
	}

	load := ParseLoadAvg("0.50 1.25 2.00 1/200 1234\n")
	if len(load) != 3 || load[0] != 0.5 || load[2] != 2.0 {
		t.Fatalf("unexpected loadavg: %v", load)
	}

	// Preserve legitimate 0.0 values and turn N/A into nil.
	gpus := ParseNvidiaSMICSV("0, 00000000:03:00.0, RTX 4090, 0, 0, 0.0, 450.0, 0, 210, 405, 24564\n1, 00000000:04:00.0, RTX 4090, N/A, [Not Supported], 120.5, 450.0, 99, 2500, 10000, 24564\n")
	if len(gpus) != 2 {
		t.Fatalf("expected 2 GPUs, got %d", len(gpus))
	}
	if gpus[0].TempC == nil || *gpus[0].TempC != 0.0 || gpus[0].PowerW == nil || *gpus[0].PowerW != 0.0 || gpus[0].Bus == nil || *gpus[0].Bus != 3 {
		t.Fatalf("expected legitimate 0.0 readings preserved on GPU 0: %+v", gpus[0])
	}
	if gpus[1].TempC != nil || gpus[1].FanPct != nil || gpus[1].Bus == nil || *gpus[1].Bus != 4 {
		t.Fatalf("expected N/A fields nil on GPU 1: %+v", gpus[1])
	}

	// Rich 18-column NVIDIA query (real WSL2 RTX 3070 Ti + CMP 170HX).
	richOut := strings.Join([]string{
		"0, 00000000:01:00.0, NVIDIA GeForce RTX 3070 Ti, 45, N/A, 32, 76.30, 290.00, 3, 1770, 9501, 8192, 94.04.5a.40.4d, 100.00, 290.00, 310.00, 610.62, 0x120B7377",
		"1, 00000000:82:00.0, GA100 [CMP 170HX 8GB], 58, 72, 65, 179.4, 180.0, 100, 1140, 1458, 65536, 92.00.6D.00.0A, 100.00, 250.00, 300.00, 610.43.03, 0x145010de",
	}, "\n")
	richGPUs, drv := ParseNvidiaSMICSVWithDriver(richOut)
	if drv != "610.62" || len(richGPUs) != 2 {
		t.Fatalf("unexpected rich parse: drv=%q len=%d", drv, len(richGPUs))
	}
	r0 := richGPUs[0]
	if r0.BusID != "01:00.0" || r0.SubVendor != "Colorful" || r0.VBIOS != "94.04.5a.40.4d" || r0.MemType != "GDDR6X" || r0.MemTempC != nil {
		t.Fatalf("unexpected RTX 3070 Ti metadata: %+v", r0)
	}
	if r0.PowerMinW == nil || *r0.PowerMinW != 100 || r0.PowerDefaultW == nil || *r0.PowerDefaultW != 290 || r0.PowerMaxW == nil || *r0.PowerMaxW != 310 {
		t.Fatalf("unexpected RTX 3070 Ti power range: %+v", r0)
	}
	r1 := richGPUs[1]
	if r1.BusID != "82:00.0" || r1.SubVendor != "NVIDIA" || r1.MemType != "HBM2" || r1.MemTempC == nil || *r1.MemTempC != 72 || r1.Bus == nil || *r1.Bus != 0x82 {
		t.Fatalf("unexpected CMP 170HX metadata: %+v", r1)
	}

	// Non-zero PCI domain preservation & /proc/driver/nvidia/version fallback.
	if got := NormalizePCIBusID("0001:05:00.0"); got != "0001:05:00.0" {
		t.Fatalf("expected non-zero domain preserved, got %q", got)
	}
	if got := ParseNvidiaProcDriverVersion("NVRM version: NVIDIA UNIX x86_64 Kernel Module  550.120  Fri Sep 13 05:30:01 UTC 2024\n"); got != "550.120" {
		t.Fatalf("unexpected proc nvidia driver: %q", got)
	}

	// AMD sysfs + DPM clocks + amdmeminfo.
	amd := ParseAMDGPUFromSysfs(AMDGPUInput{
		ID:                 "amd-card0",
		BusID:              "0000:03:00.0",
		SubVendorRaw:       "0x1da2",
		Model:              "RX 6800 XT",
		VBIOS:              "113-D4120500-101",
		MemVendorRaw:       "samsung",
		CoreClockRaw:       "0: 500Mhz\n1: 1200Mhz *\n2: 2250Mhz\n",
		MemClockRaw:        "0: 96Mhz\n1: 1000Mhz *\n",
		PowerAvgRaw:        "150000000",
		PowerCapRaw:        "250000000",
		PowerCapMinRaw:     "100000000",
		PowerCapDefaultRaw: "255000000",
		PowerCapMaxRaw:     "295000000",
		VRAMTotalBRaw:      "17179869184",
	})
	if amd.BusID != "03:00.0" || amd.SubVendor != "Sapphire" || amd.MemVendor != "Samsung" || amd.MemType != "GDDR6" || amd.VBIOS != "113-D4120500-101" {
		t.Fatalf("unexpected AMD metadata: %+v", amd)
	}
	if amd.CoreMHz == nil || *amd.CoreMHz != 1200 || amd.MemMHz == nil || *amd.MemMHz != 1000 {
		t.Fatalf("unexpected AMD DPM clocks: %+v", amd)
	}
	if amd.PowerMinW == nil || *amd.PowerMinW != 100 || amd.PowerDefaultW == nil || *amd.PowerDefaultW != 255 || amd.PowerMaxW == nil || *amd.PowerMaxW != 295 {
		t.Fatalf("unexpected AMD power caps: %+v", amd)
	}

	memMap := ParseAMDMemInfoOutput("GPU 0: 0000:03:00.0: 16384MB Samsung GDDR6\n04:00.0: SK hynix HBM2\n")
	if memMap["03:00.0"] != [2]string{"Samsung", "GDDR6"} || memMap["04:00.0"] != [2]string{"Hynix", "HBM2"} {
		t.Fatalf("unexpected amdmeminfo map: %+v", memMap)
	}

	// CPU AES flag detection & BaseBlockDevice.
	cpuInfo := ParseCPUInfo("processor : 0\nmodel name : Intel(R) Xeon(R) CPU E5-2676 v3 @ 2.40GHz\nflags : fpu vme aes avx2\n")
	if !cpuInfo.AES || cpuInfo.LogicalCPUs != 1 {
		t.Fatalf("expected AES=true, got %+v", cpuInfo)
	}
	if BaseBlockDevice("/dev/nvme0n1p2") != "nvme0n1" || BaseBlockDevice("/dev/sda1") != "sda" || BaseBlockDevice("/dev/vda2") != "vda" || BaseBlockDevice("/dev/mmcblk0p1") != "mmcblk0" {
		t.Fatal("BaseBlockDevice failed on standard Linux block paths")
	}
}

func TestWatchdogMonotonicAndGC(t *testing.T) {
	now := time.Now()
	wd := NewWatchdog(protocol.WatchdogPolicy{
		Enabled:             true,
		WarmupSec:           10,
		BadTimeoutSec:       30,
		CooldownSec:         5,
		RestartWindowSec:    300,
		MaxRestartsInWindow: 2,
		AllowHostReboot:     true,
		HostRebootCooldownS: 600,
	}, func() time.Time { return now })

	wd.NotifyStart("cpu")
	down := protocol.MinerInstanceMetrics{Instance: "cpu", Desired: "running", Phase: "running", ProcessAlive: false}

	// Within warmup -> none.
	if a := wd.Evaluate(down); a != WatchdogNone {
		t.Fatalf("expected none during warmup, got %s", a)
	}
	// Past warmup: first bad sets bad_since.
	now = now.Add(15 * time.Second)
	if a := wd.Evaluate(down); a != WatchdogNone {
		t.Fatalf("expected none on initial bad observation, got %s", a)
	}
	// Past bad_timeout -> restart 1.
	now = now.Add(35 * time.Second)
	if a := wd.Evaluate(down); a != WatchdogRestart {
		t.Fatalf("expected restart 1, got %s", a)
	}
	// Restart 2 after cooldown + bad_timeout.
	now = now.Add(10 * time.Second)
	_ = wd.Evaluate(down)
	now = now.Add(35 * time.Second)
	if a := wd.Evaluate(down); a != WatchdogRestart {
		t.Fatalf("expected restart 2, got %s", a)
	}
	// Exhausted restart budget -> host_reboot.
	now = now.Add(10 * time.Second)
	_ = wd.Evaluate(down)
	now = now.Add(35 * time.Second)
	if a := wd.Evaluate(down); a != WatchdogHostReboot {
		t.Fatalf("expected host_reboot after exhausting budget, got %s", a)
	}

	// GC keeps active/rollback versions & SHAs, removes stale .part and old unused versions.
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	verDir := filepath.Join(dir, "instances", "cpu", "versions")
	_ = os.MkdirAll(cacheDir, 0o700)
	_ = os.MkdirAll(filepath.Join(verDir, "v1"), 0o700)
	_ = os.MkdirAll(filepath.Join(verDir, "v2"), 0o700)
	_ = os.MkdirAll(filepath.Join(verDir, "old"), 0o700)
	part := filepath.Join(cacheDir, ".download.abc.part")
	_ = os.WriteFile(part, []byte("x"), 0o600)
	oldTime := now.Add(-48 * time.Hour)
	_ = os.Chtimes(part, oldTime, oldTime)
	keepTar := filepath.Join(cacheDir, "keep.tar")
	dropTar := filepath.Join(cacheDir, "drop.tar")
	_ = os.WriteFile(keepTar, []byte("k"), 0o600)
	_ = os.WriteFile(dropTar, []byte("d"), 0o600)
	_ = os.Chtimes(keepTar, oldTime, oldTime)
	_ = os.Chtimes(dropTar, oldTime, oldTime)

	RunGC(dir, map[string]struct{}{"keep": {}}, map[string]map[string]struct{}{"cpu": {"v1": {}, "v2": {}}}, now)

	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatal("expected stale .part removed")
	}
	if _, err := os.Stat(dropTar); !os.IsNotExist(err) {
		t.Fatal("expected unreferenced old tar removed")
	}
	if _, err := os.Stat(keepTar); err != nil {
		t.Fatal("expected active tar kept")
	}
	if _, err := os.Stat(filepath.Join(verDir, "old")); !os.IsNotExist(err) {
		t.Fatal("expected unused version removed")
	}
	if _, err := os.Stat(filepath.Join(verDir, "v1")); err != nil {
		t.Fatal("expected active version kept")
	}
}

type e2eStatusRow struct {
	agenthub.StatusRecord
	hw  []byte
	sys []byte
}

func TestE2EHubAndAgentClientLoop(t *testing.T) {
	// Lightweight in-memory agenthub.Repository.
	var mu sync.Mutex
	machineID := uuid.New()
	rawToken := "oag_e2e_secret_token"
	tokens := map[string]agenthub.MachineAuth{
		vault.HashToken(rawToken): {ID: machineID, Name: "rig-e2e", GroupName: "lab"},
	}
	statuses := map[uuid.UUID]e2eStatusRow{
		machineID: {StatusRecord: agenthub.StatusRecord{MachineID: machineID}},
	}
	var events []agenthub.MachineEventInput
	repo := &e2eRepo{mu: &mu, tokens: tokens, statuses: statuses, events: &events}

	hub := agenthub.New(repo, agenthub.Config{
		GracePeriod:            100 * time.Millisecond,
		HeartbeatTimeout:       5 * time.Second,
		HeartbeatSweepInterval: 50 * time.Millisecond,
	})
	hubCtx, hubCancel := context.WithCancel(context.Background())
	defer hubCancel()
	go hub.Run(hubCtx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	el, _ := NewEventLog(dir, "boot-e2e")
	// Queue an offline event before connecting to verify replay on HelloAck.
	_, _ = el.Emit("info", "agent.booted", "", nil)

	sys := newSysCollector()
	wd := NewWatchdog(DefaultWatchdogPolicy(), nil)
	sup := NewSupervisor(dir, sys.BootID(), NewProcessRunner(), el, wd, nil)
	client := NewClient(WSClientConfig{
		ServerURL:         srv.URL,
		AgentToken:        rawToken,
		AgentVersion:      "2.0.0-e2e",
		HeartbeatInterval: 100 * time.Millisecond,
		TelemetryInterval: 150 * time.Millisecond,
		MinBackoff:        50 * time.Millisecond,
		MaxBackoff:        200 * time.Millisecond,
	}, filepath.Join(dir, "oasis-agent"), sup, sys, el, wd)

	cctx, ccancel := context.WithCancel(context.Background())
	go client.Run(cctx)

	// Wait for agent to connect, replay event, and send telemetry.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := statuses[machineID].Online && len(statuses[machineID].sys) > 0 && statuses[machineID].LastEventSeq >= 1
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	mu.Lock()
	st := statuses[machineID]
	mu.Unlock()
	if !st.Online || len(st.sys) == 0 || st.LastEventSeq < 1 {
		t.Fatalf("expected agent online with telemetry and replayed event, got online=%v sys=%d seq=%d", st.Online, len(st.sys), st.LastEventSeq)
	}

	// Kill agent client -> verify offline transition preserves snapshot.
	ccancel()
	time.Sleep(250 * time.Millisecond)
	mu.Lock()
	stAfter := statuses[machineID]
	mu.Unlock()
	if stAfter.Online {
		t.Fatal("expected machine offline after agent disconnect")
	}
	if len(stAfter.sys) == 0 {
		t.Fatal("expected system snapshot preserved after offline")
	}
}

type e2eRepo struct {
	mu       *sync.Mutex
	tokens   map[string]agenthub.MachineAuth
	statuses map[uuid.UUID]e2eStatusRow
	events   *[]agenthub.MachineEventInput
}

func (r *e2eRepo) GetMachineByAgentTokenHash(_ context.Context, h string) (agenthub.MachineAuth, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, ok := r.tokens[h]
	if !ok {
		return agenthub.MachineAuth{}, agenthub.ErrNotFound
	}
	return m, nil
}
func (r *e2eRepo) GetMachineStatus(_ context.Context, id uuid.UUID) (agenthub.StatusRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.statuses[id]
	if !ok {
		return agenthub.StatusRecord{}, agenthub.ErrNotFound
	}
	return st.StatusRecord, nil
}
func (r *e2eRepo) MarkMachineOnline(_ context.Context, id uuid.UUID, now time.Time, av, bid string, hw []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.statuses[id]
	st.Online = true
	st.LastOnlineAt = &now
	st.OfflineSince = nil
	st.OfflineReason = ""
	st.AgentVersion = av
	st.BootID = bid
	if len(hw) > 0 {
		st.hw = append([]byte(nil), hw...)
	}
	r.statuses[id] = st
	return nil
}
func (r *e2eRepo) MarkMachineOffline(_ context.Context, id uuid.UUID, since time.Time, reason domain.OfflineReason, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.statuses[id]
	st.Online = false
	st.OfflineSince = &since
	st.OfflineReason = string(reason)
	r.statuses[id] = st
	return nil
}
func (r *e2eRepo) UpdateMachineHeartbeat(_ context.Context, id uuid.UUID, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.statuses[id]
	st.LastHeartbeatAt = &now
	r.statuses[id] = st
	return nil
}
func (r *e2eRepo) UpdateMachineTelemetry(_ context.Context, id uuid.UUID, sysJSON, _ []byte, _, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.statuses[id]
	st.sys = append([]byte(nil), sysJSON...)
	st.LastHeartbeatAt = &now
	r.statuses[id] = st
	return nil
}
func (r *e2eRepo) UpdateMachineLastEventSeq(_ context.Context, id uuid.UUID, seq int64, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.statuses[id]
	if seq > st.LastEventSeq {
		st.LastEventSeq = seq
	}
	r.statuses[id] = st
	return nil
}
func (r *e2eRepo) InsertMachineEvent(_ context.Context, ev agenthub.MachineEventInput) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	*r.events = append(*r.events, ev)
	return nil
}
func (r *e2eRepo) InsertMetric(_ context.Context, _ uuid.UUID, _ string, _ time.Time, _ []byte) error {
	return nil
}

func TestAdoptInstancePersistsMetadata(t *testing.T) {
	dir := t.TempDir()
	el, _ := NewEventLog(dir, "boot-adopt")
	wd := NewWatchdog(DefaultWatchdogPolicy(), nil)
	fr := &fakeRunner{
		adopted: map[int]*fakeHandle{
			4242: {pid: 4242, done: make(chan error, 1)},
		},
	}
	sup := NewSupervisor(dir, "boot-adopt", fr, el, wd, nil)
	defer sup.Close()

	err := sup.AdoptInstance(context.Background(), AdoptPayload{
		Instance:       "cpu-1",
		PID:            4242,
		PGID:           4242,
		StartTimeTicks: 99,
		Adapter:        "xmrig",
		APIPort:        18080,
		SheetID:        "sheet-1",
		SheetName:      "XMR · Proxy",
		MinerName:      "xmrig-zero",
		PackageVersion: "custom",
		ConfiguredCoin: "XMR",
		ConfiguredAlgo: "rx/0",
		Pool:           "10.0.0.10:3333",
	})
	if err != nil {
		t.Fatalf("AdoptInstance failed: %v", err)
	}
	st, ok, err := LoadInstanceState(dir, "cpu-1")
	if err != nil || !ok {
		t.Fatalf("LoadInstanceState failed: ok=%v err=%v", ok, err)
	}
	if st.ConfiguredCoin != "XMR" || st.ConfiguredAlgo != "rx/0" || st.Pool != "10.0.0.10:3333" || st.SheetName != "XMR · Proxy" {
		t.Fatalf("unexpected adopted metadata: %+v", st)
	}
	pgids := sup.ManagedProcessGroups()
	if pgids[4242] != "cpu-1" {
		t.Fatalf("expected managed pgid 4242 -> cpu-1, got %+v", pgids)
	}
}
