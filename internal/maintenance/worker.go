package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	"github.com/oasis-ops/oasis/internal/bmc"
	"github.com/oasis-ops/oasis/internal/store/db"
	"github.com/oasis-ops/oasis/internal/vault"
)

const (
	rollupWatermarkName = "metric_minutes"
	hourlyWatermarkName = "metric_hours"
	bmcHeartbeatMaxAge  = 15 * time.Minute
)

// BMCMachine holds minimal fields to poll a machine's BMC.
type BMCMachine struct {
	ID           uuid.UUID
	Name         string
	BMCConfig    json.RawMessage
	BMCSecretEnc *string
}

// Repository defines the narrow storage contract used by Worker.
type Repository interface {
	EnsureMetricPartitionsUTC(ctx context.Context) error
	GetTelemetryWatermark(ctx context.Context, name string) (time.Time, bool, error)
	UpsertTelemetryWatermark(ctx context.Context, name string, throughAt time.Time) error
	RollupMetricMinutes(ctx context.Context, from, to time.Time) error
	PruneOldMetrics(ctx context.Context, cutoff time.Time) error
	PruneOldMetricMinutes(ctx context.Context, cutoff time.Time) error
	DeleteExpiredWebSessions(ctx context.Context) error
	PruneLoginLimits(ctx context.Context, cutoff time.Time) error
	ListMachinesWithBMC(ctx context.Context) ([]BMCMachine, error)
	UpdateMachinePowerSnapshot(ctx context.Context, machineID uuid.UUID, powerJSON []byte, observedAt time.Time) error
	UpdateMachineSensorsSnapshot(ctx context.Context, machineID uuid.UUID, sensorsJSON []byte, observedAt time.Time) error
	InsertMetric(ctx context.Context, machineID uuid.UUID, kind string, observedAt time.Time, dataJSON []byte) error
}

// PGStore adapts sqlc db.Querier to Repository.
type PGStore struct {
	q db.Querier
}

func NewPGStore(q db.Querier) *PGStore { return &PGStore{q: q} }

func (s *PGStore) EnsureMetricPartitionsUTC(ctx context.Context) error {
	return s.q.EnsureMetricPartitionsUTC(ctx)
}

func (s *PGStore) GetTelemetryWatermark(ctx context.Context, name string) (time.Time, bool, error) {
	wm, err := s.q.GetTelemetryWatermark(ctx, name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, err
	}
	return wm.ThroughAt, true, nil
}

func (s *PGStore) UpsertTelemetryWatermark(ctx context.Context, name string, throughAt time.Time) error {
	return s.q.UpsertTelemetryWatermark(ctx, db.UpsertTelemetryWatermarkParams{Name: name, ThroughAt: throughAt})
}

// HourlyRollupRepository is an optional extension implemented by PGStore for 1-hour metric rollups.
type HourlyRollupRepository interface {
	RollupMetricHours(ctx context.Context, from, to time.Time) error
}

func (s *PGStore) RollupMetricHours(ctx context.Context, from, to time.Time) error {
	return s.q.RollupMetricHours(ctx, db.RollupMetricHoursParams{ObservedAt: from, ObservedAt_2: to})
}

func (s *PGStore) RollupMetricMinutes(ctx context.Context, from, to time.Time) error {
	return s.q.RollupMetricMinutes(ctx, db.RollupMetricMinutesParams{ObservedAt: from, ObservedAt_2: to})
}

func (s *PGStore) PruneOldMetrics(ctx context.Context, cutoff time.Time) error {
	return s.q.PruneOldMetrics(ctx, cutoff)
}

func (s *PGStore) PruneOldMetricMinutes(ctx context.Context, cutoff time.Time) error {
	return s.q.PruneOldMetricMinutes(ctx, cutoff)
}

func (s *PGStore) DeleteExpiredWebSessions(ctx context.Context) error {
	return s.q.DeleteExpiredWebSessions(ctx)
}

