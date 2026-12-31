package agenthub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/store"
	"github.com/oasis-ops/oasis/internal/vault"
	"github.com/oasis-ops/oasis/pkg/protocol"
)

// ErrMachineOffline is returned when an operation or stream targets a disconnected machine.
var ErrMachineOffline = errors.New("machine agent is offline")

const maxSampleAge = 24 * time.Hour

// StatusChange notifies SSE / Notify subscribers when a machine transitions online or offline.
type StatusChange struct {
	MachineID          uuid.UUID
	MachineName        string
	GroupName          string
	Online             bool
	At                 time.Time
	OfflineSince       *time.Time
	OfflineReason      domain.OfflineReason
	OfflineDurationSec int64
	Rebooted           bool
	AgentVersion       string
	BootID             string
}

// LiveSnapshot holds the latest in-memory telemetry & heartbeat state for a connected machine.
type LiveSnapshot struct {
	System           json.RawMessage
	Mining           json.RawMessage
	SystemObservedAt time.Time
	MiningObservedAt time.Time
	LastHeartbeatAt  time.Time
}

// Config configures grace period, heartbeat timeout, batch flushes, and event hooks.
type Config struct {
	GracePeriod            time.Duration
	StartupGracePeriod     time.Duration
	ReconcileInterval      time.Duration
	HeartbeatTimeout       time.Duration
	HeartbeatSweepInterval time.Duration
	HandshakeTimeout       time.Duration
	WriteTimeout           time.Duration
	MetricInsertInterval   time.Duration
	TelemetryFlushInterval time.Duration
	MetricFlushInterval    time.Duration
	BlockFlushInterval     time.Duration
	MaxMessageBytes        int64
	Now                    func() time.Time
	Logger                 *slog.Logger

	OnStatusChange func(StatusChange)
	OnEvent        func(MachineEventInput)
}

// StreamSink receives multiplexed log.chunk or term.out frames for a stream ID.
type StreamSink func(env protocol.Envelope)

type pendingOp struct {
	machineID uuid.UUID
	ch        chan protocol.OpResult
	progress  func(protocol.OpProgress)
}

type streamEntry struct {
	machineID uuid.UUID
	sink      StreamSink
	rawSink   func([]byte)
	onClose   func()
}

type agentConn struct {
	id                uint64
	machine           MachineAuth
	ws                *websocket.Conn
	writeMu           sync.Mutex
	lastSeenNano      atomic.Int64
	lastHBNano        atomic.Int64
	markedOffline     atomic.Bool
	persistedFirstTel atomic.Bool
	lastMetricAt      time.Time
	lastEventSeq      int64
	agentVersion      string
	bootID            string
	hwGPUs        map[string]protocol.GPUInfo
	hwGPUDrivers  map[string]string
	hwMemoryB     *uint64
	hwLogicalCPUs int
	lastAddresses []string
	ctx           context.Context
	cancel        context.CancelFunc
}

func (c *agentConn) hydrateSystem(sys *protocol.SystemMetrics) {
	if sys == nil {
		return
	}
	if len(sys.GPUDrivers) == 0 && len(c.hwGPUDrivers) > 0 {
		sys.GPUDrivers = c.hwGPUDrivers
	}
	if sys.MemoryTotalB == nil && c.hwMemoryB != nil {
		sys.MemoryTotalB = c.hwMemoryB
	}
	if sys.LogicalCPUs == 0 && c.hwLogicalCPUs > 0 {
		sys.LogicalCPUs = c.hwLogicalCPUs
	}
	if len(sys.Addresses) > 0 {
		c.lastAddresses = append([]string(nil), sys.Addresses...)
	} else if len(c.lastAddresses) > 0 {
		sys.Addresses = c.lastAddresses
	}
	c.hydrateSystemGPUs(sys)
}

func (c *agentConn) hydrateSystemGPUs(sys *protocol.SystemMetrics) {
	if sys == nil || len(sys.GPUs) == 0 || len(c.hwGPUs) == 0 {
		return
	}
	for i := range sys.GPUs {
		g := &sys.GPUs[i]
		info, ok := c.hwGPUs[g.ID]
		if !ok && g.BusID != "" {
			info, ok = c.hwGPUs[g.BusID]
		}
		if !ok {
			continue
		}
		if g.Vendor == "" {
			g.Vendor = info.Vendor
		}
		if g.SubVendor == "" {
			g.SubVendor = info.SubVendor
		}
		if g.Model == "" {
			g.Model = info.Model
		}
		if g.VRAMMB == nil {
			g.VRAMMB = info.VRAMMB
		}
		if g.VBIOS == "" {
			g.VBIOS = info.VBIOS
		}
		if g.MemType == "" {
			g.MemType = info.MemType
		}
		if g.MemVendor == "" {
			g.MemVendor = info.MemVendor
		}
		if g.PowerMinW == nil {
			g.PowerMinW = info.PowerMinW
		}
		if g.PowerDefaultW == nil {
			g.PowerDefaultW = info.PowerDefaultW
		}
		if g.PowerMaxW == nil {
			g.PowerMaxW = info.PowerMaxW
		}
	}
}

func (c *agentConn) sendBinary(parentCtx context.Context, writeTimeout time.Duration, frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(parentCtx, writeTimeout)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageBinary, frame)
}

func (c *agentConn) sendJSON(parentCtx context.Context, writeTimeout time.Duration, msgType protocol.MsgType, id string, payload any) error {
	frame, err := protocol.MarshalEnvelope(msgType, id, payload)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(parentCtx, writeTimeout)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageText, frame)
}

func (c *agentConn) touch(now time.Time, heartbeat bool) {
	ns := now.UnixNano()
	c.lastSeenNano.Store(ns)
	if heartbeat {
		c.lastHBNano.Store(ns)
	}
}

func (c *agentConn) snapshotTiming() (lastSeen, lastHB time.Time, markedOffline bool) {
	if ns := c.lastSeenNano.Load(); ns > 0 {
		lastSeen = time.Unix(0, ns).UTC()
	}
	if ns := c.lastHBNano.Load(); ns > 0 {
		lastHB = time.Unix(0, ns).UTC()
	}
	return lastSeen, lastHB, c.markedOffline.Load()
}

func (c *agentConn) markOfflineOnce() bool {
	return c.markedOffline.CompareAndSwap(false, true)
}

type metricBlockKey struct {
	machineID  uuid.UUID
	kind       string
	bucketHour time.Time
}

