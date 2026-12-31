package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

// TelemetryReader provides read/dismiss access for history, messages, BMC, BIOS, and audit endpoints.
type TelemetryReader interface {
	ListAuditEvents(ctx context.Context, limit, offset int) ([]domain.AuditEvent, error)
	ListMachineEvents(ctx context.Context, machineID string, unreadOnly bool, limit int) ([]map[string]any, error)
	DismissMessage(ctx context.Context, machineID, messageKey string) error
	ClearMessages(ctx context.Context, machineID string) error
	GetBIOSSnapshot(ctx context.Context, machineID string) (json.RawMessage, error)
	ListHistory(ctx context.Context, machineID, kind string, from, to time.Time, limit int) ([]json.RawMessage, error)
}

type bootstrapOutput struct {
	Body struct {
		User struct {
			UserID    string `json:"user_id"`
			Username  string `json:"username"`
			CSRFToken string `json:"csrf_token,omitempty"`
		} `json:"user"`
		Farms       []fleet.FarmView    `json:"farms"`
		Machines    []fleet.MachineView `json:"machines"`
		OnlineCount int                 `json:"online_count"`
		TotalCount  int                 `json:"total_count"`
	}
}

type telemetryOutput struct {
	Body struct {
		Machines    []fleet.MachineView `json:"machines"`
		OnlineCount int                 `json:"online_count"`
		TotalCount  int                 `json:"total_count"`
	}
}

type historyInput struct {
	ID    string `path:"id"`
	Kind  string `query:"kind" enum:"system,mining,power,sensors" default:"system"`
	Hours int    `query:"hours" default:"24" minimum:"1" maximum:"720"`
	Limit int    `query:"limit" default:"300" maximum:"2000"`
}

type historyOutput struct {
	Body struct {
		Samples []json.RawMessage `json:"samples"`
	}
}

type fleetHistoryInput struct {
	FarmID string `query:"farm_id"`
	Coin   string `query:"coin"`
	Hours  int    `query:"hours" default:"24" minimum:"1" maximum:"168"`
	Limit  int    `query:"limit" default:"96" minimum:"10" maximum:"240"`
}

type fleetHistoryCoin struct {
	Coin      string  `json:"coin"`
	Algorithm string  `json:"algorithm,omitempty"`
	CurrentHS float64 `json:"current_hs"`
	Rigs      int     `json:"rigs"`
	IsGPU     bool    `json:"is_gpu"`
}

type fleetHistoryPoint struct {
	At   time.Time `json:"at"`
	HS   float64   `json:"hs"`
	Rigs int       `json:"rigs"`
}

type fleetHistoryBody struct {
	Hours     int                 `json:"hours"`
	Coin      string              `json:"coin"`
	Algorithm string              `json:"algorithm,omitempty"`
	CurrentHS float64             `json:"current_hs"`
	AvgHS     float64             `json:"avg_hs"`
	MinHS     float64             `json:"min_hs"`
	MaxHS     float64             `json:"max_hs"`
	DeltaPct  float64             `json:"delta_pct"`
	Coins     []fleetHistoryCoin  `json:"coins"`
	Points    []fleetHistoryPoint `json:"points"`
}

type fleetHistoryOutput struct {
	Body fleetHistoryBody
}

type fleetHistCacheEntry struct {
	body      fleetHistoryBody
	expiresAt time.Time
}

type fleetHistoryCache struct {
	ttl     time.Duration
	mu      sync.Mutex
	entries map[string]fleetHistCacheEntry
	sf      singleflight.Group
}

func newFleetHistoryCache(ttl time.Duration) *fleetHistoryCache {
	return &fleetHistoryCache{
		ttl:     ttl,
		entries: make(map[string]fleetHistCacheEntry),
	}
}

