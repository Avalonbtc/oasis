package api

import (
	"bytes"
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
	"github.com/oasis-ops/oasis/internal/store/db"
	"github.com/oasis-ops/oasis/internal/vault"
)

type rbacFleetRepo struct {
	stubFleetRepo
	fleet.HiveRepository
	farms []db.Farm
}

func (r *rbacFleetRepo) ListFarms(_ context.Context) ([]db.Farm, error) {
	out := make([]db.Farm, len(r.farms))
	copy(out, r.farms)
	return out, nil
}

func (r *rbacFleetRepo) CreateFarm(_ context.Context, id uuid.UUID, name, hash, tz string, price float64, currency string, now time.Time) (db.Farm, error) {
	f := db.Farm{
		ID:                  id,
		Name:                name,
		FarmHash:            hash,
		Timezone:            tz,
		ElectricityPriceKwh: price,
		Currency:            currency,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	r.farms = append(r.farms, f)
	return f, nil
}

func TestViewerRoleReadOnlyEnforcement(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)

	authRepo := newTestAuthRepo()
	authSvc, err := auth.NewService(authRepo, auth.Config{
		JWTSecret: []byte("01234567890123456789012345678901"),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}

	cipher, err := vault.NewCipher("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	if err != nil {
		t.Fatalf("vault.NewCipher: %v", err)
	}
	fleetRepo := &rbacFleetRepo{}
	fleetSvc := fleet.NewService(fleetRepo, cipher, nil, nil)
	if _, err := fleetSvc.CreateFarm(ctx, "admin", fleet.CreateFarmInput{Name: "Prod Farm"}); err != nil {
		t.Fatalf("CreateFarm: %v", err)
	}

	if _, err := authSvc.CreateAdmin(ctx, "admin", "AdminPass123!"); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}
	viewer, err := authSvc.CreateViewer(ctx, "reviewer", "ViewerPass123!")
	if err != nil {
		t.Fatalf("CreateViewer: %v", err)
	}
	if viewer.Role != domain.RoleViewer {
		t.Fatalf("expected viewer role, got %q", viewer.Role)
	}

	handler, _ := NewServer(
		ServerConfig{Version: "2.0.0", InsecureCookie: true, Now: func() time.Time { return now }},
		Dependencies{Auth: authSvc, Fleet: fleetSvc},
		nil,
	)

	doReq := func(method, path, bearer string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("marshal body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Device login as viewer.
	loginRec := doReq(http.MethodPost, "/api/v1/auth/device/login", "", map[string]any{
		"username":    "reviewer",
		"password":    "ViewerPass123!",
		"device_name": "Review iPhone",
		"platform":    "ios",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("viewer device login status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var loginBody struct {
		User struct {
			Role string `json:"role"`
		} `json:"user"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginBody); err != nil {
		t.Fatalf("unmarshal login: %v", err)
	}
	if loginBody.User.Role != "viewer" {
		t.Fatalf("expected user.role=viewer, got %q", loginBody.User.Role)
	}
	tok := loginBody.AccessToken

	// /auth/me reports viewer role.
	meRec := doReq(http.MethodGet, "/api/v1/auth/me", tok, nil)
	if meRec.Code != http.StatusOK {
		t.Fatalf("/auth/me status=%d body=%s", meRec.Code, meRec.Body.String())
	}
	var meBody struct {
		Role string `json:"role"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("unmarshal me: %v", err)
	}
	if meBody.Role != "viewer" {
		t.Fatalf("expected me.role=viewer, got %q", meBody.Role)
	}

	// Viewer CAN read farms, but farm_hash MUST be masked.
	farmsRec := doReq(http.MethodGet, "/api/v1/farms", tok, nil)
	if farmsRec.Code != http.StatusOK {
		t.Fatalf("viewer GET /farms status=%d body=%s", farmsRec.Code, farmsRec.Body.String())
	}
	var farmsBody struct {
		Farms []fleet.FarmView `json:"farms"`
	}
	if err := json.Unmarshal(farmsRec.Body.Bytes(), &farmsBody); err != nil {
		t.Fatalf("unmarshal farms: %v", err)
	}
	if len(farmsBody.Farms) != 1 || farmsBody.Farms[0].FarmHash != "" {
		t.Fatalf("expected farm_hash masked for viewer, got %+v", farmsBody.Farms)
	}

	// Viewer GET /api/v1/bootstrap must also mask farm_hash.
	bootRec := doReq(http.MethodGet, "/api/v1/bootstrap", tok, nil)
	if bootRec.Code != http.StatusOK {
		t.Fatalf("viewer GET /bootstrap status=%d body=%s", bootRec.Code, bootRec.Body.String())
	}
	var bootBody struct {
		Farms []fleet.FarmView `json:"farms"`
	}
	if err := json.Unmarshal(bootRec.Body.Bytes(), &bootBody); err != nil {
		t.Fatalf("unmarshal bootstrap: %v", err)
	}
	if len(bootBody.Farms) != 1 || bootBody.Farms[0].FarmHash != "" {
		t.Fatalf("expected bootstrap farm_hash masked for viewer, got %+v", bootBody.Farms)
	}

	// Viewer CAN read machines.
	if rec := doReq(http.MethodGet, "/api/v1/machines", tok, nil); rec.Code != http.StatusOK {
		t.Fatalf("viewer GET /machines status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Viewer is BLOCKED (403) from all mutations, tokens, MCP, and terminals.
	machineID := uuid.NewString()
	blocked := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/jobs", map[string]any{"kind": "command"}},
		{http.MethodPut, "/api/v1/machines/" + machineID + "/oc", map[string]any{"profile": map[string]any{}}},
		{http.MethodPut, "/api/v1/machines/" + machineID + "/autofan", map[string]any{"enabled": true}},
		{http.MethodPost, "/api/v1/farms", map[string]any{"name": "Evil"}},
		{http.MethodPost, "/api/v1/flight-sheets", map[string]any{"name": "Evil"}},
		{http.MethodPost, "/api/v1/wallets", map[string]any{"name": "Evil"}},
		{http.MethodPost, "/api/v1/schedules", map[string]any{"name": "Evil"}},
		{http.MethodPut, "/api/v1/alerts/rules", map[string]any{"enabled": false}},
		{http.MethodPost, "/api/v1/alerts/test", map[string]any{}},
		{http.MethodGet, "/api/v1/tokens", nil},
		{http.MethodPost, "/api/v1/tokens", map[string]any{"name": "evil"}},
		{http.MethodPost, "/mcp", map[string]any{}},
		{http.MethodGet, "/api/v1/machines/" + machineID + "/terminal", nil},
	}
	for _, tc := range blocked {
		rec := doReq(tc.method, tc.path, tok, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for viewer %s %s, got %d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Viewer CAN update its own push token, refresh, and logout.
	if rec := doReq(http.MethodPut, "/api/v1/auth/devices/current/push-token", tok, map[string]any{
		"platform":   "ios",
		"push_token": "apns-review-token",
	}); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("viewer push-token status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/v1/auth/device/refresh", tok, map[string]any{
		"refresh_token": loginBody.RefreshToken,
	}); rec.Code != http.StatusOK {
		t.Fatalf("viewer device refresh status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/v1/auth/device/logout", tok, nil); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("viewer device logout status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Admin still sees farm_hash and passes guarded endpoints.
	adminLogin := doReq(http.MethodPost, "/api/v1/auth/device/login", "", map[string]any{
		"username":    "admin",
		"password":    "AdminPass123!",
		"device_name": "Admin Mac",
		"platform":    "ios",
	})
	if adminLogin.Code != http.StatusOK {
		t.Fatalf("admin device login status=%d", adminLogin.Code)
	}
	var adminBody struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(adminLogin.Body.Bytes(), &adminBody)
	adminFarms := doReq(http.MethodGet, "/api/v1/farms", adminBody.AccessToken, nil)
	var adminFarmsBody struct {
		Farms []fleet.FarmView `json:"farms"`
	}
	_ = json.Unmarshal(adminFarms.Body.Bytes(), &adminFarmsBody)
	if len(adminFarmsBody.Farms) != 1 || adminFarmsBody.Farms[0].FarmHash == "" {
		t.Fatalf("expected admin to receive farm_hash, got %+v", adminFarmsBody.Farms)
	}
}
