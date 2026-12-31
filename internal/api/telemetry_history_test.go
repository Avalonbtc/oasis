package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/internal/vault"
)

type multiCoinHistFleetRepo struct {
	stubFleetRepo
	fleet.HiveRepository
	machines []fleet.MachineWithStatusRecord
}

func (r *multiCoinHistFleetRepo) ListMachinesWithStatus(_ context.Context) ([]fleet.MachineWithStatusRecord, error) {
	return r.machines, nil
}

type stubTelemetryReader struct {
	history map[string][]json.RawMessage
}

func (s *stubTelemetryReader) ListAuditEvents(_ context.Context, _, _ int) ([]domain.AuditEvent, error) {
	return nil, nil
}
func (s *stubTelemetryReader) ListMachineEvents(_ context.Context, _ string, _ bool, _ int) ([]map[string]any, error) {
	return nil, nil
}
func (s *stubTelemetryReader) DismissMessage(_ context.Context, _, _ string) error { return nil }
func (s *stubTelemetryReader) ClearMessages(_ context.Context, _ string) error     { return nil }
func (s *stubTelemetryReader) GetBIOSSnapshot(_ context.Context, _ string) (json.RawMessage, error) {
	return nil, nil
}
func (s *stubTelemetryReader) ListHistory(_ context.Context, machineID, _ string, _, _ time.Time, _ int) ([]json.RawMessage, error) {
	return s.history[machineID], nil
}

