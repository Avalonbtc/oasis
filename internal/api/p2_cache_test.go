package api

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/internal/stream"
)

type stubFleetRepo struct {
	mu        sync.Mutex
	listCalls int
	listDelay time.Duration
	items     []fleet.MachineWithStatusRecord
}

func (s *stubFleetRepo) CreateMachine(_ context.Context, m fleet.MachineRecord, _ time.Time) (fleet.MachineRecord, error) {
	return m, nil
}
func (s *stubFleetRepo) GetMachineByID(_ context.Context, _ uuid.UUID) (fleet.MachineRecord, error) {
	return fleet.MachineRecord{}, fleet.ErrNotFound
}
func (s *stubFleetRepo) ListMachinesWithStatus(_ context.Context) ([]fleet.MachineWithStatusRecord, error) {
	s.mu.Lock()
	s.listCalls++
	delay := s.listDelay
	items := s.items
	s.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	return items, nil
}
func (s *stubFleetRepo) GetMachineWithStatus(_ context.Context, id uuid.UUID) (fleet.MachineWithStatusRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.items {
		if it.ID == id {
			return it, nil
		}
	}
	return fleet.MachineWithStatusRecord{}, fleet.ErrNotFound
}
func (s *stubFleetRepo) UpdateMachine(_ context.Context, m fleet.MachineRecord) (fleet.MachineRecord, error) {
	return m, nil
}
func (s *stubFleetRepo) UpdateMachineAgentToken(_ context.Context, _ uuid.UUID, _ string) (int64, error) {
	return 1, nil
}
func (s *stubFleetRepo) HasActiveJobTargets(_ context.Context, _ uuid.UUID) (bool, error) {
	return false, nil
}
func (s *stubFleetRepo) SoftDeleteMachine(_ context.Context, _ uuid.UUID, _ time.Time) (int64, error) {
	return 1, nil
}
func (s *stubFleetRepo) InsertAuditEvent(_ context.Context, _, _, _ string, _ map[string]any) error {
	return nil
}

func TestTelemetrySnapshotCacheETagAndGzip(t *testing.T) {
	authRepo := newTestAuthRepo()
	authSvc, err := auth.NewService(authRepo, auth.Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.CreateAdmin(context.Background(), "admin", "password-12345"); err != nil {
		t.Fatal(err)
	}

	fleetRepo := &stubFleetRepo{
		items: []fleet.MachineWithStatusRecord{{
			ID:          uuid.New(),
			Name:        "rig-cache-1",
			Host:        "10.0.0.1",
			Port:        22,
			Username:    "root",
			Online:      true,
			SensorCount: 4,
		}},
	}
	fleetSvc := fleet.NewService(fleetRepo, nil, nil, nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, _ := NewServer(ServerConfig{Version: "2.0.0"}, Dependencies{
		Auth:   authSvc,
		Fleet:  fleetSvc,
		Stream: stream.NewHub(),
	}, logger)

	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "password-12345",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}

	// First request builds snapshot and returns pre-gzipped JSON + ETag.
	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil)
	req1.Header.Set("Accept-Encoding", "gzip")
	req1.AddCookie(sessionCookie)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("telemetry 1 status = %d, body = %s", rec1.Code, rec1.Body.String())
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" || rec1.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected ETag and gzip encoding, got ETag=%q Content-Encoding=%q", etag, rec1.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec1.Body)
	if err != nil {
		t.Fatalf("invalid gzip payload: %v", err)
	}
	plain, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || !strings.Contains(string(plain), `"rig-cache-1"`) {
		t.Fatalf("unexpected decompressed telemetry payload: %q err=%v", string(plain), err)
	}

	// Conditional request with matching ETag returns 304 Not Modified without hitting DB.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil)
	req2.Header.Set("If-None-Match", etag)
	req2.AddCookie(sessionCookie)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec2.Code)
	}

	// Third plain request within TTL hits cached rawJSON without hitting DB.
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil)
	req3.AddCookie(sessionCookie)
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || !strings.Contains(rec3.Body.String(), `"rig-cache-1"`) {
		t.Fatalf("expected cached plain response, got %d %s", rec3.Code, rec3.Body.String())
	}

	fleetRepo.mu.Lock()
	calls := fleetRepo.listCalls
	fleetRepo.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected exactly 1 backend ListMachinesWithStatus call across 3 requests, got %d", calls)
	}
}

