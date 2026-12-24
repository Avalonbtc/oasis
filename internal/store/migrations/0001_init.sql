-- Oasis (绿洲) Initial PostgreSQL 18 Schema
-- All timestamps use timestamptz and partitions are forced to UTC.

-- ============================================================
-- 3.1 Identity, Multi-Device Sessions, and Push Tokens
-- ============================================================

CREATE TABLE users (
    id            uuid PRIMARY KEY,
    username      text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE login_limits (
    bucket       text PRIMARY KEY, -- sha256(source_ip + ':' + lower(username))
    attempts     int  NOT NULL,
    window_start timestamptz NOT NULL
);
CREATE INDEX login_limits_window_idx ON login_limits(window_start);

CREATE TABLE web_sessions (
    token_hash text PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    csrf_token text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX web_sessions_expires_idx ON web_sessions(expires_at);

CREATE TABLE device_sessions (
    id                 uuid PRIMARY KEY,
    user_id            uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_name        text NOT NULL,
    platform           text NOT NULL CHECK (platform IN ('ios', 'android', 'pwa')),
    refresh_token_hash text NOT NULL UNIQUE,
    last_seen_at       timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    revoked_at         timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_sessions_user_idx ON device_sessions(user_id) WHERE revoked_at IS NULL;

CREATE TABLE device_push_tokens (
    id                uuid PRIMARY KEY,
    device_session_id uuid NOT NULL UNIQUE REFERENCES device_sessions(id) ON DELETE CASCADE,
    user_id           uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform          text NOT NULL CHECK (platform IN ('ios', 'android')),
    push_token        text NOT NULL,
    apns_sandbox      boolean NOT NULL DEFAULT false,
    enabled           boolean NOT NULL DEFAULT true,
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX device_push_tokens_active_idx ON device_push_tokens(user_id, platform) WHERE enabled;

CREATE TABLE api_tokens (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       text NOT NULL,
    token_hash text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz
);

-- ============================================================
-- 3.2 Machines & First-Class Online/Offline Status Table
-- ============================================================

CREATE TABLE machines (
    id               uuid PRIMARY KEY,
    name             text NOT NULL,
    host             text NOT NULL,
    port             int  NOT NULL DEFAULT 22 CHECK (port BETWEEN 1 AND 65535),
    username         text NOT NULL DEFAULT 'root',
    host_key         text NOT NULL,
    group_name       text NOT NULL DEFAULT '',
    tags             text[] NOT NULL DEFAULT '{}',
    is_controller    boolean NOT NULL DEFAULT false,
    bmc_config       jsonb,                      -- {provider, url, username, ca_pem}
    policy           jsonb NOT NULL DEFAULT '{}',-- strongly typed WatchdogPolicy JSON
    agent_token_hash text UNIQUE,                -- sha256(agent_token)
    ssh_secret_enc   text,                       -- v1:<base64(nonce|ciphertext)>, AAD = machine_id:ssh
    bmc_secret_enc   text,                       -- must be set NULL when BMC is removed
    version          int  NOT NULL DEFAULT 1,    -- optimistic locking
    created_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);

CREATE UNIQUE INDEX machines_name_active_idx
    ON machines(name) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX machines_single_controller_idx
    ON machines((true)) WHERE is_controller AND deleted_at IS NULL;

CREATE TABLE machine_status (
    machine_id          uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    online              boolean NOT NULL DEFAULT false,
    last_online_at      timestamptz,
    offline_since       timestamptz,
    offline_reason      text,                    -- 'heartbeat_timeout' | 'connection_closed' | 'never_connected'
    last_heartbeat_at   timestamptz,
    agent_version       text,
    boot_id             text,
    last_event_seq      bigint NOT NULL DEFAULT 0,
    hardware            jsonb,
    system              jsonb,
    mining              jsonb,
    power               jsonb,
    sensors             jsonb,
    system_observed_at  timestamptz,
    mining_observed_at  timestamptz,
    power_observed_at   timestamptz,
    sensors_observed_at timestamptz,
    last_error          text,
    last_error_at       timestamptz,
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX machine_status_online_idx ON machine_status(online, offline_since);

-- ============================================================
-- 3.3 Coins, Wallets, and Flight Sheets
-- ============================================================

CREATE TABLE coins (
    id       uuid PRIMARY KEY,
    name     text NOT NULL,
    symbol   text NOT NULL UNIQUE CHECK (symbol = upper(symbol) AND length(symbol) BETWEEN 1 AND 24),
    revision int  NOT NULL DEFAULT 1
);

CREATE TABLE wallets (
    id       uuid PRIMARY KEY,
    name     text NOT NULL,
    coin_id  uuid NOT NULL REFERENCES coins(id),
    address  text NOT NULL,
    extra    jsonb NOT NULL DEFAULT '{}',
    revision int  NOT NULL DEFAULT 1
);

CREATE TABLE flight_sheets (
    id         uuid PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    version    int  NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE flight_tasks (
    sheet_id   uuid NOT NULL REFERENCES flight_sheets(id) ON DELETE CASCADE,
    instance   text NOT NULL CHECK (instance ~ '^[A-Za-z0-9_-]{1,40}$'),
    ordinal    int  NOT NULL,
    wallet_id  uuid NOT NULL REFERENCES wallets(id),
    miner      jsonb NOT NULL,
    pool_urls  text[] NOT NULL DEFAULT '{}',
    config     jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (sheet_id, instance)
);

-- ============================================================
-- 3.4 Jobs, Deployment Snapshots, and BIOS Cache
-- ============================================================

CREATE TABLE jobs (
    id               uuid PRIMARY KEY,
    actor_id         uuid NOT NULL REFERENCES users(id),
    actor_name       text NOT NULL,
    kind             text NOT NULL,
    action           jsonb NOT NULL,
    request_hash     text NOT NULL,
    idempotency_key  text NOT NULL,
    status           text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','succeeded','failed','unknown','cancelled')),
    concurrency      int  NOT NULL DEFAULT 4 CHECK (concurrency BETWEEN 1 AND 16),
    canary           boolean NOT NULL DEFAULT true,
    cancel_requested boolean NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL DEFAULT now(),
    finished_at      timestamptz,
    UNIQUE (actor_id, idempotency_key)
);
CREATE INDEX jobs_status_idx  ON jobs(status) WHERE status IN ('queued', 'running');
CREATE INDEX jobs_created_idx ON jobs(created_at DESC);

CREATE TABLE job_targets (
    id               uuid PRIMARY KEY,
    job_id           uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    machine_id       uuid NOT NULL REFERENCES machines(id),
    machine_name     text NOT NULL,
    ordinal          int  NOT NULL,
    operation_id     uuid NOT NULL UNIQUE,
    status           text NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued','running','reconciling','succeeded','failed','unknown','blocked','cancelled')),
    lease_id         uuid,
    lease_until      timestamptz,
    output           text NOT NULL DEFAULT '',
    output_truncated boolean NOT NULL DEFAULT false,
    result           jsonb,
    error            text,
    started_at       timestamptz,
    finished_at      timestamptz,
    UNIQUE (job_id, machine_id)
);
CREATE INDEX job_targets_queue_idx   ON job_targets(status, ordinal) WHERE status IN ('queued', 'reconciling', 'running');
CREATE INDEX job_targets_machine_idx ON job_targets(machine_id, finished_at DESC);
CREATE INDEX job_targets_lease_idx   ON job_targets(lease_until) WHERE status = 'running';

CREATE TABLE machine_locks (
    machine_id  uuid PRIMARY KEY REFERENCES machines(id),
    target_id   uuid NOT NULL UNIQUE REFERENCES job_targets(id),
    acquired_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE deployment_versions (
    id         uuid PRIMARY KEY,
    job_id     uuid NOT NULL REFERENCES jobs(id),
    machine_id uuid NOT NULL REFERENCES machines(id),
    sheet_id   uuid,
    snapshot   jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (job_id, machine_id)
);
CREATE INDEX deployment_versions_machine_idx ON deployment_versions(machine_id, created_at DESC);

CREATE TABLE bios_snapshots (
    machine_id        uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    revision          text,
    licenses          text[] NOT NULL DEFAULT '{}',
    settings          jsonb  NOT NULL DEFAULT '[]',
    pending           jsonb  NOT NULL DEFAULT '{}',
    observed_at       timestamptz,
    last_operation_id uuid
);

-- ============================================================
-- 3.5 Metrics (UTC Partitioned), Events, Audit, and Alerts
-- ============================================================

CREATE TABLE metrics (
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('system', 'mining', 'power', 'sensors')),
    observed_at timestamptz NOT NULL,
    data        jsonb NOT NULL
) PARTITION BY RANGE (observed_at);
CREATE INDEX metrics_host_time_idx ON metrics(machine_id, kind, observed_at DESC);

CREATE TABLE metric_minutes (
    machine_id  uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('system', 'mining', 'power', 'sensors')),
    observed_at timestamptz NOT NULL,
    data        jsonb NOT NULL,
    PRIMARY KEY (machine_id, kind, observed_at)
);

CREATE TABLE telemetry_watermarks (
    name       text PRIMARY KEY,
    through_at timestamptz NOT NULL
);

CREATE OR REPLACE FUNCTION create_metric_partitions_utc() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    base_day date := (now() AT TIME ZONE 'UTC')::date;
    d        date;
    tab      text;
    lo       timestamptz;
    hi       timestamptz;
BEGIN
    FOR d IN SELECT generate_series(base_day - 7, base_day + 14, interval '1 day')::date LOOP
        tab := 'metrics_' || to_char(d, 'YYYYMMDD');
        lo  := (d::timestamp) AT TIME ZONE 'UTC';
        hi  := ((d + 1)::timestamp) AT TIME ZONE 'UTC';
        IF to_regclass(tab) IS NULL THEN
            EXECUTE format(
                'CREATE TABLE IF NOT EXISTS %I PARTITION OF metrics FOR VALUES FROM (%L) TO (%L)',
                tab, lo, hi
            );
        END IF;
    END LOOP;
END $$;
SELECT create_metric_partitions_utc();

CREATE TABLE machine_events (
    id         uuid PRIMARY KEY,
    machine_id uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    seq        bigint NOT NULL,
    at         timestamptz NOT NULL,
    level      text NOT NULL CHECK (level IN ('info', 'success', 'warning', 'error')),
    source     text NOT NULL CHECK (source IN ('controller', 'agent', 'job', 'audit')),
    code       text NOT NULL,
    instance   text,
    params     jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX machine_events_machine_time_idx ON machine_events(machine_id, at DESC);

CREATE TABLE message_clears (
    machine_id uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    cleared_at timestamptz NOT NULL
);

CREATE TABLE message_dismissals (
    machine_id   uuid NOT NULL REFERENCES machines(id) ON DELETE CASCADE,
    message_key  text NOT NULL,
    dismissed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (machine_id, message_key)
);

CREATE TABLE audit_events (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor      text NOT NULL,
    action     text NOT NULL,
    target     text NOT NULL,
    detail     jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_events_time_idx   ON audit_events(created_at DESC);
CREATE INDEX audit_events_target_idx ON audit_events(target, created_at DESC);

CREATE TABLE alert_rules (
    id                    uuid PRIMARY KEY,
    user_id               uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    machine_offline_sec   int  NOT NULL DEFAULT 20,
    notify_online_recover boolean NOT NULL DEFAULT true,
    gpu_temp_limit_c      int  NOT NULL DEFAULT 85,
    miner_fault_enabled   boolean NOT NULL DEFAULT true,
    cooldown_sec          int  NOT NULL DEFAULT 300,
    quiet_hours_start     text,
    quiet_hours_end       text,
    timezone              text NOT NULL DEFAULT 'Asia/Shanghai',
    enabled               boolean NOT NULL DEFAULT true
);

CREATE TABLE alert_deliveries (
    id          uuid PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform    text NOT NULL,
    code        text NOT NULL,
    machine_ids uuid[] NOT NULL,
    payload     jsonb NOT NULL,
    status      text NOT NULL CHECK (status IN ('sent', 'failed', 'suppressed')),
    error       text,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX alert_deliveries_time_idx ON alert_deliveries(created_at DESC);
