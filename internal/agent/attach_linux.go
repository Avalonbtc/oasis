//go:build linux

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sync/errgroup"
)

// StartLocalSocket exposes /run/oasis/agent.sock for local oasis-agent CLI commands,
// including bidirectional PTY attach.
func StartLocalSocket(ctx context.Context, runDir string, sup *Supervisor) error {
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return err
	}
	sockPath := filepath.Join(runDir, "agent.sock")
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return err
	}
	_ = os.Chmod(sockPath, 0o600)

	go func() {
		<-ctx.Done()
		_ = ln.Close()
		_ = os.Remove(sockPath)
	}()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleLocalConn(ctx, conn, sup)
		}
	}()
	return nil
}

func handleLocalConn(ctx context.Context, conn net.Conn, sup *Supervisor) {
	defer conn.Close()
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return
	}
	parts := strings.Fields(string(buf[:n]))
	if len(parts) == 0 {
		return
	}
	switch parts[0] {
	case "status":
		raw, _ := json.MarshalIndent(sup.InstanceStates(), "", "  ")
		_, _ = conn.Write(append(raw, '\n'))
	case "start":
		if len(parts) < 2 || !isValidInstanceName(parts[1]) {
			_, _ = fmt.Fprintln(conn, "usage: start <instance>")
			return
		}
		if err := sup.StartInstance(ctx, parts[1]); err != nil {
			_, _ = fmt.Fprintf(conn, "error: %v\n", err)
			return
		}
		_, _ = fmt.Fprintln(conn, "ok")
	case "stop":
		if len(parts) < 2 || !isValidInstanceName(parts[1]) {
			_, _ = fmt.Fprintln(conn, "usage: stop <instance>")
			return
		}
		if err := sup.StopInstance(ctx, parts[1]); err != nil {
			_, _ = fmt.Fprintf(conn, "error: %v\n", err)
			return
		}
		_, _ = fmt.Fprintln(conn, "ok")
	case "restart":
		if len(parts) < 2 || !isValidInstanceName(parts[1]) {
			_, _ = fmt.Fprintln(conn, "usage: restart <instance>")
			return
		}
		if err := sup.RestartInstance(ctx, parts[1]); err != nil {
			_, _ = fmt.Fprintf(conn, "error: %v\n", err)
			return
		}
		_, _ = fmt.Fprintln(conn, "ok")
	case "log":
		if len(parts) < 2 || !isValidInstanceName(parts[1]) {
			_, _ = fmt.Fprintln(conn, "usage: log <instance>")
			return
		}
		rl := sup.GetLog(parts[1])
		if rl == nil {
			_, _ = fmt.Fprintln(conn, "instance not found")
			return
		}
		_, _ = conn.Write([]byte(rl.TailLines(200)))
	case "attach":
		if len(parts) < 2 || !isValidInstanceName(parts[1]) {
			_, _ = fmt.Fprintln(conn, "usage: attach <instance>")
			return
		}
		snapshot, ch, unsub, writeFn, err := sup.AttachInstance(parts[1])
		if err != nil {
			_, _ = fmt.Fprintf(conn, "error: %v\n", err)
			return
		}
		if unsub != nil {
			defer unsub()
		}
		if snapshot != "" {
			_, _ = conn.Write([]byte(snapshot))
		}
		g, gctx := errgroup.WithContext(ctx)
		go func() {
			<-gctx.Done()
			_ = conn.Close()
		}()
		g.Go(func() error {
			if ch == nil {
				<-gctx.Done()
				return nil
			}
			for {
				select {
				case <-gctx.Done():
					return nil
				case chunk, ok := <-ch:
					if !ok {
						return nil
					}
					if _, werr := conn.Write([]byte(chunk)); werr != nil {
						return werr
					}
				}
			}
		})
		g.Go(func() error {
			inBuf := make([]byte, 1024)
			for {
				nr, rerr := conn.Read(inBuf)
				if nr > 0 {
					if werr := writeFn(inBuf[:nr]); werr != nil {
						return werr
					}
				}
				if rerr != nil {
					return rerr
				}
			}
		})
		_ = g.Wait()
	default:
		_, _ = fmt.Fprintf(conn, "unknown command: %s\n", parts[0])
	}
}
