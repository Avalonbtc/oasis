package maintenance

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/bmc"
	"github.com/oasis-ops/oasis/internal/vault"
)

type memMaintRepo struct {
	mu           sync.Mutex
	watermark    time.Time
	hasWM        bool
	rollups      int
	prunedRaw    int
	prunedMin    int
	cleanedAuth  int
	bmcMachines  []BMCMachine
	powerUpdated map[uuid.UUID][]byte
	snsUpdated   map[uuid.UUID][]byte
}

func (m *memMaintRepo) EnsureMetricPartitionsUTC(context.Context) error { return nil }
func (m *memMaintRepo) GetTelemetryWatermark(context.Context, string) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.watermark, m.hasWM, nil
}
func (m *memMaintRepo) UpsertTelemetryWatermark(_ context.Context, _ string, t time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.watermark = t
	m.hasWM = true
	return nil
}
func (m *memMaintRepo) RollupMetricMinutes(context.Context, time.Time, time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollups++
	return nil
}
func (m *memMaintRepo) PruneOldMetrics(context.Context, time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prunedRaw++
	return nil
}
func (m *memMaintRepo) PruneOldMetricMinutes(context.Context, time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prunedMin++
	return nil
}
func (m *memMaintRepo) DeleteExpiredWebSessions(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanedAuth++
	return nil
}
func (m *memMaintRepo) PruneLoginLimits(context.Context, time.Time) error { return nil }
func (m *memMaintRepo) ListMachinesWithBMC(context.Context) ([]BMCMachine, error) {
	return m.bmcMachines, nil
}
func (m *memMaintRepo) UpdateMachinePowerSnapshot(_ context.Context, id uuid.UUID, p []byte, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.powerUpdated[id] = p
	return nil
}
func (m *memMaintRepo) UpdateMachineSensorsSnapshot(_ context.Context, id uuid.UUID, s []byte, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.snsUpdated[id] = s
	return nil
}
func (m *memMaintRepo) InsertMetric(context.Context, uuid.UUID, string, time.Time, []byte) error {
	return nil
}

