package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/store/db"
)

// TelemetryReader implements read/dismiss operations for history metrics, structured
// machine events, BIOS snapshots, and audit logs.
type TelemetryReader struct {
	q             db.Querier
	rawRetention  time.Duration
	now           func() time.Time
	liveSamplesFn func(machineID uuid.UUID, kind string, from, to time.Time) []DecodedBlockSample
}

// SetLiveSamplesFn registers an optional callback returning unflushed in-memory block samples.
func (r *TelemetryReader) SetLiveSamplesFn(fn func(machineID uuid.UUID, kind string, from, to time.Time) []DecodedBlockSample) {
	r.liveSamplesFn = fn
}

// NewTelemetryReader constructs a PostgreSQL-backed TelemetryReader.
func NewTelemetryReader(q db.Querier) *TelemetryReader {
	return &TelemetryReader{
		q:            q,
		rawRetention: 24 * time.Hour,
		now:          func() time.Time { return time.Now().UTC() },
	}
}

// SetRawRetention configures how long raw metrics rows are retained before falling back to metric_minutes.
func (r *TelemetryReader) SetRawRetention(d time.Duration) {
	if d > 0 {
		r.rawRetention = d
	}
}

func (r *TelemetryReader) ListAuditEvents(ctx context.Context, limit, offset int) ([]domain.AuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.q.ListAuditEvents(ctx, db.ListAuditEventsParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list audit events", err)
	}
	out := make([]domain.AuditEvent, 0, len(rows))
	for _, row := range rows {
		var detail map[string]any
		_ = json.Unmarshal(row.Detail, &detail)
		if detail == nil {
			detail = map[string]any{}
		}
		out = append(out, domain.AuditEvent{
			ID:        row.ID,
			Actor:     row.Actor,
			Action:    row.Action,
			Target:    row.Target,
			Detail:    detail,
			CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}

func (r *TelemetryReader) ListMachineEvents(ctx context.Context, machineID string, unreadOnly bool, limit int) ([]map[string]any, error) {
	mid, err := uuid.Parse(machineID)
	if err != nil {
		return nil, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	var clearedAt *time.Time
	dismissed := make(map[string]struct{})
	if unreadOnly {
		if mc, err := r.q.GetMessageClear(ctx, mid); err == nil {
			t := mc.ClearedAt
			clearedAt = &t
		}
		if ds, err := r.q.ListMessageDismissals(ctx, mid); err == nil {
			for _, d := range ds {
				dismissed[d.MessageKey] = struct{}{}
			}
		}
	}

	type feedItem struct {
		at   time.Time
		data map[string]any
	}
	var items []feedItem
	shouldInclude := func(key string, at time.Time) bool {
		if !unreadOnly {
			return true
		}
		if clearedAt != nil && !at.After(*clearedAt) {
			return false
		}
		if _, ok := dismissed[key]; ok {
			return false
		}
		return true
	}

	var rows []db.MachineEvent
	if unreadOnly {
		rows, err = r.q.ListUnreadMachineEvents(ctx, db.ListUnreadMachineEventsParams{
			MachineID: mid,
			Limit:     int32(limit),
		})
	} else {
		rows, err = r.q.ListMachineEvents(ctx, db.ListMachineEventsParams{
			MachineID: mid,
			Limit:     int32(limit),
		})
	}
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "list machine events", err)
	}
	for _, entry := range formatMachineEventRows(rows) {
		at, _ := time.Parse(time.RFC3339Nano, fmt.Sprint(entry["at"]))
		entry["message_key"] = entry["id"]
		items = append(items, feedItem{at: at, data: entry})
	}

	// Merge job targets for this machine (HiveOS Activity Feed).
	if jts, err := r.q.ListJobTargetsByMachine(ctx, db.ListJobTargetsByMachineParams{
		MachineID: mid,
		Limit:     int32(limit),
	}); err == nil {
		for _, jt := range jts {
			at := jt.CreatedAt
			if jt.FinishedAt != nil {
				at = *jt.FinishedAt
			} else if jt.StartedAt != nil {
				at = *jt.StartedAt
			}
			key := "job-" + jt.ID.String()
			if !shouldInclude(key, at) {
				continue
			}
			lvl := "info"
			switch jt.Status {
			case "succeeded":
				lvl = "success"
			case "failed", "unknown":
				lvl = "error"
			case "cancelled", "reconciling":
				lvl = "warning"
			}
			errText := ""
			if jt.Error != nil {
				errText = *jt.Error
			}
			msg := fmt.Sprintf("任务 %s：%s", jt.Kind, jt.Status)
			if errText != "" {
				msg += " (" + errText + ")"
			}
			items = append(items, feedItem{
				at: at,
				data: map[string]any{
					"id":          jt.ID.String(),
					"message_key": key,
					"machine_id":  mid.String(),
					"at":          at.UTC().Format(time.RFC3339Nano),
					"level":       lvl,
					"source":      "job",
					"code":        "job." + jt.Kind,
					"message":     msg,
					"detail": map[string]any{
						"job_id":           jt.JobID.String(),
						"target_id":        jt.ID.String(),
						"kind":             jt.Kind,
						"status":           jt.Status,
						"actor_name":       jt.ActorName,
						"cancel_requested": jt.CancelRequested,
						"output":           jt.Output,
						"output_truncated": jt.OutputTruncated,
						"error":            errText,
					},
				},
			})
		}
	}

	// Merge audit events targeting this machine.
	if audits, err := r.q.ListAuditEventsByTarget(ctx, db.ListAuditEventsByTargetParams{
		Target: mid.String(),
		Limit:  int32(limit),
	}); err == nil {
		for _, a := range audits {
			key := "audit-" + strconv.FormatInt(a.ID, 10)
			if !shouldInclude(key, a.CreatedAt) {
				continue
			}
			var detail map[string]any
			_ = json.Unmarshal(a.Detail, &detail)
			if detail == nil {
				detail = map[string]any{}
			}
			items = append(items, feedItem{
				at: a.CreatedAt,
				data: map[string]any{
					"id":          key,
					"message_key": key,
					"machine_id":  mid.String(),
					"at":          a.CreatedAt.UTC().Format(time.RFC3339Nano),
					"level":       "info",
					"source":      "audit",
					"code":        a.Action,
					"message":     fmt.Sprintf("%s 执行 %s", a.Actor, a.Action),
					"detail":      detail,
				},
			})
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].at.After(items[j].at)
	})
	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		out = append(out, it.data)
	}
	return out, nil
}

