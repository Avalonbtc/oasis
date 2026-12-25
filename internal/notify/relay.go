package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// DefaultPushRelayURL is the official stateless Oasis Push Relay endpoint used by
// self-hosted controllers paired with the official App Store / Play Store app.
const DefaultPushRelayURL = "https://mineros.avalonweb3.top/api/v1/push-relay/send"

const (
	relayMaxBodyBytes = 8 << 10 // 8 KiB
	relayMaxBuckets   = 16384
	relayBucketTTL    = 5 * time.Minute
)

// RelayRequest is the wire payload sent from a self-hosted oasis-server to the stateless Push Relay.
type RelayRequest struct {
	Platform          string          `json:"platform"`
	PushToken         string          `json:"push_token"`
	APNSSandbox       bool            `json:"apns_sandbox,omitempty"`
	Title             string          `json:"title"`
	Body              string          `json:"body"`
	InterruptionLevel string          `json:"interruption_level,omitempty"`
	Priority          string          `json:"priority,omitempty"`
	Data              PushPayloadData `json:"data"`
}

// RelayResponse is the JSON response returned by the Push Relay.
type RelayResponse struct {
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// RelayClientConfig configures a stateless Push Relay client sender.
type RelayClientConfig struct {
	Endpoint   string
	AuthToken  string
	ProxyURL   string
	HTTPClient *http.Client
	Timeout    time.Duration
}

// RelaySender implements PushSender by forwarding push payloads to an Oasis Push Relay.
type RelaySender struct {
	endpoint  string
	authToken string
	client    *http.Client
}

// NewRelaySender validates the endpoint URL and constructs a RelaySender.
func NewRelaySender(cfg RelayClientConfig) (*RelaySender, error) {
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		return nil, errors.New("push relay endpoint is required")
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid push relay URL: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return nil, fmt.Errorf("unsupported push relay scheme %q (expected http or https)", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("push relay URL missing host")
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client, err = NewPushHTTPClient(cfg.ProxyURL, true, timeout)
		if err != nil {
			return nil, err
		}
	}

	return &RelaySender{
		endpoint:  endpoint,
		authToken: strings.TrimSpace(cfg.AuthToken),
		client:    client,
	}, nil
}

// Endpoint returns the configured Push Relay URL.
func (s *RelaySender) Endpoint() string {
	return s.endpoint
}

// Send forwards a push notification request to the configured Push Relay.
func (s *RelaySender) Send(ctx context.Context, target PushTarget, msg PushMessage) error {
	payload := RelayRequest{
		Platform:          strings.ToLower(strings.TrimSpace(target.Platform)),
		PushToken:         target.PushToken,
		APNSSandbox:       target.APNSSandbox,
		Title:             msg.Title,
		Body:              msg.Body,
		InterruptionLevel: msg.InterruptionLevel,
		Priority:          msg.Priority,
		Data:              msg.Data,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal push relay payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("build push relay request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "oasis-server-push-relay/2.0")
	if s.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.authToken)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("push relay request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusGone {
		return fmt.Errorf("%w: relay upstream rejected token", ErrInvalidPushToken)
	}

	var rr RelayResponse
	_ = json.Unmarshal(respBody, &rr)
	if rr.Error != "" {
		return fmt.Errorf("push relay status %d: %s", resp.StatusCode, rr.Error)
	}
	return fmt.Errorf("push relay status %d", resp.StatusCode)
}

func isRelaySender(s PushSender) bool {
	_, ok := s.(*RelaySender)
	return ok
}

// RelayServerConfig configures the stateless Push Relay HTTP handler.
type RelayServerConfig struct {
	APNSSender     PushSender
	FCMSender      PushSender
	AuthToken      string
	TrustProxy     bool
	PerIPPerMin    int
	PerTokenPerMin int
	GlobalPerMin   int
	Logger         *slog.Logger
	Now            func() time.Time
}

// NewRelayHandler builds a stateless HTTP handler serving:
//   - GET  /api/v1/push-relay/health (and /health)
//   - POST /api/v1/push-relay/send   (and /send)
//
// It never stores user data, fleet metadata, or full device tokens.
func NewRelayHandler(cfg RelayServerConfig) http.Handler {
	if cfg.PerIPPerMin <= 0 {
		cfg.PerIPPerMin = 60
	}
	if cfg.PerTokenPerMin <= 0 {
		cfg.PerTokenPerMin = 20
	}
	if cfg.GlobalPerMin <= 0 {
		cfg.GlobalPerMin = 600
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}

	h := &relayHandler{
		apns:       cfg.APNSSender,
		fcm:        cfg.FCMSender,
		authToken:  strings.TrimSpace(cfg.AuthToken),
		trustProxy: cfg.TrustProxy,
		ipLimiter:  newRelayLimiter(float64(cfg.PerIPPerMin)/60.0, 20, nowFn),
		tokLimiter: newRelayLimiter(float64(cfg.PerTokenPerMin)/60.0, 8, nowFn),
		globalLim:  newRelayLimiter(float64(cfg.GlobalPerMin)/60.0, 120, nowFn),
		logger:     logger,
		now:        nowFn,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/push-relay/health", h.handleHealth)
	mux.HandleFunc("GET /health", h.handleHealth)
	mux.HandleFunc("POST /api/v1/push-relay/send", h.handleSend)
	mux.HandleFunc("POST /send", h.handleSend)
	return mux
}

type relayHandler struct {
	apns       PushSender
	fcm        PushSender
	authToken  string
	trustProxy bool
	ipLimiter  *relayLimiter
	tokLimiter *relayLimiter
	globalLim  *relayLimiter
	logger     *slog.Logger
	now        func() time.Time
}

func (h *relayHandler) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeRelayJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"apns":   h.apns != nil,
		"fcm":    h.fcm != nil,
	})
}

