-- P1 Performance & Storage Survival:
-- 1. BRIN indexes on metrics(observed_at) and machine_events(at) to eliminate full-table/partition scans.
-- 2. Denormalized sensor_count on machine_status so fleet list/telemetry never reads TOASTed sensors JSONB.
-- 3. HOT-update fillfactor & aggressive autovacuum on machine_status.
-- 4. Missing partial/composite operational indexes.

CREATE INDEX IF NOT EXISTS idx_metrics_observed_at_brin
    ON metrics USING BRIN (observed_at) WITH (pages_per_range = 32);

CREATE INDEX IF NOT EXISTS idx_machine_events_at_brin
    ON machine_events USING BRIN (at) WITH (pages_per_range = 32);

ALTER TABLE machine_status
    ADD COLUMN IF NOT EXISTS sensor_count integer NOT NULL DEFAULT 0;

UPDATE machine_status
SET sensor_count = CASE
    WHEN sensors IS NULL THEN 0
    WHEN jsonb_typeof(sensors) = 'array' THEN jsonb_array_length(sensors)
    WHEN jsonb_typeof(sensors->'items') = 'array' THEN jsonb_array_length(sensors->'items')
    ELSE 0
END
WHERE sensors IS NOT NULL AND sensor_count = 0;

ALTER TABLE machine_status SET (
    fillfactor = 60,
    autovacuum_vacuum_scale_factor = 0.01,
    autovacuum_vacuum_threshold = 50
);

CREATE INDEX IF NOT EXISTS idx_job_targets_active_machine
    ON job_targets (machine_id)
    WHERE status IN ('queued', 'running', 'reconciling');

CREATE INDEX IF NOT EXISTS idx_machines_bmc_active
    ON machines (id)
    WHERE deleted_at IS NULL AND bmc_config IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_machines_oc_template_id
    ON machines (oc_template_id)
    WHERE oc_template_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_audit_events_time_id
    ON audit_events (created_at DESC, id DESC);