// Hub maintains active WSS connections from Oasis agents, caches live telemetry in memory,
// batches DB flushes, and owns the machine_status online/offline state machine.
type Hub struct {
	repo          Repository
	batchRepo     BatchRepository
	blockRepo     MetricBlockRepository
	reconcileRepo OnlineReconcileRepository
	cfg           Config
	logger        *slog.Logger
	nextID        atomic.Uint64
	batchMode     bool
	startedAt     time.Time

	connsMu    sync.RWMutex
	conns      map[uuid.UUID]*agentConn
	graceTimer map[uuid.UUID]*time.Timer

	opsMu      sync.RWMutex
	pendingOps map[string]*pendingOp

	streamsMu sync.RWMutex
	streams   map[string]streamEntry

	liveMu          sync.RWMutex
	liveTelemetry   map[uuid.UUID]LiveSnapshot
	offlineMachines map[uuid.UUID]struct{}
	dirtyTelemetry  map[uuid.UUID]TelemetryUpdateRow
	pendingMetrics  []MetricInsertRow
	hourBlocks      map[metricBlockKey][]store.BlockSample
	dirtyBlocks     map[metricBlockKey]struct{}
	hydratedBlocks  map[metricBlockKey]struct{}
	blockFlushMu    sync.Mutex
	blockFlushCh    chan struct{}
}

// New creates a Hub with sensible defaults.
func New(repo Repository, cfg Config) *Hub {
	if cfg.GracePeriod <= 0 {
		cfg.GracePeriod = 5 * time.Second
	}
	if cfg.HeartbeatTimeout <= 0 {
		cfg.HeartbeatTimeout = 15 * time.Second
	}
	if cfg.StartupGracePeriod <= 0 {
		cfg.StartupGracePeriod = cfg.HeartbeatTimeout
	}
	if cfg.ReconcileInterval <= 0 {
		cfg.ReconcileInterval = 30 * time.Second
	}
	if cfg.HeartbeatSweepInterval <= 0 {
		cfg.HeartbeatSweepInterval = time.Second
	}
	if cfg.HandshakeTimeout <= 0 {
		cfg.HandshakeTimeout = 10 * time.Second
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 10 * time.Second
	}
	if cfg.MetricInsertInterval <= 0 {
		cfg.MetricInsertInterval = 60 * time.Second
	}
	if cfg.MaxMessageBytes <= 0 {
		cfg.MaxMessageBytes = 4 * 1024 * 1024
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	batchRepo, hasBatch := repo.(BatchRepository)
	blockRepo, _ := repo.(MetricBlockRepository)
	reconcileRepo, _ := repo.(OnlineReconcileRepository)
	batchMode := hasBatch || cfg.TelemetryFlushInterval > 0
	if cfg.TelemetryFlushInterval <= 0 {
		cfg.TelemetryFlushInterval = 60 * time.Second
	}
	if cfg.MetricFlushInterval <= 0 {
		cfg.MetricFlushInterval = 10 * time.Second
	}
	if cfg.BlockFlushInterval <= 0 {
		cfg.BlockFlushInterval = 5 * time.Minute
	}
	return &Hub{
		repo:            repo,
		batchRepo:       batchRepo,
		blockRepo:       blockRepo,
		reconcileRepo:   reconcileRepo,
		batchMode:       batchMode,
		startedAt:       cfg.Now(),
		cfg:             cfg,
		logger:          logger,
		conns:           make(map[uuid.UUID]*agentConn),
		graceTimer:      make(map[uuid.UUID]*time.Timer),
		pendingOps:      make(map[string]*pendingOp),
		streams:         make(map[string]streamEntry),
		liveTelemetry:   make(map[uuid.UUID]LiveSnapshot),
		offlineMachines: make(map[uuid.UUID]struct{}),
		dirtyTelemetry:  make(map[uuid.UUID]TelemetryUpdateRow),
		hourBlocks:      make(map[metricBlockKey][]store.BlockSample),
		dirtyBlocks:     make(map[metricBlockKey]struct{}),
		hydratedBlocks:  make(map[metricBlockKey]struct{}),
		blockFlushCh:    make(chan struct{}, 1),
	}
}

// HasOffline reports whether any known machine has transitioned offline.
func (h *Hub) HasOffline() bool {
	h.liveMu.RLock()
	n := len(h.offlineMachines)
	h.liveMu.RUnlock()
	return n > 0
}

// IsStartupGraceActive reports whether the controller is still within its post-restart
// reconnect grace window (avoiding false offline flips while live agents re-establish WSS).
func (h *Hub) IsStartupGraceActive() bool {
	return h.cfg.Now().Sub(h.startedAt) < h.cfg.StartupGracePeriod
}

// IsConnectedOrInGrace reports whether machineID has an active WSS socket or a pending
// short disconnect grace timer.
func (h *Hub) IsConnectedOrInGrace(machineID uuid.UUID) bool {
	h.connsMu.RLock()
	_, connected := h.conns[machineID]
	_, inGrace := h.graceTimer[machineID]
	h.connsMu.RUnlock()
	return connected || inGrace
}

// AllLiveTelemetry returns a shallow copy of live telemetry snapshots strictly for currently connected machines.
func (h *Hub) AllLiveTelemetry() map[uuid.UUID]LiveSnapshot {
	h.connsMu.RLock()
	connected := make(map[uuid.UUID]struct{}, len(h.conns))
	for id := range h.conns {
		connected[id] = struct{}{}
	}
	h.connsMu.RUnlock()

	h.liveMu.RLock()
	out := make(map[uuid.UUID]LiveSnapshot, len(connected))
	for k, v := range h.liveTelemetry {
		if _, ok := connected[k]; ok {
			out[k] = v
		}
	}
	h.liveMu.RUnlock()
	return out
}

// LiveMetricSamples returns unflushed in-memory hourly block samples matching [from, to].
func (h *Hub) LiveMetricSamples(machineID uuid.UUID, kind string, from, to time.Time) []store.DecodedBlockSample {
	if h.blockRepo == nil {
		return nil
	}
	h.liveMu.RLock()
	defer h.liveMu.RUnlock()
	var out []store.DecodedBlockSample
	fromH := from.UTC().Truncate(time.Hour)
	toH := to.UTC().Truncate(time.Hour)
	for cur := fromH; !cur.After(toH); cur = cur.Add(time.Hour) {
		key := metricBlockKey{machineID: machineID, kind: kind, bucketHour: cur}
		samples, ok := h.hourBlocks[key]
		if !ok {
			continue
		}
		for _, s := range samples {
			ts := cur.Add(time.Duration(s.OffsetSec) * time.Second)
			if !ts.Before(from) && !ts.After(to) {
				out = append(out, store.DecodedBlockSample{ObservedAt: ts, Data: s.Data})
			}
		}
	}
	return out
}

func (h *Hub) appendBlockSample(machineID uuid.UUID, kind string, observedAt time.Time, data json.RawMessage) {
	ts := observedAt.UTC()
	hour := ts.Truncate(time.Hour)
	off := uint16(ts.Sub(hour) / time.Second)
	if off > 3599 {
		off = 3599
	}
	key := metricBlockKey{machineID: machineID, kind: kind, bucketHour: hour}
	h.liveMu.Lock()
	h.hourBlocks[key] = append(h.hourBlocks[key], store.BlockSample{OffsetSec: off, Data: data})
	h.dirtyBlocks[key] = struct{}{}
	h.liveMu.Unlock()
}

func (h *Hub) flushBlocks(ctx context.Context) {
	if h.blockRepo == nil {
		return
	}
	h.blockFlushMu.Lock()
	defer h.blockFlushMu.Unlock()

	h.liveMu.Lock()
	if len(h.dirtyBlocks) == 0 {
		h.liveMu.Unlock()
		return
	}
	type pendingFlush struct {
		key      metricBlockKey
		samples  []store.BlockSample
		hydrated bool
	}
	batch := make([]pendingFlush, 0, len(h.dirtyBlocks))
	for k := range h.dirtyBlocks {
		if s := h.hourBlocks[k]; len(s) > 0 {
			cp := make([]store.BlockSample, len(s))
			copy(cp, s)
			_, hyd := h.hydratedBlocks[k]
			batch = append(batch, pendingFlush{key: k, samples: cp, hydrated: hyd})
		}
		delete(h.dirtyBlocks, k)
	}
	cutoff := h.cfg.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour)
	for k := range h.hourBlocks {
		if k.bucketHour.Before(cutoff) {
			delete(h.hourBlocks, k)
			delete(h.hydratedBlocks, k)
		}
	}
	h.liveMu.Unlock()

	requeue := func(k metricBlockKey) {
		h.liveMu.Lock()
		h.dirtyBlocks[k] = struct{}{}
		h.liveMu.Unlock()
	}

	for _, item := range batch {
		fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		samples := item.samples
		if !item.hydrated {
			existing, err := h.blockRepo.GetMetricBlock(fctx, item.key.machineID, item.key.kind, item.key.bucketHour)
			if err != nil {
				cancel()
				requeue(item.key)
				h.logger.Warn("load metric block failed", "machine_id", item.key.machineID, "kind", item.key.kind, "err", err)
				continue
			}
			if len(existing) > 0 {
				if prev, derr := store.DecodeMetricBlockRaw(existing); derr == nil && len(prev) > 0 {
					combined := make([]store.BlockSample, 0, len(prev)+len(samples))
					combined = append(combined, prev...)
					combined = append(combined, samples...)
					samples = combined
					h.liveMu.Lock()
					if cur, ok := h.hourBlocks[item.key]; ok {
						mergedMem := make([]store.BlockSample, 0, len(prev)+len(cur))
						mergedMem = append(mergedMem, prev...)
						mergedMem = append(mergedMem, cur...)
						h.hourBlocks[item.key] = mergedMem
					}
					h.liveMu.Unlock()
				}
			}
		}
		merged, count, err := store.EncodeMetricBlock(samples)
		if err != nil {
			cancel()
			requeue(item.key)
			h.logger.Warn("encode metric block failed", "machine_id", item.key.machineID, "kind", item.key.kind, "err", err)
			continue
		}
		if err := h.blockRepo.UpsertMetricBlock(fctx, item.key.machineID, item.key.kind, item.key.bucketHour, store.MetricBlockCodecGzipJSON, count, merged); err != nil {
			requeue(item.key)
			h.logger.Warn("upsert metric block failed", "machine_id", item.key.machineID, "kind", item.key.kind, "err", err)
		} else if !item.hydrated {
			h.liveMu.Lock()
			h.hydratedBlocks[item.key] = struct{}{}
			h.liveMu.Unlock()
		}
		cancel()
	}
}

