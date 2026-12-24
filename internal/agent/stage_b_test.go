package agent

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

type fakeHandle struct {
	pid  int
	done chan error
	mu   sync.Mutex
	in   []byte
}

func (f *fakeHandle) PID() int              { return f.pid }
func (f *fakeHandle) PGID() int             { return f.pid }
func (f *fakeHandle) StartTimeTicks() int64 { return 100 }
func (f *fakeHandle) Done() <-chan error    { return f.done }
func (f *fakeHandle) WriteInput(d []byte) error {
	f.mu.Lock()
	f.in = append(f.in, d...)
	f.mu.Unlock()
	return nil
}
func (f *fakeHandle) Resize(_, _ int) error { return nil }

type fakeRunner struct {
	mu      sync.Mutex
	nextPID int
	failCmd string
	started []string
	adopted map[int]*fakeHandle
}

func (r *fakeRunner) Start(_ context.Context, spec LaunchSpec) (ProcessHandle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started = append(r.started, spec.Command)
	if r.failCmd != "" && strings.Contains(spec.Command, r.failCmd) {
		return nil, errors.New("simulated start crash")
	}
	r.nextPID++
	return &fakeHandle{pid: r.nextPID, done: make(chan error, 1)}, nil
}

func (r *fakeRunner) Stop(_ context.Context, _ ProcessHandle) error { return nil }

func (r *fakeRunner) Adopt(pid, _ int, _ int64) (ProcessHandle, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if h, ok := r.adopted[pid]; ok {
		return h, true
	}
	return nil, false
}

