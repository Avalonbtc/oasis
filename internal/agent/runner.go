package agent

import (
	"context"
	"io"
)

// ProcessHandle represents a running miner process owned by a ProcessRunner.
type ProcessHandle interface {
	PID() int
	PGID() int
	StartTimeTicks() int64
	Done() <-chan error
	WriteInput(data []byte) error
	Resize(cols, rows int) error
}

// LaunchSpec specifies how to start a miner process.
type LaunchSpec struct {
	Command string
	Args    []string
	WorkDir string
	Env     []string
	Stdout  io.Writer
}

// ProcessRunner abstracts OS-specific PTY launching, adoption, and zero-orphan process-group shutdown.
type ProcessRunner interface {
	Start(ctx context.Context, spec LaunchSpec) (ProcessHandle, error)
	Stop(ctx context.Context, handle ProcessHandle) error
	Adopt(pid, pgid int, expectedStartTicks int64) (ProcessHandle, bool)
}
