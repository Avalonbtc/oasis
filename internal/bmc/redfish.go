package bmc

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	defaultMaxTLSCache   = 64
	defaultRedfishLimit  = 4
	defaultRedfishWindow = 30 * time.Second
)

// Config holds BMC connection details (credentials decrypted transiently in memory).
type Config struct {
	Provider string `json:"provider"` // "redfish" | "ipmi"
	URL      string `json:"url"`
	Host     string `json:"host,omitempty"`
	Username string `json:"username"`
	Password string `json:"-"`
	CAPEM    string `json:"ca_pem,omitempty"`
	Insecure bool   `json:"insecure,omitempty"`
}

// SensorReading represents a normalized hardware sensor reading from Redfish or IPMI.
type SensorReading struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"` // "power" | "temp" | "fan" | "voltage" | "other"
	Reading *float64 `json:"reading,omitempty"`
	Unit    string   `json:"unit,omitempty"`
	Health  string   `json:"health,omitempty"`
}

// PowerSnapshot holds BMC-reported power state and instantaneous power telemetry.
type PowerSnapshot struct {
	State string   `json:"state,omitempty"`
	Watts *float64 `json:"watts,omitempty"`
}

// SensorsSnapshot is the persisted JSON envelope expected by both Web and Mobile clients.
type SensorsSnapshot struct {
	Items       []SensorReading `json:"items"`
	Unsupported []string        `json:"unsupported,omitempty"`
}

// TelemetryResult carries Redfish/IPMI readings along with explicit SensorCount.
type TelemetryResult struct {
	Power       PowerSnapshot   `json:"power"`
	Sensors     []SensorReading `json:"sensors"`
	SensorCount int             `json:"sensor_count"`
	Unsupported []string        `json:"unsupported,omitempty"`
}

type lruEntry struct {
	key    string
	client *http.Client
}

// TLSClientCache is a bounded LRU cache of *http.Client keyed distinctly by CA PEM vs nil vs Insecure.
type TLSClientCache struct {
	mu      sync.Mutex
	maxSize int
	ll      *list.List
	items   map[string]*list.Element
}

// NewTLSClientCache creates a bounded LRU TLS client cache.
func NewTLSClientCache(maxSize int) *TLSClientCache {
	if maxSize <= 0 {
		maxSize = defaultMaxTLSCache
	}
	return &TLSClientCache{
		maxSize: maxSize,
		ll:      list.New(),
		items:   make(map[string]*list.Element),
	}
}

func cacheKey(caPEM string, insecure bool) string {
	trimmed := strings.TrimSpace(caPEM)
	if trimmed == "" {
		if insecure {
			return "insecure:true"
		}
		return "system:default"
	}
	sum := sha256.Sum256([]byte(trimmed))
	return fmt.Sprintf("ca:%s:insecure:%v", hex.EncodeToString(sum[:]), insecure)
}

// Get returns a cached *http.Client or builds a new TLS-configured client.
func (c *TLSClientCache) Get(caPEM string, insecure bool) (*http.Client, error) {
	k := cacheKey(caPEM, insecure)
	c.mu.Lock()
	if el, ok := c.items[k]; ok {
		c.ll.MoveToFront(el)
		cl := el.Value.(*lruEntry).client
		c.mu.Unlock()
		return cl, nil
	}
	c.mu.Unlock()

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(caPEM) != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(caPEM)) {
			return nil, errors.New("invalid BMC CA PEM")
		}
		tlsCfg.RootCAs = pool
		tlsCfg.InsecureSkipVerify = false
	} else if insecure {
		tlsCfg.InsecureSkipVerify = true
	}

	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tlsCfg
	cl := &http.Client{Transport: tr}

	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[k]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(*lruEntry).client, nil
	}
	el := c.ll.PushFront(&lruEntry{key: k, client: cl})
	c.items[k] = el
	for c.ll.Len() > c.maxSize {
		oldest := c.ll.Back()
		if oldest == nil {
			break
		}
		c.ll.Remove(oldest)
		delete(c.items, oldest.Value.(*lruEntry).key)
	}
	return cl, nil
}

