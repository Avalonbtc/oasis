package agent

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	defaultCommandTimeout = 60 * time.Second
	maxCommandTimeout     = 600 * time.Second
	maxCommandOutputBytes = 256 * 1024 // 256 KiB
)

// CommandPayload executes a bounded shell command on the host.
type CommandPayload struct {
	Cmd        string `json:"cmd"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

type cappedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	cap       int
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.cap - b.buf.Len()
	if rem <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		b.truncated = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *cappedBuffer) result() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String(), b.truncated
}

// RunCommand runs payload.Cmd with strict context timeout and 256 KiB output capping.
func RunCommand(ctx context.Context, payload CommandPayload) (output string, truncated bool, err error) {
	cmdText := strings.TrimSpace(payload.Cmd)
	if cmdText == "" {
		return "", false, fmt.Errorf("command cmd is required")
	}

	timeout := defaultCommandTimeout
	if payload.TimeoutSec > 0 {
		timeout = time.Duration(payload.TimeoutSec) * time.Second
		if timeout > maxCommandTimeout {
			timeout = maxCommandTimeout
		}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(cctx, "cmd", "/C", cmdText)
	} else {
		cmd = exec.CommandContext(cctx, "/bin/sh", "-c", cmdText)
	}

	outBuf := &cappedBuffer{cap: maxCommandOutputBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf
	configureProcGroup(cmd)

	runErr := cmd.Run()
	out, trunc := outBuf.result()
	if cctx.Err() != nil {
		return out, trunc, cctx.Err()
	}
	return out, trunc, runErr
}
