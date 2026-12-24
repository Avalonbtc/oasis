package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInstallScriptServedWithoutAuth(t *testing.T) {
	h, _ := NewServer(ServerConfig{Version: "2.0.0"}, Dependencies{}, nil)
	req := httptest.NewRequest(http.MethodGet, "http://oasis.local:8080/install.sh", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "#!/usr/bin/env bash") {
		t.Fatalf("expected bash shebang, got %q", body[:min(40, len(body))])
	}
	if !strings.Contains(body, "http://oasis.local:8080") {
		t.Fatalf("expected default server URL injected into script")
	}
	if !strings.Contains(body, "/api/v1/enroll") {
		t.Fatalf("expected enrollment call in install script")
	}
}
