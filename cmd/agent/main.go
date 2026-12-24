package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/oasis-ops/oasis/internal/agent"
)

const agentVersion = "2.0.0"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "version":
		fmt.Println(agentVersion)
	case "run":
		err = runDaemon(os.Args[2:], logger)
	case "status", "start", "stop", "restart", "log", "attach":
		err = runLocalCmd(os.Args[1], os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "oasis-agent: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: oasis-agent <run|status|start|stop|restart|log|attach|version> [args]")
}

func runDaemon(args []string, logger *slog.Logger) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	cfgPath := fs.String("config", "/etc/oasis/agent.json", "path to agent.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := agent.LoadConfig(*cfgPath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("starting oasis-agent", "version", agentVersion, "machine_id", cfg.MachineID)
	return agent.Run(ctx, cfg, agentVersion, logger)
}

func runLocalCmd(cmd string, args []string) error {
	runDir := os.Getenv("OASIS_RUN_DIR")
	if runDir == "" {
		runDir = "/run/oasis"
	}
	sockPath := filepath.Join(runDir, "agent.sock")
	conn, err := net.DialTimeout("unix", sockPath, 3*time.Second)
	if err != nil {
		return fmt.Errorf("connect %s: %w", sockPath, err)
	}
	defer conn.Close()

	line := strings.Join(append([]string{cmd}, args...), " ") + "\n"
	if _, err := conn.Write([]byte(line)); err != nil {
		return err
	}
	if cmd == "attach" {
		restore := enterRawMode()
		defer restore()
		go func() {
			_, _ = io.Copy(conn, os.Stdin)
		}()
	}
	_, err = io.Copy(os.Stdout, conn)
	return err
}