func (c *fleetHistoryCache) get(key string, now time.Time) (fleetHistoryBody, bool) {
	if c == nil {
		return fleetHistoryBody{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok || now.After(ent.expiresAt) {
		return fleetHistoryBody{}, false
	}
	return ent.body, true
}

func (c *fleetHistoryCache) set(key string, body fleetHistoryBody, now time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) > 64 {
		for k, v := range c.entries {
			if now.After(v.expiresAt) {
				delete(c.entries, k)
			}
		}
	}
	c.entries[key] = fleetHistCacheEntry{
		body:      body,
		expiresAt: now.Add(c.ttl),
	}
}

type messagesInput struct {
	ID     string `path:"id"`
	Unread bool   `query:"unread" default:"false"`
	Limit  int    `query:"limit" default:"100" maximum:"500"`
}

type messagesOutput struct {
	Body struct {
		Messages []map[string]any `json:"messages"`
	}
}

type dismissMessageInput struct {
	ID        string `path:"id"`
	CSRFToken string `header:"X-CSRF-Token"`
	Body      struct {
		MessageKey string `json:"message_key" minLength:"1"`
	}
}

type bmcKindInput struct {
	ID   string `path:"id"`
	Kind string `path:"kind" enum:"power,sensors,summary,events"`
}

type bmcKindOutput struct {
	Body struct {
		Kind        string          `json:"kind"`
		SensorCount int             `json:"sensor_count"`
		Data        json.RawMessage `json:"data,omitempty"`
		ObservedAt  *time.Time      `json:"observed_at,omitempty"`
	}
}

type biosOutput struct {
	Body struct {
		Snapshot json.RawMessage `json:"snapshot,omitempty"`
	}
}

type auditInput struct {
	Limit  int `query:"limit" default:"100" maximum:"500"`
	Offset int `query:"offset" default:"0" minimum:"0"`
}

type auditOutput struct {
	Body struct {
		Events []domain.AuditEvent `json:"events"`
	}
}

var validInstanceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type instanceLogInput struct {
	ID   string `path:"id"`
	Inst string `path:"inst"`
}

type instanceLogOutput struct {
	Body struct {
		Instance string `json:"instance"`
		Log      string `json:"log"`
	}
}

// CacheEpoch is a lock-free monotonic invalidation counter shared with background event hooks.
type CacheEpoch struct {
	v atomic.Uint64
}

func (e *CacheEpoch) Bump() uint64 {
	if e == nil {
		return 0
	}
	return e.v.Add(1)
}

func (e *CacheEpoch) Load() uint64 {
	if e == nil {
		return 0
	}
	return e.v.Load()
}

type telemetrySnapshot struct {
	rawJSON   []byte
	gzJSON    []byte
	etag      string
	epoch     uint64
	createdAt time.Time
}

type telemetrySnapshotCache struct {
	mu    sync.Mutex
	ttl   time.Duration
	epoch *CacheEpoch
	sf    singleflight.Group
	snap  *telemetrySnapshot
}

func newTelemetrySnapshotCache(ttl time.Duration, epoch *CacheEpoch) *telemetrySnapshotCache {
	if ttl <= 0 {
		ttl = 2 * time.Second
	}
	if epoch == nil {
		epoch = &CacheEpoch{}
	}
	return &telemetrySnapshotCache{ttl: ttl, epoch: epoch}
}

func (c *telemetrySnapshotCache) invalidate() {
	if c == nil {
		return
	}
	c.epoch.Bump()
	c.mu.Lock()
	c.snap = nil
	c.mu.Unlock()
}

func (s *server) getOrBuildTelemetrySnapshot(ctx context.Context) (*telemetrySnapshot, error) {
	c := s.telCache
	ep := c.epoch.Load()
	now := s.now()
	c.mu.Lock()
	if c.snap != nil && c.snap.epoch == ep && now.Sub(c.snap.createdAt) < c.ttl {
		snap := c.snap
		c.mu.Unlock()
		return snap, nil
	}
	c.mu.Unlock()

	v, err, _ := c.sf.Do("telemetry", func() (any, error) {
		ep2 := c.epoch.Load()
		now2 := s.now()
		c.mu.Lock()
		if c.snap != nil && c.snap.epoch == ep2 && now2.Sub(c.snap.createdAt) < c.ttl {
			snap := c.snap
			c.mu.Unlock()
			return snap, nil
		}
		c.mu.Unlock()

		buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()

		items, err := s.fleet.ListMachines(buildCtx)
		if err != nil {
			return nil, err
		}
		s.overlayLiveTelemetry(items)
		online := 0
		for i := range items {
			if items[i].Status.Online {
				online++
			}
			items[i].Status.Sensors = nil
		}
		payload := struct {
			Machines    []fleet.MachineView `json:"machines"`
			OnlineCount int                 `json:"online_count"`
			TotalCount  int                 `json:"total_count"`
		}{
			Machines:    items,
			OnlineCount: online,
			TotalCount:  len(items),
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		var gzBuf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
		_, _ = zw.Write(raw)
		_ = zw.Close()

		sum := sha256.Sum256(raw)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`
		snap := &telemetrySnapshot{
			rawJSON:   raw,
			gzJSON:    gzBuf.Bytes(),
			etag:      etag,
			epoch:     ep2,
			createdAt: s.now(),
		}
		if c.epoch.Load() == ep2 {
			c.mu.Lock()
			if c.epoch.Load() == ep2 {
				c.snap = snap
			}
			c.mu.Unlock()
		}
		return snap, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*telemetrySnapshot), nil
}

// telemetryCacheMiddleware serves GET /api/v1/telemetry from a 2s pre-serialized,
// pre-gzipped snapshot with ETag/304 support, and invalidates on fleet mutations.
func (s *server) telemetryCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			(strings.HasPrefix(r.URL.Path, "/api/v1/machines") || strings.HasPrefix(r.URL.Path, "/api/v1/farms")) {
			next.ServeHTTP(w, r)
			s.telCache.invalidate()
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/telemetry" && s.fleet != nil && s.telCache != nil {
			if _, err := requireAuth(r.Context()); err != nil {
				next.ServeHTTP(w, r)
				return
			}
			snap, err := s.getOrBuildTelemetrySnapshot(r.Context())
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("ETag", snap.etag)
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Add("Vary", "Accept-Encoding")
			if r.Header.Get("If-None-Match") == snap.etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				w.Header().Set("Content-Encoding", "gzip")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(snap.gzJSON)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(snap.rawJSON)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) overlayLiveTelemetry(items []fleet.MachineView) {
	if s.hub == nil {
		return
	}
	now := s.now().UTC()
	checkLive := !s.hub.IsStartupGraceActive()
	for i := range items {
		mid, err := uuid.Parse(items[i].ID)
		if err != nil {
			continue
		}
		if checkLive && items[i].Status.Online && !s.hub.IsConnectedOrInGrace(mid) {
			items[i].Status.Online = false
			if items[i].Status.OfflineSince == nil {
				if items[i].Status.LastHeartbeatAt != nil && !items[i].Status.LastHeartbeatAt.IsZero() {
					t := *items[i].Status.LastHeartbeatAt
					items[i].Status.OfflineSince = &t
				} else if items[i].Status.LastOnlineAt != nil && !items[i].Status.LastOnlineAt.IsZero() {
					t := *items[i].Status.LastOnlineAt
					items[i].Status.OfflineSince = &t
				} else {
					t := now
					items[i].Status.OfflineSince = &t
				}
			}
			if items[i].Status.OfflineReason == "" {
				items[i].Status.OfflineReason = string(domain.OfflineReasonHeartbeatTimeout)
			}
			continue
		}
		if !items[i].Status.Online {
			continue
		}
		snap, ok := s.hub.LiveTelemetry(mid)
		if !ok {
			continue
		}
		if len(snap.System) > 0 && (items[i].Status.SystemObservedAt == nil || snap.SystemObservedAt.After(*items[i].Status.SystemObservedAt)) {
			items[i].Status.System = snap.System
			t := snap.SystemObservedAt
			items[i].Status.SystemObservedAt = &t
		}
		if len(snap.Mining) > 0 && (items[i].Status.MiningObservedAt == nil || snap.MiningObservedAt.After(*items[i].Status.MiningObservedAt)) {
			items[i].Status.Mining = snap.Mining
			t := snap.MiningObservedAt
			items[i].Status.MiningObservedAt = &t
		}
		if !snap.LastHeartbeatAt.IsZero() && (items[i].Status.LastHeartbeatAt == nil || snap.LastHeartbeatAt.After(*items[i].Status.LastHeartbeatAt)) {
			t := snap.LastHeartbeatAt
			items[i].Status.LastHeartbeatAt = &t
		}
	}
}

func (s *server) registerTelemetryRoutes(api huma.API) {
	sec := []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "get-bootstrap",
		Method:      http.MethodGet,
		Path:        "/api/v1/bootstrap",
		Summary:     "Combined initial session, farms, and fleet telemetry in a single round-trip",
		Tags:        []string{"telemetry"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*bootstrapOutput, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &bootstrapOutput{}
		out.Body.User.UserID = ac.Principal.UserID
		out.Body.User.Username = ac.Principal.Username
		out.Body.User.CSRFToken = ac.CSRFToken
		if s.fleet != nil {
			farms, err := s.fleet.ListFarms(ctx)
			if err != nil {
				return nil, mapDomainError(err, s.logger)
			}
			if farms == nil {
				farms = []fleet.FarmView{}
			} else if ac.Principal.Role.IsReadOnly() {
				for i := range farms {
					farms[i].FarmHash = ""
				}
			}
			out.Body.Farms = farms

			items, err := s.fleet.ListMachines(ctx)
			if err != nil {
				return nil, mapDomainError(err, s.logger)
			}
			s.overlayLiveTelemetry(items)
			online := 0
			for i := range items {
				if items[i].Status.Online {
					online++
				}
				items[i].Status.Sensors = nil
			}
			out.Body.Machines = items
			out.Body.OnlineCount = online
			out.Body.TotalCount = len(items)
		} else {
			out.Body.Farms = []fleet.FarmView{}
			out.Body.Machines = []fleet.MachineView{}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-telemetry",
		Method:      http.MethodGet,
		Path:        "/api/v1/telemetry",
		Summary:     "Get fleet telemetry including machine_status and sensor_count",
		Tags:        []string{"telemetry"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*telemetryOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		items, err := s.fleet.ListMachines(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		s.overlayLiveTelemetry(items)
		online := 0
		for i := range items {
			if items[i].Status.Online {
				online++
			}
			// Keep sensor_count on fleet list responses; omit heavy per-sensor arrays.
			items[i].Status.Sensors = nil
		}
		out := &telemetryOutput{}
		out.Body.Machines = items
		out.Body.OnlineCount = online
		out.Body.TotalCount = len(items)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-machine-history",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines/{id}/history",
		Summary:     "Get historical metrics for a machine",
		Tags:        []string{"telemetry"},
		Security:    sec,
	}, func(ctx context.Context, in *historyInput) (*historyOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &historyOutput{}
		if s.telemetry == nil {
			out.Body.Samples = []json.RawMessage{}
			return out, nil
		}
		to := s.now().UTC()
		from := to.Add(-time.Duration(in.Hours) * time.Hour)
		samples, err := s.telemetry.ListHistory(ctx, in.ID, in.Kind, from, to, in.Limit)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out.Body.Samples = samples
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-fleet-history",
		Method:      http.MethodGet,
		Path:        "/api/v1/telemetry/history",
		Summary:     "Get aggregated multi-coin historical hashrate curve for a farm",
		Tags:        []string{"telemetry"},
		Security:    sec,
	}, func(ctx context.Context, in *fleetHistoryInput) (*fleetHistoryOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		hours := in.Hours
		if hours <= 0 {
			hours = 24
		} else if hours > 168 {
			hours = 168
		}
		limit := in.Limit
		if limit < 10 {
			limit = 96
		} else if limit > 240 {
			limit = 240
		}
		farmID := strings.TrimSpace(in.FarmID)
		reqCoin := strings.ToUpper(strings.TrimSpace(in.Coin))
		cacheKey := farmID + "|" + reqCoin + "|" + strconv.Itoa(hours) + "|" + strconv.Itoa(limit)

		now := s.now().UTC()
		if cached, ok := s.fleetHistCache.get(cacheKey, now); ok {
			return &fleetHistoryOutput{Body: cached}, nil
		}

		res, err, _ := s.fleetHistCache.sf.Do(cacheKey, func() (any, error) {
			if cached, ok := s.fleetHistCache.get(cacheKey, s.now().UTC()); ok {
				return cached, nil
			}
			body, err := s.computeFleetHistory(ctx, farmID, reqCoin, hours, limit, s.now().UTC())
			if err != nil {
				return fleetHistoryBody{}, err
			}
			s.fleetHistCache.set(cacheKey, body, s.now().UTC())
			return body, nil
		})
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		return &fleetHistoryOutput{Body: res.(fleetHistoryBody)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-machine-messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines/{id}/messages",
		Summary:     "Get structured machine events/messages",
		Tags:        []string{"telemetry"},
		Security:    sec,
	}, func(ctx context.Context, in *messagesInput) (*messagesOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &messagesOutput{}
		if s.telemetry == nil {
			out.Body.Messages = []map[string]any{}
			return out, nil
		}
		msgs, err := s.telemetry.ListMachineEvents(ctx, in.ID, in.Unread, in.Limit)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out.Body.Messages = msgs
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "dismiss-machine-message",
		Method:        http.MethodPost,
		Path:          "/api/v1/machines/{id}/messages/dismiss",
		Summary:       "Dismiss a machine message",
		Tags:          []string{"telemetry"},
		DefaultStatus: http.StatusNoContent,
		Security:      sec,
	}, func(ctx context.Context, in *dismissMessageInput) (*struct{}, error) {
		ac, err := requireAuth(ctx)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if err := requireCSRFIfWeb(ac, in.CSRFToken); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		if s.telemetry != nil {
			if err := s.telemetry.DismissMessage(ctx, in.ID, in.Body.MessageKey); err != nil {
				return nil, mapDomainError(err, s.logger)
			}
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-instance-log",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines/{id}/instances/{inst}/log",
		Summary:     "Read recent miner instance log from connected agent",
		Tags:        []string{"telemetry"},
		Security:    sec,
	}, func(ctx context.Context, in *instanceLogInput) (*instanceLogOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		mid, err := uuid.Parse(in.ID)
		if err != nil {
			return nil, mapDomainError(domain.NewError(domain.ErrNotFound, "machine not found"), s.logger)
		}
		if !validInstanceNameRe.MatchString(in.Inst) {
			return nil, mapDomainError(domain.NewError(domain.ErrValidation, "invalid instance name"), s.logger)
		}
		if s.hub == nil || !s.hub.IsConnected(mid) {
			return nil, mapDomainError(domain.NewError(domain.ErrConflict, "machine agent is offline"), s.logger)
		}

		streamID := uuid.NewString()
		chunkCh := make(chan string, 16)
		logDone := make(chan struct{})
		s.hub.RegisterStreamForMachine(streamID, mid, func(env protocol.Envelope) {
			if env.Type != protocol.MsgLogChunk {
				return
			}
			p, err := protocol.UnmarshalPayload[protocol.LogChunkPayload](env)
			if err != nil {
				return
			}
			select {
			case chunkCh <- p.Data:
			default:
			}
		}, func() {
			select {
			case <-logDone:
			default:
				close(logDone)
			}
		})
		defer s.hub.UnregisterStream(streamID)

		if err := s.hub.SendFrame(ctx, mid, protocol.MsgLogStart, streamID, protocol.LogStartPayload{
			StreamID:  streamID,
			Instance:  in.Inst,
			TailLines: 200,
		}); err != nil {
			return nil, mapDomainError(domain.WrapError(domain.ErrInternal, "start log stream", err), s.logger)
		}
		defer func() {
			_ = s.hub.SendFrame(context.Background(), mid, protocol.MsgLogStop, streamID, protocol.LogStopPayload{StreamID: streamID})
		}()

		const maxLogBytes = 512 * 1024
		var b strings.Builder
		idleTimer := time.NewTimer(1500 * time.Millisecond)
		defer idleTimer.Stop()
		totalTimer := time.NewTimer(5 * time.Second)
		defer totalTimer.Stop()
	collect:
		for {
			select {
			case chunk := <-chunkCh:
				rem := maxLogBytes - b.Len()
				if rem <= 0 {
					break collect
				}
				if len(chunk) > rem {
					b.WriteString(chunk[:rem])
					break collect
				}
				b.WriteString(chunk)
				// Drain immediately available follow-up chunks without blocking.
				if !idleTimer.Stop() {
					select {
					case <-idleTimer.C:
					default:
					}
				}
				idleTimer.Reset(150 * time.Millisecond)
			case <-idleTimer.C:
				break collect
			case <-totalTimer.C:
				break collect
			case <-logDone:
				break collect
			case <-ctx.Done():
				break collect
			}
		}

		out := &instanceLogOutput{}
		out.Body.Instance = in.Inst
		out.Body.Log = b.String()
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-machine-bmc",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines/{id}/bmc/{kind}",
		Summary:     "Get BMC power/sensors snapshot including sensor_count",
		Tags:        []string{"bmc"},
		Security:    sec,
	}, func(ctx context.Context, in *bmcKindInput) (*bmcKindOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		m, err := s.fleet.GetMachine(ctx, in.ID)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &bmcKindOutput{}
		out.Body.Kind = in.Kind
		out.Body.SensorCount = m.Status.SensorCount
		switch in.Kind {
		case "power":
			out.Body.Data = m.Status.Power
			out.Body.ObservedAt = m.Status.PowerObservedAt
		case "sensors", "summary":
			out.Body.Data = m.Status.Sensors
			out.Body.ObservedAt = m.Status.SensorsObservedAt
		case "events":
			out.Body.Data = json.RawMessage(`{"items":[]}`)
			out.Body.ObservedAt = m.Status.SensorsObservedAt
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-machine-bios",
		Method:      http.MethodGet,
		Path:        "/api/v1/machines/{id}/bios",
		Summary:     "Get cached Supermicro SUM BIOS snapshot",
		Tags:        []string{"bmc"},
		Security:    sec,
	}, func(ctx context.Context, in *machineIDInput) (*biosOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &biosOutput{}
		if s.telemetry != nil {
			raw, err := s.telemetry.GetBIOSSnapshot(ctx, in.ID)
			if err != nil {
				return nil, mapDomainError(err, s.logger)
			}
			out.Body.Snapshot = raw
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-audit-events",
		Method:      http.MethodGet,
		Path:        "/api/v1/audit",
		Summary:     "List audit log events",
		Tags:        []string{"audit"},
		Security:    sec,
	}, func(ctx context.Context, in *auditInput) (*auditOutput, error) {
		if _, err := requireAuth(ctx); err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out := &auditOutput{}
		if s.telemetry == nil {
			out.Body.Events = []domain.AuditEvent{}
			return out, nil
		}
		evs, err := s.telemetry.ListAuditEvents(ctx, in.Limit, in.Offset)
		if err != nil {
			return nil, mapDomainError(err, s.logger)
		}
		out.Body.Events = evs
		return out, nil
	})
}

type histMiningInst struct {
	Instance string `json:"instance"`
	Stats    *struct {
		Coin       string   `json:"coin"`
		Algorithm  string   `json:"algorithm"`
		HashrateHS *float64 `json:"hashrate_hs"`
	} `json:"stats"`
	ConfiguredCoin string `json:"configured_coin"`
	ConfiguredAlgo string `json:"configured_algo"`
}

func inferCoinFromAlgo(algo string) string {
	a := strings.ToLower(strings.TrimSpace(algo))
	switch {
	case a == "rx/0" || strings.HasPrefix(a, "randomx"):
		return "XMR"
	case strings.Contains(a, "pyrinhash"):
		return "PRL"
	case strings.Contains(a, "kawpow"):
		return "RVN"
	case strings.Contains(a, "kheavyhash"):
		return "KAS"
	case strings.Contains(a, "autolykos2"):
		return "ERG"
	case strings.Contains(a, "etchash"):
		return "ETC"
	case strings.Contains(a, "ethash"):
		return "ETH"
	case strings.Contains(a, "octopus"):
		return "CFX"
	case strings.Contains(a, "nexapow"):
		return "NEXA"
	case strings.Contains(a, "karlsenhash"):
		return "KLS"
	case strings.Contains(a, "sha512256d"):
		return "RXD"
	default:
		return ""
	}
}

func parseMiningInstances(raw json.RawMessage) []histMiningInst {
	if len(raw) == 0 {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var list []histMiningInst
		if err := json.Unmarshal(trimmed, &list); err == nil {
			return list
		}
		return nil
	}
	if trimmed[0] == '{' {
		var obj struct {
			Instances []histMiningInst `json:"instances"`
		}
		if err := json.Unmarshal(trimmed, &obj); err == nil {
			return obj.Instances
		}
	}
	return nil
}

func machineHasGPUs(hwRaw json.RawMessage) bool {
	if len(hwRaw) == 0 {
		return false
	}
	var hw struct {
		GPUs []json.RawMessage `json:"gpus"`
	}
	if err := json.Unmarshal(hwRaw, &hw); err != nil {
		return false
	}
	return len(hw.GPUs) > 0
}

func (s *server) computeFleetHistory(ctx context.Context, farmID, reqCoin string, hours, limit int, now time.Time) (fleetHistoryBody, error) {
	reqCoin = strings.ToUpper(strings.TrimSpace(reqCoin))
	body := fleetHistoryBody{
		Hours:  hours,
		Coins:  []fleetHistoryCoin{},
		Points: []fleetHistoryPoint{},
	}
	if s.fleet == nil {
		return body, nil
	}
	items, err := s.fleet.ListMachines(ctx)
	if err != nil {
		return body, err
	}
	s.overlayLiveTelemetry(items)

	filtered := make([]fleet.MachineView, 0, len(items))
	for _, m := range items {
		if farmID != "" && m.FarmID != farmID {
			continue
		}
		filtered = append(filtered, m)
	}

	type coinAgg struct {
		coin  string
		algo  string
		hs    float64
		rigs  map[string]struct{}
		isGPU bool
	}
	coinMap := make(map[string]*coinAgg)
	instCoinByMachine := make(map[string]map[string]string)
	algoCoinMap := make(map[string]string)

	for _, m := range filtered {
		isGPU := machineHasGPUs(m.Status.Hardware)
		if len(m.Status.Mining) == 0 {
			continue
		}
		insts := parseMiningInstances(m.Status.Mining)
		for _, it := range insts {
			algo := strings.TrimSpace(it.ConfiguredAlgo)
			if it.Stats != nil && strings.TrimSpace(it.Stats.Algorithm) != "" {
				algo = strings.TrimSpace(it.Stats.Algorithm)
			}
			coin := ""
			if it.Stats != nil {
				coin = strings.ToUpper(strings.TrimSpace(it.Stats.Coin))
			}
			if coin == "" {
				coin = strings.ToUpper(strings.TrimSpace(it.ConfiguredCoin))
			}
			if coin == "" {
				coin = inferCoinFromAlgo(algo)
			}
			if coin != "" {
				if it.Instance != "" {
					if instCoinByMachine[m.ID] == nil {
						instCoinByMachine[m.ID] = make(map[string]string)
					}
					instCoinByMachine[m.ID][it.Instance] = coin
				}
				if algo != "" {
					algoCoinMap[strings.ToLower(algo)] = coin
				}
			}
			if !m.Status.Online || it.Stats == nil || it.Stats.HashrateHS == nil || *it.Stats.HashrateHS <= 0 {
				continue
			}
			if coin == "" {
				coin = "UNKNOWN"
			}
			agg, ok := coinMap[coin]
			if !ok {
				agg = &coinAgg{coin: coin, algo: algo, rigs: make(map[string]struct{}), isGPU: isGPU}
				coinMap[coin] = agg
			} else if agg.algo == "" && algo != "" {
				agg.algo = algo
			}
			if isGPU {
				agg.isGPU = true
			}
			agg.hs += *it.Stats.HashrateHS
			agg.rigs[m.ID] = struct{}{}
		}
	}

	coins := make([]fleetHistoryCoin, 0, len(coinMap))
	for _, agg := range coinMap {
		coins = append(coins, fleetHistoryCoin{
			Coin:      agg.coin,
			Algorithm: agg.algo,
			CurrentHS: agg.hs,
			Rigs:      len(agg.rigs),
			IsGPU:     agg.isGPU,
		})
	}
	sort.Slice(coins, func(i, j int) bool {
		if coins[i].Rigs != coins[j].Rigs {
			return coins[i].Rigs > coins[j].Rigs
		}
		if coins[i].CurrentHS != coins[j].CurrentHS {
			return coins[i].CurrentHS > coins[j].CurrentHS
		}
		return coins[i].Coin < coins[j].Coin
	})
	body.Coins = coins

	targetCoin := reqCoin
	if targetCoin == "" && len(coins) > 0 {
		targetCoin = coins[0].Coin
	}
	body.Coin = targetCoin
	for _, c := range coins {
		if c.Coin == targetCoin {
			body.Algorithm = c.Algorithm
			body.CurrentHS = c.CurrentHS
			break
		}
	}

	bucketSec := int64(900)
	switch {
	case hours <= 1:
		bucketSec = 60
	case hours <= 6:
		bucketSec = 300
	case hours <= 24:
		bucketSec = 900
	default:
		bucketSec = 7200
	}

	queryLimit := limit
	if queryLimit < 180 {
		queryLimit = 180
	}

	from := now.Add(-time.Duration(hours) * time.Hour)
	type bucketAgg struct {
		machineHS map[string]float64
	}
	buckets := make(map[int64]*bucketAgg)

	if s.telemetry != nil && len(filtered) > 0 {
		for _, m := range filtered {
			samples, err := s.telemetry.ListHistory(ctx, m.ID, "mining", from, now, queryLimit)
			if err != nil {
				continue
			}
			mInstCoins := instCoinByMachine[m.ID]
			for _, raw := range samples {
				var wrap struct {
					ObservedAt time.Time       `json:"observed_at"`
					Data       json.RawMessage `json:"data"`
				}
				if err := json.Unmarshal(raw, &wrap); err != nil || wrap.ObservedAt.IsZero() {
					continue
				}
				insts := parseMiningInstances(wrap.Data)
				var hs float64
				matched := false
				for _, it := range insts {
					if it.Stats == nil || it.Stats.HashrateHS == nil {
						continue
					}
					c := strings.ToUpper(strings.TrimSpace(it.Stats.Coin))
					if c == "" {
						c = strings.ToUpper(strings.TrimSpace(it.ConfiguredCoin))
					}
					if c == "" && mInstCoins != nil {
						c = mInstCoins[it.Instance]
					}
					algo := strings.TrimSpace(it.Stats.Algorithm)
					if c == "" && algo != "" {
						c = algoCoinMap[strings.ToLower(algo)]
					}
					if c == "" && algo != "" {
						c = inferCoinFromAlgo(algo)
					}
					if c == "" && len(coins) == 1 {
						c = targetCoin
					}
					if targetCoin == "" && c != "" {
						targetCoin = c
						body.Coin = c
						if algo != "" {
							body.Algorithm = algo
						}
					}
					if c == targetCoin {
						hs += *it.Stats.HashrateHS
						matched = true
					}
				}
				if !matched || hs <= 0 {
					continue
				}
				bKey := (wrap.ObservedAt.UTC().Unix() / bucketSec) * bucketSec
				ba, ok := buckets[bKey]
				if !ok {
					ba = &bucketAgg{machineHS: make(map[string]float64)}
					buckets[bKey] = ba
				}
				ba.machineHS[m.ID] = hs
			}
		}
	}

	keys := make([]int64, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	carryWindow := bucketSec * 2
	if carryWindow < 300 {
		carryWindow = 300
	}
	type lastSample struct {
		bucket int64
		hs     float64
	}
	lastSeen := make(map[string]lastSample)

	pts := make([]fleetHistoryPoint, 0, len(keys)+1)
	for _, k := range keys {
		ba := buckets[k]
		var sum float64
		rigs := 0
		for mid, v := range ba.machineHS {
			sum += v
			rigs++
			lastSeen[mid] = lastSample{bucket: k, hs: v}
		}
		for mid, ls := range lastSeen {
			if _, present := ba.machineHS[mid]; present {
				continue
			}
			if k-ls.bucket <= carryWindow {
				sum += ls.hs
				rigs++
			}
		}
		pts = append(pts, fleetHistoryPoint{
			At:   time.Unix(k, 0).UTC(),
			HS:   sum,
			Rigs: rigs,
		})
	}
	// Append current live aggregate as latest point when available.
	if body.CurrentHS > 0 {
		rigs := 0
		for _, c := range coins {
			if c.Coin == targetCoin {
				rigs = c.Rigs
				break
			}
		}
		if len(pts) == 0 || now.Sub(pts[len(pts)-1].At) >= 10*time.Second {
			pts = append(pts, fleetHistoryPoint{
				At:   now,
				HS:   body.CurrentHS,
				Rigs: rigs,
			})
		} else {
			pts[len(pts)-1] = fleetHistoryPoint{
				At:   now,
				HS:   body.CurrentHS,
				Rigs: rigs,
			}
		}
	}

	// Trim up to 2 incomplete leading warm-up buckets at the window boundary
	// (e.g. before every online rig reported its first sample into the window).
	maxRigs := 0
	for _, p := range pts {
		if p.Rigs > maxRigs {
			maxRigs = p.Rigs
		}
	}
	for trimmed := 0; trimmed < 2 && len(pts) > 2 && maxRigs >= 2 && pts[0].Rigs < maxRigs; trimmed++ {
		pts = pts[1:]
	}

	if len(pts) > limit {
		sampled := make([]fleetHistoryPoint, limit)
		step := float64(len(pts)-1) / float64(limit-1)
		for i := 0; i < limit; i++ {
			idx := int(float64(i)*step + 0.5)
			if idx >= len(pts) {
				idx = len(pts) - 1
			}
			sampled[i] = pts[idx]
		}
		pts = sampled
	}
	body.Points = pts

	if len(pts) > 0 {
		minHS, maxHS, sumHS := pts[0].HS, pts[0].HS, 0.0
		for _, p := range pts {
			if p.HS < minHS {
				minHS = p.HS
			}
			if p.HS > maxHS {
				maxHS = p.HS
			}
			sumHS += p.HS
		}
		body.MinHS = minHS
		body.MaxHS = maxHS
		body.AvgHS = sumHS / float64(len(pts))
		if body.CurrentHS <= 0 {
			body.CurrentHS = pts[len(pts)-1].HS
		}
		if pts[0].HS > 0 {
			body.DeltaPct = ((pts[len(pts)-1].HS - pts[0].HS) / pts[0].HS) * 100.0
		}
	}
	return body, nil
}