func formatMachineEventRows(rows []db.MachineEvent) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		var params map[string]any
		_ = json.Unmarshal(row.Params, &params)
		if params == nil {
			params = map[string]any{}
		}
		entry := map[string]any{
			"id":         row.ID.String(),
			"machine_id": row.MachineID.String(),
			"seq":        row.Seq,
			"at":         row.At.UTC().Format(time.RFC3339Nano),
			"level":      row.Level,
			"source":     row.Source,
			"code":       row.Code,
			"params":     params,
		}
		if row.Instance != nil {
			entry["instance"] = *row.Instance
		}
		out = append(out, entry)
	}
	return out
}

func (r *TelemetryReader) DismissMessage(ctx context.Context, machineID, messageKey string) error {
	mid, err := uuid.Parse(machineID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "machine not found")
	}
	if err := r.q.InsertMessageDismissal(ctx, db.InsertMessageDismissalParams{
		MachineID:   mid,
		MessageKey:  messageKey,
		DismissedAt: time.Now().UTC(),
	}); err != nil {
		return domain.WrapError(domain.ErrInternal, "dismiss message", err)
	}
	return nil
}

func (r *TelemetryReader) ClearMessages(ctx context.Context, machineID string) error {
	mid, err := uuid.Parse(machineID)
	if err != nil {
		return domain.NewError(domain.ErrNotFound, "machine not found")
	}
	if err := r.q.UpsertMessageClear(ctx, db.UpsertMessageClearParams{
		MachineID: mid,
		ClearedAt: time.Now().UTC(),
	}); err != nil {
		return domain.WrapError(domain.ErrInternal, "clear messages", err)
	}
	return nil
}