func (s *PGStore) PruneLoginLimits(ctx context.Context, cutoff time.Time) error {
	return s.q.PruneLoginLimits(ctx, cutoff)
}

func (s *PGStore) ListMachinesWithBMC(ctx context.Context) ([]BMCMachine, error) {
	rows, err := s.q.ListMachinesWithBMC(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]BMCMachine, 0, len(rows))
	for _, r := range rows {
		out = append(out, BMCMachine{
			ID:           r.ID,
			Name:         r.Name,
			BMCConfig:    r.BmcConfig,
			BMCSecretEnc: r.BmcSecretEnc,
		})
	}
	return out, nil
}

// CombinedBMCRepository is an optional extension that merges BMC power & sensors into one UPDATE.
type CombinedBMCRepository interface {
	UpdateMachineBMCSnapshot(ctx context.Context, machineID uuid.UUID, powerJSON, sensorsJSON []byte, observedAt time.Time, updateSensors bool) error
}

func (s *PGStore) UpdateMachinePowerSnapshot(ctx context.Context, machineID uuid.UUID, powerJSON []byte, observedAt time.Time) error {
	return s.q.UpdateMachinePowerSnapshot(ctx, db.UpdateMachinePowerSnapshotParams{
		MachineID:       machineID,
		Power:           powerJSON,
		PowerObservedAt: &observedAt,
	})
}

func (s *PGStore) UpdateMachineSensorsSnapshot(ctx context.Context, machineID uuid.UUID, sensorsJSON []byte, observedAt time.Time) error {
	return s.q.UpdateMachineSensorsSnapshot(ctx, db.UpdateMachineSensorsSnapshotParams{
		MachineID:         machineID,
		Sensors:           sensorsJSON,
		SensorsObservedAt: &observedAt,
	})
}

func (s *PGStore) UpdateMachineBMCSnapshot(ctx context.Context, machineID uuid.UUID, powerJSON, sensorsJSON []byte, observedAt time.Time, updateSensors bool) error {
	return s.q.UpdateMachineBMCSnapshot(ctx, db.UpdateMachineBMCSnapshotParams{
		MachineID:       machineID,
		Power:           powerJSON,
		PowerObservedAt: &observedAt,
		Sensors:         sensorsJSON,
		UpdateSensors:   updateSensors,
	})
}

func (s *PGStore) InsertMetric(ctx context.Context, machineID uuid.UUID, kind string, observedAt time.Time, dataJSON []byte) error {
	return s.q.InsertMetric(ctx, db.InsertMetricParams{
		MachineID:  machineID,
		Kind:       kind,
		ObservedAt: observedAt,
		Data:       dataJSON,
	})
}

// Config configures intervals and retention policies for background maintenance.
type Config struct {
	PartitionInterval   time.Duration
	RollupInterval      time.Duration
	AuthCleanupInterval time.Duration
	BMCPollInterval     time.Duration
	RawRetention        time.Duration
	MinuteRetention     time.Duration
	BMCConcurrency      int
	TLSCache            *bmc.TLSClientCache
	Now                 func() time.Time
	Logger              *slog.Logger
	OnBMCUpdate         func(machineID uuid.UUID, res bmc.TelemetryResult)
}

type bmcSnapshotState struct {
	powerFP          string
	sensorsFP        string
	lastPowerWrite   time.Time
	lastSensorsWrite time.Time
}

// Worker runs periodic UTC partition provisioning, metric minute rollups, retention pruning,
// expired auth session cleanup, and Redfish/IPMI BMC telemetry polling.
type Worker struct {
	repo    Repository
	cipher  *vault.Cipher
	cfg     Config
	logger  *slog.Logger
	bmcMu   sync.Mutex
	lastBMC map[uuid.UUID]bmcSnapshotState
}