// LiveTelemetry returns the latest in-memory telemetry snapshot for machineID if present.
func (h *Hub) LiveTelemetry(machineID uuid.UUID) (LiveSnapshot, bool) {
	h.liveMu.RLock()
	snap, ok := h.liveTelemetry[machineID]
	h.liveMu.RUnlock()
	return snap, ok
}

// Run executes the heartbeat timeout sweeper and batched DB flushers until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) {
	sweepTicker := time.NewTicker(h.cfg.HeartbeatSweepInterval)
	defer sweepTicker.Stop()
	telFlushTicker := time.NewTicker(h.cfg.TelemetryFlushInterval)
	defer telFlushTicker.Stop()
	metricFlushTicker := time.NewTicker(h.cfg.MetricFlushInterval)
	defer metricFlushTicker.Stop()
	blockFlushTicker := time.NewTicker(h.cfg.BlockFlushInterval)
	defer blockFlushTicker.Stop()
	reconcileTicker := time.NewTicker(h.cfg.ReconcileInterval)
	defer reconcileTicker.Stop()
	startupTimer := time.NewTimer(h.cfg.StartupGracePeriod)
	defer startupTimer.Stop()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-h.blockFlushCh:
				h.flushBlocks(ctx)
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			h.shutdown()
			return
		case <-sweepTicker.C:
			h.sweepHeartbeats(ctx)
		case <-startupTimer.C:
			h.reconcileStaleOnline(ctx)
		case <-reconcileTicker.C:
			if !h.IsStartupGraceActive() {
				h.reconcileStaleOnline(ctx)
			}
		case <-telFlushTicker.C:
			h.flushTelemetry(ctx)
		case <-metricFlushTicker.C:
			h.flushMetrics(ctx)
		case <-blockFlushTicker.C:
			select {
			case h.blockFlushCh <- struct{}{}:
			default:
			}
		}
	}
}

func (h *Hub) reconcileStaleOnline(parentCtx context.Context) {
	if h.reconcileRepo == nil {
		return
	}
	rctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
	defer cancel()
	rows, err := h.reconcileRepo.ListOnlineMachines(rctx)
	if err != nil {
		h.logger.Warn("reconcile stale online machines failed", "err", err)
		return
	}
	now := h.cfg.Now()
	for _, row := range rows {
		if h.IsConnectedOrInGrace(row.ID) {
			continue
		}
		offlineSince := now
		if row.LastHeartbeatAt != nil && !row.LastHeartbeatAt.IsZero() {
			offlineSince = *row.LastHeartbeatAt
		} else if row.LastOnlineAt != nil && !row.LastOnlineAt.IsZero() {
			offlineSince = *row.LastOnlineAt
		}
		h.persistOffline(rctx, MachineAuth{
			ID:        row.ID,
			Name:      row.Name,
			GroupName: row.GroupName,
		}, offlineSince, domain.OfflineReasonHeartbeatTimeout, now)
	}
}

func (h *Hub) flushTelemetry(ctx context.Context) {
	h.liveMu.Lock()
	if len(h.dirtyTelemetry) == 0 {
		h.liveMu.Unlock()
		return
	}
	rows := make([]TelemetryUpdateRow, 0, len(h.dirtyTelemetry))
	for _, r := range h.dirtyTelemetry {
		rows = append(rows, r)
	}
	clear(h.dirtyTelemetry)
	h.liveMu.Unlock()

	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if h.batchRepo != nil {
		if err := h.batchRepo.BatchUpdateMachineTelemetry(fctx, rows); err != nil {
			h.logger.Warn("batch telemetry flush failed", "count", len(rows), "err", err)
		}
		return
	}
	for _, r := range rows {
		if err := h.repo.UpdateMachineTelemetry(fctx, r.MachineID, r.SystemJSON, r.MiningJSON, r.ObservedAt, r.HeartbeatAt); err != nil {
			h.logger.Warn("telemetry flush failed", "machine_id", r.MachineID, "err", err)
		}
	}
}

