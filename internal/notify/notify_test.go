package notify

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type memNotifyRepo struct {
	mu         sync.Mutex
	rules      map[uuid.UUID]AlertRule
	tokens     map[uuid.UUID][]PushTarget
	deliveries []AlertDelivery
}

func newMemNotifyRepo() *memNotifyRepo {
	return &memNotifyRepo{
		rules:  make(map[uuid.UUID]AlertRule),
		tokens: make(map[uuid.UUID][]PushTarget),
	}
}
func (m *memNotifyRepo) GetAlertRuleByUser(_ context.Context, uid uuid.UUID) (AlertRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rules[uid]
	if !ok {
		return AlertRule{}, ErrNotFound
	}
	return r, nil
}
func (m *memNotifyRepo) ListEnabledAlertRules(_ context.Context) ([]AlertRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AlertRule
	for _, r := range m.rules {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *memNotifyRepo) SaveAlertRule(_ context.Context, uid uuid.UUID, rule AlertRule) (AlertRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rule.ID = uuid.NewString()
	rule.UserID = uid.String()
	m.rules[uid] = rule
	return rule, nil
}
func (m *memNotifyRepo) ListActivePushTokensByUser(_ context.Context, uid uuid.UUID) ([]PushTarget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PushTarget, len(m.tokens[uid]))
	copy(out, m.tokens[uid])
	return out, nil
}
func (m *memNotifyRepo) DisablePushToken(_ context.Context, deviceSessionID uuid.UUID, pushToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for uid, list := range m.tokens {
		kept := list[:0]
		for _, t := range list {
			if t.DeviceSessionID == deviceSessionID && t.PushToken == pushToken {
				continue
			}
			kept = append(kept, t)
		}
		m.tokens[uid] = kept
	}
	return nil
}
func (m *memNotifyRepo) InsertAlertDelivery(_ context.Context, d AlertDelivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deliveries = append(m.deliveries, d)
	return nil
}
func (m *memNotifyRepo) ListAlertDeliveriesByUser(_ context.Context, uid uuid.UUID, limit, _ int) ([]AlertDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []AlertDelivery
	for _, d := range m.deliveries {
		if d.UserID == uid.String() {
			out = append(out, d)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type captureSender struct {
	mu   sync.Mutex
	msgs []PushMessage
}

func (c *captureSender) Send(_ context.Context, _ PushTarget, msg PushMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, msg)
	return nil
}

func TestDebounceAggregationAndRecovery(t *testing.T) {
	repo := newMemNotifyRepo()
	uid := uuid.New()
	_, _ = repo.SaveAlertRule(context.Background(), uid, AlertRule{
		MachineOfflineSec:   1,
		NotifyOnlineRecover: true,
		GPUTempLimitC:       85,
		MinerFaultEnabled:   true,
		CooldownSec:         300,
		Timezone:            "Asia/Shanghai",
		Enabled:             true,
	})
	repo.tokens[uid] = []PushTarget{{
		DeviceSessionID: uuid.New(),
		UserID:          uid,
		Platform:        "ios",
		PushToken:       "dev-token-1",
	}}
	sender := &captureSender{}
	eng := NewEngine(repo, EngineConfig{
		AggregationWindow: 120 * time.Millisecond,
		APNSSender:        sender,
	})
	defer eng.Close()

	// 1. Transient blip (< debounce) -> ZERO notifications!
	blipID := uuid.New()
	eng.HandleEvent(context.Background(), AlertEvent{Code: "machine.offline", MachineID: blipID, MachineName: "rig-blip", GroupName: "A区"})
	time.Sleep(150 * time.Millisecond)
	eng.HandleEvent(context.Background(), AlertEvent{Code: "machine.online", MachineID: blipID, MachineName: "rig-blip", GroupName: "A区"})
	time.Sleep(1200 * time.Millisecond)
	sender.mu.Lock()
	if len(sender.msgs) != 0 {
		t.Fatalf("expected 0 pushes for transient blip, got %d", len(sender.msgs))
	}
	sender.mu.Unlock()

	// 2. 50 simultaneous offlines in group "A区" -> merged into ONE batch push!
	for i := 0; i < 50; i++ {
		eng.HandleEvent(context.Background(), AlertEvent{
			Code:        "machine.offline",
			MachineID:   uuid.New(),
			MachineName: fmt.Sprintf("rig-%02d", i+1),
			GroupName:   "A区",
		})
	}
	time.Sleep(1400 * time.Millisecond)

	sender.mu.Lock()
	if len(sender.msgs) != 1 {
		t.Fatalf("expected 1 aggregated push for 50 offlines, got %d", len(sender.msgs))
	}
	got := sender.msgs[0]
	sender.mu.Unlock()

	if got.Data.Count != 50 || !strings.Contains(got.Data.Route, "/fleet?filter=offline&group=") {
		t.Fatalf("unexpected batch push payload: %+v", got)
	}
	repo.mu.Lock()
	if len(repo.deliveries) != 1 || len(repo.deliveries[0].MachineIDs) != 50 || repo.deliveries[0].Status != "sent" {
		t.Fatalf("unexpected delivery audit: %+v", repo.deliveries)
	}
	repo.mu.Unlock()
}

func TestQuietHoursOvernightAndFormatDuration(t *testing.T) {
	start, end := "23:00", "08:00"
	rule := AlertRule{QuietHoursStart: &start, QuietHoursEnd: &end, Timezone: "Asia/Shanghai"}
	loc, _ := time.LoadLocation("Asia/Shanghai")

	if !inQuietHours(rule, time.Date(2026, 12, 22, 23, 30, 0, 0, loc)) {
		t.Fatal("expected 23:30 Asia/Shanghai to be in quiet hours")
	}
	if !inQuietHours(rule, time.Date(2026, 12, 23, 7, 59, 0, 0, loc)) {
		t.Fatal("expected 07:59 Asia/Shanghai to be in quiet hours")
	}
	if inQuietHours(rule, time.Date(2026, 12, 23, 12, 0, 0, 0, loc)) {
		t.Fatal("expected 12:00 Asia/Shanghai NOT in quiet hours")
	}
	if got := formatDurationCN(12*60 + 34); got != "12 分 34 秒" {
		t.Fatalf("unexpected duration format: %q", got)
	}
}

func TestAPNSAndFCMSendersAndProxy(t *testing.T) {
	// Proxy validation.
	for _, good := range []string{"", "http://127.0.0.1:7890", "https://proxy:8443", "socks5://127.0.0.1:1080"} {
		if _, err := NewPushHTTPClient(good, true, time.Second); err != nil {
			t.Fatalf("expected valid proxy %q, got %v", good, err)
		}
	}
	if _, err := NewPushHTTPClient("ftp://bad:21", true, time.Second); err == nil {
		t.Fatal("expected invalid proxy scheme rejected")
	}

	// APNs ES256 HTTP/2 sender test.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(ecKey)
	p8PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	var apnsAuth, apnsTopic, apnsPushType string
	apnsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apnsAuth = r.Header.Get("authorization")
		apnsTopic = r.Header.Get("apns-topic")
		apnsPushType = r.Header.Get("apns-push-type")
		w.WriteHeader(http.StatusOK)
	}))
	defer apnsSrv.Close()

	apns, err := NewAPNSSender(APNSConfig{
		KeyID:              "KEY123",
		TeamID:             "TEAM456",
		BundleID:           "com.oasis.app",
		PrivateKeyPEM:      p8PEM,
		ProductionEndpoint: apnsSrv.URL,
		SandboxEndpoint:    apnsSrv.URL,
		HTTPClient:         apnsSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	msg := PushMessage{
		Title:             "rig-01 offline",
		Body:              "offline 20s",
		InterruptionLevel: "time-sensitive",
		Data:              PushPayloadData{Type: "machine_offline", Count: 1, MachineID: "m1", Route: "/machines/m1"},
	}
	if err := apns.Send(context.Background(), PushTarget{Platform: "ios", PushToken: "tok1"}, msg); err != nil {
		t.Fatalf("APNSSender.Send failed: %v", err)
	}
	if apnsTopic != "com.oasis.app" || apnsPushType != "alert" || !strings.HasPrefix(apnsAuth, "bearer ") {
		t.Fatalf("unexpected APNs headers: topic=%q type=%q auth=%q", apnsTopic, apnsPushType, apnsAuth)
	}
	parsed, err := jwt.Parse(strings.TrimPrefix(apnsAuth, "bearer "), func(*jwt.Token) (any, error) { return &ecKey.PublicKey, nil })
	if err != nil || !parsed.Valid {
		t.Fatalf("invalid APNs ES256 JWT: %v", err)
	}

	// FCM HTTP v1 RS256 OAuth2 sender test.
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaDER, _ := x509.MarshalPKCS8PrivateKey(rsaKey)
	rsaPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rsaDER})

	var fcmPriority, fcmAuth, fcmChannel, fcmEvent, fcmDeliveryID string
	fcmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.mock", "expires_in": 3600})
			return
		}
		fcmAuth = r.Header.Get("Authorization")
		var body struct {
			Message struct {
				Android struct {
					Priority     string `json:"priority"`
					Notification struct {
						ChannelID string `json:"channel_id"`
					} `json:"notification"`
				} `json:"android"`
				Data map[string]string `json:"data"`
			} `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		fcmPriority = body.Message.Android.Priority
		fcmChannel = body.Message.Android.Notification.ChannelID
		fcmEvent = body.Message.Data["event"]
		fcmDeliveryID = body.Message.Data["delivery_id"]
		w.WriteHeader(http.StatusOK)
	}))
	defer fcmSrv.Close()

	saJSON, _ := json.Marshal(map[string]string{
		"client_email": "oasis@test.iam.gserviceaccount.com",
		"private_key":  string(rsaPEM),
		"token_uri":    fcmSrv.URL + "/token",
		"project_id":   "oasis-test",
	})
	fcm, err := NewFCMSender(FCMConfig{
		CredentialsJSON: saJSON,
		Endpoint:        fcmSrv.URL + "/messages:send",
		HTTPClient:      fcmSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	msg.Data.Event = "offline"
	msg.Data.DeliveryID = "del-123"
	if err := fcm.Send(context.Background(), PushTarget{Platform: "android", PushToken: "fcm1"}, msg); err != nil {
		t.Fatalf("FCMSender.Send failed: %v", err)
	}
	if fcmAuth != "Bearer ya29.mock" || fcmPriority != "HIGH" || fcmChannel != "oasis_alerts_critical" || fcmEvent != "offline" || fcmDeliveryID != "del-123" {
		t.Fatalf("unexpected FCM request: auth=%q priority=%q channel=%q event=%q del=%q", fcmAuth, fcmPriority, fcmChannel, fcmEvent, fcmDeliveryID)
	}

	// Engine.ChannelStatus masks tokens and exposes sender metadata.
	statusRepo := newMemNotifyRepo()
	uid := uuid.New()
	statusRepo.tokens[uid] = []PushTarget{{Platform: "ios", APNSSandbox: true, PushToken: "abcdef0123456789"}}
	eng := NewEngine(statusRepo, EngineConfig{APNSSender: apns, FCMSender: fcm, ProxyConfigured: true})
	defer eng.Close()
	st, err := eng.ChannelStatus(context.Background(), uid.String())
	if err != nil {
		t.Fatalf("ChannelStatus failed: %v", err)
	}
	if !st.APNSConfigured || st.APNSBundleID != "com.oasis.app" || !st.FCMConfigured || st.FCMProjectID != "oasis-test" || !st.ProxyConfigured {
		t.Fatalf("unexpected ChannelStatus: %+v", st)
	}
	if len(st.RegisteredDevices) != 1 || st.RegisteredDevices[0].TokenPrefix != "abcdef01..." {
		t.Fatalf("unexpected masked devices: %+v", st.RegisteredDevices)
	}
}

func TestOnAlertAndRichDeliveryPayload(t *testing.T) {
	repo := newMemNotifyRepo()
	uid := uuid.New()

	var mu sync.Mutex
	var gotEvents []struct {
		id    string
		code  string
		title string
		body  string
		route string
	}

	eng := NewEngine(repo, EngineConfig{
		AggregationWindow: 50 * time.Millisecond,
		OnAlert: func(_ uuid.UUID, deliveryID, code string, _ []string, msg PushMessage) {
			mu.Lock()
			gotEvents = append(gotEvents, struct {
				id    string
				code  string
				title string
				body  string
				route string
			}{deliveryID, code, msg.Title, msg.Body, msg.Data.Route})
			mu.Unlock()
		},
	})
	defer eng.Close()

	// EnsureDefaultRule creates an enabled rule idempotently.
	if err := eng.EnsureDefaultRule(context.Background(), uid.String()); err != nil {
		t.Fatalf("EnsureDefaultRule failed: %v", err)
	}
	if err := eng.EnsureDefaultRule(context.Background(), uid.String()); err != nil {
		t.Fatalf("second EnsureDefaultRule failed: %v", err)
	}

	// SendTestPush triggers OnAlert and records rich sent delivery even without APNs/FCM tokens.
	if err := eng.SendTestPush(context.Background(), uid.String()); err != nil {
		t.Fatalf("SendTestPush failed: %v", err)
	}

	// gpu.critical_temp is handled and aggregated.
	eng.HandleEvent(context.Background(), AlertEvent{
		Code:        "gpu.critical_temp",
		MachineID:   uuid.New(),
		MachineName: "rig-hot",
		GPUTempC:    92,
	})
	time.Sleep(150 * time.Millisecond)

	mu.Lock()
	if len(gotEvents) != 2 {
		t.Fatalf("expected 2 OnAlert callbacks, got %d: %+v", len(gotEvents), gotEvents)
	}
	if gotEvents[0].code != "alert.test" || gotEvents[0].route != "/alerts" || gotEvents[0].title == "" {
		t.Fatalf("unexpected test push callback: %+v", gotEvents[0])
	}
	if gotEvents[1].code != "gpu.critical_temp" || !strings.HasPrefix(gotEvents[1].route, "/machines/") {
		t.Fatalf("unexpected critical temp callback: %+v", gotEvents[1])
	}
	mu.Unlock()

	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.deliveries) != 2 {
		t.Fatalf("expected 2 delivery records, got %d", len(repo.deliveries))
	}
	if repo.deliveries[0].Status != "sent" || repo.deliveries[0].Platform != "stream" {
		t.Fatalf("expected stream sent delivery, got %+v", repo.deliveries[0])
	}
	var payload map[string]any
	if err := json.Unmarshal(repo.deliveries[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal payload failed: %v", err)
	}
	if payload["title"] == nil || payload["body"] == nil || payload["route"] != "/alerts" {
		t.Fatalf("expected rich payload fields, got %+v", payload)
	}
}

func TestInvalidPushTokenAutoDisable(t *testing.T) {
	// APNs sender stub returning 410 Unregistered, 400 BadDeviceToken, or 500.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(ecKey)
	p8PEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})

	apnsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/gone-tok"):
			w.WriteHeader(http.StatusGone)
			_, _ = w.Write([]byte(`{"reason":"Unregistered"}`))
		case strings.HasSuffix(r.URL.Path, "/bad-tok"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"reason":"BadDeviceToken"}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"reason":"InternalServerError"}`))
		}
	}))
	defer apnsSrv.Close()

	apns, err := NewAPNSSender(APNSConfig{
		KeyID:              "KEY123",
		TeamID:             "TEAM456",
		BundleID:           "ops.oasis.oasisMobile",
		PrivateKeyPEM:      p8PEM,
		ProductionEndpoint: apnsSrv.URL,
		SandboxEndpoint:    apnsSrv.URL,
		HTTPClient:         apnsSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// FCM sender stub returning 404 UNREGISTERED or 500.
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaDER, _ := x509.MarshalPKCS8PrivateKey(rsaKey)
	rsaPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: rsaDER})

	fcmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.mock", "expires_in": 3600})
			return
		}
		var body struct {
			Message struct {
				Token string `json:"token"`
			} `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Message.Token == "fcm-unreg" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"status":"INTERNAL"}}`))
	}))
	defer fcmSrv.Close()

	saJSON, _ := json.Marshal(map[string]string{
		"client_email": "oasis@test.iam.gserviceaccount.com",
		"private_key":  string(rsaPEM),
		"token_uri":    fcmSrv.URL + "/token",
		"project_id":   "oasis-test",
	})
	fcm, err := NewFCMSender(FCMConfig{
		CredentialsJSON: saJSON,
		Endpoint:        fcmSrv.URL + "/messages:send",
		HTTPClient:      fcmSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	repo := newMemNotifyRepo()
	uid := uuid.New()
	repo.tokens[uid] = []PushTarget{
		{DeviceSessionID: uuid.New(), UserID: uid, Platform: "ios", PushToken: "gone-tok"},
		{DeviceSessionID: uuid.New(), UserID: uid, Platform: "ios", PushToken: "bad-tok"},
		{DeviceSessionID: uuid.New(), UserID: uid, Platform: "ios", PushToken: "keep-ios-500"},
		{DeviceSessionID: uuid.New(), UserID: uid, Platform: "android", PushToken: "fcm-unreg"},
		{DeviceSessionID: uuid.New(), UserID: uid, Platform: "android", PushToken: "keep-fcm-500"},
	}

	eng := NewEngine(repo, EngineConfig{APNSSender: apns, FCMSender: fcm})
	defer eng.Close()

	if err := eng.SendTestPush(context.Background(), uid.String()); err != nil {
		t.Fatalf("SendTestPush failed: %v", err)
	}

	repo.mu.Lock()
	remaining := repo.tokens[uid]
	repo.mu.Unlock()
	if len(remaining) != 2 {
		t.Fatalf("expected only 2 transient-500 tokens kept, got %d: %+v", len(remaining), remaining)
	}
	kept := map[string]bool{}
	for _, tk := range remaining {
		kept[tk.PushToken] = true
	}
	if !kept["keep-ios-500"] || !kept["keep-fcm-500"] {
		t.Fatalf("unexpected remaining tokens: %+v", remaining)
	}
}

type countingNotifyRepo struct {
	*memNotifyRepo
	cmu       sync.Mutex
	listCalls int
}

func (c *countingNotifyRepo) ListEnabledAlertRules(ctx context.Context) ([]AlertRule, error) {
	c.cmu.Lock()
	c.listCalls++
	c.cmu.Unlock()
	return c.memNotifyRepo.ListEnabledAlertRules(ctx)
}

func TestRulesCacheAndQuietHoursDoesNotBurnCooldown(t *testing.T) {
	base := newMemNotifyRepo()
	repo := &countingNotifyRepo{memNotifyRepo: base}
	uid := uuid.New()
	now := time.Date(2026, 12, 24, 15, 30, 0, 0, time.UTC) // 23:30 Asia/Shanghai
	qStart, qEnd := "23:00", "07:00"
	base.rules[uid] = AlertRule{
		ID:                uuid.NewString(),
		UserID:            uid.String(),
		MachineOfflineSec: 10,
		GPUTempLimitC:     80,
		MinerFaultEnabled: true,
		CooldownSec:       300,
		QuietHoursStart:   &qStart,
		QuietHoursEnd:     &qEnd,
		Timezone:          "Asia/Shanghai",
		Enabled:           true,
	}

	eng := NewEngine(repo, EngineConfig{
		Now:               func() time.Time { return now },
		AggregationWindow: 20 * time.Millisecond,
	})
	defer eng.Close()

	// Multiple events inside TTL hit cache -> only 1 ListEnabledAlertRules DB call.
	mid := uuid.New()
	for i := 0; i < 4; i++ {
		eng.HandleEvent(context.Background(), AlertEvent{Code: "gpu.overheat", MachineID: mid, GPUTempC: 88, At: now})
	}
	repo.cmu.Lock()
	callsBefore := repo.listCalls
	repo.cmu.Unlock()
	if callsBefore != 1 {
		t.Fatalf("expected 1 cached ListEnabledAlertRules call, got %d", callsBefore)
	}

	// UpsertRule invalidates cache immediately.
	if _, err := eng.UpsertRule(context.Background(), uid.String(), base.rules[uid]); err != nil {
		t.Fatal(err)
	}
	eng.HandleEvent(context.Background(), AlertEvent{Code: "gpu.overheat", MachineID: mid, GPUTempC: 88, At: now})
	repo.cmu.Lock()
	callsAfter := repo.listCalls
	repo.cmu.Unlock()
	if callsAfter != 2 {
		t.Fatalf("expected cache invalidation on UpsertRule (2 calls), got %d", callsAfter)
	}

	// Flush during quiet hours -> suppressed, and cooldown map MUST stay empty.
	ak := aggKey{userID: uid, code: "gpu.overheat", group: "默认分组"}
	eng.flushBucket(ak)
	eng.mu.Lock()
	cdCount := len(eng.cooldowns)
	eng.mu.Unlock()
	if cdCount != 0 {
		t.Fatalf("expected quiet-hours suppression not to burn cooldown, got %d entries", cdCount)
	}
}
