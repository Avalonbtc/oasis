package agenthub

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/store/db"
)

// ErrNotFound indicates a missing machine or status row.
var ErrNotFound = errors.New("not found")

// MachineAuth represents the minimal machine metadata needed to authenticate an agent connection.
type MachineAuth struct {
	ID        uuid.UUID
	Name      string
	GroupName string
	Policy    json.RawMessage
	Autofan   json.RawMessage
}

// StatusRecord mirrors the connection state machine fields in machine_status.
type StatusRecord struct {
	MachineID       uuid.UUID
	Online          bool
	LastOnlineAt    *time.Time
	OfflineSince    *time.Time
	OfflineReason   string
	LastHeartbeatAt *time.Time
	AgentVersion    string
	BootID          string
	LastEventSeq    int64
}

// MachineEventInput represents a structured event to persist in machine_events.
type MachineEventInput struct {
	ID        uuid.UUID
	MachineID uuid.UUID
	Seq       int64
	At        time.Time
	Level     domain.EventLevel
	Source    domain.EventSource
	Code      string
	Instance  string
	Params    map[string]any
}

// Repository defines the narrow storage contract used by Hub.
type Repository interface {
	GetMachineByAgentTokenHash(ctx context.Context, tokenHash string) (MachineAuth, error)
	GetMachineStatus(ctx context.Context, machineID uuid.UUID) (StatusRecord, error)
	MarkMachineOnline(ctx context.Context, machineID uuid.UUID, now time.Time, agentVersion, bootID string, hardwareJSON []byte) error
	MarkMachineOffline(ctx context.Context, machineID uuid.UUID, offlineSince time.Time, reason domain.OfflineReason, now time.Time) error
	UpdateMachineHeartbeat(ctx context.Context, machineID uuid.UUID, now time.Time) error
	UpdateMachineTelemetry(ctx context.Context, machineID uuid.UUID, systemJSON, miningJSON []byte, observedAt, now time.Time) error
	UpdateMachineLastEventSeq(ctx context.Context, machineID uuid.UUID, seq int64, now time.Time) error
	InsertMachineEvent(ctx context.Context, ev MachineEventInput) error
	InsertMetric(ctx context.Context, machineID uuid.UUID, kind string, observedAt time.Time, dataJSON []byte) error
}

// TelemetryUpdateRow is a single batched update for machine_status telemetry columns.
type TelemetryUpdateRow struct {
	MachineID   uuid.UUID
	SystemJSON  []byte
	MiningJSON  []byte
	ObservedAt  time.Time
	HeartbeatAt time.Time
}

// MetricInsertRow is a single batched insert into the metrics hypertable/partitioned table.
type MetricInsertRow struct {
	MachineID  uuid.UUID
	Kind       string
	ObservedAt time.Time
	DataJSON   []byte
}

// OnlineMachineRecord represents a machine currently marked online=true in machine_status.
type OnlineMachineRecord struct {
	ID              uuid.UUID
	Name            string
	GroupName       string
	LastHeartbeatAt *time.Time
	LastOnlineAt    *time.Time
}

// OnlineReconcileRepository is an optional extension implemented by PGStore so Hub can
// reconcile stale DB online=true records after controller restarts or missed disconnects.
type OnlineReconcileRepository interface {
	ListOnlineMachines(ctx context.Context) ([]OnlineMachineRecord, error)
}

// MetricBlockRepository is an optional extension implemented by PGStore for hourly
// compressed metric blocks (eliminating per-minute PG row/index bloat).
type MetricBlockRepository interface {
	GetMetricBlock(ctx context.Context, machineID uuid.UUID, kind string, bucketHour time.Time) ([]byte, error)
	UpsertMetricBlock(ctx context.Context, machineID uuid.UUID, kind string, bucketHour time.Time, codec int16, sampleCount int, payload []byte) error
}

// BatchRepository is an optional extension implemented by PGStore for high-throughput
// batched telemetry updates and metric inserts.
type BatchRepository interface {
	BatchUpdateMachineTelemetry(ctx context.Context, rows []TelemetryUpdateRow) error
	InsertMetricsBatch(ctx context.Context, rows []MetricInsertRow) error
}

// TxBeginner abstracts pgxpool.Pool.Begin for transaction-scoped settings like synchronous_commit=off.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PGStore adapts sqlc-generated db.Querier to Repository.
type PGStore struct {
	q  db.Querier
	tx TxBeginner
}

