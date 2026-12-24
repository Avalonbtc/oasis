package protocol

import (
	"encoding/json"
	"math"
	"testing"
)

func TestEnvelopeRoundTripAndZeroVsNil(t *testing.T) {
	zero := 0.0
	temp := 62.5
	payload := TelemetryPayload{
		BootID:      "boot-123",
		SampleAgeMS: 42,
		System: SystemMetrics{
			CPUPct:   &zero,
			CPUTempC: &temp,
			// CPUPowerW intentionally nil (missing/unsupported)
			LogicalCPUs: 16,
		},
	}

	raw, err := MarshalEnvelope(MsgTelemetry, "req-1", payload)
	if err != nil {
		t.Fatalf("MarshalEnvelope failed: %v", err)
	}

	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if env.Version != ProtocolVersion || env.Type != MsgTelemetry || env.ID != "req-1" {
		t.Fatalf("unexpected envelope header: %+v", env)
	}

	got, err := UnmarshalPayload[TelemetryPayload](env)
	if err != nil {
		t.Fatalf("UnmarshalPayload failed: %v", err)
	}
	if got.System.CPUPct == nil || *got.System.CPUPct != 0.0 {
		t.Fatalf("expected CPUPct to preserve 0.0, got %v", got.System.CPUPct)
	}
	if got.System.CPUPowerW != nil {
		t.Fatalf("expected CPUPowerW to remain nil, got %v", *got.System.CPUPowerW)
	}
}

func TestSanitizeFloat(t *testing.T) {
	nan := math.NaN()
	pinf := math.Inf(1)
	ninf := math.Inf(-1)
	zero := 0.0
	val := 12.34

	if SanitizeFloat(nil) != nil {
		t.Fatal("expected nil -> nil")
	}
	if SanitizeFloat(&nan) != nil {
		t.Fatal("expected NaN -> nil")
	}
	if SanitizeFloat(&pinf) != nil {
		t.Fatal("expected +Inf -> nil")
	}
	if SanitizeFloat(&ninf) != nil {
		t.Fatal("expected -Inf -> nil")
	}
	if got := SanitizeFloat(&zero); got == nil || *got != 0.0 {
		t.Fatalf("expected 0.0 -> 0.0, got %v", got)
	}
	if got := SanitizeFloat(&val); got == nil || *got != 12.34 {
		t.Fatalf("expected 12.34 -> 12.34, got %v", got)
	}
}

func TestBinaryTermFrameRoundTrip(t *testing.T) {
	raw, err := EncodeBinaryTermFrame(BinOpTermOut, "stream-123", []byte("hello pty\r\n"))
	if err != nil {
		t.Fatalf("EncodeBinaryTermFrame failed: %v", err)
	}
	op, sid, data, ok := DecodeBinaryTermFrame(raw)
	if !ok || op != BinOpTermOut || sid != "stream-123" || string(data) != "hello pty\r\n" {
		t.Fatalf("unexpected decode: ok=%v op=%d sid=%q data=%q", ok, op, sid, string(data))
	}
	if _, err := EncodeBinaryTermFrame(BinOpTermIn, "", []byte("x")); err == nil {
		t.Fatal("expected empty streamID rejected")
	}
	if _, _, _, ok := DecodeBinaryTermFrame([]byte{BinOpTermOut, 10, 'a'}); ok {
		t.Fatal("expected truncated binary frame rejected")
	}
}