func TestFleetHistoryMultiCoinAggregation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 15, 0, 0, 0, time.UTC)

	authRepo := newTestAuthRepo()
	authSvc, err := auth.NewService(authRepo, auth.Config{
		JWTSecret: []byte("01234567890123456789012345678901"),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	if _, err := authSvc.CreateAdmin(ctx, "admin", "AdminPass123!"); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}

	cipher, err := vault.NewCipher("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatalf("vault.NewCipher: %v", err)
	}
	cpuID := uuid.New()
	gpuID := uuid.New()
	fleetRepo := &multiCoinHistFleetRepo{
		machines: []fleet.MachineWithStatusRecord{
			{
				ID:     cpuID,
				Name:   "cpu-01",
				Online: true,
				Mining: []byte(`[{"instance":"xmr","phase":"running","stats":{"coin":"XMR","algorithm":"rx/0","hashrate_hs":66000}}]`),
			},
			{
				ID:       gpuID,
				Name:     "gpu-01",
				Online:   true,
				Hardware: []byte(`{"gpus":[{"id":"0","model":"RTX 4090"}]}`),
				Mining:   []byte(`[{"instance":"prl","phase":"running","stats":{"coin":"PRL","algorithm":"pyrinhash","hashrate_hs":1420000000}}]`),
			},
		},
	}
	fleetSvc := fleet.NewService(fleetRepo, cipher, nil, nil)

	t1 := now.Add(-2 * time.Hour).Format(time.RFC3339)
	t2 := now.Add(-1 * time.Hour).Format(time.RFC3339)
	telReader := &stubTelemetryReader{
		history: map[string][]json.RawMessage{
			cpuID.String(): {
				json.RawMessage(`{"observed_at":"` + t1 + `","data":[{"instance":"xmr","stats":{"coin":"XMR","algorithm":"rx/0","hashrate_hs":60000}}]}`),
				json.RawMessage(`{"observed_at":"` + t2 + `","data":[{"instance":"xmr","stats":{"coin":"XMR","algorithm":"rx/0","hashrate_hs":64000}}]}`),
			},
			gpuID.String(): {
				json.RawMessage(`{"observed_at":"` + t1 + `","data":[{"instance":"prl","stats":{"coin":"PRL","algorithm":"pyrinhash","hashrate_hs":1400000000}}]}`),
				json.RawMessage(`{"observed_at":"` + t2 + `","data":[{"instance":"prl","stats":{"coin":"PRL","algorithm":"pyrinhash","hashrate_hs":1410000000}}]}`),
			},
		},
	}

	handler, _ := NewServer(
		ServerConfig{Version: "2.0.0", InsecureCookie: true, Now: func() time.Time { return now }},
		Dependencies{Auth: authSvc, Fleet: fleetSvc, Telemetry: telReader},
		nil,
	)

	// Login to get bearer token.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/device/login", nil)
	loginReq.Body = http.NoBody
	_ = loginReq
	loginRes, err := authSvc.DeviceLogin(ctx, "127.0.0.1", "admin", "AdminPass123!", "Test", domain.DevicePlatform("ios"))
	if err != nil {
		t.Fatalf("DeviceLogin: %v", err)
	}

	// Request PRL explicitly — must NOT mix XMR KH/s into GH/s.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry/history?coin=PRL&hours=24", nil)
	req.Header.Set("Authorization", "Bearer "+loginRes.AccessToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body fleetHistoryBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.Coin != "PRL" {
		t.Fatalf("expected coin=PRL, got %q", body.Coin)
	}
	if len(body.Coins) != 2 {
		t.Fatalf("expected 2 coins discovered, got %+v", body.Coins)
	}
	if body.MinHS != 1400000000 {
		t.Fatalf("expected min_hs=1400000000 (isolated PRL), got %v", body.MinHS)
	}
	if body.CurrentHS != 1420000000 {
		t.Fatalf("expected current_hs=1420000000, got %v", body.CurrentHS)
	}
	if len(body.Points) != 3 {
		t.Fatalf("expected 3 points (t1, t2, live), got %d", len(body.Points))
	}
}

func TestFleetHistoryLegacyBlocksWithoutCoin(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC)

	authRepo := newTestAuthRepo()
	authSvc, err := auth.NewService(authRepo, auth.Config{
		JWTSecret: []byte("01234567890123456789012345678901"),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	if _, err := authSvc.CreateAdmin(ctx, "admin", "AdminPass123!"); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}
	cipher, err := vault.NewCipher("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatalf("vault.NewCipher: %v", err)
	}

	m1 := uuid.New()
	m2 := uuid.New()
	fleetRepo := &multiCoinHistFleetRepo{
		machines: []fleet.MachineWithStatusRecord{
			{
				ID:     m1,
				Name:   "7702-01",
				Online: true,
				// Exact shape reported by live xmrig agents: algorithm rx/0, no stats.coin.
				Mining: []byte(`[{"instance":"cpu-1","phase":"running","configured_coin":"XMR","stats":{"algorithm":"rx/0","hashrate_hs":66500}}]`),
			},
			{
				ID:     m2,
				Name:   "7702-02",
				Online: true,
				Mining: []byte(`[{"instance":"cpu-1","phase":"running","stats":{"algorithm":"rx/0","hashrate_hs":71600}}]`),
			},
		},
	}
	fleetSvc := fleet.NewService(fleetRepo, cipher, nil, nil)

	// Staggered historical block samples stripped of configured_coin & stats.coin.
	t1a := now.Add(-60 * time.Minute).Format(time.RFC3339)
	t1b := now.Add(-58 * time.Minute).Format(time.RFC3339)
	t2a := now.Add(-30 * time.Minute).Format(time.RFC3339)
	t2b := now.Add(-29 * time.Minute).Format(time.RFC3339)
	telReader := &stubTelemetryReader{
		history: map[string][]json.RawMessage{
			m1.String(): {
				json.RawMessage(`{"observed_at":"` + t1a + `","data":[{"instance":"cpu-1","phase":"running","stats":{"algorithm":"rx/0","hashrate_hs":66000}}]}`),
				json.RawMessage(`{"observed_at":"` + t2a + `","data":[{"instance":"cpu-1","phase":"running","stats":{"algorithm":"rx/0","hashrate_hs":66400}}]}`),
			},
			m2.String(): {
				json.RawMessage(`{"observed_at":"` + t1b + `","data":[{"instance":"cpu-1","phase":"running","stats":{"algorithm":"rx/0","hashrate_hs":71000}}]}`),
				json.RawMessage(`{"observed_at":"` + t2b + `","data":[{"instance":"cpu-1","phase":"running","stats":{"algorithm":"rx/0","hashrate_hs":71500}}]}`),
			},
		},
	}

	handler, _ := NewServer(
		ServerConfig{Version: "2.0.0", InsecureCookie: true, Now: func() time.Time { return now }},
		Dependencies{Auth: authSvc, Fleet: fleetSvc, Telemetry: telReader},
		nil,
	)
	loginRes, err := authSvc.DeviceLogin(ctx, "127.0.0.1", "admin", "AdminPass123!", "Test", domain.DevicePlatform("ios"))
	if err != nil {
		t.Fatalf("DeviceLogin: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry/history?coin=XMR&hours=24", nil)
	req.Header.Set("Authorization", "Bearer "+loginRes.AccessToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body fleetHistoryBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.Coin != "XMR" {
		t.Fatalf("expected coin=XMR, got %q", body.Coin)
	}
	if len(body.Points) < 3 {
		t.Fatalf("expected >= 3 points from legacy rx/0 blocks, got %d (%+v)", len(body.Points), body.Points)
	}
	if body.AvgHS <= 0 || body.CurrentHS <= 0 {
		t.Fatalf("expected positive avg/current hs, got avg=%v current=%v", body.AvgHS, body.CurrentHS)
	}
	// Staggered t1a/t1b inside same 15m bucket must sum both machines (~137k).
	if body.Points[0].HS != 137000 || body.Points[0].Rigs != 2 {
		t.Fatalf("expected first bucket 137000 H/s with 2 rigs, got %+v", body.Points[0])
	}
}