func (r *TelemetryReader) GetBIOSSnapshot(ctx context.Context, machineID string) (json.RawMessage, error) {
	mid, err := uuid.Parse(machineID)
	if err != nil {
		return nil, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	row, err := r.q.GetBIOSSnapshot(ctx, mid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, domain.WrapError(domain.ErrInternal, "get bios snapshot", err)
	}
	var settings, pending any
	_ = json.Unmarshal(row.Settings, &settings)
	_ = json.Unmarshal(row.Pending, &pending)
	snap := map[string]any{
		"machine_id":  row.MachineID.String(),
		"revision":    row.Revision,
		"licenses":    row.Licenses,
		"settings":    settings,
		"pending":     pending,
		"observed_at": row.ObservedAt,
	}
	if row.LastOperationID != nil {
		snap["last_operation_id"] = row.LastOperationID.String()
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "marshal bios snapshot", err)
	}
	return raw, nil
}

func marshalHistorySample(observedAt time.Time, data []byte) json.RawMessage {
	if len(data) == 0 {
		data = []byte("null")
	}
	const prefix = `{"observed_at":"`
	const middle = `","data":`
	buf := make([]byte, 0, len(prefix)+len(time.RFC3339Nano)+len(middle)+len(data)+1)
	buf = append(buf, prefix...)
	buf = observedAt.UTC().AppendFormat(buf, time.RFC3339Nano)
	buf = append(buf, middle...)
	buf = append(buf, data...)
	buf = append(buf, '}')
	return json.RawMessage(buf)
}

