package agenthub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/vault"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

type memHubRepo struct {
	mu       sync.Mutex
	tokens   map[string]MachineAuth
	statuses map[uuid.UUID]struct {
		StatusRecord
		Hardware []byte
		System   []byte
		Mining   []byte
		SysAt    time.Time
	}
	events  []MachineEventInput
	metrics []struct {
		Kind string
		At   time.Time
		Data []byte
	}
}

func newMemHubRepo() *memHubRepo {
	return &memHubRepo{
		tokens: make(map[string]MachineAuth),
		statuses: make(map[uuid.UUID]struct {
			StatusRecord
			Hardware []byte
			System   []byte
			Mining   []byte
			SysAt    time.Time
		}),
	}
}

func (m *memHubRepo) addMachine(id uuid.UUID, name, group, rawToken string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[vault.HashToken(rawToken)] = MachineAuth{ID: id, Name: name, GroupName: group}
	m.statuses[id] = struct {
		StatusRecord
		Hardware []byte
		System   []byte
		Mining   []byte
		SysAt    time.Time
	}{
		StatusRecord: StatusRecord{
			MachineID:     id,
			OfflineReason: string(domain.OfflineReasonNeverConnected),
		},
	}
}

func (m *memHubRepo) ListOnlineMachines(_ context.Context) ([]OnlineMachineRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []OnlineMachineRecord
	for id, st := range m.statuses {
		if !st.Online {
			continue
		}
		var name, group string
		for _, ma := range m.tokens {
			if ma.ID == id {
				name = ma.Name
				group = ma.GroupName
				break
			}
		}
		out = append(out, OnlineMachineRecord{
			ID:              id,
			Name:            name,
			GroupName:       group,
			LastHeartbeatAt: st.LastHeartbeatAt,
			LastOnlineAt:    st.LastOnlineAt,
		})
	}
	return out, nil
}

func (m *memHubRepo) GetMachineByAgentTokenHash(_ context.Context, tokenHash string) (MachineAuth, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ma, ok := m.tokens[tokenHash]
	if !ok {
		return MachineAuth{}, ErrNotFound
	}
	return ma, nil
}

func (m *memHubRepo) GetMachineStatus(_ context.Context, machineID uuid.UUID) (StatusRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.statuses[machineID]
	if !ok {
		return StatusRecord{}, ErrNotFound
	}
	return st.StatusRecord, nil
}

func (m *memHubRepo) MarkMachineOnline(_ context.Context, machineID uuid.UUID, now time.Time, agentVersion, bootID string, hardwareJSON []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.statuses[machineID]
	st.Online = true
	st.LastOnlineAt = &now
	st.OfflineSince = nil
	st.OfflineReason = ""
	st.LastHeartbeatAt = &now
	st.AgentVersion = agentVersion
	st.BootID = bootID
	if len(hardwareJSON) > 0 {
		st.Hardware = append([]byte(nil), hardwareJSON...)
	}
	m.statuses[machineID] = st
	return nil
}

func (m *memHubRepo) MarkMachineOffline(_ context.Context, machineID uuid.UUID, offlineSince time.Time, reason domain.OfflineReason, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.statuses[machineID]
	st.Online = false
	st.OfflineSince = &offlineSince
	st.OfflineReason = string(reason)
	// Intentionally preserve Hardware, System, Mining, SysAt!
	m.statuses[machineID] = st
	return nil
}

func (m *memHubRepo) UpdateMachineHeartbeat(_ context.Context, machineID uuid.UUID, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.statuses[machineID]
	st.LastHeartbeatAt = &now
	st.LastOnlineAt = &now
	m.statuses[machineID] = st
	return nil
}

func (m *memHubRepo) UpdateMachineTelemetry(_ context.Context, machineID uuid.UUID, systemJSON, miningJSON []byte, observedAt, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.statuses[machineID]
	st.System = append([]byte(nil), systemJSON...)
	st.Mining = append([]byte(nil), miningJSON...)
	st.SysAt = observedAt
	st.LastHeartbeatAt = &now
	st.LastOnlineAt = &now
	m.statuses[machineID] = st
	return nil
}

