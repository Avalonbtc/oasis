package agent

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/oasis-ops/oasis/pkg/protocol"
)

// Run starts the full oasis-agent runtime: boot recovery, local socket, watchdog loop, autofan loop, periodic GC, and WSS client.
func Run(ctx context.Context, cfg Config, version string, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	sys := newSysCollector()
	if cl, ok := sys.(interface{ Close() }); ok {
		defer cl.Close()
	}
	events, err := NewEventLog(cfg.DataDir, sys.BootID())
	if err != nil {
		return err
	}
	dl, err := NewDownloader(filepath.Join(cfg.DataDir, "cache"))
	if err != nil {
		logger.Warn("package downloader init failed", "err", err)
	}
	watchdog := NewWatchdog(DefaultWatchdogPolicy(), nil)
	sup := NewSupervisor(cfg.DataDir, sys.BootID(), NewProcessRunner(), events, watchdog, logger)
	sup.SetRunDir(cfg.RunDir)
	if dl != nil {
		sup.SetDownloader(dl)
	}
	sup.Recover(ctx)

	ocExec := NewOCExecutor()
	autofan := NewAutofanController(
		protocol.AutofanPolicy{},
		ocExec.SetFanPct,
		func(cCtx context.Context, gpu protocol.GPUMetrics, tempC float64, action string) {
			logger.Warn("autofan critical temperature action", "gpu_id", gpu.ID, "temp_c", tempC, "action", action)
			switch action {
			case "stop_miner":
				for _, st := range sup.InstanceStates() {
					_ = sup.StopInstance(cCtx, st.Instance)
				}
			case "reboot":
				rebootHost()
			}
		},
		func(level, code string, params map[string]any) {
			_, _ = events.Emit(level, code, "", params)
		},
	)
	if saved, ok := loadPersistedPolicySync(cfg.DataDir); ok {
		watchdog.UpdatePolicy(saved.Policy)
		if saved.Autofan != nil {
			autofan.UpdatePolicy(*saved.Autofan)
		}
	}

	if err := StartLocalSocket(ctx, cfg.RunDir, sup); err != nil {
		logger.Warn("failed to start local unix socket", "err", err)
	}
	go sup.RunPeriodicGC(ctx)
	go sup.RunWatchdogLoop(ctx, 10*time.Second, rebootHost)
	go autofan.RunLoop(ctx, 5*time.Second, func() []protocol.GPUMetrics {
		return sys.Collect().GPUs
	})

	client := NewClient(WSClientConfig{
		ServerURL:    cfg.ServerURL,
		AgentToken:   cfg.AgentToken,
		TLSPinSHA256: cfg.TLSPinSHA256,
		CAPEM:        cfg.CAPEM,
		AgentVersion: version,
		Logger:       logger,
		OnUpgradeExit: func() {
			logger.Info("exiting gracefully for systemd self-upgrade restart")
			cancel()
		},
	}, cfg.BinPath, sup, sys, events, watchdog)
	client.SetHardwareControllers(ocExec, autofan)

	client.Run(ctx)
	return nil
}

// DefaultWatchdogPolicy returns safe defaults until the server pushes PolicySync.
func DefaultWatchdogPolicy() protocol.WatchdogPolicy {
	return protocol.WatchdogPolicy{
		Enabled:             false,
		WarmupSec:           120,
		BadTimeoutSec:       180,
		CooldownSec:         60,
		RestartWindowSec:    1800,
		MaxRestartsInWindow: 3,
		HostRebootCooldownS: 1800,
	}
}