func (h *Hub) flushMetrics(ctx context.Context) {
	h.liveMu.Lock()
	if len(h.pendingMetrics) == 0 {
		h.liveMu.Unlock()
		return
	}
	rows := h.pendingMetrics
	h.pendingMetrics = nil
	h.liveMu.Unlock()

	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if h.batchRepo != nil {
		if err := h.batchRepo.InsertMetricsBatch(fctx, rows); err != nil {
			h.logger.Warn("batch metrics flush failed", "count", len(rows), "err", err)
		}
		return
	}
	for _, r := range rows {
		_ = h.repo.InsertMetric(fctx, r.MachineID, r.Kind, r.ObservedAt, r.DataJSON)
	}
}

func (h *Hub) flushAll(ctx context.Context) {
	h.flushTelemetry(ctx)
	h.flushMetrics(ctx)
	h.flushBlocks(ctx)
}

func (h *Hub) closeStreamsForMachine(machineID uuid.UUID) {
	var toClose []func()
	h.streamsMu.Lock()
	for id, entry := range h.streams {
		if entry.machineID == machineID {
			if entry.onClose != nil {
				toClose = append(toClose, entry.onClose)
			}
			delete(h.streams, id)
		}
	}
	h.streamsMu.Unlock()
	for _, fn := range toClose {
		fn()
	}
}

func (h *Hub) shutdown() {
	h.connsMu.Lock()
	for id, t := range h.graceTimer {
		t.Stop()
		delete(h.graceTimer, id)
	}
	conns := make([]*agentConn, 0, len(h.conns))
	for id, c := range h.conns {
		conns = append(conns, c)
		delete(h.conns, id)
	}
	h.connsMu.Unlock()

	h.streamsMu.Lock()
	var toClose []func()
	for id, entry := range h.streams {
		if entry.onClose != nil {
			toClose = append(toClose, entry.onClose)
		}
		delete(h.streams, id)
	}
	h.streamsMu.Unlock()

	for _, fn := range toClose {
		fn()
	}
	for _, c := range conns {
		c.cancel()
		_ = c.ws.Close(websocket.StatusGoingAway, "server shutting down")
	}
	h.flushAll(context.Background())
}

func (h *Hub) sweepHeartbeats(parentCtx context.Context) {
	now := h.cfg.Now()
	var expiredIDs []uuid.UUID

	// Fast path: scan under RLock using lock-free atomic timestamps.
	h.connsMu.RLock()
	for id, c := range h.conns {
		lastSeen, _, already := c.snapshotTiming()
		if !already && now.Sub(lastSeen) >= h.cfg.HeartbeatTimeout {
			expiredIDs = append(expiredIDs, id)
		}
	}
	h.connsMu.RUnlock()

	if len(expiredIDs) == 0 {
		return
	}

	var timedOut []*agentConn
	h.connsMu.Lock()
	for _, id := range expiredIDs {
		c, ok := h.conns[id]
		if !ok {
			continue
		}
		lastSeen, _, already := c.snapshotTiming()
		if !already && now.Sub(lastSeen) >= h.cfg.HeartbeatTimeout {
			if c.markOfflineOnce() {
				delete(h.conns, id)
				timedOut = append(timedOut, c)
			}
		}
	}
	h.connsMu.Unlock()

	for _, c := range timedOut {
		h.closeStreamsForMachine(c.machine.ID)
		_, lastHB, _ := c.snapshotTiming()
		if lastHB.IsZero() {
			lastHB = now
		}
		h.persistOffline(parentCtx, c.machine, lastHB, domain.OfflineReasonHeartbeatTimeout, now)
		c.cancel()
		_ = c.ws.Close(websocket.StatusPolicyViolation, "heartbeat timeout")
	}
}

// HandleConnect authenticates an agent Bearer token, upgrades to WSS, completes Hello/HelloAck,
// and processes inbound frames until disconnect.
func (h *Hub) HandleConnect(w http.ResponseWriter, r *http.Request) {
	token := extractBearer(r.Header.Get("Authorization"))
	if token == "" {
		http.Error(w, "missing agent bearer token", http.StatusUnauthorized)
		return
	}
	machine, err := h.repo.GetMachineByAgentTokenHash(r.Context(), vault.HashToken(token))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			http.Error(w, "invalid agent token", http.StatusUnauthorized)
			return
		}
		h.logger.Error("agent auth lookup failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify:   true,
		CompressionMode:      websocket.CompressionNoContextTakeover,
		CompressionThreshold: 256,
	})
	if err != nil {
		h.logger.Warn("agent websocket upgrade failed", "machine_id", machine.ID, "err", err)
		return
	}
	ws.SetReadLimit(h.cfg.MaxMessageBytes)

	hsCtx, hsCancel := context.WithTimeout(r.Context(), h.cfg.HandshakeTimeout)
	_, raw, err := ws.Read(hsCtx)
	hsCancel()
	if err != nil {
		_ = ws.Close(websocket.StatusProtocolError, "hello timeout")
		return
	}

	var env protocol.Envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Type != protocol.MsgHello {
		_ = ws.Close(websocket.StatusProtocolError, "expected hello frame")
		return
	}
	hello, err := protocol.UnmarshalPayload[protocol.HelloPayload](env)
	if err != nil {
		_ = ws.Close(websocket.StatusProtocolError, "invalid hello payload")
		return
	}

	connCtx, connCancel := context.WithCancel(r.Context())
	startNow := h.cfg.Now()
	var hwGPUs map[string]protocol.GPUInfo
	var hwGPUDrivers map[string]string
	var hwMemoryB *uint64
	var hwLogicalCPUs int
	var lastAddresses []string
	if hello.Hardware != nil {
		if len(hello.Hardware.GPUs) > 0 {
			hwGPUs = make(map[string]protocol.GPUInfo, len(hello.Hardware.GPUs)*2)
			for _, g := range hello.Hardware.GPUs {
				if g.ID != "" {
					hwGPUs[g.ID] = g
				}
				if g.BusID != "" {
					hwGPUs[g.BusID] = g
				}
			}
		}
		if len(hello.Hardware.GPUDrivers) > 0 {
			hwGPUDrivers = hello.Hardware.GPUDrivers
		}
		if hello.Hardware.MemoryB != nil {
			v := *hello.Hardware.MemoryB
			hwMemoryB = &v
		}
		if hello.Hardware.CPU != nil && hello.Hardware.CPU.LogicalCPUs > 0 {
			hwLogicalCPUs = hello.Hardware.CPU.LogicalCPUs
		}
		for _, nic := range hello.Hardware.NICs {
			if nic.Address != "" {
				lastAddresses = append(lastAddresses, nic.Address)
			}
		}
	}
	conn := &agentConn{
		id:            h.nextID.Add(1),
		machine:       machine,
		ws:            ws,
		agentVersion:  hello.AgentVersion,
		bootID:        hello.BootID,
		hwGPUs:        hwGPUs,
		hwGPUDrivers:  hwGPUDrivers,
		hwMemoryB:     hwMemoryB,
		hwLogicalCPUs: hwLogicalCPUs,
		lastAddresses: lastAddresses,
		ctx:           connCtx,
		cancel:        connCancel,
	}
	conn.touch(startNow, true)

	now := h.cfg.Now()
	lastSeq, err := h.handleOnlineTransition(connCtx, machine, hello, now)
	if err != nil {
		h.logger.Error("failed online transition", "machine_id", machine.ID, "err", err)
		connCancel()
		_ = ws.Close(websocket.StatusInternalError, "online transition failed")
		return
	}
	conn.lastEventSeq = lastSeq

	// Send HelloAck BEFORE registering conn in h.conns so concurrent dispatches
	// cannot race ahead of hello.ack, and failed transitions never leave ghost online state.
	ack := protocol.HelloAckPayload{
		ServerTimeMS: now.UnixMilli(),
		LastEventSeq: lastSeq,
	}
	if err := conn.sendJSON(connCtx, h.cfg.WriteTimeout, protocol.MsgHelloAck, env.ID, ack); err != nil {
		h.logger.Warn("failed to send hello.ack", "machine_id", machine.ID, "err", err)
		connCancel()
		_ = ws.Close(websocket.StatusInternalError, "ack failed")
		return
	}

	// Cancel any pending grace-period offline timer and supersede older socket for the same machine.
	var prevConn *agentConn
	h.connsMu.Lock()
	if t, ok := h.graceTimer[machine.ID]; ok {
		t.Stop()
		delete(h.graceTimer, machine.ID)
	}
	if old, ok := h.conns[machine.ID]; ok {
		prevConn = old
	}
	h.conns[machine.ID] = conn
	h.connsMu.Unlock()

	if prevConn != nil {
		prevConn.markOfflineOnce() // prevent old conn disconnect from scheduling grace offline
		h.closeStreamsForMachine(machine.ID)
		prevConn.cancel()
		_ = prevConn.ws.Close(websocket.StatusGoingAway, "superseded by new connection")
	}

	// Push persisted Watchdog & Autofan policy only when agent digest differs (avoids reconnect OC storms).
	if ps, ok := buildInitialPolicySync(machine); ok && (hello.PolicyDigest == "" || hello.PolicyDigest != ps.Digest) {
		_ = conn.sendJSON(connCtx, h.cfg.WriteTimeout, protocol.MsgPolicySync, "", ps)
	}

	h.readLoop(conn)
	h.onDisconnect(conn, h.cfg.Now())
	connCancel()
	_ = ws.Close(websocket.StatusNormalClosure, "closed")
}

