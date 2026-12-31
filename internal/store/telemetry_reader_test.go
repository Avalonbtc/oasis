package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/store/db"
)

type stubBlocksQuerier struct {
	db.Querier
	rows []db.ListMetricBlocksRangeRow
}

func (s *stubBlocksQuerier) ListMetricBlocksRange(_ context.Context, _ db.ListMetricBlocksRangeParams) ([]db.ListMetricBlocksRangeRow, error) {
	return s.rows, nil
}

func (s *stubBlocksQuerier) ListMetricsRange(_ context.Context, _ db.ListMetricsRangeParams) ([]db.Metric, error) {
	return nil, nil
}

func (s *stubBlocksQuerier) ListMetricMinutesRange(_ context.Context, _ db.ListMetricMinutesRangeParams) ([]db.MetricMinute, error) {
	return nil, nil
}

func (s *stubBlocksQuerier) ListMetricHoursRange(_ context.Context, _ db.ListMetricHoursRangeParams) ([]db.MetricMinute, error) {
	return nil, nil
}

func TestListHistoryLimitOneNoPanic(t *testing.T) {
	base := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	var rows []db.ListMetricBlocksRangeRow
	for h := 0; h < 5; h++ {
		payload, _, err := EncodeMetricBlock([]BlockSample{
			{OffsetSec: 0, Data: json.RawMessage(`{"hs":10}`)},
			{OffsetSec: 60, Data: json.RawMessage(`{"hs":20}`)},
		})
		if err != nil {
			t.Fatalf("EncodeMetricBlock: %v", err)
		}
		rows = append(rows, db.ListMetricBlocksRangeRow{
			BucketHour: base.Add(time.Duration(h) * time.Hour),
			Payload:    payload,
		})
	}
	reader := NewTelemetryReader(&stubBlocksQuerier{rows: rows})
	out, err := reader.ListHistory(context.Background(), uuid.NewString(), "mining", base, base.Add(5*time.Hour), 1)
	if err != nil {
		t.Fatalf("ListHistory(limit=1) error: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("expected 1 point, got %d", len(out))
	}
}

func TestMarshalHistorySample(t *testing.T) {
	ts := time.Date(2026, 12, 24, 9, 10, 11, 123456789, time.FixedZone("CST", 8*3600))

	raw := marshalHistorySample(ts, []byte(`{"cpu_pct":42.5,"gpus":[]}`))
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json %q: %v", string(raw), err)
	}
	if parsed["observed_at"] != ts.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("unexpected observed_at: %v", parsed["observed_at"])
	}
	dataMap, ok := parsed["data"].(map[string]any)
	if !ok || dataMap["cpu_pct"] != 42.5 {
		t.Fatalf("unexpected data payload: %#v", parsed["data"])
	}

	rawEmpty := marshalHistorySample(ts, nil)
	var parsedEmpty map[string]any
	if err := json.Unmarshal(rawEmpty, &parsedEmpty); err != nil {
		t.Fatalf("invalid json for empty data %q: %v", string(rawEmpty), err)
	}
	if parsedEmpty["data"] != nil {
		t.Fatalf("expected null data for empty input, got %#v", parsedEmpty["data"])
	}
}
