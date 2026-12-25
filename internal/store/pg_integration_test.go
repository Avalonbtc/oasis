package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/oasis-ops/oasis/internal/agenthub"
	"github.com/oasis-ops/oasis/internal/auth"
	"github.com/oasis-ops/oasis/internal/domain"
	"github.com/oasis-ops/oasis/internal/fleet"
	"github.com/oasis-ops/oasis/internal/flights"
	"github.com/oasis-ops/oasis/internal/jobs"
	"github.com/oasis-ops/oasis/internal/maintenance"
	"github.com/oasis-ops/oasis/internal/notify"
	"github.com/oasis-ops/oasis/internal/schedules"
	"github.com/oasis-ops/oasis/internal/store"
	"github.com/oasis-ops/oasis/internal/store/db"
)

func TestPostgresIntegration(t *testing.T) {
	dbURL := os.Getenv("OASIS_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("OASIS_TEST_DATABASE_URL is not set; skipping real PostgreSQL integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool, err := store.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	// Reset public schema so this test is repeatable against a dedicated test DB.
	if _, err := pool.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public;"); err != nil {
		t.Fatalf("reset public schema: %v", err)
	}

	// 1. Migration idempotency.
	applied1, err := store.Migrate(ctx, pool)
	if err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if len(applied1) < 7 || applied1[0] != "0001_init.sql" || applied1[len(applied1)-1] != "0012_storage_p3.sql" {
		t.Fatalf("unexpected applied migrations: %v", applied1)
	}
	var sysUserExists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = '00000000-0000-0000-0000-000000000000')").Scan(&sysUserExists); err != nil || !sysUserExists {
		t.Fatalf("expected seeded system actor user, exists=%v err=%v", sysUserExists, err)
	}
	applied2, err := store.Migrate(ctx, pool)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if len(applied2) != 0 {
		t.Fatalf("expected second migrate to apply 0 files, got %v", applied2)
	}

	// 2. Verify all 26 core tables exist in public schema.
	expectedTables := []string{
		"users", "login_limits", "web_sessions", "device_sessions", "device_push_tokens", "api_tokens",
		"machines", "machine_status",
		"coins", "wallets", "flight_sheets", "flight_tasks",
		"jobs", "job_targets", "machine_locks", "deployment_versions", "bios_snapshots",
		"metrics", "metric_minutes", "telemetry_watermarks",
		"machine_events", "message_clears", "message_dismissals", "audit_events",
		"alert_rules", "alert_deliveries",
		"farms", "oc_templates", "schedules",
	}
	for _, tbl := range expectedTables {
		var exists bool
		err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = 'public' AND table_name = $1
			)`, tbl).Scan(&exists)
		if err != nil || !exists {
			t.Fatalf("expected table %q to exist (exists=%v err=%v)", tbl, exists, err)
		}
	}

	// 3. Verify UTC partition function created partitions around today.
	var partCount int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_inherits
		JOIN pg_class parent ON pg_inherits.inhparent = parent.oid
		WHERE parent.relname = 'metrics'
	`).Scan(&partCount); err != nil {
		t.Fatalf("count metrics partitions: %v", err)
	}
	if partCount < 5 {
		t.Fatalf("expected >= 5 UTC partitions on metrics (including default), got %d", partCount)
	}

	queries := db.New(pool)
	now := time.Now().UTC().Truncate(time.Second)

	// 4. auth.PGStore
	authStore := auth.NewPGStore(queries)
	userID := uuid.New()
	user, err := authStore.CreateUser(ctx, userID, "pg-admin", "$argon2id$test", domain.RoleAdmin)
	if err != nil {
		t.Fatalf("auth CreateUser: %v", err)
	}
	gotUser, err := authStore.GetUserByUsername(ctx, user.Username)
	if err != nil || gotUser.ID != userID {
		t.Fatalf("auth GetUserByUsername failed: got=%v err=%v", gotUser, err)
	}
	if err := authStore.CreateWebSession(ctx, "hash-ws-1", userID, "csrf-1", now.Add(time.Hour)); err != nil {
		t.Fatalf("auth CreateWebSession: %v", err)
	}
	if err := authStore.CreateWebSession(ctx, "hash-ws-expired", userID, "csrf-2", now.Add(-time.Hour)); err != nil {
		t.Fatalf("auth CreateWebSession expired: %v", err)
	}

	// 5. fleet.PGStore + partial unique indexes.
	fleetStore := fleet.NewPGStore(queries)
	tokHash := "agent-token-hash-1"
	m1ID := uuid.New()
	m1, err := fleetStore.CreateMachine(ctx, fleet.MachineRecord{
		ID:             m1ID,
		Name:           "rig-alpha",
		Host:           "10.0.0.10",
		Port:           22,
		Username:       "root",
		HostKey:        "ssh-ed25519 AAAA",
		GroupName:      "A",
		Tags:           []string{"cpu"},
		IsController:   true,
		Policy:         json.RawMessage(`{}`),
		AgentTokenHash: &tokHash,
		Version:        1,
	}, now)
	if err != nil {
		t.Fatalf("fleet CreateMachine m1: %v", err)
	}

	// Duplicate active name -> 23505.
	_, err = fleetStore.CreateMachine(ctx, fleet.MachineRecord{
		ID:           uuid.New(),
		Name:         "rig-alpha",
		Host:         "10.0.0.11",
		Port:         22,
		Username:     "root",
		HostKey:      "ssh-ed25519 AAAA",
		Tags:         []string{},
		IsController: false,
		Policy:       json.RawMessage(`{}`),
		Version:      1,
	}, now)
	assertSQLState(t, err, "23505", "machines_name_active_idx duplicate name")

	// Second active controller -> 23505.
	_, err = fleetStore.CreateMachine(ctx, fleet.MachineRecord{
		ID:           uuid.New(),
		Name:         "rig-beta",
		Host:         "10.0.0.12",
		Port:         22,
		Username:     "root",
		HostKey:      "ssh-ed25519 AAAA",
		Tags:         []string{},
		IsController: true,
		Policy:       json.RawMessage(`{}`),
		Version:      1,
	}, now)
	assertSQLState(t, err, "23505", "machines_single_controller_idx second controller")

	// Soft-deleting m1 allows re-using the name on a new machine.
	mDelID := uuid.New()
	if _, err := fleetStore.CreateMachine(ctx, fleet.MachineRecord{
		ID:           mDelID,
		Name:         "rig-temp",
		Host:         "10.0.0.20",
		Port:         22,
		Username:     "root",
		HostKey:      "ssh-ed25519 AAAA",
		Tags:         []string{},
		IsController: false,
		Policy:       json.RawMessage(`{}`),
		Version:      1,
	}, now); err != nil {
		t.Fatalf("create rig-temp: %v", err)
	}
	if _, err := fleetStore.SoftDeleteMachine(ctx, mDelID, now); err != nil {
		t.Fatalf("soft delete rig-temp: %v", err)
	}
	if _, err := fleetStore.CreateMachine(ctx, fleet.MachineRecord{
		ID:           uuid.New(),
		Name:         "rig-temp",
		Host:         "10.0.0.21",
		Port:         22,
		Username:     "root",
		HostKey:      "ssh-ed25519 AAAA",
		Tags:         []string{},
		IsController: false,
		Policy:       json.RawMessage(`{}`),
		Version:      1,
	}, now); err != nil {
		t.Fatalf("recreate soft-deleted name rig-temp: %v", err)
	}

	// 6. agenthub.PGStore + metrics partition insert/query.
	hubStore := agenthub.NewPGStore(queries)
	ma, err := hubStore.GetMachineByAgentTokenHash(ctx, tokHash)
	if err != nil || ma.ID != m1.ID {
		t.Fatalf("agenthub GetMachineByAgentTokenHash: ma=%v err=%v", ma, err)
	}
	if err := hubStore.MarkMachineOnline(ctx, m1.ID, now, "2.0.0", "boot-1", []byte(`{"arch":"amd64"}`)); err != nil {
		t.Fatalf("agenthub MarkMachineOnline: %v", err)
	}
	metricAt := now.Add(-2 * time.Minute).Truncate(time.Minute).Add(10 * time.Second)
	if err := hubStore.InsertMetric(ctx, m1.ID, "system", metricAt, []byte(`{"cpu_pct":12.5}`)); err != nil {
		t.Fatalf("agenthub InsertMetric: %v", err)
	}
	if err := hubStore.InsertMachineEvent(ctx, agenthub.MachineEventInput{
		ID:        uuid.New(),
		MachineID: m1.ID,
		Seq:       1,
		At:        now,
		Level:     domain.EventLevelInfo,
		Source:    domain.EventSourceAgent,
		Code:      "agent.started",
		Params:    map[string]any{"ver": "2.0.0"},
	}); err != nil {
		t.Fatalf("agenthub InsertMachineEvent: %v", err)
	}

	// 7. flights.PGStore
	flightsStore := flights.NewPGStore(queries)
	coin, err := flightsStore.CreateCoin(ctx, uuid.New(), "Monero", "XMR")
	if err != nil {
		t.Fatalf("flights CreateCoin: %v", err)
	}
	coinID, _ := uuid.Parse(coin.ID)
	wallet, err := flightsStore.CreateWallet(ctx, uuid.New(), coinID, "Main", "44testaddr", map[string]any{})
	if err != nil {
		t.Fatalf("flights CreateWallet: %v", err)
	}
	sheet, err := flightsStore.CreateFlightSheet(ctx, uuid.New(), "Default Sheet", []flights.FlightTaskInput{
		{
			Instance: "cpu",
			Ordinal:  0,
			WalletID: wallet.ID,
			Miner:    flights.MinerSpec{Adapter: "xmrig", Name: "xmrig"},
			PoolURLs: []string{"stratum+tcp://pool.example:3333"},
			Config:   flights.TaskConfig{Algorithm: "rx/0"},
		},
	}, now)
	if err != nil {
		t.Fatalf("flights CreateFlightSheet: %v", err)
	}
	if sheet.Version != 1 {
		t.Fatalf("expected sheet version 1, got %d", sheet.Version)
	}

	// 8. jobs.PGStore (UNNEST insert, claim with machine_locks, finish).
	jobsStore := jobs.NewPGStore(queries)
	jobID := uuid.New()
	targetID := uuid.New()
	if _, err := jobsStore.CreateJobWithTargets(ctx, jobs.JobRecord{
		ID:             jobID,
		ActorID:        userID,
		ActorName:      user.Username,
		Kind:           domain.JobKindCommand,
		Action:         json.RawMessage(`{"command":"uname -a"}`),
		RequestHash:    "req-hash-1",
		IdempotencyKey: "idem-1",
		Status:         domain.JobStatusQueued,
		Concurrency:    2,
		Canary:         false,
		CreatedAt:      now,
	}, []jobs.TargetRecord{
		{
			ID:          targetID,
			JobID:       jobID,
			MachineID:   m1.ID,
			MachineName: m1.Name,
			Ordinal:     0,
			OperationID: uuid.New(),
			Status:      domain.TargetStatusQueued,
		},
	}); err != nil {
		t.Fatalf("jobs CreateJobWithTargets: %v", err)
	}
	claimed, ok, err := jobsStore.ClaimNextQueuedTarget(ctx, uuid.New(), now.Add(time.Minute), now)
	if err != nil || !ok || claimed.ID != targetID {
		t.Fatalf("jobs ClaimNextQueuedTarget: ok=%v claimed=%v err=%v", ok, claimed.ID, err)
	}
	if err := jobsStore.FinishJobTarget(ctx, targetID, m1.ID, domain.TargetStatusSucceeded, "Linux ok", false, json.RawMessage(`{}`), nil, now); err != nil {
		t.Fatalf("jobs FinishJobTarget: %v", err)
	}

	// 9. notify.PGStore
	notifyStore := notify.NewPGStore(queries)
	savedRule, err := notifyStore.SaveAlertRule(ctx, userID, notify.AlertRule{
		MachineOfflineSec:   20,
		NotifyOnlineRecover: true,
		GPUTempLimitC:       85,
		MinerFaultEnabled:   true,
		CooldownSec:         300,
		Timezone:            "Asia/Shanghai",
		Enabled:             true,
	})
	if err != nil || savedRule.GPUTempLimitC != 85 {
		t.Fatalf("notify SaveAlertRule: rule=%v err=%v", savedRule, err)
	}
	if err := notifyStore.InsertAlertDelivery(ctx, notify.AlertDelivery{
		ID:         uuid.NewString(),
		UserID:     userID.String(),
		Platform:   "ios",
		Code:       "machine.offline",
		MachineIDs: []string{m1.ID.String()},
		Payload:    json.RawMessage(`{"title":"test"}`),
		Status:     "suppressed",
		CreatedAt:  now,
	}); err != nil {
		t.Fatalf("notify InsertAlertDelivery: %v", err)
	}

	// 10. maintenance.PGStore
	maintStore := maintenance.NewPGStore(queries)
	if err := maintStore.EnsureMetricPartitionsUTC(ctx); err != nil {
		t.Fatalf("maintenance EnsureMetricPartitionsUTC: %v", err)
	}
	if err := maintStore.RollupMetricMinutes(ctx, now.Add(-10*time.Minute), now); err != nil {
		t.Fatalf("maintenance RollupMetricMinutes: %v", err)
	}
	var rollupCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM metric_minutes WHERE machine_id = $1", m1.ID).Scan(&rollupCount); err != nil {
		t.Fatalf("count metric_minutes: %v", err)
	}
	if rollupCount < 1 {
		t.Fatalf("expected >= 1 rolled-up metric_minutes row, got %d", rollupCount)
	}
	if err := maintStore.DeleteExpiredWebSessions(ctx); err != nil {
		t.Fatalf("maintenance DeleteExpiredWebSessions: %v", err)
	}
	var activeSessions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM web_sessions").Scan(&activeSessions); err != nil {
		t.Fatalf("count web_sessions: %v", err)
	}
	if activeSessions != 1 {
		t.Fatalf("expected 1 surviving web_session after cleanup, got %d", activeSessions)
	}

	// 11. store.TelemetryReader
	reader := store.NewTelemetryReader(queries)
	hist, err := reader.ListHistory(ctx, m1.ID.String(), "system", now.Add(-time.Hour), now.Add(time.Minute), 100)
	if err != nil || len(hist) != 1 {
		t.Fatalf("TelemetryReader ListHistory: len=%d err=%v", len(hist), err)
	}

	// 12. Farms, OC Templates & Schedules (Stage 2 HiveOS Core)
	farms, err := fleetStore.ListFarms(ctx)
	if err != nil || len(farms) < 1 {
		t.Fatalf("expected seeded default farm, got len=%d err=%v", len(farms), err)
	}
	f2, err := fleetStore.CreateFarm(ctx, uuid.New(), "GPU Rack B", "deadbeef0123456789", "Asia/Shanghai", 0.62, "CNY", now)
	if err != nil {
		t.Fatalf("CreateFarm: %v", err)
	}
	gotFarm, err := fleetStore.GetFarmByHash(ctx, "deadbeef0123456789")
	if err != nil || gotFarm.ID != f2.ID {
		t.Fatalf("GetFarmByHash failed: got=%v err=%v", gotFarm.ID, err)
	}
	tpl, err := fleetStore.CreateOCTemplate(ctx, uuid.New(), f2.ID, "RTX3080 Efficient", "low power", json.RawMessage(`{"enabled":true}`), now)
	if err != nil {
		t.Fatalf("CreateOCTemplate: %v", err)
	}
	if _, err := fleetStore.UpdateMachineOC(ctx, m1.ID, &tpl.ID, json.RawMessage(`{"enabled":true}`)); err != nil {
		t.Fatalf("UpdateMachineOC: %v", err)
	}
	if _, err := fleetStore.UpdateMachineAutofan(ctx, m1.ID, json.RawMessage(`{"enabled":true,"target_core_temp_c":62}`)); err != nil {
		t.Fatalf("UpdateMachineAutofan: %v", err)
	}
	schedStore := schedules.NewPGStore(queries)
	schedRec, err := schedStore.CreateSchedule(ctx, schedules.Record{
		ID:               uuid.New(),
		FarmID:           f2.ID,
		Name:             "Daily Restart",
		Enabled:          true,
		CronExpr:         "0 4 * * *",
		ActionKind:       "miner",
		Action:           json.RawMessage(`{"action":"restart"}`),
		TargetMachineIDs: []uuid.UUID{m1.ID},
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	if err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}
	enabledScheds, err := schedStore.ListEnabledSchedules(ctx)
	if err != nil || len(enabledScheds) != 1 || enabledScheds[0].ID != schedRec.ID {
		t.Fatalf("ListEnabledSchedules failed: len=%d err=%v", len(enabledScheds), err)
	}
}

func assertSQLState(t *testing.T, err error, want, label string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected SQLSTATE %s, got nil", label, want)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != want {
		t.Fatalf("%s: expected SQLSTATE %s, got %v", label, want, err)
	}
}