func (h *Hub) handleOnlineTransition(ctx context.Context, machine MachineAuth, hello protocol.HelloPayload, now time.Time) (int64, error) {
	prev, err := h.repo.GetMachineStatus(ctx, machine.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return 0, err
	}

	var hwJSON []byte
	if hello.Hardware != nil {
		hwJSON, err = json.Marshal(hello.Hardware)
		if err != nil {
			return 0, err
		}
	}

	if err := h.repo.MarkMachineOnline(ctx, machine.ID, now, hello.AgentVersion, hello.BootID, hwJSON); err != nil {
		return 0, err
	}
	h.liveMu.Lock()
	delete(h.offlineMachines, machine.ID)
	h.liveMu.Unlock()

	var offlineDurSec int64
	rebooted := prev.BootID != "" && hello.BootID != "" && prev.BootID != hello.BootID
	if !prev.Online && prev.OfflineSince != nil {
		offlineDurSec = int64(now.Sub(*prev.OfflineSince).Seconds())
		if offlineDurSec < 0 {
			offlineDurSec = 0
		}
		ev := MachineEventInput{
			ID:        uuid.New(),
			MachineID: machine.ID,
			Seq:       0,
			At:        now,
			Level:     domain.EventLevelSuccess,
			Source:    domain.EventSourceController,
			Code:      "machine.online",
			Params: map[string]any{
				"offline_duration_sec": offlineDurSec,
				"rebooted":             rebooted,
				"agent_version":        hello.AgentVersion,
			},
		}
		if err := h.repo.InsertMachineEvent(ctx, ev); err != nil {
			h.logger.Warn("insert machine.online event failed", "machine_id", machine.ID, "err", err)
		} else if h.cfg.OnEvent != nil {
			h.cfg.OnEvent(ev)
		}
	}

	if h.cfg.OnStatusChange != nil {
		h.cfg.OnStatusChange(StatusChange{
			MachineID:          machine.ID,
			MachineName:        machine.Name,
			GroupName:          machine.GroupName,
			Online:             true,
			At:                 now,
			OfflineDurationSec: offlineDurSec,
			Rebooted:           rebooted,
			AgentVersion:       hello.AgentVersion,
			BootID:             hello.BootID,
		})
	}
	return prev.LastEventSeq, nil
}

