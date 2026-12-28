package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/api"
	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/bmc"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/internal/flights"
	"github.com/oasis-ops/oasis/internal/jobs"
	"github.com/oasis-ops/oasis/internal/maintenance"
	"github.com/oasis-ops/oasis/internal/notify"
	"github.com/oasis-ops/oasis/internal/schedules"
	"github.com/oasis-ops/oasis/internal/store"
	"github.com/oasis-ops/oasis/internal/store/db"
	"github.com/oasis-ops/oasis/internal/stream"
	"github.com/oasis-ops/oasis/internal/vault"
)

const serverVersion = "2.0.0"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "serve":
		err = runServe(logger)
	case "migrate":
		err = runMigrate(logger)
	case "create-admin":
		err = runCreateUser(os.Args[2:], domain.RoleAdmin, logger)
	case "create-viewer":
		err = runCreateUser(os.Args[2:], domain.RoleViewer, logger)
	case "delete-user":
		err = runDeleteUser(os.Args[2:], logger)
	case "generate-key":
		err = runGenerateKey()
	case "openapi":
		err = runOpenAPI(os.Args[2:])
	case "push-relay":
		err = runPushRelay(logger)
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		logger.Error("command failed", "cmd", os.Args[1], "err", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: oasis-server <serve|migrate|create-admin|create-viewer|delete-user|generate-key|openapi|push-relay> [flags]")
}

