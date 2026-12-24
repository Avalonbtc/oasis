package store

import (
	"encoding/json"
	"testing"
	"time"
)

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