func (h *Hub) readLoop(conn *agentConn) {
	for {
		msgType, raw, err := conn.ws.Read(conn.ctx)
		if err != nil {
			return
		}
		now := h.cfg.Now()
		conn.touch(now, false)

		if msgType == websocket.MessageBinary {
			if op, streamID, data, ok := protocol.DecodeBinaryTermFrame(raw); ok && op == protocol.BinOpTermOut {
				h.streamsMu.RLock()
				entry, exists := h.streams[streamID]
				h.streamsMu.RUnlock()
				if exists && (entry.machineID == uuid.Nil || entry.machineID == conn.machine.ID) {
					if entry.rawSink != nil {
						entry.rawSink(data)
					} else if entry.sink != nil {
						payload, _ := json.Marshal(protocol.TermOutPayload{StreamID: streamID, Data: data})
						entry.sink(protocol.Envelope{Version: protocol.ProtocolVersion, Type: protocol.MsgTermOut, ID: streamID, Payload: payload})
					}
				}
			}
			continue
		}

		var env protocol.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			h.logger.Warn("malformed agent envelope", "machine_id", conn.machine.ID, "err", err)
			continue
		}

		switch env.Type {
		case protocol.MsgHeartbeat:
			// Track heartbeat in memory only — eliminates 50% of controller DB writes.
			conn.touch(now, true)
			h.liveMu.Lock()
			snap := h.liveTelemetry[conn.machine.ID]
			snap.LastHeartbeatAt = now
			h.liveTelemetry[conn.machine.ID] = snap
			h.liveMu.Unlock()

		case protocol.MsgTelemetry:
			conn.touch(now, true)
			tel, err := protocol.UnmarshalPayload[protocol.TelemetryPayload](env)
			if err != nil {
				h.logger.Warn("invalid telemetry payload", "machine_id", conn.machine.ID, "err", err)
				continue
			}
			observedAt := calibrateSampleTime(now, tel.SampleAgeMS)
			conn.hydrateSystem(&tel.System)
			sysJSON, sysErr := json.Marshal(tel.System)
			minJSON, minErr := json.Marshal(tel.Mining)
			if sysErr != nil || minErr != nil {
				h.logger.Warn("marshal telemetry payload failed", "machine_id", conn.machine.ID, "sys_err", sysErr, "min_err", minErr)
				continue
			}
			h.liveMu.Lock()
			h.liveTelemetry[conn.machine.ID] = LiveSnapshot{
				System:           sysJSON,
				Mining:           minJSON,
				SystemObservedAt: observedAt,
				MiningObservedAt: observedAt,
				LastHeartbeatAt:  now,
			}
			if h.batchMode && conn.persistedFirstTel.Load() {
				h.dirtyTelemetry[conn.machine.ID] = TelemetryUpdateRow{
					MachineID:   conn.machine.ID,
					SystemJSON:  sysJSON,
					MiningJSON:  minJSON,
					ObservedAt:  observedAt,
					HeartbeatAt: now,
				}
				h.liveMu.Unlock()
			} else {
				h.liveMu.Unlock()
				if err := h.repo.UpdateMachineTelemetry(conn.ctx, conn.machine.ID, sysJSON, minJSON, observedAt, now); err != nil {
					h.logger.Warn("telemetry status update failed", "machine_id", conn.machine.ID, "err", err)
				} else {
					conn.persistedFirstTel.Store(true)
				}
			}
			if conn.lastMetricAt.IsZero() || now.Sub(conn.lastMetricAt) >= h.cfg.MetricInsertInterval {
				prevHour := conn.lastMetricAt.UTC().Truncate(time.Hour)
				curHour := observedAt.UTC().Truncate(time.Hour)
				conn.lastMetricAt = now
				if h.blockRepo != nil {
					if compactSys, err := json.Marshal(compactSystemMetric(tel.System)); err == nil {
						h.appendBlockSample(conn.machine.ID, "system", observedAt, compactSys)
					}
					if compactMin, err := json.Marshal(compactMiningMetric(tel.Mining)); err == nil {
						h.appendBlockSample(conn.machine.ID, "mining", observedAt, compactMin)
					}
					if !prevHour.IsZero() && curHour.After(prevHour) {
						select {
						case h.blockFlushCh <- struct{}{}:
						default:
						}
					}
				} else if h.batchRepo != nil {
					var toFlush bool
					h.liveMu.Lock()
					if compactSys, err := json.Marshal(compactSystemMetric(tel.System)); err == nil {
						h.pendingMetrics = append(h.pendingMetrics, MetricInsertRow{
							MachineID:  conn.machine.ID,
							Kind:       "system",
							ObservedAt: observedAt,
							DataJSON:   compactSys,
						})
					}
					if compactMin, err := json.Marshal(compactMiningMetric(tel.Mining)); err == nil {
						h.pendingMetrics = append(h.pendingMetrics, MetricInsertRow{
							MachineID:  conn.machine.ID,
							Kind:       "mining",
							ObservedAt: observedAt,
							DataJSON:   compactMin,
						})
					}
					toFlush = len(h.pendingMetrics) >= 200
					h.liveMu.Unlock()
					if toFlush {
						go h.flushMetrics(context.Background())
					}
				} else {
					if compactSys, err := json.Marshal(compactSystemMetric(tel.System)); err == nil {
						_ = h.repo.InsertMetric(conn.ctx, conn.machine.ID, "system", observedAt, compactSys)
					}
					if compactMin, err := json.Marshal(compactMiningMetric(tel.Mining)); err == nil {
						_ = h.repo.InsertMetric(conn.ctx, conn.machine.ID, "mining", observedAt, compactMin)
					}
				}
			}

		case protocol.MsgEvents:
			batch, err := protocol.UnmarshalPayload[protocol.EventsPayload](env)
			if err != nil {
				h.logger.Warn("invalid events payload", "machine_id", conn.machine.ID, "err", err)
				continue
			}
			maxSeq := conn.lastEventSeq
			for _, rec := range batch.Events {
				if rec.Seq > 0 && rec.Seq <= maxSeq {
					continue
				}
				evID, err := uuid.Parse(rec.ID)
				if err != nil {
					evID = uuid.New()
				}
				at := calibrateSampleTime(now, rec.AgeMS)
				ev := MachineEventInput{
					ID:        evID,
					MachineID: conn.machine.ID,
					Seq:       rec.Seq,
					At:        at,
					Level:     domain.EventLevel(rec.Level),
					Source:    domain.EventSourceAgent,
					Code:      rec.Code,
					Instance:  rec.Instance,
					Params:    rec.Params,
				}
				if err := h.repo.InsertMachineEvent(conn.ctx, ev); err != nil {
					h.logger.Warn("insert agent event failed", "machine_id", conn.machine.ID, "seq", rec.Seq, "err", err)
					continue
				}
				if rec.Seq > maxSeq {
					maxSeq = rec.Seq
				}
				if h.cfg.OnEvent != nil {
					h.cfg.OnEvent(ev)
				}
			}
			if maxSeq > conn.lastEventSeq {
				conn.lastEventSeq = maxSeq
				_ = h.repo.UpdateMachineLastEventSeq(conn.ctx, conn.machine.ID, maxSeq, now)
			}

		case protocol.MsgOpProgress:
			prog, err := protocol.UnmarshalPayload[protocol.OpProgress](env)
			if err != nil {
				continue
			}
			h.opsMu.RLock()
			pending := h.pendingOps[prog.OperationID]
			h.opsMu.RUnlock()
			if pending != nil && pending.machineID == conn.machine.ID && pending.progress != nil {
				pending.progress(prog)
			}

		case protocol.MsgOpResult:
			res, err := protocol.UnmarshalPayload[protocol.OpResult](env)
			if err != nil {
				continue
			}
			h.opsMu.Lock()
			pending := h.pendingOps[res.OperationID]
			if pending != nil && pending.machineID == conn.machine.ID {
				delete(h.pendingOps, res.OperationID)
			} else {
				pending = nil
			}
			h.opsMu.Unlock()
			if pending != nil {
				select {
				case pending.ch <- res:
				default:
				}
			}

		case protocol.MsgLogChunk, protocol.MsgTermOut:
			if env.ID == "" {
				continue
			}
			h.streamsMu.RLock()
			entry, ok := h.streams[env.ID]
			h.streamsMu.RUnlock()
			if ok && (entry.machineID == uuid.Nil || entry.machineID == conn.machine.ID) {
				if env.Type == protocol.MsgTermOut && entry.rawSink != nil {
					if p, err := protocol.UnmarshalPayload[protocol.TermOutPayload](env); err == nil {
						entry.rawSink(p.Data)
					}
				} else if entry.sink != nil {
					entry.sink(env)
				}
			}
		}
	}
}

func (h *Hub) removeConnIfActive(conn *agentConn) {
	h.connsMu.Lock()
	if cur, ok := h.conns[conn.machine.ID]; ok && cur.id == conn.id {
		delete(h.conns, conn.machine.ID)
	}
	h.connsMu.Unlock()
}