func TestApplySwitchRollbackAdoptAndConflicts(t *testing.T) {
	dir := t.TempDir()
	el, _ := NewEventLog(dir, "b1")
	wd := NewWatchdog(DefaultWatchdogPolicy(), nil)
	runner := &fakeRunner{nextPID: 100, adopted: make(map[int]*fakeHandle)}
	sup := NewSupervisor(dir, "b1", runner, el, wd, nil)
	defer sup.Close()

	// Target-set port conflict must fail.
	err := sup.ApplyDeployment(context.Background(), ApplyPayload{
		SheetID: "s1",
		Tasks: []ApplyTaskSpec{
			{Instance: "a", APIPort: 18080, Executable: "m1"},
			{Instance: "b", APIPort: 18080, Executable: "m2"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "api_port") {
		t.Fatalf("expected api_port conflict, got %v", err)
	}

	// Serve a downloadable archive for happy path.
	archive := buildTarGz(t, []struct {
		name string
		body string
		kind byte
	}{{name: "miner-v1", body: "#!/bin/sh\necho ok\n", kind: tar.TypeReg}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	dl, err := NewDownloader(filepath.Join(dir, "cache"))
	if err != nil {
		t.Fatal(err)
	}
	sup.SetDownloader(dl)

	// 1. Happy path apply v1.
	err = sup.ApplyDeployment(context.Background(), ApplyPayload{
		SheetID:   "s1",
		SheetName: "prod",
		Version:   1,
		Tasks: []ApplyTaskSpec{{
			Instance:   "cpu",
			Adapter:    "xmrig",
			Executable: "miner-v1",
			APIPort:    18081,
			Miner:      ApplyMinerSpec{Adapter: "xmrig", Name: "xmrig", Version: "v1", URL: srv.URL + "/v1.tgz"},
			Config:     ApplyTaskConfig{VerificationSeconds: 1},
		}},
	})
	if err != nil {
		t.Fatalf("apply v1 failed: %v", err)
	}
	st, _, _ := LoadInstanceState(dir, "cpu")
	if st.Phase != domain.InstancePhaseRunning || st.Switching || st.PackageVersion != "v1" {
		t.Fatalf("unexpected state after apply v1: %+v", st)
	}

	// 2. Failing v2 MUST auto-rollback to v1 and clear Switching!
	runner.failCmd = "miner-v2"
	err = sup.ApplyDeployment(context.Background(), ApplyPayload{
		SheetID:   "s2",
		SheetName: "broken",
		Version:   2,
		Tasks: []ApplyTaskSpec{{
			Instance:   "cpu",
			Adapter:    "xmrig",
			Executable: "miner-v2",
			APIPort:    18081,
			Miner:      ApplyMinerSpec{Adapter: "xmrig", Name: "xmrig", Version: "v2"},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	st2, _, _ := LoadInstanceState(dir, "cpu")
	if st2.Phase != domain.InstancePhaseRunning || st2.Switching || st2.PackageVersion != "v1" {
		t.Fatalf("expected rolled back to v1 running with Switching=false, got %+v", st2)
	}

	// 3. Failing first-time instance with no previous version ends Stopped with Switching=false.
	err = sup.ApplyDeployment(context.Background(), ApplyPayload{
		SheetID: "s3",
		Tasks: []ApplyTaskSpec{{
			Instance:   "newinst",
			Adapter:    "xmrig",
			Executable: "miner-v2",
			Miner:      ApplyMinerSpec{Adapter: "xmrig", Name: "xmrig", Version: "v2"},
		}},
	})
	if err == nil {
		t.Fatal("expected first-time failure")
	}
	stNew, _, _ := LoadInstanceState(dir, "newinst")
	if stNew.Phase != domain.InstancePhaseStopped || stNew.Switching {
		t.Fatalf("expected newinst Stopped with Switching=false, got %+v", stNew)
	}

	// 4. Adopt live PID without restarting.
	live := &fakeHandle{pid: 9999, done: make(chan error, 1)}
	runner.adopted[9999] = live
	startedBefore := len(runner.started)
	if err := sup.AdoptInstance(context.Background(), AdoptPayload{Instance: "adopted", PID: 9999, Adapter: "xmrig"}); err != nil {
		t.Fatalf("AdoptInstance failed: %v", err)
	}
	if len(runner.started) != startedBefore {
		t.Fatal("AdoptInstance must not restart the adopted process")
	}
	// Bidirectional attach helper verifies stdin forwarding.
	_, _, unsub, writeFn, err := sup.AttachInstance("adopted")
	if err != nil {
		t.Fatalf("AttachInstance failed: %v", err)
	}
	defer unsub()
	if err := writeFn([]byte("hi")); err != nil || string(live.in) != "hi" {
		t.Fatalf("expected attach write forwarded, err=%v got=%q", err, string(live.in))
	}
}

func TestRunCommandAndTruncation(t *testing.T) {
	out, trunc, err := RunCommand(context.Background(), CommandPayload{Cmd: "echo oasis-ok", TimeoutSec: 5})
	if err != nil || trunc || !strings.Contains(out, "oasis-ok") {
		t.Fatalf("RunCommand failed: out=%q trunc=%v err=%v", out, trunc, err)
	}

	// Verify cappedBuffer truncates accurately past 256 KiB.
	cb := &cappedBuffer{cap: 16}
	_, _ = cb.Write([]byte("0123456789abcdefghij"))
	res, isTrunc := cb.result()
	if !isTrunc || len(res) != 16 {
		t.Fatalf("expected truncated 16 bytes, got len=%d trunc=%v", len(res), isTrunc)
	}
}

func TestLocalStatsPollingAndWatchdogLoop(t *testing.T) {
	// XMRig HTTP server.
	xmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":    "6.22",
			"algo":       "rx/0",
			"hashrate":   map[string]any{"total": []any{1500.5}},
			"results":    map[string]any{"shares_good": 10, "shares_total": 12},
			"connection": map[string]any{"pool": "p1:3333"},
		})
	}))
	defer xmSrv.Close()
	_, xmPortStr, _ := net.SplitHostPort(strings.TrimPrefix(xmSrv.URL, "http://"))
	xmPort, _ := strconv.Atoi(xmPortStr)

	xs, err := PollInstanceStats(context.Background(), InstanceState{Adapter: "xmrig", APIPort: xmPort})
	if err != nil || xs == nil || xs.HashrateHS == nil || *xs.HashrateHS != 1500.5 || *xs.Rejected != 2 {
		t.Fatalf("pollXMRig failed: st=%+v err=%v", xs, err)
	}

	// cpuminer-opt multi-chunk TCP server.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 32)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("VER=5.0;ALGO=yespower;"))
		time.Sleep(15 * time.Millisecond)
		_, _ = conn.Write([]byte("KHS=4.2;ACC=3;REJ=0;UPTIME=60\n"))
	}()
	_, cpPortStr, _ := net.SplitHostPort(ln.Addr().String())
	cpPort, _ := strconv.Atoi(cpPortStr)
	cs, err := PollInstanceStats(context.Background(), InstanceState{Adapter: "cpuminer-opt", APIPort: cpPort})
	if err != nil || cs == nil || cs.HashrateHS == nil || *cs.HashrateHS != 4200 {
		t.Fatalf("pollCPUMinerOpt failed: st=%+v err=%v", cs, err)
	}

	// Watchdog loop transitions exhausted instance to Faulted and emits miner.faulted.
	now := time.Now()
	el, _ := NewEventLog(t.TempDir(), "b-wd")
	wd := NewWatchdog(protocol.WatchdogPolicy{
		Enabled:             true,
		WarmupSec:           0,
		BadTimeoutSec:       10,
		CooldownSec:         1,
		RestartWindowSec:    300,
		MaxRestartsInWindow: 1,
	}, func() time.Time { return now })
	sup := NewSupervisor(t.TempDir(), "b-wd", &fakeRunner{}, el, wd, nil)
	defer sup.Close()
	inst := sup.ensureInstance("gpu")
	inst.state.Desired = domain.InstanceDesiredRunning
	inst.state.Phase = domain.InstancePhaseRunning
	inst.state.Command = "dummy"
	sup.EvaluateWatchdogOnce(context.Background(), nil) // sets bad_since
	now = now.Add(15 * time.Second)
	sup.EvaluateWatchdogOnce(context.Background(), nil) // restart 1
	now = now.Add(5 * time.Second)
	sup.EvaluateWatchdogOnce(context.Background(), nil) // sets bad_since again
	now = now.Add(15 * time.Second)
	sup.EvaluateWatchdogOnce(context.Background(), nil) // faulted!

	if inst.state.Phase != domain.InstancePhaseFaulted {
		t.Fatalf("expected WatchdogFault transition, got %s", inst.state.Phase)
	}
}

func TestRAPLCPUTempAndAMDGPU(t *testing.T) {
	// Normal RAPL delta.
	p1 := ComputeRAPLPowerW(1_000_000, 11_000_000, 100_000_000, 2*time.Second)
	if p1 == nil || *p1 != 5.0 {
		t.Fatalf("expected 5.0 W, got %v", p1)
	}
	// Wraparound rollover delta: (100 - 95 + 5) MJ / 2s = 5.0 W.
	p2 := ComputeRAPLPowerW(95_000_000, 5_000_000, 100_000_000, 2*time.Second)
	if p2 == nil || *p2 != 5.0 {
		t.Fatalf("expected rollover 5.0 W, got %v", p2)
	}
	// Zero readings preserved.
	if z := ParseMillidegreeC("0"); z == nil || *z != 0.0 {
		t.Fatalf("expected 0.0°C preserved, got %v", z)
	}
	if z := ParseMicroWatts("0"); z == nil || *z != 0.0 {
		t.Fatalf("expected 0.0 W preserved, got %v", z)
	}

	g := ParseAMDGPUFromSysfs(AMDGPUInput{
		ID:            "amd-card0",
		BusID:         "0000:07:00.0",
		Model:         "RX 7900 XTX",
		EdgeTempRaw:   "62000",
		MemTempRaw:    "78000",
		PWM:           "127",
		PWMMax:        "255",
		PowerAvgRaw:   "285000000",
		PowerCapRaw:   "355000000",
		BusyPctRaw:    "99",
		VRAMTotalBRaw: "25769803776",
	})
	if g.Bus == nil || *g.Bus != 7 || g.TempC == nil || *g.TempC != 62.0 || g.PowerW == nil || *g.PowerW != 285.0 || g.VRAMMB == nil || *g.VRAMMB != 24576 {
		t.Fatalf("unexpected AMD GPU parse: %+v", g)
	}
}

func TestCPUInfoOSReleaseAndMinerDiscoveryParsers(t *testing.T) {
	cpuinfo := `processor	: 0
model name	: AMD EPYC 9654 96-Core Processor
physical id	: 0
core id		: 0

processor	: 1
model name	: AMD EPYC 9654 96-Core Processor
physical id	: 0
core id		: 0

processor	: 2
model name	: AMD EPYC 9654 96-Core Processor
physical id	: 1
core id		: 0
`
	ci := ParseCPUInfo(cpuinfo)
	if ci.Model != "AMD EPYC 9654 96-Core Processor" || ci.Sockets != 2 || ci.Cores != 2 || ci.LogicalCPUs != 3 {
		t.Fatalf("unexpected CPUInfo parse: %+v", ci)
	}

	osr := ParseOSRelease("NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 22.04.5 LTS\"\n")
	if osr != "Ubuntu 22.04.5 LTS" {
		t.Fatalf("unexpected OSRelease parse: %q", osr)
	}

	statLine := "1234 (my miner) S 1 1234 1234 0 -1 4194304 100 0 0 0 10 5 0 0 20 0 4 0 987654 102400 20 18446744073709551615"
	if st := ParseProcStatStartTime(statLine); st != "987654" {
		t.Fatalf("expected starttime 987654, got %q", st)
	}

	if !IsKnownMinerBinary("xmrig") || !IsKnownMinerBinary("SRBMiner-MULTI") || IsKnownMinerBinary("systemd") {
		t.Fatalf("unexpected IsKnownMinerBinary results")
	}
}