func (r *TelemetryReader) ListHistory(ctx context.Context, machineID, kind string, from, to time.Time, limit int) ([]json.RawMessage, error) {
	mid, err := uuid.Parse(machineID)
	if err != nil {
		return nil, domain.NewError(domain.ErrNotFound, "machine not found")
	}
	if limit <= 0 {
		limit = 300
	} else if limit > 2000 {
		limit = 2000
	}

	nowFn := r.now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	rawRet := r.rawRetention
	if rawRet <= 0 {
		rawRet = 24 * time.Hour
	}

	// Fast path: merge compressed hourly metric_blocks + unflushed in-memory samples.
	// If blocks cover the requested range (or live samples exist), only hit legacy tables
	// for timestamps strictly older than the earliest block (seamless migration window).
	type histPoint struct {
		at   time.Time
		data []byte
	}
	bySec := make(map[int64]histPoint)
	var earliestBlock time.Time

	if bRows, berr := r.q.ListMetricBlocksRange(ctx, db.ListMetricBlocksRangeParams{
		MachineID:    mid,
		Kind:         kind,
		BucketHour:   from.UTC().Truncate(time.Hour),
		BucketHour_2: to.UTC().Truncate(time.Hour),
	}); berr == nil && len(bRows) > 0 {
		// Record block coverage before downsampling so we don't fall back to legacy tables
		// for hours already stored in metric_blocks.
		for _, br := range bRows {
			if earliestBlock.IsZero() || br.BucketHour.Before(earliestBlock) {
				earliestBlock = br.BucketHour
			}
		}
		// Downsample hourly blocks before gzip decompression when range spans more blocks than limit.
		if len(bRows) > limit {
			if limit == 1 {
				bRows = bRows[len(bRows)-1:]
			} else {
				sampledBlocks := make([]db.ListMetricBlocksRangeRow, limit)
				step := float64(len(bRows)-1) / float64(limit-1)
				for i := 0; i < limit; i++ {
					idx := int(float64(i)*step + 0.5)
					if idx >= len(bRows) {
						idx = len(bRows) - 1
					}
					sampledBlocks[i] = bRows[idx]
				}
				bRows = sampledBlocks
			}
		}
		for _, br := range bRows {
			decoded, derr := DecodeMetricBlock(br.BucketHour, br.Payload)
			if derr != nil {
				continue
			}
			for _, s := range decoded {
				if s.ObservedAt.Before(from) || s.ObservedAt.After(to) {
					continue
				}
				if earliestBlock.IsZero() || s.ObservedAt.Before(earliestBlock) {
					earliestBlock = s.ObservedAt
				}
				sec := s.ObservedAt.Unix()
				bySec[sec] = histPoint{at: s.ObservedAt, data: s.Data}
			}
		}
	}
	if r.liveSamplesFn != nil {
		for _, s := range r.liveSamplesFn(mid, kind, from, to) {
			if s.ObservedAt.Before(from) || s.ObservedAt.After(to) {
				continue
			}
			if earliestBlock.IsZero() || s.ObservedAt.Before(earliestBlock) {
				earliestBlock = s.ObservedAt
			}
			sec := s.ObservedAt.Unix()
			bySec[sec] = histPoint{at: s.ObservedAt, data: s.Data}
		}
	}

	needLegacy := len(bySec) == 0 || (!earliestBlock.IsZero() && earliestBlock.Sub(from) > 10*time.Minute)
	if needLegacy {
		legacyTo := to
		if !earliestBlock.IsZero() && earliestBlock.Before(legacyTo) {
			legacyTo = earliestBlock.Add(-time.Second)
		}
		if to.Sub(from) <= 24*time.Hour && nowFn().Sub(from) <= rawRet {
			if rows, err := r.q.ListMetricsRange(ctx, db.ListMetricsRangeParams{
				MachineID:    mid,
				Kind:         kind,
				ObservedAt:   from,
				ObservedAt_2: legacyTo,
				Limit:        int32(limit),
			}); err == nil {
				for _, row := range rows {
					sec := row.ObservedAt.Unix()
					if _, exists := bySec[sec]; !exists {
						bySec[sec] = histPoint{at: row.ObservedAt, data: row.Data}
					}
				}
			}
		} else if to.Sub(from) > 72*time.Hour {
			hRows, herr := r.q.ListMetricHoursRange(ctx, db.ListMetricHoursRangeParams{
				MachineID:    mid,
				Kind:         kind,
				ObservedAt:   from,
				ObservedAt_2: legacyTo,
				Limit:        int32(limit),
			})
			if herr == nil && len(hRows) > 0 {
				for _, row := range hRows {
					sec := row.ObservedAt.Unix()
					if _, exists := bySec[sec]; !exists {
						bySec[sec] = histPoint{at: row.ObservedAt, data: row.Data}
					}
				}
			} else if rows, err := r.q.ListMetricMinutesRange(ctx, db.ListMetricMinutesRangeParams{
				MachineID:    mid,
				Kind:         kind,
				ObservedAt:   from,
				ObservedAt_2: legacyTo,
				Limit:        int32(limit),
			}); err == nil {
				for _, row := range rows {
					sec := row.ObservedAt.Unix()
					if _, exists := bySec[sec]; !exists {
						bySec[sec] = histPoint{at: row.ObservedAt, data: row.Data}
					}
				}
			}
		} else {
			if rows, err := r.q.ListMetricMinutesRange(ctx, db.ListMetricMinutesRangeParams{
				MachineID:    mid,
				Kind:         kind,
				ObservedAt:   from,
				ObservedAt_2: legacyTo,
				Limit:        int32(limit),
			}); err == nil {
				for _, row := range rows {
					sec := row.ObservedAt.Unix()
					if _, exists := bySec[sec]; !exists {
						bySec[sec] = histPoint{at: row.ObservedAt, data: row.Data}
					}
				}
			}
		}
	}

	if len(bySec) == 0 {
		return []json.RawMessage{}, nil
	}
	pts := make([]histPoint, 0, len(bySec))
	for _, p := range bySec {
		pts = append(pts, p)
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].at.Before(pts[j].at) })
	// Downsample uniformly if exceeding requested limit while keeping first and last points.
	if len(pts) > limit {
		if limit == 1 {
			pts = pts[len(pts)-1:]
		} else {
			sampled := make([]histPoint, limit)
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
	}
	out := make([]json.RawMessage, len(pts))
	for i, p := range pts {
		out[i] = marshalHistorySample(p.at, p.data)
	}
	return out, nil
}