func (h *Hub) onDisconnect(conn *agentConn, disconnectedAt time.Time) {
	h.connsMu.Lock()
	cur, ok := h.conns[conn.machine.ID]
	if !ok || cur.id != conn.id {
		// Already superseded or swept by heartbeat timeout.
		h.connsMu.Unlock()
		return
	}
	delete(h.conns, conn.machine.ID)
	h.connsMu.Unlock()
	h.closeStreamsForMachine(conn.machine.ID)
	h.connsMu.Lock()

	_, _, alreadyOffline := conn.snapshotTiming()
	if alreadyOffline {
		h.connsMu.Unlock()
		return
	}

	if oldTimer, ok := h.graceTimer[conn.machine.ID]; ok {
		oldTimer.Stop()
	}

	machine := conn.machine
	connID := conn.id
	var timer *time.Timer
	timer = time.AfterFunc(h.cfg.GracePeriod, func() {
		h.connsMu.Lock()
		if curTimer, ok := h.graceTimer[machine.ID]; !ok || curTimer != timer {
			h.connsMu.Unlock()
			return
		}
		delete(h.graceTimer, machine.ID)
		if _, active := h.conns[machine.ID]; active {
			h.connsMu.Unlock()
			return
		}
		h.connsMu.Unlock()

		if conn.markOfflineOnce() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			h.persistOffline(ctx, machine, disconnectedAt, domain.OfflineReasonConnectionClosed, h.cfg.Now())
		}
		_ = connID
	})
	h.graceTimer[machine.ID] = timer
	h.connsMu.Unlock()
}

func (h *Hub) persistOffline(ctx context.Context, machine MachineAuth, offlineSince time.Time, reason domain.OfflineReason, now time.Time) {
	if err := h.repo.MarkMachineOffline(ctx, machine.ID, offlineSince, reason, now); err != nil {
		h.logger.Error("failed to mark machine offline", "machine_id", machine.ID, "err", err)
		return
	}
	h.liveMu.Lock()
	delete(h.liveTelemetry, machine.ID)
	h.offlineMachines[machine.ID] = struct{}{}
	h.liveMu.Unlock()
	ev := MachineEventInput{
		ID:        uuid.New(),
		MachineID: machine.ID,
		Seq:       0,
		At:        now,
		Level:     domain.EventLevelError,
		Source:    domain.EventSourceController,
		Code:      "machine.offline",
		Params: map[string]any{
			"reason":         string(reason),
			"last_online_at": offlineSince.UTC().Format(time.RFC3339),
		},
	}
	if err := h.repo.InsertMachineEvent(ctx, ev); err != nil {
		h.logger.Warn("insert machine.offline event failed", "machine_id", machine.ID, "err", err)
	} else if h.cfg.OnEvent != nil {
		h.cfg.OnEvent(ev)
	}

	if h.cfg.OnStatusChange != nil {
		osCopy := offlineSince
		h.cfg.OnStatusChange(StatusChange{
			MachineID:     machine.ID,
			MachineName:   machine.Name,
			GroupName:     machine.GroupName,
			Online:        false,
			At:            now,
			OfflineSince:  &osCopy,
			OfflineReason: reason,
		})
	}
}

// IsConnected reports whether machineID currently has an active WSS agent connection.
func (h *Hub) IsConnected(machineID uuid.UUID) bool {
	h.connsMu.RLock()
	defer h.connsMu.RUnlock()
	_, ok := h.conns[machineID]
	return ok
}

// ConnectedCount returns the number of currently connected agents.
func (h *Hub) ConnectedCount() int {
	h.connsMu.RLock()
	defer h.connsMu.RUnlock()
	return len(h.conns)
}

// DispatchOp sends an operation to a connected agent and waits for its op.result.
// If ctx is cancelled while awaiting the result, op.cancel is sent at most once.
func (h *Hub) DispatchOp(ctx context.Context, machineID uuid.UUID, op protocol.OpDispatch, onProgress func(protocol.OpProgress)) (protocol.OpResult, error) {
	h.connsMu.RLock()
	conn, ok := h.conns[machineID]
	h.connsMu.RUnlock()
	if !ok {
		return protocol.OpResult{}, ErrMachineOffline
	}
	po := &pendingOp{
		machineID: machineID,
		ch:        make(chan protocol.OpResult, 1),
		progress:  onProgress,
	}
	h.opsMu.Lock()
	h.pendingOps[op.OperationID] = po
	h.opsMu.Unlock()

	defer func() {
		h.opsMu.Lock()
		if cur, ok := h.pendingOps[op.OperationID]; ok && cur == po {
			delete(h.pendingOps, op.OperationID)
		}
		h.opsMu.Unlock()
	}()

	if err := conn.sendJSON(ctx, h.cfg.WriteTimeout, protocol.MsgOpDispatch, op.OperationID, op); err != nil {
		return protocol.OpResult{}, fmt.Errorf("dispatch op %s: %w", op.OperationID, err)
	}

	select {
	case res := <-po.ch:
		return res, nil
	case <-conn.ctx.Done():
		return protocol.OpResult{}, ErrMachineOffline
	case <-ctx.Done():
		// Send op.cancel once on best-effort basis without overriding terminal state.
		_ = conn.sendJSON(context.Background(), h.cfg.WriteTimeout, protocol.MsgOpCancel, op.OperationID, protocol.OpCancel{OperationID: op.OperationID})
		return protocol.OpResult{}, ctx.Err()
	}
}

// SendPolicySync pushes a WatchdogPolicy update to a connected agent.
func (h *Hub) SendPolicySync(ctx context.Context, machineID uuid.UUID, payload protocol.PolicySyncPayload) error {
	h.connsMu.RLock()
	conn, ok := h.conns[machineID]
	h.connsMu.RUnlock()
	if !ok {
		return ErrMachineOffline
	}
	return conn.sendJSON(ctx, h.cfg.WriteTimeout, protocol.MsgPolicySync, "", payload)
}

// SendFrame sends an arbitrary server->agent frame (used by log/terminal streams).
func (h *Hub) SendFrame(ctx context.Context, machineID uuid.UUID, msgType protocol.MsgType, streamID string, payload any) error {
	h.connsMu.RLock()
	conn, ok := h.conns[machineID]
	h.connsMu.RUnlock()
	if !ok {
		return ErrMachineOffline
	}
	return conn.sendJSON(ctx, h.cfg.WriteTimeout, msgType, streamID, payload)
}

// SendBinaryTermIn sends raw PTY input bytes to an agent as a binary WebSocket frame.
func (h *Hub) SendBinaryTermIn(ctx context.Context, machineID uuid.UUID, streamID string, data []byte) error {
	h.connsMu.RLock()
	conn, ok := h.conns[machineID]
	h.connsMu.RUnlock()
	if !ok {
		return ErrMachineOffline
	}
	frame, err := protocol.EncodeBinaryTermFrame(protocol.BinOpTermIn, streamID, data)
	if err != nil {
		return err
	}
	return conn.sendBinary(ctx, h.cfg.WriteTimeout, frame)
}

