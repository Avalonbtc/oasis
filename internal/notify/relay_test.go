package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type capturePushSender struct {
	mu      sync.Mutex
	targets []PushTarget
	msgs    []PushMessage
	err     error
}

func (s *capturePushSender) Send(_ context.Context, target PushTarget, msg PushMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.targets = append(s.targets, target)
	s.msgs = append(s.msgs, msg)
	return nil
}

func validIOSTokenHex() string {
	return strings.Repeat("ab", 32)
}

func validAndroidToken() string {
	return "fcm_token_example_1234567890_abcdef"
}

func TestRelayEndToEndAndHealth(t *testing.T) {
	apns := &capturePushSender{}
	fcm := &capturePushSender{}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	srv := httptest.NewServer(NewRelayHandler(RelayServerConfig{
		APNSSender: apns,
		FCMSender:  fcm,
		Logger:     logger,
	}))
	defer srv.Close()

	// Health endpoint reports both APNs and FCM available.
	resp, err := http.Get(srv.URL + "/api/v1/push-relay/health")
	if err != nil {
		t.Fatalf("health GET failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var health map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatalf("decode health failed: %v", err)
	}
	if health["status"] != "ok" || health["apns"] != true || health["fcm"] != true {
		t.Fatalf("unexpected health response: %+v", health)
	}

	client, err := NewRelaySender(RelayClientConfig{
		Endpoint:   srv.URL + "/api/v1/push-relay/send",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewRelaySender failed: %v", err)
	}

	iosTarget := PushTarget{
		Platform:    "ios",
		PushToken:   validIOSTokenHex(),
		APNSSandbox: true,
	}
	iosMsg := PushMessage{
		Title:             "Rig offline",
		Body:              "7702-01 is offline",
		InterruptionLevel: "time-sensitive",
		Priority:          "HIGH",
		Data: PushPayloadData{
			Type:  "alert",
			Event: "offline",
			Count: 1,
			Route: "/machines/rig-1",
		},
	}
	if err := client.Send(context.Background(), iosTarget, iosMsg); err != nil {
		t.Fatalf("iOS relay Send failed: %v", err)
	}

	androidTarget := PushTarget{
		Platform:  "android",
		PushToken: validAndroidToken(),
	}
	if err := client.Send(context.Background(), androidTarget, iosMsg); err != nil {
		t.Fatalf("Android relay Send failed: %v", err)
	}

	if len(apns.targets) != 1 || !apns.targets[0].APNSSandbox || apns.targets[0].PushToken != iosTarget.PushToken {
		t.Fatalf("unexpected APNs capture: %+v", apns.targets)
	}
	if apns.msgs[0].Data.Route != "/machines/rig-1" || apns.msgs[0].InterruptionLevel != "time-sensitive" {
		t.Fatalf("unexpected APNs message: %+v", apns.msgs[0])
	}
	if len(fcm.targets) != 1 || fcm.targets[0].PushToken != androidTarget.PushToken {
		t.Fatalf("unexpected FCM capture: %+v", fcm.targets)
	}
}

func TestRelayPropagatesInvalidTokenAs410(t *testing.T) {
	apns := &capturePushSender{err: ErrInvalidPushToken}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv := httptest.NewServer(NewRelayHandler(RelayServerConfig{
		APNSSender: apns,
		Logger:     logger,
	}))
	defer srv.Close()

	client, err := NewRelaySender(RelayClientConfig{
		Endpoint:   srv.URL + "/api/v1/push-relay/send",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewRelaySender failed: %v", err)
	}

	sendErr := client.Send(context.Background(), PushTarget{
		Platform:  "ios",
		PushToken: validIOSTokenHex(),
	}, PushMessage{
		Title: "Test",
		Body:  "Body",
	})
	if !errors.Is(sendErr, ErrInvalidPushToken) {
		t.Fatalf("expected ErrInvalidPushToken, got %v", sendErr)
	}
}

func TestRelayValidationRejectsBadPayloads(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv := httptest.NewServer(NewRelayHandler(RelayServerConfig{
		APNSSender: &capturePushSender{},
		FCMSender:  &capturePushSender{},
		Logger:     logger,
	}))
	defer srv.Close()

	cases := []struct {
		name string
		body string
	}{
		{"invalid platform", `{"platform":"web","push_token":"` + validAndroidToken() + `","title":"hi","body":"b","data":{"route":"/alerts"}}`},
		{"non-hex ios token", `{"platform":"ios","push_token":"` + strings.Repeat("zz", 32) + `","title":"hi","body":"b","data":{"route":"/alerts"}}`},
		{"short android token", `{"platform":"android","push_token":"short","title":"hi","body":"b","data":{"route":"/alerts"}}`},
		{"empty title", `{"platform":"ios","push_token":"` + validIOSTokenHex() + `","title":"   ","body":"b","data":{"route":"/alerts"}}`},
		{"unsafe route", `{"platform":"ios","push_token":"` + validIOSTokenHex() + `","title":"hi","body":"b","data":{"route":"https://evil.com"}}`},
		{"oversized body", `{"platform":"ios","push_token":"` + validIOSTokenHex() + `","title":"hi","body":"` + strings.Repeat("a", 9000) + `","data":{"route":"/alerts"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Post(srv.URL+"/api/v1/push-relay/send", "application/json", strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("POST failed: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d", resp.StatusCode)
			}
		})
	}
}

func TestRelayOptionalBearerAuth(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv := httptest.NewServer(NewRelayHandler(RelayServerConfig{
		APNSSender: &capturePushSender{},
		AuthToken:  "secret-relay-token",
		Logger:     logger,
	}))
	defer srv.Close()

	body := []byte(`{"platform":"ios","push_token":"` + validIOSTokenHex() + `","title":"hi","body":"b","data":{"route":"/alerts"}}`)

	// Missing token -> 401
	req1, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/push-relay/send", bytes.NewReader(body))
	resp1, err := srv.Client().Do(req1)
	if err != nil {
		t.Fatalf("req1 failed: %v", err)
	}
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp1.StatusCode)
	}

	// Wrong token -> 401
	req2, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/push-relay/send", bytes.NewReader(body))
	req2.Header.Set("Authorization", "Bearer wrong-token")
	resp2, err := srv.Client().Do(req2)
	if err != nil {
		t.Fatalf("req2 failed: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", resp2.StatusCode)
	}

	// Valid token -> 200
	client, err := NewRelaySender(RelayClientConfig{
		Endpoint:   srv.URL + "/api/v1/push-relay/send",
		AuthToken:  "secret-relay-token",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewRelaySender failed: %v", err)
	}
	if err := client.Send(context.Background(), PushTarget{Platform: "ios", PushToken: validIOSTokenHex()}, PushMessage{Title: "hi", Body: "b"}); err != nil {
		t.Fatalf("expected valid token send to succeed, got %v", err)
	}
}

func TestRelayRateLimitingPerTokenAndPerIP(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	srv := httptest.NewServer(NewRelayHandler(RelayServerConfig{
		APNSSender:     &capturePushSender{},
		PerTokenPerMin: 20, // burst = 8
		PerIPPerMin:    60, // burst = 20
		Logger:         logger,
		Now:            func() time.Time { return now },
	}))
	defer srv.Close()

	client, err := NewRelaySender(RelayClientConfig{
		Endpoint:   srv.URL + "/api/v1/push-relay/send",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewRelaySender failed: %v", err)
	}

	tok1 := strings.Repeat("11", 32)
	var tokRateLimited bool
	for i := 0; i < 10; i++ {
		err := client.Send(context.Background(), PushTarget{Platform: "ios", PushToken: tok1}, PushMessage{Title: "t", Body: "b"})
		if err != nil && strings.Contains(err.Error(), "429") {
			tokRateLimited = true
			break
		}
	}
	if !tokRateLimited {
		t.Fatalf("expected per-token rate limit 429")
	}

	// Exhaust per-IP burst using distinct tokens.
	var ipRateLimited bool
	for i := 0; i < 25; i++ {
		tok := strings.Repeat("a", 62) + uuid.NewString()[:2]
		// Guarantee valid hex by hashing via uuid bytes without hyphen.
		tok = strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", "")
		err := client.Send(context.Background(), PushTarget{Platform: "ios", PushToken: tok}, PushMessage{Title: "t", Body: "b"})
		if err != nil && strings.Contains(err.Error(), "429") {
			ipRateLimited = true
			break
		}
	}
	if !ipRateLimited {
		t.Fatalf("expected per-IP rate limit 429")
	}
}

func TestChannelStatusReportsRelayConfigured(t *testing.T) {
	rs, err := NewRelaySender(RelayClientConfig{
		Endpoint: "https://relay.example.com/api/v1/push-relay/send",
	})
	if err != nil {
		t.Fatalf("NewRelaySender failed: %v", err)
	}
	repo := newMemNotifyRepo()
	eng := NewEngine(repo, EngineConfig{
		APNSSender: rs,
		FCMSender:  rs,
	})
	defer eng.Close()

	st, err := eng.ChannelStatus(context.Background(), uuid.New().String())
	if err != nil {
		t.Fatalf("ChannelStatus failed: %v", err)
	}
	if !st.APNSConfigured || !st.FCMConfigured || !st.RelayConfigured {
		t.Fatalf("expected apns/fcm/relay configured=true, got %+v", st)
	}
}