// NewWorker constructs a background maintenance Worker.
func NewWorker(repo Repository, cipher *vault.Cipher, cfg Config) *Worker {
	if cfg.PartitionInterval <= 0 {
		cfg.PartitionInterval = 6 * time.Hour
	}
	if cfg.RollupInterval <= 0 {
		cfg.RollupInterval = 5 * time.Minute
	}
	if cfg.AuthCleanupInterval <= 0 {
		cfg.AuthCleanupInterval = 15 * time.Minute
	}
	if cfg.BMCPollInterval <= 0 {
		cfg.BMCPollInterval = 2 * time.Minute
	}
	if cfg.RawRetention <= 0 {
		cfg.RawRetention = 24 * time.Hour
	}
	if cfg.MinuteRetention <= 0 {
		cfg.MinuteRetention = 14 * 24 * time.Hour
	}
	if cfg.BMCConcurrency <= 0 {
		cfg.BMCConcurrency = 8
	}
	if cfg.TLSCache == nil {
		cfg.TLSCache = bmc.DefaultTLSCache
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{
		repo:    repo,
		cipher:  cipher,
		cfg:     cfg,
		logger:  logger,
		lastBMC: make(map[uuid.UUID]bmcSnapshotState),
	}
}

// Run starts all periodic maintenance loops until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	// Ensure UTC partitions exist immediately on startup.
	if err := w.repo.EnsureMetricPartitionsUTC(ctx); err != nil {
		w.logger.Warn("initial UTC partition check failed", "err", err)
	}

	partTicker := time.NewTicker(w.cfg.PartitionInterval)
	rollupTicker := time.NewTicker(w.cfg.RollupInterval)
	pruneTicker := time.NewTicker(time.Hour)
	authTicker := time.NewTicker(w.cfg.AuthCleanupInterval)
	bmcTicker := time.NewTicker(w.cfg.BMCPollInterval)
	defer partTicker.Stop()
	defer rollupTicker.Stop()
	defer pruneTicker.Stop()
	defer authTicker.Stop()
	defer bmcTicker.Stop()

	var bmcRunning atomic.Bool
	// Trigger an initial non-blocking BMC poll at startup so dashboards show data immediately.
	if bmcRunning.CompareAndSwap(false, true) {
		go func() {
			defer bmcRunning.Store(false)
			w.PollBMCOnce(ctx)
		}()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-partTicker.C:
			if err := w.repo.EnsureMetricPartitionsUTC(ctx); err != nil {
				w.logger.Warn("partition maintenance failed", "err", err)
			}
		case <-rollupTicker.C:
			w.RollupOnce(ctx)
		case <-pruneTicker.C:
			w.PruneOnce(ctx)
		case <-authTicker.C:
			w.CleanupAuthOnce(ctx)
		case <-bmcTicker.C:
			if bmcRunning.CompareAndSwap(false, true) {
				go func() {
					defer bmcRunning.Store(false)
					w.PollBMCOnce(ctx)
				}()
			}
		}
	}
}

// RollupOnce aggregates completed raw metrics into metric_minutes aligned to 5-minute buckets
// (avoiding repeated ON CONFLICT DO UPDATE rewrites) with a 1-hour batch cap after downtime.
func (w *Worker) RollupOnce(ctx context.Context) {
	now := w.cfg.Now().UTC()
	var target time.Time
	if w.cfg.RollupInterval >= 5*time.Minute {
		target = now.Truncate(5 * time.Minute)
	} else {
		target = now.Truncate(time.Minute).Add(-time.Minute)
	}
	from, ok, err := w.repo.GetTelemetryWatermark(ctx, rollupWatermarkName)
	if err != nil {
		w.logger.Warn("load telemetry watermark failed", "err", err)
		return
	}
	if !ok {
		from = target.Add(-10 * time.Minute)
	}
	if !from.Before(target) {
		return
	}
	if target.Sub(from) > time.Hour {
		target = from.Add(time.Hour)
	}
	if err := w.repo.RollupMetricMinutes(ctx, from, target); err != nil {
		w.logger.Warn("rollup metric_minutes failed", "err", err)
		return
	}
	if err := w.repo.UpsertTelemetryWatermark(ctx, rollupWatermarkName, target); err != nil {
		w.logger.Warn("advance telemetry watermark failed", "err", err)
	}
	w.rollupHoursOnce(ctx)
}

