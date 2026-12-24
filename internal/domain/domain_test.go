package domain

import (
	"errors"
	"testing"
)

func TestCanTransitionInstancePhase(t *testing.T) {
	tests := []struct {
		from InstancePhase
		to   InstancePhase
		want bool
	}{
		{InstancePhaseStopped, InstancePhaseStarting, true},
		{InstancePhaseStopped, InstancePhaseRunning, false},
		{InstancePhaseStopped, InstancePhaseStopped, false},

		{InstancePhaseStarting, InstancePhaseRunning, true},
		{InstancePhaseStarting, InstancePhaseFaulted, true},
		{InstancePhaseStarting, InstancePhaseStopping, true},
		{InstancePhaseStarting, InstancePhaseSwitching, false},

		{InstancePhaseRunning, InstancePhaseStopping, true},
		{InstancePhaseRunning, InstancePhaseSwitching, true},
		{InstancePhaseRunning, InstancePhaseFaulted, true},
		{InstancePhaseRunning, InstancePhaseStopped, false},

		{InstancePhaseStopping, InstancePhaseStopped, true},
		{InstancePhaseStopping, InstancePhaseRunning, false},

		{InstancePhaseSwitching, InstancePhaseRunning, true},
		{InstancePhaseSwitching, InstancePhaseStopped, true},
		{InstancePhaseSwitching, InstancePhaseFaulted, false},

		{InstancePhaseFaulted, InstancePhaseStarting, true},
		{InstancePhaseFaulted, InstancePhaseStopping, true},
		{InstancePhaseFaulted, InstancePhaseRunning, false},

		{InstancePhase("bogus"), InstancePhaseRunning, false},
	}

	for _, tc := range tests {
		got := CanTransitionInstancePhase(tc.from, tc.to)
		if got != tc.want {
			t.Errorf("CanTransitionInstancePhase(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestPlatformValidation(t *testing.T) {
	for _, p := range []DevicePlatform{DevicePlatformIOS, DevicePlatformAndroid, DevicePlatformPWA} {
		if !p.Valid() {
			t.Errorf("expected device platform %q to be valid", p)
		}
	}
	if DevicePlatform("windows").Valid() {
		t.Error("expected windows device platform to be invalid")
	}

	for _, p := range []PushPlatform{PushPlatformIOS, PushPlatformAndroid} {
		if !p.Valid() {
			t.Errorf("expected push platform %q to be valid", p)
		}
	}
	if PushPlatform("pwa").Valid() {
		t.Error("expected pwa push platform to be invalid")
	}
}

func TestErrorHelpers(t *testing.T) {
	cause := errors.New("boom")
	err := WrapError(ErrConflict, "duplicate entry", cause).WithDetails(map[string]any{"field": "name"})

	if !IsCode(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	if IsCode(err, ErrNotFound) {
		t.Fatalf("did not expect ErrNotFound")
	}
	if !errors.Is(err, cause) {
		t.Fatalf("expected errors.Is to match wrapped cause")
	}
	de, ok := AsError(err)
	if !ok || de.Details["field"] != "name" {
		t.Fatalf("expected details field=name, got %+v", de)
	}
}