func TestWorkerRollupAuthCleanupAndBMCPoll(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redfish/v1/Chassis":
			_ = json.NewEncoder(w).Encode(map[string]any{"Members": []map[string]string{{"@odata.id": "/redfish/v1/Chassis/1"}}})
		case "/redfish/v1/Chassis/1/Power":
			_ = json.NewEncoder(w).Encode(map[string]any{"PowerControl": []map[string]any{{"Name": "Total", "PowerConsumedWatts": 310.0}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	keyHex, _ := vault.GenerateMasterKeyHex()
	cipher, _ := vault.NewCipher(keyHex)
	mid := uuid.New()
	encSecret, _ := cipher.Encrypt("bmc-pass", vault.MachineSecretAAD(mid, "bmc"))
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	bmcCfg, _ := json.Marshal(map[string]any{"provider": "redfish", "url": srv.URL, "username": "admin", "ca_pem": caPEM})

	repo := &memMaintRepo{
		bmcMachines:  []BMCMachine{{ID: mid, Name: "rig-bmc", BMCConfig: bmcCfg, BMCSecretEnc: &encSecret}},
		powerUpdated: make(map[uuid.UUID][]byte),
		snsUpdated:   make(map[uuid.UUID][]byte),
	}
	now := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	w := NewWorker(repo, cipher, Config{
		TLSCache: bmc.NewTLSClientCache(4),
		Now:      func() time.Time { return now },
	})

	w.RollupOnce(context.Background())
	if repo.rollups != 1 || !repo.hasWM {
		t.Fatalf("unexpected rollup state: rollups=%d hasWM=%v", repo.rollups, repo.hasWM)
	}
	w.PruneOnce(context.Background())
	// Default 24h raw retention skips full-partition DELETE; daily DROP TABLE handles it in O(1).
	if repo.prunedRaw != 0 || repo.prunedMin != 1 {
		t.Fatalf("unexpected prune state: raw=%d min=%d", repo.prunedRaw, repo.prunedMin)
	}
	wShort := NewWorker(repo, cipher, Config{
		RawRetention: 6 * time.Hour,
		Now:          func() time.Time { return now },
	})
	wShort.PruneOnce(context.Background())
	if repo.prunedRaw != 1 {
		t.Fatalf("expected short raw retention (6h) to run PruneOldMetrics, got %d", repo.prunedRaw)
	}
	w.CleanupAuthOnce(context.Background())
	if repo.cleanedAuth != 1 {
		t.Fatalf("expected auth cleanup count 1, got %d", repo.cleanedAuth)
	}
	w.PollBMCOnce(context.Background())
	if len(repo.powerUpdated[mid]) == 0 || len(repo.snsUpdated[mid]) == 0 {
		t.Fatalf("expected BMC power & sensors snapshots persisted")
	}
	var snap bmc.SensorsSnapshot
	if err := json.Unmarshal(repo.snsUpdated[mid], &snap); err != nil {
		t.Fatalf("expected SensorsSnapshot JSON object, got %q: %v", repo.snsUpdated[mid], err)
	}
	if len(snap.Items) != 1 || snap.Items[0].Name != "Total" {
		t.Fatalf("unexpected SensorsSnapshot items: %+v", snap)
	}
}

type memHourlyMaintRepo struct {
	memMaintRepo
	watermarks    map[string]time.Time
	hourlyRollups int
}

func (m *memHourlyMaintRepo) GetTelemetryWatermark(_ context.Context, name string) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.watermarks[name]
	return t, ok, nil
}

func (m *memHourlyMaintRepo) UpsertTelemetryWatermark(_ context.Context, name string, t time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.watermarks[name] = t
	return nil
}

func (m *memHourlyMaintRepo) RollupMetricHours(context.Context, time.Time, time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hourlyRollups++
	return nil
}

func TestWorkerHourlyRollupRunsOncePerCompletedHour(t *testing.T) {
	repo := &memHourlyMaintRepo{
		watermarks: make(map[string]time.Time),
	}
	now := time.Date(2026, 12, 24, 15, 5, 0, 0, time.UTC)
	w := NewWorker(repo, nil, Config{
		Now: func() time.Time { return now },
	})

	// First run at 15:05 catches up completed hours 13:00..15:00 once.
	w.RollupOnce(context.Background())
	if repo.hourlyRollups != 1 {
		t.Fatalf("expected hourlyRollups=1 at 15:05, got %d", repo.hourlyRollups)
	}

	// Subsequent ticks inside the same hour must NOT rewrite metric_hours.
	now = time.Date(2026, 12, 24, 15, 6, 0, 0, time.UTC)
	w.RollupOnce(context.Background())
	now = time.Date(2026, 12, 24, 15, 59, 0, 0, time.UTC)
	w.RollupOnce(context.Background())
	if repo.hourlyRollups != 1 {
		t.Fatalf("expected hourlyRollups to remain 1 during 15:xx, got %d", repo.hourlyRollups)
	}

	// After crossing into 16:01, the completed 15:00..16:00 hour rolls up once.
	now = time.Date(2026, 12, 24, 16, 1, 0, 0, time.UTC)
	w.RollupOnce(context.Background())
	if repo.hourlyRollups != 2 {
		t.Fatalf("expected hourlyRollups=2 at 16:01, got %d", repo.hourlyRollups)
	}
}

type combinedBMCCall struct {
	updateSensors bool
	power         []byte
	sensors       []byte
}

type memCombinedBMCRepo struct {
	memMaintRepo
	calls []combinedBMCCall
}

func (m *memCombinedBMCRepo) UpdateMachineBMCSnapshot(_ context.Context, _ uuid.UUID, powerJSON, sensorsJSON []byte, _ time.Time, updateSensors bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, combinedBMCCall{
		updateSensors: updateSensors,
		power:         powerJSON,
		sensors:       sensorsJSON,
	})
	return nil
}

func TestWorkerBMCSensorDeltaSuppression(t *testing.T) {
	var mu sync.Mutex
	watts := 310.0
	tempC := 50.0
	fanRPM := 3000.0

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		pw, tc, fr := watts, tempC, fanRPM
		mu.Unlock()
		switch r.URL.Path {
		case "/redfish/v1/Chassis":
			_ = json.NewEncoder(w).Encode(map[string]any{"Members": []map[string]string{{"@odata.id": "/redfish/v1/Chassis/1"}}})
		case "/redfish/v1/Chassis/1/Power":
			_ = json.NewEncoder(w).Encode(map[string]any{"PowerControl": []map[string]any{{"Name": "Total", "PowerConsumedWatts": pw}}})
		case "/redfish/v1/Chassis/1/Thermal":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Temperatures": []map[string]any{{"Name": "CPU1 Temp", "ReadingCelsius": tc}},
				"Fans":         []map[string]any{{"Name": "FAN1", "Reading": fr, "ReadingUnits": "RPM"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	keyHex, _ := vault.GenerateMasterKeyHex()
	cipher, _ := vault.NewCipher(keyHex)
	mid := uuid.New()
	encSecret, _ := cipher.Encrypt("bmc-pass", vault.MachineSecretAAD(mid, "bmc"))
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	bmcCfg, _ := json.Marshal(map[string]any{"provider": "redfish", "url": srv.URL, "username": "admin", "ca_pem": caPEM})

	repo := &memCombinedBMCRepo{
		memMaintRepo: memMaintRepo{
			bmcMachines:  []BMCMachine{{ID: mid, Name: "rig-delta", BMCConfig: bmcCfg, BMCSecretEnc: &encSecret}},
			powerUpdated: make(map[uuid.UUID][]byte),
			snsUpdated:   make(map[uuid.UUID][]byte),
		},
	}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	w := NewWorker(repo, cipher, Config{
		TLSCache: bmc.NewTLSClientCache(4),
		Now:      func() time.Time { return now },
	})

	// 1. Initial poll writes both power & sensors in one UPDATE.
	w.PollBMCOnce(context.Background())
	if len(repo.calls) != 1 || !repo.calls[0].updateSensors || len(repo.calls[0].sensors) == 0 {
		t.Fatalf("expected 1 initial combined write with sensors, got %+v", repo.calls)
	}

	// 2. Noise-only change (temp +0.2C, fan +10 RPM) is suppressed -> 0 extra writes.
	now = now.Add(2 * time.Minute)
	mu.Lock()
	tempC = 50.2
	fanRPM = 3010.0
	mu.Unlock()
	w.PollBMCOnce(context.Background())
	if len(repo.calls) != 1 {
		t.Fatalf("expected noise-only poll to skip DB write, got %d calls", len(repo.calls))
	}

	// 3. Power-only change writes power without rewriting TOASTed sensors JSONB.
	now = now.Add(2 * time.Minute)
	mu.Lock()
	watts = 325.0
	mu.Unlock()
	w.PollBMCOnce(context.Background())
	if len(repo.calls) != 2 || repo.calls[1].updateSensors || len(repo.calls[1].sensors) != 0 {
		t.Fatalf("expected power-only write with updateSensors=false, got %+v", repo.calls)
	}

	// 4. Meaningful sensor delta (temp +2C) updates sensors.
	now = now.Add(2 * time.Minute)
	mu.Lock()
	tempC = 52.0
	mu.Unlock()
	w.PollBMCOnce(context.Background())
	if len(repo.calls) != 3 || !repo.calls[2].updateSensors || len(repo.calls[2].sensors) == 0 {
		t.Fatalf("expected sensor-delta write with updateSensors=true, got %+v", repo.calls)
	}

	// 5. After 15m without changes, heartbeat refresh writes both.
	now = now.Add(15 * time.Minute)
	w.PollBMCOnce(context.Background())
	if len(repo.calls) != 4 || !repo.calls[3].updateSensors {
		t.Fatalf("expected 15m heartbeat refresh with updateSensors=true, got %+v", repo.calls)
	}
}
