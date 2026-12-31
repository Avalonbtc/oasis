package notify

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	fcmScope        = "https://www.googleapis.com/auth/firebase.messaging"
	defaultTokenURI = "https://oauth2.googleapis.com/token"
)

// FCMConfig configures direct FCM HTTP v1 delivery using a Google Service Account JSON.
type FCMConfig struct {
	ProjectID       string
	CredentialsFile string
	CredentialsJSON []byte
	ProxyURL        string
	Endpoint        string
	HTTPClient      *http.Client
	Now             func() time.Time
}

type serviceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
	ProjectID   string `json:"project_id"`
}

// FCMSender implements PushSender using FCM HTTP v1 + RS256 OAuth2 JWT token exchange.
type FCMSender struct {
	projectID string
	endpoint  string
	sa        serviceAccount
	privKey   *rsa.PrivateKey
	client    *http.Client
	now       func() time.Time

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

// NewFCMSender validates configuration and parses the Service Account private key.
func NewFCMSender(cfg FCMConfig) (*FCMSender, error) {
	raw := cfg.CredentialsJSON
	if len(raw) == 0 && cfg.CredentialsFile != "" {
		var err error
		raw, err = os.ReadFile(cfg.CredentialsFile)
		if err != nil {
			return nil, fmt.Errorf("read FCM credentials file: %w", err)
		}
	}
	if len(raw) == 0 {
		return nil, errors.New("FCM service account credentials are required")
	}

	var sa serviceAccount
	if err := json.Unmarshal(raw, &sa); err != nil {
		return nil, fmt.Errorf("parse FCM service account JSON: %w", err)
	}
	if sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, errors.New("FCM service account missing client_email or private_key")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = defaultTokenURI
	}

	block, _ := pem.Decode([]byte(sa.PrivateKey))
	if block == nil {
		return nil, errors.New("invalid FCM private_key PEM")
	}
	var rsaKey *rsa.PrivateKey
	if pk, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		k, ok := pk.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("FCM private_key is not RSA")
		}
		rsaKey = k
	} else if pk, err2 := x509.ParsePKCS1PrivateKey(block.Bytes); err2 == nil {
		rsaKey = pk
	} else {
		return nil, fmt.Errorf("parse FCM private_key: %w", err)
	}

	projectID := cfg.ProjectID
	if projectID == "" {
		projectID = sa.ProjectID
	}
	if projectID == "" {
		return nil, errors.New("FCM project_id is required")
	}

	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", projectID)
	}

	client := cfg.HTTPClient
	if client == nil {
		var err error
		client, err = NewPushHTTPClient(cfg.ProxyURL, true, 15*time.Second)
		if err != nil {
			return nil, err
		}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}

	return &FCMSender{
		projectID: projectID,
		endpoint:  endpoint,
		sa:        sa,
		privKey:   rsaKey,
		client:    client,
		now:       nowFn,
	}, nil
}

func (s *FCMSender) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	if s.token != "" && s.now().Before(s.expiresAt) {
		tok := s.token
		s.mu.Unlock()
		return tok, nil
	}
	s.mu.Unlock()

	now := s.now()
	assertion := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   s.sa.ClientEmail,
		"scope": fcmScope,
		"aud":   s.sa.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	signed, err := assertion.SignedString(s.privKey)
	if err != nil {
		return "", fmt.Errorf("sign FCM OAuth2 assertion: %w", err)
	}

	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {signed},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.sa.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fcm oauth token exchange: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("fcm oauth HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return "", err
	}
	if tr.AccessToken == "" {
		return "", errors.New("fcm oauth response missing access_token")
	}
	ttl := time.Duration(tr.ExpiresIn) * time.Second
	if ttl > time.Minute {
		ttl -= time.Minute
	}

	s.mu.Lock()
	s.token = tr.AccessToken
	s.expiresAt = now.Add(ttl)
	s.mu.Unlock()
	return tr.AccessToken, nil
}

// ProjectID returns the configured Firebase project ID.
func (s *FCMSender) ProjectID() string { return s.projectID }

// Send dispatches a HIGH-priority Android push notification via FCM HTTP v1.
func (s *FCMSender) Send(ctx context.Context, target PushTarget, msg PushMessage) error {
	tok, err := s.accessToken(ctx)
	if err != nil {
		return err
	}
	priority := msg.Priority
	if priority == "" {
		priority = "HIGH"
	}

	dataMap := map[string]string{
		"type":  msg.Data.Type,
		"count": strconv.Itoa(msg.Data.Count),
		"group": msg.Data.Group,
		"route": msg.Data.Route,
	}
	if msg.Data.Event != "" {
		dataMap["event"] = msg.Data.Event
	}
	if msg.Data.DeliveryID != "" {
		dataMap["delivery_id"] = msg.Data.DeliveryID
	}
	if msg.Data.MachineID != "" {
		dataMap["machine_id"] = msg.Data.MachineID
	}
	if msg.Data.OfflineSince != "" {
		dataMap["offline_since"] = msg.Data.OfflineSince
	}

	channelID := "oasis_alerts_critical"
	notifColor := "#F0555F"
	switch msg.Data.Event {
	case "recovered":
		channelID = "oasis_alerts_recovery"
		notifColor = "#10B981"
	case "overheat":
		notifColor = "#FFAD5C"
	}

	androidNotif := map[string]any{
		"channel_id": channelID,
		"icon":       "ic_stat_oasis",
		"color":      notifColor,
		"sound":      "default",
	}
	if msg.Data.DeliveryID != "" {
		androidNotif["tag"] = msg.Data.DeliveryID
	}

	payload := map[string]any{
		"message": map[string]any{
			"token": target.PushToken,
			"notification": map[string]string{
				"title": msg.Title,
				"body":  msg.Body,
			},
			"android": map[string]any{
				"priority":     priority,
				"notification": androidNotif,
			},
			"data": dataMap,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("fcm send request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusUnauthorized {
			s.mu.Lock()
			if s.token == tok {
				s.token = ""
				s.expiresAt = time.Time{}
			}
			s.mu.Unlock()
		}
		errCode := parseFCMErrorCode(errBody)
		if errCode == "UNREGISTERED" || (resp.StatusCode == http.StatusNotFound && (errCode == "NOT_FOUND" || errCode == "")) {
			return fmt.Errorf("fcm HTTP %d (%s): %w: %s", resp.StatusCode, errCode, ErrInvalidPushToken, strings.TrimSpace(string(errBody)))
		}
		if errCode != "" {
			return fmt.Errorf("fcm HTTP %d (%s): %s", resp.StatusCode, errCode, strings.TrimSpace(string(errBody)))
		}
		return fmt.Errorf("fcm HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}

func parseFCMErrorCode(raw []byte) string {
	var parsed struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return ""
	}
	for _, d := range parsed.Error.Details {
		if code := strings.TrimSpace(d.ErrorCode); code != "" {
			return code
		}
	}
	return strings.TrimSpace(parsed.Error.Status)
}
