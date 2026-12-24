package store

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestMetricBlockEncodeDecodeMergeAndCompression(t *testing.T) {
	base := time.Date(2026, 12, 24, 14, 0, 0, 0, time.UTC)
	samples := make([]BlockSample, 0, 60)
	rawBytes := 0
	for m := 0; m < 60; m++ {
		data := json.RawMessage(fmt.Sprintf(`{"cpu_pct":%.1f,"cpu_temp_c":%.1f,"cpu_power_w":%.1f,"load":[%.1f]}`,
			98.5+float64(m%3)*0.2, 54.0+float64(m%2)*0.5, 305.0+float64(m%4), 128.0))
		rawBytes += len(data)
		samples = append(samples, BlockSample{OffsetSec: uint16(m * 60), Data: data})
	}
	encoded, count, err := EncodeMetricBlock(samples)
	if err != nil {
		t.Fatalf("EncodeMetricBlock failed: %v", err)
	}
	if count != 60 {
		t.Fatalf("expected 60 samples, got %d", count)
	}
	if len(encoded) >= rawBytes/10 {
		t.Fatalf("expected >10x compression over raw JSON (%d bytes), got %d bytes", rawBytes, len(encoded))
	}

	// Merge an overlapping offset (0) and a new offset (3599).
	merged, mcount, err := MergeMetricBlock(encoded, []BlockSample{
		{OffsetSec: 0, Data: json.RawMessage(`{"cpu_pct":99.9}`)},
		{OffsetSec: 3599, Data: json.RawMessage(`{"cpu_pct":50.0}`)},
	})
	if err != nil {
		t.Fatalf("MergeMetricBlock failed: %v", err)
	}
	if mcount != 61 {
		t.Fatalf("expected 61 merged samples, got %d", mcount)
	}
	decoded, err := DecodeMetricBlock(base, merged)
	if err != nil {
		t.Fatalf("DecodeMetricBlock failed: %v", err)
	}
	if len(decoded) != 61 {
		t.Fatalf("expected 61 decoded samples, got %d", len(decoded))
	}
	if !decoded[0].ObservedAt.Equal(base) || string(decoded[0].Data) != `{"cpu_pct":99.9}` {
		t.Fatalf("unexpected overwritten sample 0: %+v", decoded[0])
	}
	if !decoded[60].ObservedAt.Equal(base.Add(3599 * time.Second)) {
		t.Fatalf("unexpected sample 60 time: %v", decoded[60].ObservedAt)
	}
}