func (w *Worker) rollupHoursOnce(ctx context.Context) {
	hr, ok := w.repo.(HourlyRollupRepository)
	if !ok {
		return
	}
	target := w.cfg.Now().UTC().Truncate(time.Hour)
	from, hasWM, err := w.repo.GetTelemetryWatermark(ctx, hourlyWatermarkName)
	if err != nil {
		w.logger.Warn("load hourly telemetry watermark failed", "err", err)
		return
	}
	if !hasWM {
		from = target.Add(-2 * time.Hour)
	}
	if !from.Before(target) {
		return
	}
	if target.Sub(from) > 24*time.Hour {
		target = from.Add(24 * time.Hour)
	}
	if err := hr.RollupMetricHours(ctx, from, target); err != nil {
		w.logger.Warn("rollup metric_hours failed", "err", err)
		return
	}
	if err := w.repo.UpsertTelemetryWatermark(ctx, hourlyWatermarkName, target); err != nil {
		w.logger.Warn("advance hourly telemetry watermark failed", "err", err)
	}
}

// PruneOnce deletes expired raw metrics and minute rollups according to retention policy.
// When RawRetention is in [24h, 48h], daily DROP TABLE partitions in EnsureMetricPartitionsUTC
// already reclaim expired raw metrics in O(1) without full-partition DELETE bloat.
func (w *Worker) PruneOnce(ctx context.Context) {
	now := w.cfg.Now().UTC().Truncate(time.Minute)
	if w.cfg.RawRetention < 24*time.Hour || w.cfg.RawRetention > 48*time.Hour {
		if err := w.repo.PruneOldMetrics(ctx, now.Add(-w.cfg.RawRetention)); err != nil {
			w.logger.Warn("prune old metrics failed", "err", err)
		}
	}
	if err := w.repo.PruneOldMetricMinutes(ctx, now.Add(-w.cfg.MinuteRetention)); err != nil {
		w.logger.Warn("prune old metric_minutes failed", "err", err)
	}
}

// CleanupAuthOnce removes expired web sessions and stale login rate-limit buckets.
func (w *Worker) CleanupAuthOnce(ctx context.Context) {
	if err := w.repo.DeleteExpiredWebSessions(ctx); err != nil {
		w.logger.Warn("delete expired web sessions failed", "err", err)
	}
	if err := w.repo.PruneLoginLimits(ctx, w.cfg.Now().UTC().Add(-24*time.Hour)); err != nil {
		w.logger.Warn("prune login limits failed", "err", err)
	}
}