func (m *memHubRepo) UpdateMachineLastEventSeq(_ context.Context, machineID uuid.UUID, seq int64, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.statuses[machineID]
	if seq > st.LastEventSeq {
		st.LastEventSeq = seq
	}
	m.statuses[machineID] = st
	return nil
}

func (m *memHubRepo) InsertMachineEvent(_ context.Context, ev MachineEventInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, ev)
	return nil
}

func (m *memHubRepo) InsertMetric(_ context.Context, _ uuid.UUID, kind string, observedAt time.Time, dataJSON []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.metrics = append(m.metrics, struct {
		Kind string
		At   time.Time
		Data []byte
	}{Kind: kind, At: observedAt, Data: dataJSON})
	return nil
}

func dialAgent(t *testing.T, serverURL, token string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(serverURL, "http") + "/api/v1/agent/connect"
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+token)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: hdr})
}

func TestAgentHubInvalidToken(t *testing.T) {
	repo := newMemHubRepo()
	hub := New(repo, Config{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	conn, resp, err := dialAgent(t, srv.URL, "bad-token")
	if err == nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		t.Fatal("expected dial with invalid token to fail")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %v", resp)
	}
}

func TestGracePeriodReconnectAndOfflinePreservesSnapshot(t *testing.T) {
	repo := newMemHubRepo()
	machineID := uuid.New()
	repo.addMachine(machineID, "rig-01", "A", "tok-rig-01")

	nowMu := sync.Mutex{}
	nowVal := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return nowVal
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		nowVal = nowVal.Add(d)
		nowMu.Unlock()
	}

	hub := New(repo, Config{
		GracePeriod:            120 * time.Millisecond,
		HeartbeatTimeout:       500 * time.Millisecond,
		HeartbeatSweepInterval: 20 * time.Millisecond,
		Now:                    getNow,
	})
	hubCtx, hubCancel := context.WithCancel(context.Background())
	defer hubCancel()
	go hub.Run(hubCtx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 1. Connect and send Hello + Telemetry with 500ms sample age.
	ws1, _, err := dialAgent(t, srv.URL, "tok-rig-01")
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	helloFrame, _ := protocol.MarshalEnvelope(protocol.MsgHello, "h1", protocol.HelloPayload{
		AgentVersion: "2.0.0",
		BootID:       "boot-A",
		Hardware:     &protocol.HardwareInfo{Hostname: "rig-01", Arch: "amd64"},
	})
	if err := ws1.Write(context.Background(), websocket.MessageText, helloFrame); err != nil {
		t.Fatal(err)
	}
	_, ackRaw, err := ws1.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ackEnv protocol.Envelope
	_ = json.Unmarshal(ackRaw, &ackEnv)
	if ackEnv.Type != protocol.MsgHelloAck {
		t.Fatalf("expected hello.ack, got %s", ackEnv.Type)
	}

	cpuPct := 0.0
	cpuTemp := 52.5
	hs := 71234.5
	telFrame, _ := protocol.MarshalEnvelope(protocol.MsgTelemetry, "", protocol.TelemetryPayload{
		BootID:      "boot-A",
		SampleAgeMS: 500,
		System:      protocol.SystemMetrics{CPUPct: &cpuPct, CPUTempC: &cpuTemp, LogicalCPUs: 8, Addresses: []string{"10.0.0.1"}},
		Mining: []protocol.MinerInstanceMetrics{
			{Instance: "cpu-1", Phase: "running", SheetName: "XMR Sheet", Pool: "10.0.0.2:3333", Stats: &protocol.MinerStats{Algorithm: "rx/0", HashrateHS: &hs}},
		},
	})
	_ = ws1.Write(context.Background(), websocket.MessageText, telFrame)
	// Immediate second frame within default 60s MetricInsertInterval must NOT insert another metrics row.
	_ = ws1.Write(context.Background(), websocket.MessageText, telFrame)
	time.Sleep(40 * time.Millisecond)

	repo.mu.Lock()
	if len(repo.metrics) != 2 {
		t.Fatalf("expected throttled InsertMetric (1 system + 1 mining), got %d", len(repo.metrics))
	}
	for _, m := range repo.metrics {
		if m.Kind == "system" && strings.Contains(string(m.Data), "addresses") {
			t.Fatalf("expected compact system metric without addresses, got %s", m.Data)
		}
		if m.Kind == "system" && !strings.Contains(string(m.Data), "cpu_temp_c") {
			t.Fatalf("expected compact system metric to retain cpu_temp_c, got %s", m.Data)
		}
		if m.Kind == "mining" && strings.Contains(string(m.Data), "sheet_name") {
			t.Fatalf("expected compact mining metric without sheet_name, got %s", m.Data)
		}
		if m.Kind == "mining" && !strings.Contains(string(m.Data), "hashrate_hs") {
			t.Fatalf("expected compact mining metric to retain hashrate_hs, got %s", m.Data)
		}
	}
	repo.mu.Unlock()

	// Verify monotonic sample age calibration.
	repo.mu.Lock()
	gotSysAt := repo.statuses[machineID].SysAt
	repo.mu.Unlock()
	if !gotSysAt.Equal(getNow().Add(-500 * time.Millisecond)) {
		t.Fatalf("expected calibrated observed_at %v, got %v", getNow().Add(-500*time.Millisecond), gotSysAt)
	}

	// 2. Disconnect and reconnect within grace period -> NO offline event.
	_ = ws1.Close(websocket.StatusNormalClosure, "quick upgrade")
	time.Sleep(30 * time.Millisecond)

	ws2, _, err := dialAgent(t, srv.URL, "tok-rig-01")
	if err != nil {
		t.Fatalf("reconnect failed: %v", err)
	}
	_ = ws2.Write(context.Background(), websocket.MessageText, helloFrame)
	_, _, err = ws2.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)

	repo.mu.Lock()
	if !repo.statuses[machineID].Online || len(repo.events) != 0 {
		t.Fatalf("expected no offline event during grace reconnect, online=%v events=%d", repo.statuses[machineID].Online, len(repo.events))
	}
	repo.mu.Unlock()

	// 3. Disconnect and let grace period expire -> offline, snapshot preserved.
	_ = ws2.Close(websocket.StatusNormalClosure, "power loss")
	time.Sleep(200 * time.Millisecond)

	repo.mu.Lock()
	st := repo.statuses[machineID]
	if st.Online {
		t.Fatal("expected machine offline after grace period")
	}
	if st.OfflineSince == nil || st.OfflineReason != string(domain.OfflineReasonConnectionClosed) {
		t.Fatalf("unexpected offline state: %+v", st.StatusRecord)
	}
	if len(st.Hardware) == 0 || len(st.System) == 0 {
		t.Fatal("expected hardware and system snapshots to be preserved when offline")
	}
	repo.mu.Unlock()

	// 4. Advance clock 45s and reconnect with new bootID -> machine.online with offline_duration_sec and rebooted=true.
	advance(45 * time.Second)
	ws3, _, err := dialAgent(t, srv.URL, "tok-rig-01")
	if err != nil {
		t.Fatalf("reconnect after offline failed: %v", err)
	}
	defer ws3.Close(websocket.StatusNormalClosure, "")
	helloReboot, _ := protocol.MarshalEnvelope(protocol.MsgHello, "h3", protocol.HelloPayload{
		AgentVersion: "2.0.1",
		BootID:       "boot-B",
	})
	_ = ws3.Write(context.Background(), websocket.MessageText, helloReboot)
	_, _, err = ws3.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	repo.mu.Lock()
	var onlineEv *MachineEventInput
	for i := range repo.events {
		if repo.events[i].Code == "machine.online" {
			onlineEv = &repo.events[i]
		}
	}
	repo.mu.Unlock()
	if onlineEv == nil {
		t.Fatal("expected machine.online event after reconnect")
	}
	if onlineEv.Params["rebooted"] != true {
		t.Fatalf("expected rebooted=true, got %v", onlineEv.Params["rebooted"])
	}
	if dur, _ := onlineEv.Params["offline_duration_sec"].(int64); dur != 45 {
		t.Fatalf("expected offline_duration_sec=45, got %v", onlineEv.Params["offline_duration_sec"])
	}

	// 5. DispatchOp round-trip.
	go func() {
		_, opRaw, err := ws3.Read(context.Background())
		if err != nil {
			return
		}
		var env protocol.Envelope
		_ = json.Unmarshal(opRaw, &env)
		op, _ := protocol.UnmarshalPayload[protocol.OpDispatch](env)
		resFrame, _ := protocol.MarshalEnvelope(protocol.MsgOpResult, op.OperationID, protocol.OpResult{
			OperationID: op.OperationID,
			Status:      "succeeded",
			Output:      "ok",
		})
		_ = ws3.Write(context.Background(), websocket.MessageText, resFrame)
	}()

	res, err := hub.DispatchOp(context.Background(), machineID, protocol.OpDispatch{
		OperationID: "op-123",
		Kind:        "miner",
		Payload:     json.RawMessage(`{"action":"restart","instance":"cpu"}`),
	}, nil)
	if err != nil || res.Status != "succeeded" {
		t.Fatalf("DispatchOp failed: res=%+v err=%v", res, err)
	}

	// 6. Test event backfill cursor deduplication.
	evBatch, _ := protocol.MarshalEnvelope(protocol.MsgEvents, "", protocol.EventsPayload{
		Events: []protocol.EventRecord{
			{ID: uuid.NewString(), Seq: 1, BootID: "boot-B", AgeMS: 100, Level: "info", Code: "miner.started"},
			{ID: uuid.NewString(), Seq: 2, BootID: "boot-B", AgeMS: 50, Level: "info", Code: "miner.healthy"},
			{ID: uuid.NewString(), Seq: 1, BootID: "boot-B", AgeMS: 100, Level: "info", Code: "miner.started"}, // duplicate
		},
	})
	_ = ws3.Write(context.Background(), websocket.MessageText, evBatch)
	time.Sleep(40 * time.Millisecond)

	repo.mu.Lock()
	gotSeq := repo.statuses[machineID].LastEventSeq
	minerStartedCount := 0
	for _, ev := range repo.events {
		if ev.Code == "miner.started" {
			minerStartedCount++
		}
	}
	repo.mu.Unlock()
	if gotSeq != 2 || minerStartedCount != 1 {
		t.Fatalf("expected last_event_seq=2 and deduplicated miner.started=1, got seq=%d count=%d", gotSeq, minerStartedCount)
	}
}