// NewPGStore constructs a PostgreSQL-backed Repository for AgentHub.
func NewPGStore(q db.Querier, tx ...TxBeginner) *PGStore {
	var beginner TxBeginner
	if len(tx) > 0 {
		beginner = tx[0]
	}
	return &PGStore{q: q, tx: beginner}
}

func (s *PGStore) withAsyncCommitTx(ctx context.Context, fn func(q db.Querier) error) error {
	if s.tx == nil {
		return fn(s.q)
	}
	tx, err := s.tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL synchronous_commit = off"); err != nil {
		return err
	}
	if err := fn(db.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) GetMachineByAgentTokenHash(ctx context.Context, tokenHash string) (MachineAuth, error) {
	row, err := s.q.GetMachineByAgentTokenHash(ctx, &tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MachineAuth{}, ErrNotFound
		}
		return MachineAuth{}, err
	}
	return MachineAuth{
		ID:        row.ID,
		Name:      row.Name,
		GroupName: row.GroupName,
		Policy:    row.Policy,
		Autofan:   row.Autofan,
	}, nil
}

func (s *PGStore) GetMachineStatus(ctx context.Context, machineID uuid.UUID) (StatusRecord, error) {
	row, err := s.q.GetMachineStatus(ctx, machineID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return StatusRecord{}, ErrNotFound
		}
		return StatusRecord{}, err
	}
	var reason, agentVer, bootID string
	if row.OfflineReason != nil {
		reason = *row.OfflineReason
	}
	if row.AgentVersion != nil {
		agentVer = *row.AgentVersion
	}
	if row.BootID != nil {
		bootID = *row.BootID
	}
	return StatusRecord{
		MachineID:       row.MachineID,
		Online:          row.Online,
		LastOnlineAt:    row.LastOnlineAt,
		OfflineSince:    row.OfflineSince,
		OfflineReason:   reason,
		LastHeartbeatAt: row.LastHeartbeatAt,
		AgentVersion:    agentVer,
		BootID:          bootID,
		LastEventSeq:    row.LastEventSeq,
	}, nil
}

func (s *PGStore) MarkMachineOnline(ctx context.Context, machineID uuid.UUID, now time.Time, agentVersion, bootID string, hardwareJSON []byte) error {
	var av, bid *string
	if agentVersion != "" {
		av = &agentVersion
	}
	if bootID != "" {
		bid = &bootID
	}
	return s.q.MarkMachineOnline(ctx, db.MarkMachineOnlineParams{
		MachineID:    machineID,
		LastOnlineAt: &now,
		AgentVersion: av,
		BootID:       bid,
		Hardware:     hardwareJSON,
	})
}

func (s *PGStore) MarkMachineOffline(ctx context.Context, machineID uuid.UUID, offlineSince time.Time, reason domain.OfflineReason, now time.Time) error {
	r := string(reason)
	return s.q.MarkMachineOffline(ctx, db.MarkMachineOfflineParams{
		MachineID:     machineID,
		OfflineSince:  &offlineSince,
		OfflineReason: &r,
		UpdatedAt:     now,
	})
}

func (s *PGStore) UpdateMachineHeartbeat(ctx context.Context, machineID uuid.UUID, now time.Time) error {
	return s.q.UpdateMachineHeartbeat(ctx, db.UpdateMachineHeartbeatParams{
		MachineID:       machineID,
		LastHeartbeatAt: &now,
	})
}

func (s *PGStore) UpdateMachineTelemetry(ctx context.Context, machineID uuid.UUID, systemJSON, miningJSON []byte, observedAt, now time.Time) error {
	return s.q.UpdateMachineTelemetry(ctx, db.UpdateMachineTelemetryParams{
		MachineID:        machineID,
		System:           systemJSON,
		Mining:           miningJSON,
		SystemObservedAt: &observedAt,
		LastHeartbeatAt:  &now,
	})
}

func (s *PGStore) UpdateMachineLastEventSeq(ctx context.Context, machineID uuid.UUID, seq int64, now time.Time) error {
	return s.q.UpdateMachineLastEventSeq(ctx, db.UpdateMachineLastEventSeqParams{
		MachineID:    machineID,
		LastEventSeq: seq,
		UpdatedAt:    now,
	})
}

