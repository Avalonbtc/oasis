package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestExtractClientIPRightmostXFF(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 198.51.100.42")

	if got := extractClientIP(req, true); got != "198.51.100.42" {
		t.Fatalf("expected rightmost XFF IP 198.51.100.42, got %q", got)
	}
	if got := extractClientIP(req, false); got != "127.0.0.1" {
		t.Fatalf("expected RemoteAddr IP 127.0.0.1 when trustProxy=false, got %q", got)
	}
}

func TestTerminalRejectsCrossOriginCookieAuth(t *testing.T) {
	h, _ := newTestServer(t)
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

	// Cross-origin request with cookie auth must be rejected with 403 before upgrade.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/machines/"+uuid.NewString()+"/terminal", nil)
	req.Host = "oasis.example.com"
	req.Header.Set("Origin", "https://evil.example.com")
	req.AddCookie(sessionCookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin cookie terminal request, got %d", rec.Code)
	}

	// Missing Origin with cookie auth must also be rejected with 403.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/machines/"+uuid.NewString()+"/terminal", nil)
	req2.Host = "oasis.example.com"
	req2.AddCookie(sessionCookie)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for missing Origin cookie terminal request, got %d", rec2.Code)
	}
}

func TestInstallScriptRejectsBadHostAndVerifiesSHA(t *testing.T) {
	h, _ := newTestServer(t)

	badReq := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	badReq.Host = "evil.com$(id)"
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for shell metacharacters in Host header, got %d", badRec.Code)
	}

	okReq := httptest.NewRequest(http.MethodGet, "/install.sh", nil)
	okReq.Host = "oasis.local:8443"
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid Host header, got %d", okRec.Code)
	}
	body := okRec.Body.String()
	if !strings.Contains(body, ".sha256") || !strings.Contains(body, "sha256sum") || !strings.Contains(body, "LimitCORE=0") {
		t.Fatalf("install script missing SHA-256 verification or LimitCORE=0 hardening")
	}
}