// PollBMCOnce polls all machines with bmc_config concurrently (bounded by BMCConcurrency).
func (w *Worker) PollBMCOnce(ctx context.Context) {
	machines, err := w.repo.ListMachinesWithBMC(ctx)
	if err != nil {
		w.logger.Warn("list machines with BMC failed", "err", err)
		return
	}
	if len(machines) == 0 {
		return
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(w.cfg.BMCConcurrency)

	for _, m := range machines {
		machine := m
		g.Go(func() error {
			var cfg bmc.Config
			if err := json.Unmarshal(machine.BMCConfig, &cfg); err != nil {
				return nil
			}
			if w.cipher != nil && machine.BMCSecretEnc != nil && *machine.BMCSecretEnc != "" {
				if plain, err := w.cipher.Decrypt(*machine.BMCSecretEnc, vault.MachineSecretAAD(machine.ID, "bmc")); err == nil {
					cfg.Password = plain
				}
			}
			var res bmc.TelemetryResult
			switch cfg.Provider {
			case "redfish":
				r, err := bmc.CollectRedfish(gctx, w.cfg.TLSCache, cfg)
				if err != nil {
					w.logger.Warn("redfish poll failed", "machine", machine.Name, "err", err)
					return nil
				}
				res = r
			case "ipmi":
				r, err := bmc.CollectIPMI(gctx, cfg)
				if err != nil {
					w.logger.Warn("ipmi poll failed", "machine", machine.Name, "err", err)
					return nil
				}
				res = r
			default:
				return nil
			}

			items := res.Sensors
			if items == nil {
				items = []bmc.SensorReading{}
			}
			pwrJSON, _ := json.Marshal(res.Power)
			snsJSON, _ := json.Marshal(bmc.SensorsSnapshot{
				Items:       items,
				Unsupported: res.Unsupported,
			})
			observedAt := w.cfg.Now().UTC()

			pwrFP := string(pwrJSON)
			snsFP := sensorFingerprint(items, res.Unsupported)

			w.bmcMu.Lock()
			prev, hasPrev := w.lastBMC[machine.ID]
			w.bmcMu.Unlock()

			powerChanged := !hasPrev || prev.powerFP != pwrFP || observedAt.Sub(prev.lastPowerWrite) >= bmcHeartbeatMaxAge
			sensorsChanged := !hasPrev || prev.sensorsFP != snsFP || observedAt.Sub(prev.lastSensorsWrite) >= bmcHeartbeatMaxAge

			if powerChanged || sensorsChanged {
				var writeErr error
				if combined, ok := w.repo.(CombinedBMCRepository); ok {
					var snsPayload []byte
					if sensorsChanged {
						snsPayload = snsJSON
					}
					writeErr = combined.UpdateMachineBMCSnapshot(gctx, machine.ID, pwrJSON, snsPayload, observedAt, sensorsChanged)
				} else {
					if powerChanged {
						writeErr = w.repo.UpdateMachinePowerSnapshot(gctx, machine.ID, pwrJSON, observedAt)
					}
					if sensorsChanged {
						if err := w.repo.UpdateMachineSensorsSnapshot(gctx, machine.ID, snsJSON, observedAt); writeErr == nil {
							writeErr = err
						}
					}
				}
				if writeErr == nil {
					w.bmcMu.Lock()
					next := prev
					next.powerFP = pwrFP
					next.lastPowerWrite = observedAt
					if sensorsChanged {
						next.sensorsFP = snsFP
						next.lastSensorsWrite = observedAt
					}
					w.lastBMC[machine.ID] = next
					w.bmcMu.Unlock()
				}
				if w.cfg.OnBMCUpdate != nil {
					w.cfg.OnBMCUpdate(machine.ID, res)
				}
			}
			if res.Power.Watts != nil {
				_ = w.repo.InsertMetric(gctx, machine.ID, "power", observedAt, pwrJSON)
			}
			return nil
		})
	}
	_ = g.Wait()
}

func sensorFingerprint(items []bmc.SensorReading, unsupported []string) string {
	var b strings.Builder
	b.Grow(len(items)*32 + len(unsupported)*16)
	for _, s := range items {
		b.WriteString(s.Name)
		b.WriteByte('|')
		b.WriteString(s.Health)
		b.WriteByte('|')
		if s.Reading == nil {
			b.WriteString("nil")
		} else if s.Kind == "power" {
			// Exact system wattage is already persisted in the lightweight power column;
			// skip numeric watt jitter here so 4KB TOASTed sensors aren't rewritten on normal load swings.
			b.WriteByte('*')
		} else {
			v := *s.Reading
			u := strings.ToUpper(s.Unit)
			switch {
			case s.Kind == "fan" || strings.Contains(u, "RPM"):
				v = math.Round(v/50) * 50
			case s.Kind == "temp" || strings.Contains(u, "C"):
				v = math.Round(v)
			default:
				v = math.Round(v*10) / 10
			}
			b.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
		}
		b.WriteByte('\n')
	}
	if len(unsupported) > 0 {
		u := slices.Clone(unsupported)
		slices.Sort(u)
		b.WriteString("U:")
		for _, item := range u {
			b.WriteString(item)
			b.WriteByte(',')
		}
	}
	return b.String()
}