// RegisterTermStream registers a zero-copy raw byte callback for PTY output scoped to machineID.
func (h *Hub) RegisterTermStream(streamID string, machineID uuid.UUID, rawSink func([]byte), onClose func()) {
	h.streamsMu.Lock()
	h.streams[streamID] = streamEntry{
		machineID: machineID,
		rawSink:   rawSink,
		onClose:   onClose,
	}
	h.streamsMu.Unlock()
}

// RegisterStream registers a callback for inbound log.chunk/term.out frames matching streamID.
func (h *Hub) RegisterStream(streamID string, sink StreamSink) {
	h.RegisterStreamForMachine(streamID, uuid.Nil, sink, nil)
}

// RegisterStreamForMachine registers a stream callback strictly scoped to machineID.
// When the agent disconnects, onClose (if non-nil) is invoked.
func (h *Hub) RegisterStreamForMachine(streamID string, machineID uuid.UUID, sink StreamSink, onClose func()) {
	h.streamsMu.Lock()
	h.streams[streamID] = streamEntry{
		machineID: machineID,
		sink:      sink,
		onClose:   onClose,
	}
	h.streamsMu.Unlock()
}

// UnregisterStream removes a previously registered stream sink.
func (h *Hub) UnregisterStream(streamID string) {
	h.streamsMu.Lock()
	delete(h.streams, streamID)
	h.streamsMu.Unlock()
}

func calibrateSampleTime(serverNow time.Time, sampleAgeMS int64) time.Time {
	if sampleAgeMS <= 0 {
		return serverNow
	}
	d := time.Duration(sampleAgeMS) * time.Millisecond
	if d > maxSampleAge {
		d = maxSampleAge
	}
	return serverNow.Add(-d)
}

func buildInitialPolicySync(machine MachineAuth) (protocol.PolicySyncPayload, bool) {
	var pol protocol.WatchdogPolicy
	hasAny := false
	if len(machine.Policy) > 0 && string(machine.Policy) != "{}" && string(machine.Policy) != "null" {
		if err := json.Unmarshal(machine.Policy, &pol); err == nil {
			hasAny = true
		}
	}
	var af *protocol.AutofanPolicy
	if len(machine.Autofan) > 0 && string(machine.Autofan) != "{}" && string(machine.Autofan) != "null" {
		var parsed protocol.AutofanPolicy
		if err := json.Unmarshal(machine.Autofan, &parsed); err == nil {
			af = &parsed
			hasAny = true
		}
	}
	if !hasAny {
		return protocol.PolicySyncPayload{}, false
	}
	return protocol.PolicySyncPayload{
		Digest:  vault.HashToken(string(machine.Policy) + "|" + string(machine.Autofan)),
		Policy:  pol,
		Autofan: af,
	}, true
}

func extractBearer(hdr string) string {
	scheme, tok, ok := strings.Cut(strings.TrimSpace(hdr), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(tok)
}

type compactGPUMetricSample struct {
	ID       string   `json:"id"`
	TempC    *float64 `json:"temp_c,omitempty"`
	MemTempC *float64 `json:"mem_temp_c,omitempty"`
	PowerW   *float64 `json:"power_w,omitempty"`
	FanPct   *float64 `json:"fan_pct,omitempty"`
	UtilPct  *float64 `json:"util_pct,omitempty"`
}

type compactSystemMetricSample struct {
	CPUPct       *float64                 `json:"cpu_pct,omitempty"`
	CPUTempC     *float64                 `json:"cpu_temp_c,omitempty"`
	CPUPowerW    *float64                 `json:"cpu_power_w,omitempty"`
	Load         []float64                `json:"load,omitempty"`
	MemoryUsedB  *uint64                  `json:"memory_used_b,omitempty"`
	MemoryTotalB *uint64                  `json:"memory_total_b,omitempty"`
	GPUs         []compactGPUMetricSample `json:"gpus,omitempty"`
}

func roundPtr(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	r := math.Round(*v*factor) / factor
	return &r
}

func compactSystemMetric(s protocol.SystemMetrics) compactSystemMetricSample {
	out := compactSystemMetricSample{
		CPUPct:       roundPtr(s.CPUPct, 10),
		CPUTempC:     roundPtr(s.CPUTempC, 10),
		CPUPowerW:    roundPtr(s.CPUPowerW, 10),
		MemoryUsedB:  s.MemoryUsedB,
		MemoryTotalB: s.MemoryTotalB,
	}
	if len(s.Load) > 0 {
		out.Load = []float64{math.Round(s.Load[0]*10) / 10}
	}
	if len(s.GPUs) > 0 {
		out.GPUs = make([]compactGPUMetricSample, 0, len(s.GPUs))
		for _, g := range s.GPUs {
			out.GPUs = append(out.GPUs, compactGPUMetricSample{
				ID:       g.ID,
				TempC:    roundPtr(g.TempC, 10),
				MemTempC: roundPtr(g.MemTempC, 10),
				PowerW:   roundPtr(g.PowerW, 10),
				FanPct:   roundPtr(g.FanPct, 10),
				UtilPct:  roundPtr(g.UtilPct, 10),
			})
		}
	}
	return out
}

type compactMinerStatsSample struct {
	Coin       string   `json:"coin,omitempty"`
	Algorithm  string   `json:"algorithm,omitempty"`
	HashrateHS *float64 `json:"hashrate_hs,omitempty"`
	Accepted   *int64   `json:"accepted,omitempty"`
	Rejected   *int64   `json:"rejected,omitempty"`
}

type compactMiningMetricSample struct {
	Instance string                   `json:"instance"`
	Phase    string                   `json:"phase,omitempty"`
	Pool     string                   `json:"pool,omitempty"`
	Stats    *compactMinerStatsSample `json:"stats,omitempty"`
}

func compactMiningMetric(items []protocol.MinerInstanceMetrics) []compactMiningMetricSample {
	if len(items) == 0 {
		return []compactMiningMetricSample{}
	}
	out := make([]compactMiningMetricSample, 0, len(items))
	for _, it := range items {
		row := compactMiningMetricSample{
			Instance: it.Instance,
			Phase:    it.Phase,
			Pool:     it.Pool,
		}
		if it.Stats != nil {
			coin := strings.TrimSpace(it.Stats.Coin)
			if coin == "" {
				coin = strings.TrimSpace(it.ConfiguredCoin)
			}
			algo := strings.TrimSpace(it.Stats.Algorithm)
			if algo == "" {
				algo = strings.TrimSpace(it.ConfiguredAlgo)
			}
			row.Stats = &compactMinerStatsSample{
				Coin:       coin,
				Algorithm:  algo,
				HashrateHS: roundPtr(it.Stats.HashrateHS, 100),
				Accepted:   it.Stats.Accepted,
				Rejected:   it.Stats.Rejected,
			}
		}
		out = append(out, row)
	}
	return out
}
