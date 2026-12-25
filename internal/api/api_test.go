package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/stream"
)

// testAuthRepo is a lightweight in-memory auth.Repository for end-to-end HTTP tests.
type testAuthRepo struct {
	mu             sync.Mutex
	users          map[uuid.UUID]auth.UserRecord
	usersByName    map[string]uuid.UUID
	loginLimits    map[string]auth.LoginLimitRecord
	webSessions    map[string]auth.WebSessionRecord
	deviceSessions map[uuid.UUID]auth.DeviceSessionRecord
	pushTokens     map[uuid.UUID]domain.PushToken
	apiTokens      map[uuid.UUID]auth.APITokenRecord
}

func newTestAuthRepo() *testAuthRepo {
	return &testAuthRepo{
		users:          make(map[uuid.UUID]auth.UserRecord),
		usersByName:    make(map[string]uuid.UUID),
		loginLimits:    make(map[string]auth.LoginLimitRecord),
		webSessions:    make(map[string]auth.WebSessionRecord),
		deviceSessions: make(map[uuid.UUID]auth.DeviceSessionRecord),
		pushTokens:     make(map[uuid.UUID]domain.PushToken),
		apiTokens:      make(map[uuid.UUID]auth.APITokenRecord),
	}
}

func (m *testAuthRepo) CreateUser(_ context.Context, id uuid.UUID, username, passwordHash string, role domain.UserRole) (auth.UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := auth.UserRecord{ID: id, Username: username, PasswordHash: passwordHash, Role: role.Normalize(), CreatedAt: time.Now().UTC()}
	m.users[id] = rec
	m.usersByName[strings.ToLower(username)] = id
	return rec, nil
}
func (m *testAuthRepo) DeleteUserByUsername(_ context.Context, username string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	lower := strings.ToLower(username)
	id, ok := m.usersByName[lower]
	if !ok {
		return 0, nil
	}
	delete(m.usersByName, lower)
	delete(m.users, id)
	return 1, nil
}
func (m *testAuthRepo) GetUserByUsername(_ context.Context, username string) (auth.UserRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.usersByName[strings.ToLower(username)]
	if !ok {
		return auth.UserRecord{}, auth.ErrRecordNotFound
	}
	return m.users[id], nil
}
func (m *testAuthRepo) GetLoginLimit(_ context.Context, bucket string) (auth.LoginLimitRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.loginLimits[bucket]
	if !ok {
		return auth.LoginLimitRecord{}, auth.ErrRecordNotFound
	}
	return rec, nil
}
func (m *testAuthRepo) UpsertLoginLimit(_ context.Context, bucket string, attempts int, windowStart time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loginLimits[bucket] = auth.LoginLimitRecord{Bucket: bucket, Attempts: attempts, WindowStart: windowStart}
	return nil
}
func (m *testAuthRepo) ResetLoginLimit(_ context.Context, bucket string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.loginLimits, bucket)
	return nil
}
func (m *testAuthRepo) CreateWebSession(_ context.Context, tokenHash string, userID uuid.UUID, csrfToken string, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	m.webSessions[tokenHash] = auth.WebSessionRecord{TokenHash: tokenHash, UserID: userID, Username: u.Username, Role: u.Role.Normalize(), CSRFToken: csrfToken, ExpiresAt: expiresAt, CreatedAt: time.Now().UTC()}
	return nil
}
func (m *testAuthRepo) GetWebSessionByHash(_ context.Context, tokenHash string) (auth.WebSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.webSessions[tokenHash]
	if !ok {
		return auth.WebSessionRecord{}, auth.ErrRecordNotFound
	}
	return rec, nil
}
func (m *testAuthRepo) DeleteWebSession(_ context.Context, tokenHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.webSessions, tokenHash)
	return nil
}
func (m *testAuthRepo) CreateDeviceSession(_ context.Context, rec auth.DeviceSessionRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deviceSessions[rec.ID] = rec
	return nil
}
func (m *testAuthRepo) GetDeviceSessionByID(_ context.Context, id uuid.UUID) (auth.DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok {
		return auth.DeviceSessionRecord{}, auth.ErrRecordNotFound
	}
	return rec, nil
}
func (m *testAuthRepo) GetDeviceSessionByRefreshHash(_ context.Context, refreshHash string) (auth.DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.deviceSessions {
		if rec.RefreshTokenHash == refreshHash {
			return rec, nil
		}
	}
	return auth.DeviceSessionRecord{}, auth.ErrRecordNotFound
}
func (m *testAuthRepo) GetDeviceSessionByPrevRefreshHash(_ context.Context, prevRefreshHash string) (auth.DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.deviceSessions {
		if rec.PrevRefreshTokenHash != nil && *rec.PrevRefreshTokenHash == prevRefreshHash {
			return rec, nil
		}
	}
	return auth.DeviceSessionRecord{}, auth.ErrRecordNotFound
}
func (m *testAuthRepo) RotateDeviceSession(_ context.Context, id uuid.UUID, oldHash, newHash string, now, newExpiresAt time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok || rec.RefreshTokenHash != oldHash || rec.RevokedAt != nil || !rec.ExpiresAt.After(now) {
		return 0, nil
	}
	prev := oldHash
	rec.PrevRefreshTokenHash = &prev
	rec.RefreshTokenHash = newHash
	rec.LastSeenAt = now
	rec.ExpiresAt = newExpiresAt
	m.deviceSessions[id] = rec
	return 1, nil
}
func (m *testAuthRepo) ListActiveDeviceSessionsByUser(_ context.Context, userID uuid.UUID) ([]auth.DeviceSessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []auth.DeviceSessionRecord
	for _, rec := range m.deviceSessions {
		if rec.UserID == userID && rec.RevokedAt == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}
func (m *testAuthRepo) RevokeDeviceSession(_ context.Context, id, userID uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok || rec.UserID != userID || rec.RevokedAt != nil {
		return 0, nil
	}
	rec.RevokedAt = &now
	m.deviceSessions[id] = rec
	return 1, nil
}
func (m *testAuthRepo) RevokeDeviceSessionByID(_ context.Context, id uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.deviceSessions[id]
	if !ok || rec.RevokedAt != nil {
		return 0, nil
	}
	rec.RevokedAt = &now
	m.deviceSessions[id] = rec
	return 1, nil
}
func (m *testAuthRepo) UpsertDevicePushToken(_ context.Context, id, deviceSessionID, userID uuid.UUID, platform domain.PushPlatform, pushToken string, apnsSandbox bool, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pushTokens[deviceSessionID] = domain.PushToken{ID: id.String(), DeviceSessionID: deviceSessionID.String(), UserID: userID.String(), Platform: platform, PushToken: pushToken, APNSSandbox: apnsSandbox, Enabled: true, UpdatedAt: now}
	return nil
}
func (m *testAuthRepo) CreateAPIToken(_ context.Context, id, userID uuid.UUID, name, tokenHash string) (auth.APITokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	rec := auth.APITokenRecord{ID: id, UserID: userID, Username: u.Username, Role: u.Role.Normalize(), Name: name, TokenHash: tokenHash, CreatedAt: time.Now().UTC()}
	m.apiTokens[id] = rec
	return rec, nil
}
func (m *testAuthRepo) GetAPITokenByHash(_ context.Context, tokenHash string) (auth.APITokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range m.apiTokens {
		if rec.TokenHash == tokenHash && rec.RevokedAt == nil {
			return rec, nil
		}
	}
	return auth.APITokenRecord{}, auth.ErrRecordNotFound
}
func (m *testAuthRepo) ListAPITokensByUser(_ context.Context, userID uuid.UUID) ([]auth.APITokenRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []auth.APITokenRecord
	for _, rec := range m.apiTokens {
		if rec.UserID == userID && rec.RevokedAt == nil {
			out = append(out, rec)
		}
	}
	return out, nil
}
func (m *testAuthRepo) RevokeAPIToken(_ context.Context, id, userID uuid.UUID, now time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.apiTokens[id]
	if !ok || rec.UserID != userID || rec.RevokedAt != nil {
		return 0, nil
	}
	rec.RevokedAt = &now
	m.apiTokens[id] = rec
	return 1, nil
}
func (m *testAuthRepo) InsertAuditEvent(_ context.Context, _ auth.AuditEventInput) error {
	return nil
}

func newTestServer(t *testing.T) (http.Handler, *auth.Service) {
	t.Helper()
	repo := newTestAuthRepo()
	authSvc, err := auth.NewService(repo, auth.Config{
		JWTSecret: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authSvc.CreateAdmin(context.Background(), "admin", "password-12345"); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler, _ := NewServer(ServerConfig{Version: "2.0.0"}, Dependencies{Auth: authSvc, Stream: stream.NewHub()}, logger)
	return handler, authSvc
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWebAuthAndCSRF(t *testing.T) {
	h, _ := newTestServer(t)

	// Login sets HttpOnly, SameSite=Strict, Secure cookie and X-Oasis-Time.
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "password-12345",
	}, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := time.Parse(time.RFC3339Nano, rec.Header().Get(ServerTimeHeader)); err != nil {
		t.Fatalf("invalid %s header: %q", ServerTimeHeader, rec.Header().Get(ServerTimeHeader))
	}
	setCookie := rec.Header().Get("Set-Cookie")
	if !strings.Contains(setCookie, "HttpOnly") || !strings.Contains(setCookie, "SameSite=Strict") {
		t.Fatalf("unexpected Set-Cookie header: %q", setCookie)
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing session cookie")
	}
	var loginBody struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginBody); err != nil {
		t.Fatal(err)
	}

	// /auth/me works with cookie.
	me := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, nil, []*http.Cookie{sessionCookie})
	if me.Code != http.StatusOK {
		t.Fatalf("me status = %d, body = %s", me.Code, me.Body.String())
	}

	// Logout without CSRF fails with 403.
	badLogout := doJSON(t, h, http.MethodPost, "/api/v1/auth/logout", nil, nil, []*http.Cookie{sessionCookie})
	if badLogout.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF, got %d (%s)", badLogout.Code, badLogout.Body.String())
	}

	// Push token requires device auth (not web cookie).
	pushResp := doJSON(t, h, http.MethodPut, "/api/v1/auth/devices/current/push-token", map[string]any{
		"platform":   "ios",
		"push_token": "abc",
	}, map[string]string{CSRFHeaderName: loginBody.CSRFToken}, []*http.Cookie{sessionCookie})
	if pushResp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for push-token with web cookie, got %d", pushResp.Code)
	}

	// Logout with valid CSRF returns 204 and invalidates session.
	okLogout := doJSON(t, h, http.MethodPost, "/api/v1/auth/logout", nil, map[string]string{CSRFHeaderName: loginBody.CSRFToken}, []*http.Cookie{sessionCookie})
	if okLogout.Code != http.StatusNoContent {
		t.Fatalf("expected 204 logout, got %d (%s)", okLogout.Code, okLogout.Body.String())
	}
	afterMe := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, nil, []*http.Cookie{sessionCookie})
	if afterMe.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", afterMe.Code)
	}
}