func TestHeartbeatTimeoutMarksOffline(t *testing.T) {
	repo := newMemHubRepo()
	machineID := uuid.New()
	repo.addMachine(machineID, "rig-02", "B", "tok-rig-02")

	var mu sync.Mutex
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	hub := New(repo, Config{
		GracePeriod:            5 * time.Second,
		HeartbeatTimeout:       15 * time.Second,
		HeartbeatSweepInterval: 20 * time.Millisecond,
		Now:                    getNow,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ws, _, err := dialAgent(t, srv.URL, "tok-rig-02")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close(websocket.StatusNormalClosure, "")
	helloFrame, _ := protocol.MarshalEnvelope(protocol.MsgHello, "h", protocol.HelloPayload{AgentVersion: "2.0.0", BootID: "b1"})
	_ = ws.Write(context.Background(), websocket.MessageText, helloFrame)
	_, _, _ = ws.Read(context.Background())

	advance(16 * time.Second)
	time.Sleep(80 * time.Millisecond)

	repo.mu.Lock()
	st := repo.statuses[machineID]
	repo.mu.Unlock()
	if st.Online {
		t.Fatal("expected machine offline due to heartbeat timeout")
	}
	if st.OfflineReason != string(domain.OfflineReasonHeartbeatTimeout) {
		t.Fatalf("expected heartbeat_timeout, got %q", st.OfflineReason)
	}
}

type batchMemHubRepo struct {
	*memHubRepo
	bmu        sync.Mutex
	hbWrites   int
	batchTel   int
	batchMet   int
	directTel  int
}

func (b *batchMemHubRepo) UpdateMachineHeartbeat(ctx context.Context, machineID uuid.UUID, now time.Time) error {
	b.bmu.Lock()
	b.hbWrites++
	b.bmu.Unlock()
	return b.memHubRepo.UpdateMachineHeartbeat(ctx, machineID, now)
}

func (b *batchMemHubRepo) UpdateMachineTelemetry(ctx context.Context, machineID uuid.UUID, sysJSON, minJSON []byte, obsAt, now time.Time) error {
	b.bmu.Lock()
	b.directTel++
	b.bmu.Unlock()
	return b.memHubRepo.UpdateMachineTelemetry(ctx, machineID, sysJSON, minJSON, obsAt, now)
}

func (b *batchMemHubRepo) BatchUpdateMachineTelemetry(ctx context.Context, rows []TelemetryUpdateRow) error {
	b.bmu.Lock()
	b.batchTel += len(rows)
	b.bmu.Unlock()
	for _, r := range rows {
		_ = b.memHubRepo.UpdateMachineTelemetry(ctx, r.MachineID, r.SystemJSON, r.MiningJSON, r.ObservedAt, r.HeartbeatAt)
	}
	return nil
}

func (b *batchMemHubRepo) InsertMetricsBatch(_ context.Context, rows []MetricInsertRow) error {
	b.bmu.Lock()
	b.batchMet += len(rows)
	b.bmu.Unlock()
	return nil
}

func TestHubBatchTelemetryAndZeroHeartbeatDBWrites(t *testing.T) {
	base := newMemHubRepo()
	repo := &batchMemHubRepo{memHubRepo: base}
	machineID := uuid.New()
	base.addMachine(machineID, "rig-batch", "A", "tok-batch")

	hub := New(repo, Config{
		GracePeriod:            5 * time.Second,
		HeartbeatTimeout:       15 * time.Second,
		TelemetryFlushInterval: 60 * time.Millisecond,
		MetricFlushInterval:    60 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ws, _, err := dialAgent(t, srv.URL, "tok-batch")
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close(websocket.StatusNormalClosure, "")
	helloFrame, _ := protocol.MarshalEnvelope(protocol.MsgHello, "h", protocol.HelloPayload{AgentVersion: "2.0.0", BootID: "b1"})
	_ = ws.Write(context.Background(), websocket.MessageText, helloFrame)
	_, _, _ = ws.Read(context.Background())

	// Send 3 heartbeats -> zero DB writes.
	hbFrame, _ := protocol.MarshalEnvelope(protocol.MsgHeartbeat, "", protocol.HeartbeatPayload{UptimeSec: 42})
	for i := 0; i < 3; i++ {
		_ = ws.Write(context.Background(), websocket.MessageText, hbFrame)
	}

	// Send 2 telemetry frames -> first persists directly, second batches.
	cpu := 25.0
	telFrame1, _ := protocol.MarshalEnvelope(protocol.MsgTelemetry, "", protocol.TelemetryPayload{
		BootID: "b1",
		System: protocol.SystemMetrics{CPUPct: &cpu},
	})
	cpu2 := 75.0
	telFrame2, _ := protocol.MarshalEnvelope(protocol.MsgTelemetry, "", protocol.TelemetryPayload{
		BootID: "b1",
		System: protocol.SystemMetrics{CPUPct: &cpu2},
	})
	_ = ws.Write(context.Background(), websocket.MessageText, telFrame1)
	_ = ws.Write(context.Background(), websocket.MessageText, telFrame2)

	time.Sleep(150 * time.Millisecond)

	repo.bmu.Lock()
	hbWrites, directTel, batchTel, batchMet := repo.hbWrites, repo.directTel, repo.batchTel, repo.batchMet
	repo.bmu.Unlock()

	if hbWrites != 0 {
		t.Fatalf("expected 0 heartbeat DB writes, got %d", hbWrites)
	}
	if directTel != 1 || batchTel < 1 || batchMet < 2 {
		t.Fatalf("expected directTel=1 batchTel>=1 batchMet>=2, got direct=%d batchTel=%d batchMet=%d", directTel, batchTel, batchMet)
	}
	snap, ok := hub.LiveTelemetry(machineID)
	if !ok || !strings.Contains(string(snap.System), "75") {
		t.Fatalf("expected LiveTelemetry to hold latest frame (75), got ok=%v sys=%s", ok, string(snap.System))
	}
}

func TestHubRehydratesGPUStaticAndBinaryPTYAndSkipsMatchingPolicy(t *testing.T) {
	repo := newMemHubRepo()
	machineID := uuid.New()
	rawToken := "tok-p2"
	polJSON := json.RawMessage(`{"enabled":true,"warmup_sec":30}`)
	repo.mu.Lock()
	repo.tokens[vault.HashToken(rawToken)] = MachineAuth{ID: machineID, Name: "rig-p2", GroupName: "A", Policy: polJSON}
	repo.statuses[machineID] = struct {
		StatusRecord
		Hardware []byte
		System   []byte
		Mining   []byte
		SysAt    time.Time
	}{StatusRecord: StatusRecord{MachineID: machineID, OfflineReason: string(domain.OfflineReasonNeverConnected)}}
	repo.mu.Unlock()

	hub := New(repo, Config{
		GracePeriod:      5 * time.Second,
		HeartbeatTimeout: 15 * time.Second,
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go hub.Run(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ws, _, err := dialAgent(t, srv.URL, rawToken)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close(websocket.StatusNormalClosure, "")

	vram := 24576
	digest := vault.HashToken(string(polJSON) + "|")
	helloFrame, _ := protocol.MarshalEnvelope(protocol.MsgHello, "h", protocol.HelloPayload{
		AgentVersion: "2.0.0",
		BootID:       "b1",
		PolicyDigest: digest,
		Hardware: &protocol.HardwareInfo{
			GPUs: []protocol.GPUInfo{{ID: "nv-0", BusID: "01:00.0", Vendor: "NVIDIA", Model: "RTX 4090", VRAMMB: &vram}},
		},
	})
	_ = ws.Write(context.Background(), websocket.MessageText, helloFrame)
	_, _, _ = ws.Read(context.Background()) // hello.ack

	// Register binary PTY stream and verify zero-JSON BinOpTermOut delivery.
	gotPTY := make(chan string, 1)
	hub.RegisterTermStream("pty-1", machineID, func(data []byte) {
		gotPTY <- string(data)
	}, nil)
	defer hub.UnregisterStream("pty-1")

	binOut, _ := protocol.EncodeBinaryTermFrame(protocol.BinOpTermOut, "pty-1", []byte("hi-binary"))
	_ = ws.Write(context.Background(), websocket.MessageBinary, binOut)
	select {
	case got := <-gotPTY:
		if got != "hi-binary" {
			t.Fatalf("expected hi-binary, got %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for binary PTY frame")
	}

	// Verify SendBinaryTermIn delivers Binary frame (and NOT a redundant policy.sync!).
	if err := hub.SendBinaryTermIn(context.Background(), machineID, "pty-1", []byte("ls\n")); err != nil {
		t.Fatal(err)
	}
	mt, rawIn, err := ws.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if mt != websocket.MessageBinary {
		t.Fatalf("expected first server frame after matching PolicyDigest to be binary term.in (no policy.sync), got type=%v raw=%s", mt, string(rawIn))
	}
	if op, sid, data, ok := protocol.DecodeBinaryTermFrame(rawIn); !ok || op != protocol.BinOpTermIn || sid != "pty-1" || string(data) != "ls\n" {
		t.Fatalf("unexpected decoded term.in: ok=%v op=%d sid=%q data=%q", ok, op, sid, string(data))
	}

	// Send slimmed telemetry (missing Vendor/Model/VRAMMB) -> hub must re-hydrate from Hello.Hardware.
	temp := 55.0
	telFrame, _ := protocol.MarshalEnvelope(protocol.MsgTelemetry, "", protocol.TelemetryPayload{
		BootID: "b1",
		System: protocol.SystemMetrics{
			GPUs: []protocol.GPUMetrics{{ID: "nv-0", BusID: "01:00.0", TempC: &temp}},
		},
	})
	_ = ws.Write(context.Background(), websocket.MessageText, telFrame)
	time.Sleep(80 * time.Millisecond)

	live, ok := hub.LiveTelemetry(machineID)
	if !ok {
		t.Fatal("expected live telemetry present")
	}
	s := string(live.System)
	if !strings.Contains(s, `"RTX 4090"`) || !strings.Contains(s, `"NVIDIA"`) || !strings.Contains(s, `24576`) {
		t.Fatalf("expected re-hydrated GPU static metadata, got %s", s)
	}
}

func TestHubHydratesStaticSystemFieldsAndCleansOfflineLiveTelemetry(t *testing.T) {
	repo := newMemHubRepo()
	machineID := uuid.New()
	repo.addMachine(machineID, "rig-p3", "A", "tok-p3")

	hub := New(repo, Config{GracePeriod: 50 * time.Millisecond})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/connect", hub.HandleConnect)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ws, _, err := dialAgent(t, srv.URL, "tok-p3")
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}

	memB := uint64(34359738368)
	helloFrame, _ := protocol.MarshalEnvelope(protocol.MsgHello, "h", protocol.HelloPayload{
		AgentVersion: "2.0.0",
		BootID:       "b-p3",
		Hardware: &protocol.HardwareInfo{
			GPUDrivers: map[string]string{"nvidia": "550.54"},
			MemoryB:    &memB,
			CPU:        &protocol.CPUInfo{LogicalCPUs: 16},
			NICs:       []protocol.NICInfo{{Name: "eth0", Address: "192.168.1.10"}},
		},
	})
	_ = ws.Write(context.Background(), websocket.MessageText, helloFrame)
	_, _, _ = ws.Read(context.Background()) // hello.ack

	cpuPct := 33.456
	telFrame, _ := protocol.MarshalEnvelope(protocol.MsgTelemetry, "", protocol.TelemetryPayload{
		BootID: "b-p3",
		System: protocol.SystemMetrics{
			CPUPct: &cpuPct,
		},
	})
	_ = ws.Write(context.Background(), websocket.MessageText, telFrame)
	time.Sleep(80 * time.Millisecond)

	live, ok := hub.LiveTelemetry(machineID)
	if !ok {
		t.Fatal("expected live telemetry entry")
	}
	var sys protocol.SystemMetrics
	if err := json.Unmarshal(live.System, &sys); err != nil {
		t.Fatalf("unmarshal live system: %v", err)
	}
	if sys.GPUDrivers["nvidia"] != "550.54" {
		t.Fatalf("expected hydrated gpu_drivers, got %#v", sys.GPUDrivers)
	}
	if sys.MemoryTotalB == nil || *sys.MemoryTotalB != memB {
		t.Fatalf("expected hydrated memory_total_b=%d, got %v", memB, sys.MemoryTotalB)
	}
	if sys.LogicalCPUs != 16 {
		t.Fatalf("expected hydrated logical_cpus=16, got %d", sys.LogicalCPUs)
	}
	if len(sys.Addresses) != 1 || sys.Addresses[0] != "192.168.1.10" {
		t.Fatalf("expected hydrated addresses, got %#v", sys.Addresses)
	}

	// Verify compactSystemMetric rounds to 1 decimal place and compactMiningMetric to 2.
	hs := 1234.5678
	cm := compactSystemMetric(sys)
	if cm.CPUPct == nil || *cm.CPUPct != 33.5 {
		t.Fatalf("expected rounded cpu_pct=33.5, got %v", cm.CPUPct)
	}
	cmin := compactMiningMetric([]protocol.MinerInstanceMetrics{{
		Instance: "m1",
		Stats:    &protocol.MinerStats{HashrateHS: &hs},
	}})
	if len(cmin) != 1 || cmin[0].Stats == nil || cmin[0].Stats.HashrateHS == nil || *cmin[0].Stats.HashrateHS != 1234.57 {
		t.Fatalf("expected rounded hashrate_hs=1234.57, got %#v", cmin)
	}

	// Verify persistOffline cleans up liveTelemetry.
	hub.persistOffline(context.Background(), MachineAuth{ID: machineID, Name: "rig-p3"}, time.Now().UTC(), domain.OfflineReasonConnectionClosed, time.Now().UTC())
	if _, still := hub.LiveTelemetry(machineID); still {
		t.Fatal("expected liveTelemetry entry deleted on persistOffline")
	}
	_ = ws.Close(websocket.StatusNormalClosure, "")
}

func TestReconcileStaleOnlineMarksDisconnectedOffline(t *testing.T) {
	repo := newMemHubRepo()
	connectedID := uuid.New()
	staleID := uuid.New()
	repo.addMachine(connectedID, "rig-live", "g1", "tok-live")
	repo.addMachine(staleID, "rig-stale", "g1", "tok-stale")

	past := time.Now().UTC().Add(-2 * time.Minute)
	_ = repo.MarkMachineOnline(context.Background(), connectedID, past, "2.0.0", "boot-1", nil)
	_ = repo.MarkMachineOnline(context.Background(), staleID, past, "2.0.0", "boot-2", nil)

	var mu sync.Mutex
	var changes []StatusChange
	hub := New(repo, Config{
		StartupGracePeriod: 10 * time.Millisecond,
		OnStatusChange: func(sc StatusChange) {
			mu.Lock()
			changes = append(changes, sc)
			mu.Unlock()
		},
	})

	// Simulate one active WSS connection and one stale DB-online machine.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hub.conns[connectedID] = &agentConn{
		id:      1,
		machine: MachineAuth{ID: connectedID, Name: "rig-live", GroupName: "g1"},
		ctx:     ctx,
		cancel:  cancel,
	}
	hub.liveTelemetry[connectedID] = LiveSnapshot{System: json.RawMessage(`{}`)}
	hub.liveTelemetry[staleID] = LiveSnapshot{System: json.RawMessage(`{}`)}

	// AllLiveTelemetry must filter out disconnected machines.
	live := hub.AllLiveTelemetry()
	if _, ok := live[connectedID]; !ok {
		t.Fatal("expected connected machine in AllLiveTelemetry")
	}
	if _, ok := live[staleID]; ok {
		t.Fatal("expected disconnected machine excluded from AllLiveTelemetry")
	}

	hub.reconcileStaleOnline(context.Background())

	liveSt, _ := repo.GetMachineStatus(context.Background(), connectedID)
	staleSt, _ := repo.GetMachineStatus(context.Background(), staleID)
	if !liveSt.Online {
		t.Fatal("expected connected machine to stay online")
	}
	if staleSt.Online {
		t.Fatal("expected stale machine to be marked offline")
	}
	if staleSt.OfflineReason != string(domain.OfflineReasonHeartbeatTimeout) {
		t.Fatalf("unexpected offline_reason: %q", staleSt.OfflineReason)
	}
	if staleSt.OfflineSince == nil || !staleSt.OfflineSince.Equal(past) {
		t.Fatalf("expected offline_since=%v, got %v", past, staleSt.OfflineSince)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(changes) != 1 || changes[0].MachineID != staleID || changes[0].Online {
		t.Fatalf("expected single offline StatusChange for stale machine, got %+v", changes)
	}
}
