//go:build linux

package agent

import (
	"context"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

type termSession struct {
	mu      sync.Mutex
	ptmx    *os.File
	cmd     *exec.Cmd
	writeFn func([]byte) error
	unsub   func()
}

func (c *Client) openTerminal(sessCtx context.Context, req protocol.TermOpenPayload, sendFrame func(context.Context, protocol.MsgType, string, any) error, sendBinary ...func(context.Context, []byte) error) {
	var binSend func(context.Context, []byte) error
	if len(sendBinary) > 0 {
		binSend = sendBinary[0]
	}
	sendTerm := func(ctx context.Context, data []byte) error {
		if binSend != nil {
			if frame, err := protocol.EncodeBinaryTermFrame(protocol.BinOpTermOut, req.StreamID, data); err == nil {
				return binSend(ctx, frame)
			}
		}
		return sendFrame(ctx, protocol.MsgTermOut, req.StreamID, protocol.TermOutPayload{
			StreamID: req.StreamID,
			Data:     data,
		})
	}
	if req.Instance != "" {
		if c.sup == nil {
			_ = sendTerm(sessCtx, []byte("agent supervisor unavailable\r\n"))
			return
		}
		snapshot, ch, unsub, writeFn, err := c.sup.AttachInstance(req.Instance)
		if err != nil {
			_ = sendTerm(sessCtx, []byte("failed to attach instance: "+err.Error()+"\r\n"))
			return
		}
		if snapshot != "" {
			_ = sendTerm(sessCtx, []byte(snapshot))
		}
		ts := &termSession{writeFn: writeFn, unsub: unsub}
		c.termMu.Lock()
		old := c.terms[req.StreamID]
		c.terms[req.StreamID] = ts
		c.termMu.Unlock()
		if old != nil {
			old.close()
		}

		go func() {
			defer c.closeTerminal(req.StreamID)
			if ch == nil {
				return
			}
			for {
				select {
				case <-sessCtx.Done():
					return
				case chunk, ok := <-ch:
					if !ok {
						return
					}
					_ = sendTerm(sessCtx, []byte(chunk))
				}
			}
		}()
		return
	}

	shell := "/bin/bash"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	cmd := exec.CommandContext(sessCtx, shell, "-l")
	cols, rows := uint16(120), uint16(32)
	if req.Cols > 0 {
		cols = uint16(req.Cols)
	}
	if req.Rows > 0 {
		rows = uint16(req.Rows)
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		_ = sendTerm(sessCtx, []byte("failed to open pty: "+err.Error()+"\r\n"))
		return
	}
	ts := &termSession{ptmx: ptmx, cmd: cmd}
	c.termMu.Lock()
	old := c.terms[req.StreamID]
	c.terms[req.StreamID] = ts
	c.termMu.Unlock()
	if old != nil {
		old.close()
	}

	go func() {
		defer func() {
			c.closeTerminal(req.StreamID)
		}()
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				cp := make([]byte, n)
				copy(cp, buf[:n])
				_ = sendTerm(sessCtx, cp)
			}
			if err != nil {
				return
			}
		}
	}()
}

func (ts *termSession) write(data []byte) {
	ts.mu.Lock()
	writeFn := ts.writeFn
	ptmx := ts.ptmx
	ts.mu.Unlock()
	if writeFn != nil {
		_ = writeFn(data)
		return
	}
	if ptmx != nil {
		_, _ = ptmx.Write(data)
	}
}

func (ts *termSession) resize(cols, rows int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.ptmx != nil && cols > 0 && rows > 0 {
		_ = pty.Setsize(ts.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	}
}

func (ts *termSession) close() {
	ts.mu.Lock()
	unsub := ts.unsub
	ts.unsub = nil
	ts.writeFn = nil
	if ts.ptmx != nil {
		_ = ts.ptmx.Close()
		ts.ptmx = nil
	}
	cmd := ts.cmd
	ts.cmd = nil
	ts.mu.Unlock()
	if unsub != nil {
		unsub()
	}
	if cmd != nil {
		killProcessGroup(cmd)
		_ = cmd.Wait()
	}
}