// Len returns the number of cached TLS clients.
func (c *TLSClientCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

// DefaultTLSCache is the shared bounded LRU cache for Redfish clients.
var DefaultTLSCache = NewTLSClientCache(defaultMaxTLSCache)

// CollectRedfish reads Chassis Power & Thermal endpoints with concurrency <= 4 per machine,
// a 30s total timeout, and graceful 404 skipping for individual sensor endpoints.
func CollectRedfish(ctx context.Context, cache *TLSClientCache, cfg Config) (TelemetryResult, error) {
	if cache == nil {
		cache = DefaultTLSCache
	}
	ctx, cancel := context.WithTimeout(ctx, defaultRedfishWindow)
	defer cancel()

	client, err := cache.Get(cfg.CAPEM, cfg.Insecure)
	if err != nil {
		return TelemetryResult{}, err
	}
	base := strings.TrimRight(cfg.URL, "/")

	var chassisList struct {
		Members []struct {
			ID string `json:"@odata.id"`
		} `json:"Members"`
	}
	if status, err := rfGetJSON(ctx, client, base+"/redfish/v1/Chassis", cfg, &chassisList); err != nil || status == http.StatusNotFound {
		if err != nil {
			return TelemetryResult{}, fmt.Errorf("redfish chassis list: %w", err)
		}
		return TelemetryResult{Sensors: []SensorReading{}}, nil
	}

	var mu sync.Mutex
	var sensors []SensorReading
	var totalWatts float64
	hasWatts := false

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(defaultRedfishLimit)

	for _, m := range chassisList.Members {
		memberID := m.ID
		g.Go(func() error {
			// Power endpoint (404 tolerated).
			var pwr struct {
				PowerControl []struct {
					Name                 string   `json:"Name"`
					PowerConsumedWatts   *float64 `json:"PowerConsumedWatts"`
				} `json:"PowerControl"`
			}
			if status, err := rfGetJSON(gctx, client, base+memberID+"/Power", cfg, &pwr); err == nil && status == http.StatusOK {
				mu.Lock()
				for _, pc := range pwr.PowerControl {
					if pc.PowerConsumedWatts != nil && *pc.PowerConsumedWatts > 0 {
						totalWatts += *pc.PowerConsumedWatts
						hasWatts = true
					}
					sensors = append(sensors, SensorReading{
						Name:    pc.Name,
						Kind:    "power",
						Reading: pc.PowerConsumedWatts,
						Unit:    "W",
					})
				}
				mu.Unlock()
			}

			// Thermal endpoint (404 tolerated).
			var therm struct {
				Temperatures []struct {
					Name            string   `json:"Name"`
					ReadingCelsius  *float64 `json:"ReadingCelsius"`
					Status          struct{ Health string } `json:"Status"`
				} `json:"Temperatures"`
				Fans []struct {
					Name    string   `json:"Name"`
					Reading *float64 `json:"Reading"`
					Units   string   `json:"ReadingUnits"`
					Status  struct{ Health string } `json:"Status"`
				} `json:"Fans"`
			}
			if status, err := rfGetJSON(gctx, client, base+memberID+"/Thermal", cfg, &therm); err == nil && status == http.StatusOK {
				mu.Lock()
				for _, t := range therm.Temperatures {
					sensors = append(sensors, SensorReading{
						Name:    t.Name,
						Kind:    "temp",
						Reading: t.ReadingCelsius,
						Unit:    "C",
						Health:  t.Status.Health,
					})
				}
				for _, f := range therm.Fans {
					sensors = append(sensors, SensorReading{
						Name:    f.Name,
						Kind:    "fan",
						Reading: f.Reading,
						Unit:    f.Units,
						Health:  f.Status.Health,
					})
				}
				mu.Unlock()
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return TelemetryResult{}, err
	}
	if sensors == nil {
		sensors = []SensorReading{}
	}
	res := TelemetryResult{
		Sensors:     sensors,
		SensorCount: len(sensors),
	}
	if hasWatts {
		res.Power.Watts = &totalWatts
	}
	return res, nil
}

// RedfishPowerAction invokes ComputerSystem.Reset on the first discovered Redfish system.
func RedfishPowerAction(ctx context.Context, cache *TLSClientCache, cfg Config, resetType string) error {
	if cache == nil {
		cache = DefaultTLSCache
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	client, err := cache.Get(cfg.CAPEM, cfg.Insecure)
	if err != nil {
		return err
	}
	base := strings.TrimRight(cfg.URL, "/")

	var systems struct {
		Members []struct {
			ID string `json:"@odata.id"`
		} `json:"Members"`
	}
	if _, err := rfGetJSON(ctx, client, base+"/redfish/v1/Systems", cfg, &systems); err != nil {
		return fmt.Errorf("redfish systems list: %w", err)
	}
	if len(systems.Members) == 0 {
		return errors.New("no Redfish ComputerSystem members found")
	}
	body, _ := json.Marshal(map[string]string{"ResetType": resetType})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+systems.Members[0].ID+"/Actions/ComputerSystem.Reset", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("redfish reset HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func rfGetJSON(ctx context.Context, client *http.Client, url string, cfg Config, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if cfg.Username != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return http.StatusNotFound, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("redfish GET %s returned HTTP %d", url, resp.StatusCode)
	}
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(out)
}
