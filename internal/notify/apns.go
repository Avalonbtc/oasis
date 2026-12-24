package notify

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	defaultAPNSProdEndpoint    = "https://api.push.apple.com"
	defaultAPNSSandboxEndpoint = "https://api.sandbox.push.apple.com"
	apnsJWTRefreshWindow       = 45 * time.Minute
)

// APNSConfig configures direct HTTP/2 ES256 (.p8) push delivery to Apple Push Notification service.
type APNSConfig struct {
	KeyID              string
	TeamID             string
	BundleID           string
	PrivateKeyPath     string
	PrivateKeyPEM      []byte
	ProxyURL           string
	ProductionEndpoint string
	SandboxEndpoint    string
	HTTPClient         *http.Client
	Now                func() time.Time
}

// APNSSender implements PushSender using APNs HTTP/2 token authentication (.p8 ES256 JWT).
type APNSSender struct {
	cfg     APNSConfig
	privKey *ecdsa.PrivateKey
	client  *http.Client
	now     func() time.Time

	mu       sync.Mutex
	cached   string
	cachedAt time.Time
}

// NewAPNSSender validates configuration and parses the ECDSA P-256 .p8 private key.
func NewAPNSSender(cfg APNSConfig) (*APNSSender, error) {
	if cfg.KeyID == "" || cfg.TeamID == "" || cfg.BundleID == "" {
		return nil, errors.New("APNS key_id, team_id, and bundle_id are required")
	}
	pemBytes := cfg.PrivateKeyPEM
	if len(pemBytes) == 0 && cfg.PrivateKeyPath != "" {
		var err error
		pemBytes, err = os.ReadFile(cfg.PrivateKeyPath)
		if err != nil {
			return nil, fmt.Errorf("read APNs .p8 key: %w", err)
		}
	}
	if len(pemBytes) == 0 {
		return nil, errors.New("APNS private key is required")
	}

	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("invalid APNs .p8 PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse APNs PKCS8 key: %w", err)
	}
	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNs .p8 key must be ECDSA P-256")
	}

	if cfg.ProductionEndpoint == "" {
		cfg.ProductionEndpoint = defaultAPNSProdEndpoint
	}
	if cfg.SandboxEndpoint == "" {
		cfg.SandboxEndpoint = defaultAPNSSandboxEndpoint
	}
	client := cfg.HTTPClient
	if client == nil {
		client, err = NewPushHTTPClient(cfg.ProxyURL, true, 15*time.Second)
		if err != nil {
			return nil, err
		}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}

	return &APNSSender{
		cfg:     cfg,
		privKey: ecKey,
		client:  client,
		now:     nowFn,
	}, nil
}

func (s *APNSSender) jwtToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.cached != "" && now.Sub(s.cachedAt) < apnsJWTRefreshWindow {
		return s.cached, nil
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": s.cfg.TeamID,
		"iat": now.Unix(),
	})
	tok.Header["kid"] = s.cfg.KeyID
	signed, err := tok.SignedString(s.privKey)
	if err != nil {
		return "", fmt.Errorf("sign APNs JWT: %w", err)
	}
	s.cached = signed
	s.cachedAt = now
	return signed, nil
}

// BundleID returns the configured Apple APNs topic / bundle identifier.
func (s *APNSSender) BundleID() string { return s.cfg.BundleID }

// Send dispatches an alert push notification over HTTP/2 to APNs.
func (s *APNSSender) Send(ctx context.Context, target PushTarget, msg PushMessage) error {
	tok, err := s.jwtToken()
	if err != nil {
		return err
	}

	interruption := msg.InterruptionLevel
	if interruption == "" {
		interruption = "time-sensitive"
	}
	bodyMap := map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{
				"title": msg.Title,
				"body":  msg.Body,
			},
			"sound":              "default",
			"interruption-level": interruption,
			"mutable-content":    1,
		},
		"type":  msg.Data.Type,
		"count": msg.Data.Count,
		"group": msg.Data.Group,
		"route": msg.Data.Route,
	}
	if msg.Data.Event != "" {
		bodyMap["event"] = msg.Data.Event
	}
	if msg.Data.DeliveryID != "" {
		bodyMap["delivery_id"] = msg.Data.DeliveryID
	}
	if msg.Data.MachineID != "" {
		bodyMap["machine_id"] = msg.Data.MachineID
	}
	if msg.Data.OfflineSince != "" {
		bodyMap["offline_since"] = msg.Data.OfflineSince
	}

	raw, err := json.Marshal(bodyMap)
	if err != nil {
		return err
	}

	endpoint := s.cfg.ProductionEndpoint
	if target.APNSSandbox {
		endpoint = s.cfg.SandboxEndpoint
	}
	url := strings.TrimRight(endpoint, "/") + "/3/device/" + target.PushToken

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "bearer "+tok)
	req.Header.Set("apns-topic", s.cfg.BundleID)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("content-type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("apns request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var apnsErr struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(errBody, &apnsErr)
		reason := strings.TrimSpace(apnsErr.Reason)
		if resp.StatusCode == http.StatusGone ||
			(resp.StatusCode == http.StatusBadRequest && (reason == "BadDeviceToken" || reason == "DeviceTokenNotForTopic")) {
			return fmt.Errorf("apns HTTP %d (%s): %w: %s", resp.StatusCode, reason, ErrInvalidPushToken, strings.TrimSpace(string(errBody)))
		}
		if reason != "" {
			return fmt.Errorf("apns HTTP %d (%s): %s", resp.StatusCode, reason, strings.TrimSpace(string(errBody)))
		}
		return fmt.Errorf("apns HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}
