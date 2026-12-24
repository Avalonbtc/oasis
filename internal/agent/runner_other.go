//go:build !linux

package agent

import (
	"context"
	"errors"
)

type stubProcessRunner struct{}

// NewProcessRunner returns a non-Linux stub so unit tests and cross-builds succeed on Windows/macOS.
func NewProcessRunner() ProcessRunner {
	return &stubProcessRunner{}
}

func (s *stubProcessRunner) Start(_ context.Context, _ LaunchSpec) (ProcessHandle, error) {
	return nil, errors.New("pty process runner is only supported on Linux")
}

func (s *stubProcessRunner) Stop(_ context.Context, _ ProcessHandle) error {
	return nil
}

func (s *stubProcessRunner) Adopt(_, _ int, _ int64) (ProcessHandle, bool) {
	return nil, false
}

func isDetachedHandle(_ ProcessHandle) bool { return false }