func TestTelemetrySnapshotCacheSingleflightAndEpochInvalidation(t *testing.T) {
	authRepo := newTestAuthRepo()
	authSvc, err := auth.NewService(authRepo, auth.Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.CreateAdmin(context.Background(), "admin", "password-12345"); err != nil {
		t.Fatal(err)
	}

	fleetRepo := &stubFleetRepo{
		listDelay: 30 * time.Millisecond,
		items: []fleet.MachineWithStatusRecord{{
			ID:     uuid.New(),
			Name:   "rig-sf-1",
			Host:   "10.0.0.2",
			Port:   22,
			Online: true,
		}},
	}
	epoch := &CacheEpoch{}
	fleetSvc := fleet.NewService(fleetRepo, nil, nil, nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, _ := NewServer(ServerConfig{Version: "2.0.0"}, Dependencies{
		Auth:                authSvc,
		Fleet:               fleetSvc,
		Stream:              stream.NewHub(),
		TelemetryCacheEpoch: epoch,
	}, logger)

	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "password-12345",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d", loginRec.Code)
	}
	var sessionCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}

	const n = 16
	var wg sync.WaitGroup
	wg.Add(n)
	codes := make([]int, n)
	for i := 0; i < n; i++ {
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil)
			req.AddCookie(sessionCookie)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			codes[idx] = rec.Code
		}(i)
	}
	wg.Wait()
	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("request %d failed with %d", i, code)
		}
	}
	fleetRepo.mu.Lock()
	calls := fleetRepo.listCalls
	fleetRepo.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected singleflight to coalesce %d requests into 1 DB call, got %d", n, calls)
	}

	// Bumping shared CacheEpoch invalidates snapshot immediately even inside TTL.
	epoch.Bump()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/telemetry", nil)
	req.AddCookie(sessionCookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("post-bump request failed with %d", rec.Code)
	}
	fleetRepo.mu.Lock()
	calls = fleetRepo.listCalls
	fleetRepo.mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected 2 DB calls after epoch bump, got %d", calls)
	}
}

func TestMachineSummaryOmitsSensorsWhileBMCKeepsThem(t *testing.T) {
	authRepo := newTestAuthRepo()
	authSvc, err := auth.NewService(authRepo, auth.Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.CreateAdmin(context.Background(), "admin", "password-12345"); err != nil {
		t.Fatal(err)
	}

	mid := uuid.New()
	fleetRepo := &stubFleetRepo{
		items: []fleet.MachineWithStatusRecord{{
			ID:          mid,
			Name:        "rig-bmc-summary",
			Host:        "10.0.0.3",
			Port:        22,
			Username:    "root",
			Online:      true,
			SensorCount: 2,
			Sensors:     []byte(`{"items":[{"name":"CPU1","value":55},{"name":"FAN1","value":3000}]}`),
		}},
	}
	fleetSvc := fleet.NewService(fleetRepo, nil, nil, nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, _ := NewServer(ServerConfig{Version: "2.0.0"}, Dependencies{
		Auth:   authSvc,
		Fleet:  fleetSvc,
		Stream: stream.NewHub(),
	}, logger)

	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "password-12345",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}

	// Summary endpoint omits sensors blob while preserving sensor_count.
	sumRec := doJSON(t, h, http.MethodGet, "/api/v1/machines/"+mid.String(), nil, nil, []*http.Cookie{sessionCookie})
	if sumRec.Code != http.StatusOK {
		t.Fatalf("get machine failed: %d %s", sumRec.Code, sumRec.Body.String())
	}
	if strings.Contains(sumRec.Body.String(), `"sensors":`) || !strings.Contains(sumRec.Body.String(), `"sensor_count":2`) {
		t.Fatalf("expected sensor_count=2 and no sensors blob, got %s", sumRec.Body.String())
	}

	// BMC sensors endpoint still returns full sensor items.
	bmcRec := doJSON(t, h, http.MethodGet, "/api/v1/machines/"+mid.String()+"/bmc/sensors", nil, nil, []*http.Cookie{sessionCookie})
	if bmcRec.Code != http.StatusOK {
		t.Fatalf("get bmc sensors failed: %d %s", bmcRec.Code, bmcRec.Body.String())
	}
	if !strings.Contains(bmcRec.Body.String(), `"CPU1"`) || !strings.Contains(bmcRec.Body.String(), `"FAN1"`) {
		t.Fatalf("expected full sensor items from /bmc/sensors, got %s", bmcRec.Body.String())
	}
}

func TestOverlayLiveTelemetryMarksUnconnectedOfflineAfterStartupGrace(t *testing.T) {
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	curNow := now
	hub := agenthub.New(nil, agenthub.Config{
		StartupGracePeriod: 15 * time.Second,
		Now:                func() time.Time { return curNow },
	})
	s := &server{
		hub: hub,
		now: func() time.Time { return curNow },
	}
	hb := now.Add(-1 * time.Minute)
	id := uuid.New()
	items := []fleet.MachineView{{
		ID: id.String(),
		Status: fleet.MachineStatusView{
			Online:          true,
			LastHeartbeatAt: &hb,
		},
	}}

	// Within startup grace: leave DB status untouched so reconnecting agents aren't flashed offline.
	s.overlayLiveTelemetry(items)
	if !items[0].Status.Online {
		t.Fatal("expected machine to stay online during startup grace window")
	}

	// After startup grace: unconnected DB-online machine MUST be reported offline.
	curNow = now.Add(20 * time.Second)
	s.overlayLiveTelemetry(items)
	if items[0].Status.Online {
		t.Fatal("expected unconnected machine to be flipped offline after startup grace")
	}
	if items[0].Status.OfflineReason != string(domain.OfflineReasonHeartbeatTimeout) {
		t.Fatalf("unexpected offline_reason: %q", items[0].Status.OfflineReason)
	}
	if items[0].Status.OfflineSince == nil || !items[0].Status.OfflineSince.Equal(hb) {
		t.Fatalf("expected offline_since=%v, got %v", hb, items[0].Status.OfflineSince)
	}
}