func runServe(logger *slog.Logger) error {
	listenAddr := envOr("OASIS_LISTEN_ADDR", ":8080")
	dbURL := os.Getenv("OASIS_DATABASE_URL")
	masterKey := os.Getenv("OASIS_MASTER_KEY")
	insecureCookie := envBool("OASIS_INSECURE_COOKIE")
	trustProxy := envBool("OASIS_TRUST_PROXY")

	if dbURL == "" {
		return errors.New("OASIS_DATABASE_URL is required")
	}
	if masterKey == "" {
		return errors.New("OASIS_MASTER_KEY is required")
	}

	cipher, err := vault.NewCipher(masterKey)
	if err != nil {
		return fmt.Errorf("invalid OASIS_MASTER_KEY: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := store.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	queries := db.New(pool)
	authSvc, err := auth.NewService(auth.NewPGStore(queries), auth.Config{
		JWTSecret: cipher.DeriveSubkey("jwt-device-access"),
	})
	if err != nil {
		return err
	}

	sseHub := stream.NewHub()

	pushProxy := os.Getenv("OASIS_PUSH_PROXY")
	apnsSender, fcmSender := loadDirectPushSenders(pushProxy, logger)

	relayServerEnabled := envBool("OASIS_PUSH_RELAY_SERVER")
	relayToken := strings.TrimSpace(os.Getenv("OASIS_PUSH_RELAY_TOKEN"))
	var pushRelayHandler http.Handler
	if relayServerEnabled && (apnsSender != nil || fcmSender != nil) {
		pushRelayHandler = notify.NewRelayHandler(notify.RelayServerConfig{
			APNSSender: apnsSender,
			FCMSender:  fcmSender,
			AuthToken:  relayToken,
			TrustProxy: trustProxy,
			Logger:     logger,
		})
		logger.Info("push relay endpoint enabled", "apns", apnsSender != nil, "fcm", fcmSender != nil, "auth_required", relayToken != "")
	} else if relayServerEnabled {
		logger.Warn("OASIS_PUSH_RELAY_SERVER=true but neither APNs nor FCM direct credentials loaded")
	}

	if apnsSender == nil || fcmSender == nil {
		relayURL := strings.TrimSpace(os.Getenv("OASIS_PUSH_RELAY_URL"))
		switch strings.ToLower(relayURL) {
		case "disabled", "none", "off", "false":
			relayURL = ""
		case "":
			if !relayServerEnabled {
				relayURL = notify.DefaultPushRelayURL
			}
		}
		if relayURL != "" {
			rs, err := notify.NewRelaySender(notify.RelayClientConfig{
				Endpoint:  relayURL,
				AuthToken: relayToken,
				ProxyURL:  pushProxy,
			})
			if err != nil {
				logger.Warn("push relay client disabled", "err", err)
			} else {
				if apnsSender == nil {
					apnsSender = rs
				}
				if fcmSender == nil {
					fcmSender = rs
				}
				logger.Info("push relay client enabled", "endpoint", rs.Endpoint())
			}
		}
	}

	notifyEngine := notify.NewEngine(notify.NewPGStore(queries), notify.EngineConfig{
		APNSSender:      apnsSender,
		FCMSender:       fcmSender,
		ProxyConfigured: pushProxy != "",
		Logger:          logger,
		OnAlert: func(userID uuid.UUID, deliveryID, code string, machineIDs []string, msg notify.PushMessage) {
			sseHub.PublishToUser(userID.String(), "alert.push", map[string]any{
				"id":          deliveryID,
				"user_id":     userID.String(),
				"code":        code,
				"event":       notify.EventKindForCode(code),
				"title":       msg.Title,
				"body":        msg.Body,
				"route":       msg.Data.Route,
				"machine_ids": machineIDs,
				"at":          time.Now().UTC().Format(time.RFC3339Nano),
			})
		},
	})
	defer notifyEngine.Close()

	telCacheEpoch := &api.CacheEpoch{}
	var bmcHealer *jobs.BMCHealer
	hub := agenthub.New(agenthub.NewPGStore(queries, pool), agenthub.Config{
		Logger: logger,
		OnStatusChange: func(sc agenthub.StatusChange) {
			telCacheEpoch.Bump()
			sseHub.Publish("machine.status", sc)
			code := "machine.offline"
			if sc.Online {
				code = "machine.online"
			}
			notifyEngine.HandleEvent(ctx, notify.AlertEvent{
				Code:               code,
				MachineID:          sc.MachineID,
				MachineName:        sc.MachineName,
				GroupName:          sc.GroupName,
				At:                 sc.At,
				OfflineSince:       sc.OfflineSince,
				OfflineDurationSec: sc.OfflineDurationSec,
			})
		},
		OnEvent: func(ev agenthub.MachineEventInput) {
			sseHub.Publish("machine.event", ev)
			if ev.Code == "watchdog.host_reboot_failed" && bmcHealer != nil {
				go bmcHealer.HandleAgentEvent(ctx, ev.MachineID, ev.Code)
			}
			if ev.Code == "miner.faulted" || ev.Code == "gpu.overheat" || ev.Code == "gpu.critical_temp" {
				var temp float64
				if v, ok := ev.Params["temp_c"].(float64); ok {
					temp = v
				}
				notifyEngine.HandleEvent(ctx, notify.AlertEvent{
					Code:      ev.Code,
					MachineID: ev.MachineID,
					At:        ev.At,
					GPUTempC:  temp,
					Instance:  ev.Instance,
				})
			}
		},
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		hub.Run(ctx)
	}()

	sshPool := fleet.NewSSHPool()
	defer sshPool.Close()
	fleetSvc := fleet.NewService(fleet.NewPGStore(queries, pool), cipher, sshPool, hub)
	flightsSvc := flights.NewService(flights.NewPGStore(queries, pool))

	executor := &jobs.MultiExecutor{
		Agent:      hub,
		Fleet:      fleetSvc,
		Flights:    flightsSvc,
		DeployRec:  pgDeployRecorder{q: queries},
		BIOSStore:  pgBIOSStore{q: queries},
		TLSCache:   bmc.DefaultTLSCache,
		SUMPath:    envOr("OASIS_SUM_PATH", "/opt/oasis/tools/sum/sum"),
		SUMWorkDir: envOr("OASIS_SUM_WORK_DIR", "/var/lib/oasis/sum"),
	}
	jobSched := jobs.NewScheduler(jobs.NewPGStore(queries, pool), executor, jobs.Config{
		Logger: logger,
		OnJobUpdate: func(ev jobs.JobEvent) {
			sseHub.Publish("job.status", ev)
		},
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		jobSched.Run(ctx)
	}()

	bmcHealer = jobs.NewBMCHealer(fleetSvc, jobSched, logger)
	bmcHealer.SetHasOfflineFn(hub.HasOffline)
	wg.Add(1)
	go func() {
		defer wg.Done()
		bmcHealer.Run(ctx)
	}()

	// Push compact telemetry deltas over SSE every 5s when subscribers exist (0 HTTP polling, 0 DB hits).
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		type deltaItem struct {
			ID               string          `json:"id"`
			System           json.RawMessage `json:"system,omitempty"`
			Mining           json.RawMessage `json:"mining,omitempty"`
			SystemObservedAt *time.Time      `json:"system_observed_at,omitempty"`
			MiningObservedAt *time.Time      `json:"mining_observed_at,omitempty"`
			LastHeartbeatAt  *time.Time      `json:"last_heartbeat_at,omitempty"`
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if sseHub.ClientCount() == 0 {
					continue
				}
				live := hub.AllLiveTelemetry()
				if len(live) == 0 {
					continue
				}
				items := make([]deltaItem, 0, len(live))
				for mid, snap := range live {
					it := deltaItem{
						ID:     mid.String(),
						System: snap.System,
						Mining: snap.Mining,
					}
					if !snap.SystemObservedAt.IsZero() {
						st := snap.SystemObservedAt
						it.SystemObservedAt = &st
					}
					if !snap.MiningObservedAt.IsZero() {
						mt := snap.MiningObservedAt
						it.MiningObservedAt = &mt
					}
					if !snap.LastHeartbeatAt.IsZero() {
						ht := snap.LastHeartbeatAt
						it.LastHeartbeatAt = &ht
					}
					items = append(items, it)
				}
				sseHub.Publish("telemetry.delta", map[string]any{"items": items})
			}
		}
	}()

	schedSvc := schedules.NewService(schedules.NewPGStore(queries), jobSched, machineNameResolver{fleet: fleetSvc}, logger)
	wg.Add(1)
	go func() {
		defer wg.Done()
		schedSvc.Run(ctx)
	}()

	// Automatically enqueue a canary apply rollout when a bound flight sheet is updated.
	flightsSvc.OnBoundSheetUpdate = func(uCtx context.Context, actor string, sheet flights.FlightSheetDTO, machineIDs []uuid.UUID) string {
		nameByID := make(map[string]string, len(machineIDs))
		if items, err := fleetSvc.ListMachines(uCtx); err == nil {
			for _, mv := range items {
				nameByID[mv.ID] = mv.Name
			}
		}
		targets := make([]jobs.JobTargetRef, 0, len(machineIDs))
		for _, mid := range machineIDs {
			idStr := mid.String()
			name := nameByID[idStr]
			if name == "" {
				name = idStr[:8]
			}
			targets = append(targets, jobs.JobTargetRef{MachineID: idStr, MachineName: name})
		}
		action, _ := json.Marshal(map[string]string{"sheet_id": sheet.ID})
		jv, _, err := jobSched.Enqueue(uCtx, jobs.EnqueueRequest{
			ActorID:        uuid.Nil.String(),
			ActorName:      actor,
			Kind:           domain.JobKindApply,
			Action:         action,
			IdempotencyKey: fmt.Sprintf("sheet-update:%s:v%d", sheet.ID, sheet.Version),
			Canary:         true,
			Targets:        targets,
		})
		if err != nil {
			logger.Warn("auto canary apply enqueue failed", "sheet_id", sheet.ID, "err", err)
			return ""
		}
		return jv.ID
	}

	var rawRetention time.Duration
	if h, err := strconv.Atoi(os.Getenv("OASIS_RAW_RETENTION_HOURS")); err == nil && h > 0 {
		rawRetention = time.Duration(h) * time.Hour
	}
	var minuteRetention time.Duration
	if d, err := strconv.Atoi(os.Getenv("OASIS_MINUTE_RETENTION_DAYS")); err == nil && d > 0 {
		minuteRetention = time.Duration(d) * 24 * time.Hour
	}
	maintWorker := maintenance.NewWorker(maintenance.NewPGStore(queries), cipher, maintenance.Config{
		Logger:          logger,
		RawRetention:    rawRetention,
		MinuteRetention: minuteRetention,
		OnBMCUpdate: func(machineID uuid.UUID, res bmc.TelemetryResult) {
			telCacheEpoch.Bump()
			sseHub.Publish("machine.status", map[string]any{
				"machine_id":   machineID.String(),
				"sensor_count": res.SensorCount,
			})
		},
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		maintWorker.Run(ctx)
	}()

	telemetryReader := store.NewTelemetryReader(queries)
	telemetryReader.SetLiveSamplesFn(hub.LiveMetricSamples)
	if rawRetention > 0 {
		telemetryReader.SetRawRetention(rawRetention)
	}

	handler, _ := api.NewServer(api.ServerConfig{
		Version:        serverVersion,
		InsecureCookie: insecureCookie,
		TrustProxy:     trustProxy,
		AgentBinDir:    os.Getenv("OASIS_AGENT_BIN_DIR"),
		WebDistDir:     os.Getenv("OASIS_WEB_DIST_DIR"),
	}, api.Dependencies{
		Auth:                authSvc,
		TelemetryCacheEpoch: telCacheEpoch,
		Fleet:     fleetSvc,
		Flights:   flightsSvc,
		Jobs:      jobSched,
		Hub:       hub,
		Stream:    sseHub,
		Notify:    notifyEngine,
		PushRelay: pushRelayHandler,
		Schedules: schedSvc,
		Telemetry: telemetryReader,
	}, logger)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("oasis server listening", "addr", listenAddr, "version", serverVersion)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			logger.Warn("background workers did not finish within shutdown timeout")
		}
		return err
	}
}

func runMigrate(logger *slog.Logger) error {
	dbURL := os.Getenv("OASIS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("OASIS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool, err := store.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := store.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		logger.Info("database schema is up to date")
	} else {
		logger.Info("applied database migrations", "migrations", applied)
	}
	return nil
}

func runCreateUser(args []string, role domain.UserRole, logger *slog.Logger) error {
	fs := flag.NewFlagSet("create-"+string(role), flag.ContinueOnError)
	username := fs.String("username", "", string(role)+" username")
	password := fs.String("password", "", string(role)+" password (defaults to OASIS_ADMIN_PASSWORD for admin)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *password == "" && role == domain.RoleAdmin {
		*password = os.Getenv("OASIS_ADMIN_PASSWORD")
	}
	if *username == "" || *password == "" {
		return errors.New("both -username and -password are required")
	}

	dbURL := os.Getenv("OASIS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("OASIS_DATABASE_URL is required")
	}
	masterKey := os.Getenv("OASIS_MASTER_KEY")
	var jwtSecret []byte
	if masterKey != "" {
		cipher, err := vault.NewCipher(masterKey)
		if err != nil {
			return fmt.Errorf("invalid OASIS_MASTER_KEY: %w", err)
		}
		jwtSecret = cipher.DeriveSubkey("jwt-device-access")
	} else {
		jwtSecret = []byte("create-admin-unused-jwt-secret-placeholder")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := store.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	authSvc, err := auth.NewService(auth.NewPGStore(db.New(pool)), auth.Config{JWTSecret: jwtSecret})
	if err != nil {
		return err
	}

	user, err := authSvc.CreateUser(ctx, *username, *password, role)
	if err != nil {
		return err
	}
	logger.Info("user created", "id", user.ID, "username", user.Username, "role", user.Role)
	return nil
}

func runDeleteUser(args []string, logger *slog.Logger) error {
	fs := flag.NewFlagSet("delete-user", flag.ContinueOnError)
	username := fs.String("username", "", "username to delete")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *username == "" {
		return errors.New("-username is required")
	}
	dbURL := os.Getenv("OASIS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("OASIS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := store.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	authSvc, err := auth.NewService(auth.NewPGStore(db.New(pool)), auth.Config{JWTSecret: []byte("delete-user-unused-jwt-secret-placeholder")})
	if err != nil {
		return err
	}
	deleted, err := authSvc.DeleteUser(ctx, *username)
	if err != nil {
		return err
	}
	logger.Info("user delete completed", "username", *username, "deleted", deleted)
	return nil
}

func runGenerateKey() error {
	keyHex, err := vault.GenerateMasterKeyHex()
	if err != nil {
		return err
	}
	fmt.Printf("OASIS_MASTER_KEY=%s\n", keyHex)
	return nil
}

func runOpenAPI(args []string) error {
	fs := flag.NewFlagSet("openapi", flag.ContinueOnError)
	outPath := fs.String("out", "", "output file path (stdout if empty)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	_, humaAPI := api.NewServer(api.ServerConfig{Version: serverVersion}, api.Dependencies{}, nil)
	data, err := json.MarshalIndent(humaAPI.OpenAPI(), "", "  ")
	if err != nil {
		return fmt.Errorf("marshal openapi spec: %w", err)
	}
	data = append(data, '\n')

	if *outPath == "" {
		_, err = os.Stdout.Write(data)
		return err
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		return fmt.Errorf("write openapi spec to %s: %w", *outPath, err)
	}
	return nil
}

type machineNameResolver struct {
	fleet *fleet.Service
}

func (r machineNameResolver) ResolveMachineName(ctx context.Context, machineID uuid.UUID) string {
	mv, err := r.fleet.GetMachine(ctx, machineID.String())
	if err != nil {
		return ""
	}
	return mv.Name
}

func loadDirectPushSenders(pushProxy string, logger *slog.Logger) (notify.PushSender, notify.PushSender) {
	var apnsSender, fcmSender notify.PushSender
	if keyID, teamID, bundleID, keyPath := os.Getenv("APNS_KEY_ID"), os.Getenv("APNS_TEAM_ID"), os.Getenv("APNS_BUNDLE_ID"), os.Getenv("APNS_PRIVATE_KEY_PATH"); keyID != "" && teamID != "" && bundleID != "" && keyPath != "" {
		s, err := notify.NewAPNSSender(notify.APNSConfig{
			KeyID:          keyID,
			TeamID:         teamID,
			BundleID:       bundleID,
			PrivateKeyPath: keyPath,
			ProxyURL:       pushProxy,
		})
		if err != nil {
			logger.Warn("APNs sender disabled", "err", err)
		} else {
			apnsSender = s
			logger.Info("APNs HTTP/2 sender enabled", "bundle_id", bundleID)
		}
	}
	if credFile := os.Getenv("FCM_CREDENTIALS_FILE"); credFile != "" {
		s, err := notify.NewFCMSender(notify.FCMConfig{
			ProjectID:       os.Getenv("FCM_PROJECT_ID"),
			CredentialsFile: credFile,
			ProxyURL:        pushProxy,
		})
		if err != nil {
			logger.Warn("FCM sender disabled", "err", err)
		} else {
			fcmSender = s
			logger.Info("FCM HTTP v1 sender enabled")
		}
	}
	return apnsSender, fcmSender
}

func runPushRelay(logger *slog.Logger) error {
	listenAddr := envOr("OASIS_LISTEN_ADDR", ":8090")
	pushProxy := os.Getenv("OASIS_PUSH_PROXY")
	trustProxy := envBool("OASIS_TRUST_PROXY")
	authToken := strings.TrimSpace(os.Getenv("OASIS_PUSH_RELAY_TOKEN"))

	apnsSender, fcmSender := loadDirectPushSenders(pushProxy, logger)
	if apnsSender == nil && fcmSender == nil {
		return errors.New("at least one of APNS_* or FCM_* credentials must be configured for push-relay")
	}

	handler := notify.NewRelayHandler(notify.RelayServerConfig{
		APNSSender: apnsSender,
		FCMSender:  fcmSender,
		AuthToken:  authToken,
		TrustProxy: trustProxy,
		Logger:     logger,
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("oasis push-relay listening", "addr", listenAddr, "apns", apnsSender != nil, "fcm", fcmSender != nil, "auth_required", authToken != "")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBool(key string) bool {
	v := os.Getenv(key)
	if v == "" {
		return false
	}
	b, err := strconv.ParseBool(v)
	return err == nil && b
}
