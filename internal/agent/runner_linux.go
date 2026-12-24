//go:build linux

package agent

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
)

type linuxProcessRunner struct{}

// NewProcessRunner returns the Linux creack/pty + Setpgid ProcessRunner.
func NewProcessRunner() ProcessRunner {
	return &linuxProcessRunner{}
}

type linuxHandle struct {
	pid        int
	pgid       int
	startTicks int64
	ptmx       *os.File
	done       chan error
	mu         sync.Mutex
}

func (h *linuxHandle) PID() int              { return h.pid }
func (h *linuxHandle) PGID() int             { return h.pgid }
func (h *linuxHandle) StartTimeTicks() int64 { return h.startTicks }
func (h *linuxHandle) Done() <-chan error    { return h.done }

func (h *linuxHandle) WriteInput(data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ptmx == nil {
		return errors.New("pty unavailable (adopted process)")
	}
	_, err := h.ptmx.Write(data)
	return err
}

func (h *linuxHandle) Resize(cols, rows int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ptmx == nil {
		return nil
	}
	return pty.Setsize(h.ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}

func isDetachedHandle(h ProcessHandle) bool {
	if h == nil {
		return true
	}
	lh, ok := h.(*linuxHandle)
	if !ok {
		return false
	}
	lh.mu.Lock()
	defer lh.mu.Unlock()
	return lh.ptmx == nil
}

func (r *linuxProcessRunner) Start(_ context.Context, spec LaunchSpec) (ProcessHandle, error) {
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = spec.WorkDir
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}

	// Note: creack/pty sets Setsid: true by default; setting Setpgid puts the miner in its own PGID
	// while avoiding duplicate Setsid conflict with Setpgid.
	ptmx, err := pty.StartWithAttrs(cmd, &pty.Winsize{Rows: 32, Cols: 120}, &syscall.SysProcAttr{
		Setpgid: true,
	})
	if err != nil {
		return nil, err
	}

	pid := cmd.Process.Pid
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		pgid = pid
	}
	startTicks := readProcStartTicks(pid)

	h := &linuxHandle{
		pid:        pid,
		pgid:       pgid,
		startTicks: startTicks,
		ptmx:       ptmx,
		done:       make(chan error, 1),
	}

	go func() {
		if spec.Stdout != nil {
			_, _ = io.Copy(spec.Stdout, ptmx)
		} else {
			_, _ = io.Copy(io.Discard, ptmx)
		}
	}()

	go func() {
		waitErr := cmd.Wait()
		h.mu.Lock()
		if h.ptmx != nil {
			_ = h.ptmx.Close()
			h.ptmx = nil
		}
		h.mu.Unlock()
		h.done <- waitErr
		close(h.done)
	}()

	return h, nil
}

// Stop sends Ctrl+C + SIGINT to -pgid (10s), then SIGTERM (5s), then SIGKILL, ignoring ESRCH.
func (r *linuxProcessRunner) Stop(ctx context.Context, handle ProcessHandle) error {
	if handle == nil {
		return nil
	}
	pgid := handle.PGID()
	if pgid <= 0 {
		pgid = handle.PID()
	}

	_ = handle.WriteInput([]byte{0x03}) // Ctrl+C
	signalGroup(pgid, syscall.SIGINT)

	if waitGroupExit(ctx, handle.Done(), pgid, 10*time.Second) {
		return nil
	}
	signalGroup(pgid, syscall.SIGTERM)
	if waitGroupExit(ctx, handle.Done(), pgid, 5*time.Second) {
		return nil
	}
	signalGroup(pgid, syscall.SIGKILL)
	_ = waitGroupExit(ctx, handle.Done(), pgid, 3*time.Second)
	return nil
}

// Adopt verifies PID ownership via /proc/<pid>/stat start time and attaches a monitor goroutine.
func (r *linuxProcessRunner) Adopt(pid, pgid int, expectedStartTicks int64) (ProcessHandle, bool) {
	if pid <= 0 {
		return nil, false
	}
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return nil, false
	}
	ticks := readProcStartTicks(pid)
	if expectedStartTicks > 0 && ticks > 0 && ticks != expectedStartTicks {
		return nil, false
	}
	if pgid <= 0 {
		if g, err := syscall.Getpgid(pid); err == nil {
			pgid = g
		} else {
			pgid = pid
		}
	}
	h := &linuxHandle{
		pid:        pid,
		pgid:       pgid,
		startTicks: ticks,
		done:       make(chan error, 1),
	}
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
				h.done <- nil
				close(h.done)
				return
			}
		}
	}()
	return h, true
}

func signalGroup(pgid int, sig syscall.Signal) {
	if pgid <= 0 {
		return
	}
	if err := syscall.Kill(-pgid, sig); errors.Is(err, syscall.ESRCH) {
		return
	}
}

func waitGroupExit(ctx context.Context, done <-chan error, pgid int, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			done = nil
			if !groupAlive(pgid) {
				return true
			}
		case <-ticker.C:
			if !groupAlive(pgid) {
				return true
			}
		case <-timer.C:
			return !groupAlive(pgid)
		case <-ctx.Done():
			return !groupAlive(pgid)
		}
	}
}

func groupAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	err := syscall.Kill(-pgid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func readProcStartTicks(pid int) int64 {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(raw)
	closeIdx := strings.LastIndexByte(s, ')')
	if closeIdx < 0 || closeIdx+2 >= len(s) {
		return 0
	}
	fields := strings.Fields(s[closeIdx+2:])
	// Field 22 in /proc/<pid>/stat is starttime; index 19 after ') '.
	if len(fields) < 20 {
		return 0
	}
	v, _ := strconv.ParseInt(fields[19], 10, 64)
	return v
}