func (s *PGStore) InsertMachineEvent(ctx context.Context, ev MachineEventInput) error {
	params := ev.Params
	if params == nil {
		params = map[string]any{}
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	var inst *string
	if ev.Instance != "" {
		inst = &ev.Instance
	}
	return s.q.InsertMachineEvent(ctx, db.InsertMachineEventParams{
		ID:        ev.ID,
		MachineID: ev.MachineID,
		Seq:       ev.Seq,
		At:        ev.At,
		Level:     string(ev.Level),
		Source:    string(ev.Source),
		Code:      ev.Code,
		Instance:  inst,
		Params:    raw,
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

func (s *PGStore) BatchUpdateMachineTelemetry(ctx context.Context, rows []TelemetryUpdateRow) error {
	if len(rows) == 0 {
		return nil
	}
	n := len(rows)
	mids := make([]uuid.UUID, n)
	systems := make([][]byte, n)
	minings := make([][]byte, n)
	obsAts := make([]time.Time, n)
	hbAts := make([]time.Time, n)
	for i, r := range rows {
		mids[i] = r.MachineID
		systems[i] = r.SystemJSON
		minings[i] = r.MiningJSON
		obsAts[i] = r.ObservedAt
		hbAts[i] = r.HeartbeatAt
	}
	return s.withAsyncCommitTx(ctx, func(q db.Querier) error {
		return q.BatchUpdateMachineTelemetry(ctx, db.BatchUpdateMachineTelemetryParams{
			MachineIds:   mids,
			Systems:      systems,
			Minings:      minings,
			ObservedAts:  obsAts,
			HeartbeatAts: hbAts,
		})
	})
}

func (s *PGStore) InsertMetricsBatch(ctx context.Context, rows []MetricInsertRow) error {
	if len(rows) == 0 {
		return nil
	}
	n := len(rows)
	mids := make([]uuid.UUID, n)
	kinds := make([]string, n)
	obsAts := make([]time.Time, n)
	datas := make([][]byte, n)
	for i, r := range rows {
		mids[i] = r.MachineID
		kinds[i] = r.Kind
		obsAts[i] = r.ObservedAt
		datas[i] = r.DataJSON
	}
	return s.withAsyncCommitTx(ctx, func(q db.Querier) error {
		return q.InsertMetricsBatch(ctx, db.InsertMetricsBatchParams{
			MachineIds:  mids,
			Kinds:       kinds,
			ObservedAts: obsAts,
			Datas:       datas,
		})
	})
}

type rowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *PGStore) ListOnlineMachines(ctx context.Context) ([]OnlineMachineRecord, error) {
	// Narrow query skips TOASTed JSONB telemetry blobs fetched by ListMachinesWithStatus.
	if rq, ok := s.tx.(rowsQuerier); ok {
		rows, err := rq.Query(ctx, `
			SELECT m.id, m.name, m.group_name, ms.last_heartbeat_at, ms.last_online_at
			FROM machines m
			JOIN machine_status ms ON ms.machine_id = m.id
			WHERE ms.online = true`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []OnlineMachineRecord
		for rows.Next() {
			var r OnlineMachineRecord
			if err := rows.Scan(&r.ID, &r.Name, &r.GroupName, &r.LastHeartbeatAt, &r.LastOnlineAt); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rows.Err()
	}
	rows, err := s.q.ListMachinesWithStatus(ctx)
	if err != nil {
		return nil, err
	}
	var out []OnlineMachineRecord
	for _, r := range rows {
		if !r.Online {
			continue
		}
		out = append(out, OnlineMachineRecord{
			ID:              r.ID,
			Name:            r.Name,
			GroupName:       r.GroupName,
			LastHeartbeatAt: r.LastHeartbeatAt,
			LastOnlineAt:    r.LastOnlineAt,
		})
	}
	return out, nil
}

func (s *PGStore) GetMetricBlock(ctx context.Context, machineID uuid.UUID, kind string, bucketHour time.Time) ([]byte, error) {
	payload, err := s.q.GetMetricBlock(ctx, db.GetMetricBlockParams{
		MachineID:  machineID,
		Kind:       kind,
		BucketHour: bucketHour,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return payload, nil
}

func (s *PGStore) UpsertMetricBlock(ctx context.Context, machineID uuid.UUID, kind string, bucketHour time.Time, codec int16, sampleCount int, payload []byte) error {
	return s.withAsyncCommitTx(ctx, func(q db.Querier) error {
		return q.UpsertMetricBlock(ctx, db.UpsertMetricBlockParams{
			MachineID:   machineID,
			Kind:        kind,
			BucketHour:  bucketHour,
			Codec:       codec,
			SampleCount: int32(sampleCount),
			Payload:     payload,
		})
	})
}