func TestDeviceAuthRefreshRevokeAndAPITokens(t *testing.T) {
	h, _ := newTestServer(t)

	// Device login.
	login := doJSON(t, h, http.MethodPost, "/api/v1/auth/device/login", map[string]string{
		"username":    "admin",
		"password":    "password-12345",
		"device_name": "Pixel 9 Pro",
		"platform":    "android",
	}, nil, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("device login = %d (%s)", login.Code, login.Body.String())
	}
	var toks struct {
		DeviceSessionID string `json:"device_session_id"`
		AccessToken     string `json:"access_token"`
		RefreshToken    string `json:"refresh_token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &toks); err != nil {
		t.Fatal(err)
	}

	authHdr := map[string]string{"Authorization": "Bearer " + toks.AccessToken}

	// Register push token -> 204.
	push := doJSON(t, h, http.MethodPut, "/api/v1/auth/devices/current/push-token", map[string]any{
		"platform":   "android",
		"push_token": "fcm-token-xyz",
	}, authHdr, nil)
	if push.Code != http.StatusNoContent {
		t.Fatalf("push-token = %d (%s)", push.Code, push.Body.String())
	}

	// Create API token -> 201.
	tokCreate := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]string{"name": "mcp"}, authHdr, nil)
	if tokCreate.Code != http.StatusCreated {
		t.Fatalf("create token = %d (%s)", tokCreate.Code, tokCreate.Body.String())
	}
	var created struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		TokenValue string `json:"token_value"`
	}
	if err := json.Unmarshal(tokCreate.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// Authenticate with API token.
	meAPI := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, map[string]string{"Authorization": "Bearer " + created.TokenValue}, nil)
	if meAPI.Code != http.StatusOK {
		t.Fatalf("api token auth = %d (%s)", meAPI.Code, meAPI.Body.String())
	}

	// Delete API token -> 204, repeat delete -> 404.
	del1 := doJSON(t, h, http.MethodDelete, "/api/v1/tokens/"+created.Token.ID, nil, authHdr, nil)
	if del1.Code != http.StatusNoContent {
		t.Fatalf("delete token = %d", del1.Code)
	}
	del2 := doJSON(t, h, http.MethodDelete, "/api/v1/tokens/"+created.Token.ID, nil, authHdr, nil)
	if del2.Code != http.StatusNotFound {
		t.Fatalf("repeat delete token = %d, want 404", del2.Code)
	}

	// Refresh rotates token.
	ref := doJSON(t, h, http.MethodPost, "/api/v1/auth/device/refresh", map[string]string{"refresh_token": toks.RefreshToken}, nil, nil)
	if ref.Code != http.StatusOK {
		t.Fatalf("refresh = %d (%s)", ref.Code, ref.Body.String())
	}
	var refToks struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(ref.Body.Bytes(), &refToks); err != nil {
		t.Fatal(err)
	}
	// Replaying old refresh token immediately triggers reuse detection (401) and revokes the session.
	oldRef := doJSON(t, h, http.MethodPost, "/api/v1/auth/device/refresh", map[string]string{"refresh_token": toks.RefreshToken}, nil, nil)
	if oldRef.Code != http.StatusUnauthorized {
		t.Fatalf("old refresh = %d, want 401", oldRef.Code)
	}
	afterReuse := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, map[string]string{"Authorization": "Bearer " + refToks.AccessToken}, nil)
	if afterReuse.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after refresh reuse revocation, got %d", afterReuse.Code)
	}

	// Verify explicit device revocation on a fresh session -> 204 and immediately invalidates active JWT.
	loginRev := doJSON(t, h, http.MethodPost, "/api/v1/auth/device/login", map[string]string{
		"username":    "admin",
		"password":    "password-12345",
		"device_name": "PhoneRev",
		"platform":    "ios",
	}, nil, nil)
	if loginRev.Code != http.StatusOK {
		t.Fatalf("device loginRev = %d (%s)", loginRev.Code, loginRev.Body.String())
	}
	var revToks struct {
		DeviceSessionID string `json:"device_session_id"`
		AccessToken     string `json:"access_token"`
	}
	if err := json.Unmarshal(loginRev.Body.Bytes(), &revToks); err != nil {
		t.Fatal(err)
	}
	rev := doJSON(t, h, http.MethodDelete, "/api/v1/auth/devices/"+revToks.DeviceSessionID, nil, map[string]string{"Authorization": "Bearer " + revToks.AccessToken}, nil)
	if rev.Code != http.StatusNoContent {
		t.Fatalf("revoke device = %d", rev.Code)
	}
	afterRev := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, map[string]string{"Authorization": "Bearer " + revToks.AccessToken}, nil)
	if afterRev.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after device revoke, got %d", afterRev.Code)
	}

	// Device self-logout endpoint revokes the current device session immediately.
	login2 := doJSON(t, h, http.MethodPost, "/api/v1/auth/device/login", map[string]string{
		"username":    "admin",
		"password":    "password-12345",
		"device_name": "Phone2",
		"platform":    "ios",
	}, nil, nil)
	if login2.Code != http.StatusOK {
		t.Fatalf("device login2 = %d (%s)", login2.Code, login2.Body.String())
	}
	var toks2 struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(login2.Body.Bytes(), &toks2); err != nil {
		t.Fatal(err)
	}
	lo := doJSON(t, h, http.MethodPost, "/api/v1/auth/device/logout", nil, map[string]string{"Authorization": "Bearer " + toks2.AccessToken}, nil)
	if lo.Code != http.StatusNoContent {
		t.Fatalf("device logout = %d (%s)", lo.Code, lo.Body.String())
	}
	afterLo := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, map[string]string{"Authorization": "Bearer " + toks2.AccessToken}, nil)
	if afterLo.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after device logout, got %d", afterLo.Code)
	}
}

func TestOpenAPI31SpecExport(t *testing.T) {
	_, humaAPI := NewServer(ServerConfig{Version: "2.0.0"}, Dependencies{}, nil)
	raw, err := json.Marshal(humaAPI.OpenAPI())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if ver, _ := doc["openapi"].(string); !strings.HasPrefix(ver, "3.1.") {
		t.Fatalf("expected OpenAPI 3.1.x, got %q", ver)
	}
	paths, _ := doc["paths"].(map[string]any)
	for _, want := range []string{
		"/api/v1/health",
		"/api/v1/auth/login",
		"/api/v1/auth/logout",
		"/api/v1/auth/me",
		"/api/v1/auth/device/login",
		"/api/v1/auth/device/refresh",
		"/api/v1/auth/device/logout",
		"/api/v1/auth/devices",
		"/api/v1/auth/devices/{id}",
		"/api/v1/auth/devices/current/push-token",
		"/api/v1/tokens",
		"/api/v1/tokens/{id}",
		"/api/v1/machines",
		"/api/v1/machines/batch",
		"/api/v1/machines/{id}",
		"/api/v1/machines/{id}/test",
		"/api/v1/machines/{id}/bootstrap",
		"/api/v1/ssh/host-keys",
		"/api/v1/adapters",
		"/api/v1/coins",
		"/api/v1/coins/{id}",
		"/api/v1/wallets",
		"/api/v1/wallets/{id}",
		"/api/v1/flight-sheets",
		"/api/v1/flight-sheets/{id}",
		"/api/v1/jobs",
		"/api/v1/jobs/{id}",
		"/api/v1/jobs/{id}/cancel",
		"/api/v1/job-targets/{id}/resolve",
		"/api/v1/telemetry",
		"/api/v1/machines/{id}/history",
		"/api/v1/machines/{id}/messages",
		"/api/v1/machines/{id}/messages/dismiss",
		"/api/v1/machines/{id}/instances/{inst}/log",
		"/api/v1/machines/{id}/bmc/{kind}",
		"/api/v1/machines/{id}/bios",
		"/api/v1/alerts/rules",
		"/api/v1/alerts/deliveries",
		"/api/v1/alerts/test",
		"/api/v1/audit",
	} {
		if _, ok := paths[want]; !ok {
			t.Errorf("missing path %q in exported OpenAPI spec", want)
		}
	}

	// Verify exact status codes per architecture Section 6.1.
	cancelOp := paths["/api/v1/jobs/{id}/cancel"].(map[string]any)["post"].(map[string]any)["responses"].(map[string]any)
	if _, ok := cancelOp["202"]; !ok {
		t.Errorf("expected POST /api/v1/jobs/{id}/cancel to document 202, got %v", cancelOp)
	}
	resolveOp := paths["/api/v1/job-targets/{id}/resolve"].(map[string]any)["post"].(map[string]any)["responses"].(map[string]any)
	if _, ok := resolveOp["204"]; !ok {
		t.Errorf("expected POST /api/v1/job-targets/{id}/resolve to document 204, got %v", resolveOp)
	}
}

func TestSSERequiresAuthAndTerminalRejectsQueryCSRFAndMCPAuth(t *testing.T) {
	h, _ := newTestServer(t)

	// SSE unauthenticated -> 401.
	sseRec := doJSON(t, h, http.MethodGet, "/api/v1/stream", nil, nil, nil)
	if sseRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated SSE, got %d", sseRec.Code)
	}

	// Terminal rejects CSRF in URL query params -> 400.
	termRec := doJSON(t, h, http.MethodGet, "/api/v1/machines/"+uuid.NewString()+"/terminal?csrf=leak", nil, nil, nil)
	if termRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for query-param CSRF on terminal, got %d", termRec.Code)
	}

	// MCP unauthenticated -> 401.
	mcpRec := doJSON(t, h, http.MethodPost, "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil, nil)
	if mcpRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated MCP, got %d", mcpRec.Code)
	}
}

func TestWebDistDirSPAServing(t *testing.T) {
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>Oasis SPA</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "app.js"), []byte("console.log('ok');"), 0o644); err != nil {
		t.Fatal(err)
	}

	h, _ := NewServer(ServerConfig{Version: "2.0.0", WebDistDir: dir}, Dependencies{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	// Root returns index.html with no-cache.
	rootRec := doJSON(t, h, http.MethodGet, "/", nil, nil, nil)
	if rootRec.Code != http.StatusOK || !strings.Contains(rootRec.Body.String(), "Oasis SPA") {
		t.Fatalf("GET / = %d (%s)", rootRec.Code, rootRec.Body.String())
	}
	if cc := rootRec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("expected no-cache on /, got %q", cc)
	}

	// Immutable hashed asset returns JS with long Cache-Control.
	assetRec := doJSON(t, h, http.MethodGet, "/assets/app.js", nil, nil, nil)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), "console.log") {
		t.Fatalf("GET /assets/app.js = %d", assetRec.Code)
	}
	if cc := assetRec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("expected immutable cache on asset, got %q", cc)
	}

	// Client-side SPA route falls back to index.html.
	spaRec := doJSON(t, h, http.MethodGet, "/machines/123", nil, nil, nil)
	if spaRec.Code != http.StatusOK || !strings.Contains(spaRec.Body.String(), "Oasis SPA") {
		t.Fatalf("GET /machines/123 = %d", spaRec.Code)
	}

	// Path traversal blocked and falls back safely.
	travRec := doJSON(t, h, http.MethodGet, "/../../etc/passwd", nil, nil, nil)
	if strings.Contains(travRec.Body.String(), "root:") {
		t.Fatalf("path traversal leaked file contents")
	}

	// API health still routes to backend.
	apiRec := doJSON(t, h, http.MethodGet, "/api/v1/health", nil, nil, nil)
	if apiRec.Code != http.StatusOK || !strings.Contains(apiRec.Body.String(), `"ok"`) {
		t.Fatalf("GET /api/v1/health = %d (%s)", apiRec.Code, apiRec.Body.String())
	}

	// Gzip compression on HTML and JSON when Accept-Encoding: gzip is sent.
	gzReq := httptest.NewRequest(http.MethodGet, "/", nil)
	gzReq.Header.Set("Accept-Encoding", "gzip")
	gzRec := httptest.NewRecorder()
	h.ServeHTTP(gzRec, gzReq)
	if gzRec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected Content-Encoding: gzip on /, got %q", gzRec.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(bytes.NewReader(gzRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	unzipped, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || !strings.Contains(string(unzipped), "Oasis SPA") {
		t.Fatalf("unexpected unzipped body: err=%v body=%q", err, unzipped)
	}

	// SSE endpoint is explicitly skipped by GzipMiddleware.
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/stream", nil)
	sseReq.Header.Set("Accept-Encoding", "gzip")
	sseRec := httptest.NewRecorder()
	h.ServeHTTP(sseRec, sseReq)
	if sseRec.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("expected SSE endpoint to bypass gzip compression")
	}

	// sw.js serves with Cache-Control containing no-store.
	if err := os.WriteFile(filepath.Join(dir, "sw.js"), []byte("self.addEventListener('install', ()=>{});"), 0o644); err != nil {
		t.Fatal(err)
	}
	swRec := doJSON(t, h, http.MethodGet, "/sw.js", nil, nil, nil)
	if swRec.Code != http.StatusOK || !strings.Contains(swRec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("GET /sw.js = %d cc=%q", swRec.Code, swRec.Header().Get("Cache-Control"))
	}

	// Missing hashed static asset returns 404 (never HTML SPA fallback).
	missRec := doJSON(t, h, http.MethodGet, "/assets/missing-chunk.js", nil, nil, nil)
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing asset, got %d (%s)", missRec.Code, missRec.Body.String())
	}

	// /api/v1/bootstrap requires auth (401 when unauthenticated).
	authH, _ := newTestServer(t)
	bsUnauth := doJSON(t, authH, http.MethodGet, "/api/v1/bootstrap", nil, nil, nil)
	if bsUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/v1/bootstrap, got %d", bsUnauth.Code)
	}
	// Login and verify /api/v1/bootstrap returns user, farms, and machines.
	loginRec := doJSON(t, authH, http.MethodPost, "/api/v1/auth/device/login", map[string]string{
		"username":    "admin",
		"password":    "password-12345",
		"device_name": "bs-test",
		"platform":    "pwa",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("bootstrap login = %d (%s)", loginRec.Code, loginRec.Body.String())
	}
	var lt struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(loginRec.Body.Bytes(), &lt)
	bsRec := doJSON(t, authH, http.MethodGet, "/api/v1/bootstrap", nil, map[string]string{"Authorization": "Bearer " + lt.AccessToken}, nil)
	if bsRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/bootstrap = %d (%s)", bsRec.Code, bsRec.Body.String())
	}
	if !strings.Contains(bsRec.Body.String(), `"username":"admin"`) || !strings.Contains(bsRec.Body.String(), `"farms"`) || !strings.Contains(bsRec.Body.String(), `"machines"`) {
		t.Fatalf("unexpected /api/v1/bootstrap payload: %s", bsRec.Body.String())
	}
}