func (h *relayHandler) handleSend(w http.ResponseWriter, r *http.Request) {
	start := h.now()

	if h.authToken != "" && !checkBearerToken(r.Header.Get("Authorization"), h.authToken) {
		writeRelayJSON(w, http.StatusUnauthorized, RelayResponse{Error: "unauthorized"})
		return
	}

	clientIP := relayClientIP(r, h.trustProxy)
	if !h.globalLim.allow("global") || !h.ipLimiter.allow(clientIP) {
		w.Header().Set("Retry-After", "10")
		writeRelayJSON(w, http.StatusTooManyRequests, RelayResponse{Error: "rate_limit_exceeded"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, relayMaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req RelayRequest
	if err := dec.Decode(&req); err != nil {
		writeRelayJSON(w, http.StatusBadRequest, RelayResponse{Error: "invalid_json"})
		return
	}

	target, msg, err := validateRelayRequest(&req)
	if err != nil {
		writeRelayJSON(w, http.StatusBadRequest, RelayResponse{Error: err.Error()})
		return
	}

	sum := sha256.Sum256([]byte(target.Platform + ":" + target.PushToken))
	if !h.tokLimiter.allow(hex.EncodeToString(sum[:])) {
		w.Header().Set("Retry-After", "10")
		writeRelayJSON(w, http.StatusTooManyRequests, RelayResponse{Error: "token_rate_limit_exceeded"})
		return
	}

	var sender PushSender
	switch target.Platform {
	case "ios":
		sender = h.apns
	case "android":
		sender = h.fcm
	}
	if sender == nil {
		writeRelayJSON(w, http.StatusServiceUnavailable, RelayResponse{Error: "platform_not_configured"})
		return
	}

	tokenPrefix := target.PushToken
	if len(tokenPrefix) > 8 {
		tokenPrefix = tokenPrefix[:8]
	}

	sendErr := sender.Send(r.Context(), target, msg)
	durMs := h.now().Sub(start).Milliseconds()

	if sendErr == nil {
		h.logger.Info("push relay delivered",
			"platform", target.Platform,
			"token_prefix", tokenPrefix,
			"status", http.StatusOK,
			"duration_ms", durMs,
		)
		writeRelayJSON(w, http.StatusOK, RelayResponse{Status: "sent"})
		return
	}

	if errors.Is(sendErr, ErrInvalidPushToken) {
		h.logger.Info("push relay invalid token",
			"platform", target.Platform,
			"token_prefix", tokenPrefix,
			"status", http.StatusGone,
			"duration_ms", durMs,
		)
		writeRelayJSON(w, http.StatusGone, RelayResponse{Error: "invalid_push_token"})
		return
	}

	h.logger.Warn("push relay upstream failed",
		"platform", target.Platform,
		"token_prefix", tokenPrefix,
		"status", http.StatusBadGateway,
		"duration_ms", durMs,
		"err", sendErr,
	)
	writeRelayJSON(w, http.StatusBadGateway, RelayResponse{Error: "upstream_push_failed"})
}

func validateRelayRequest(req *RelayRequest) (PushTarget, PushMessage, error) {
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	token := strings.TrimSpace(req.PushToken)

	switch platform {
	case "ios":
		if !isValidIOSToken(token) {
			return PushTarget{}, PushMessage{}, errors.New("invalid_ios_token")
		}
	case "android":
		if !isValidAndroidToken(token) {
			return PushTarget{}, PushMessage{}, errors.New("invalid_android_token")
		}
	default:
		return PushTarget{}, PushMessage{}, errors.New("invalid_platform")
	}

	title := strings.TrimSpace(req.Title)
	titleLen := utf8.RuneCountInString(title)
	if titleLen == 0 || titleLen > 200 {
		return PushTarget{}, PushMessage{}, errors.New("invalid_title")
	}
	if titleLen > 120 {
		title = truncateRunes(title, 120)
	}

	body := strings.TrimSpace(req.Body)
	bodyLen := utf8.RuneCountInString(body)
	if bodyLen > 1000 {
		return PushTarget{}, PushMessage{}, errors.New("invalid_body")
	}
	if bodyLen > 500 {
		body = truncateRunes(body, 500)
	}

	interruption := strings.TrimSpace(req.InterruptionLevel)
	switch interruption {
	case "", "passive", "active", "time-sensitive":
	default:
		return PushTarget{}, PushMessage{}, errors.New("invalid_interruption_level")
	}

	priority := strings.ToUpper(strings.TrimSpace(req.Priority))
	switch priority {
	case "", "HIGH", "NORMAL":
	default:
		return PushTarget{}, PushMessage{}, errors.New("invalid_priority")
	}

	route := strings.TrimSpace(req.Data.Route)
	if route != "" {
		if len(route) > 128 || !strings.HasPrefix(route, "/") || strings.Contains(route, "..") || strings.ContainsAny(route, " \t\r\n") {
			return PushTarget{}, PushMessage{}, errors.New("invalid_route")
		}
	}
	data := req.Data
	data.Route = route

	return PushTarget{
			Platform:    platform,
			PushToken:   token,
			APNSSandbox: req.APNSSandbox,
		}, PushMessage{
			Title:             title,
			Body:              body,
			InterruptionLevel: interruption,
			Priority:          priority,
			Data:              data,
		}, nil
}

func isValidIOSToken(token string) bool {
	if len(token) < 64 || len(token) > 256 {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func isValidAndroidToken(token string) bool {
	if len(token) < 20 || len(token) > 512 {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if c <= 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func checkBearerToken(header, expected string) bool {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return false
	}
	got := strings.TrimSpace(header[len(prefix):])
	return subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func relayClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			return cf
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if first != "" {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeRelayJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type tokenBucket struct {
	tokens   float64
	lastSeen time.Time
}

type relayLimiter struct {
	ratePerSec float64
	burst      float64
	now        func() time.Time

	mu      sync.Mutex
	buckets map[string]*tokenBucket
	lastGC  time.Time
}

func newRelayLimiter(ratePerSec float64, burst int, nowFn func() time.Time) *relayLimiter {
	if ratePerSec <= 0 {
		ratePerSec = 1
	}
	if burst <= 0 {
		burst = 1
	}
	return &relayLimiter{
		ratePerSec: ratePerSec,
		burst:      float64(burst),
		now:        nowFn,
		buckets:    make(map[string]*tokenBucket),
		lastGC:     nowFn(),
	}
}

func (l *relayLimiter) allow(key string) bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastGC) >= time.Minute || len(l.buckets) >= relayMaxBuckets {
		for k, b := range l.buckets {
			if now.Sub(b.lastSeen) > relayBucketTTL {
				delete(l.buckets, k)
			}
		}
		l.lastGC = now
	}

	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= relayMaxBuckets {
			return false
		}
		l.buckets[key] = &tokenBucket{
			tokens:   l.burst - 1.0,
			lastSeen: now,
		}
		return true
	}

	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.ratePerSec
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
	}
	b.lastSeen = now
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}
