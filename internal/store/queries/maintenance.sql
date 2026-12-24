-- Partition maintenance (forced UTC)
-- name: EnsureMetricPartitionsUTC :exec
SELECT create_metric_partitions_utc();

-- Telemetry watermarks & minute rollup
-- name: GetTelemetryWatermark :one
SELECT name, through_at
FROM telemetry_watermarks
WHERE name = $1;

-- name: UpsertTelemetryWatermark :exec
INSERT INTO telemetry_watermarks (name, through_at)
VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE
SET through_at = EXCLUDED.through_at;

-- name: RollupMetricMinutes :exec
INSERT INTO metric_minutes (machine_id, kind, observed_at, data)
SELECT DISTINCT ON (metrics.machine_id, metrics.kind, date_trunc('hour', metrics.observed_at) + floor(extract(minute FROM metrics.observed_at) / 5) * interval '5 minutes')
       metrics.machine_id, metrics.kind,
       (date_trunc('hour', metrics.observed_at) + floor(extract(minute FROM metrics.observed_at) / 5) * interval '5 minutes') AS bucket,
       metrics.data
FROM metrics
WHERE metrics.observed_at >= $1 AND metrics.observed_at < $2
ORDER BY metrics.machine_id, metrics.kind,
         date_trunc('hour', metrics.observed_at) + floor(extract(minute FROM metrics.observed_at) / 5) * interval '5 minutes',
         metrics.observed_at DESC
ON CONFLICT (machine_id, kind, observed_at) DO UPDATE SET data = EXCLUDED.data;

-- name: RollupMetricHours :exec
INSERT INTO metric_hours (machine_id, kind, observed_at, data)
SELECT DISTINCT ON (metric_minutes.machine_id, metric_minutes.kind, date_trunc('hour', metric_minutes.observed_at))
       metric_minutes.machine_id, metric_minutes.kind,
       date_trunc('hour', metric_minutes.observed_at) AS bucket,
       metric_minutes.data
FROM metric_minutes
WHERE metric_minutes.observed_at >= $1 AND metric_minutes.observed_at < $2
ORDER BY metric_minutes.machine_id, metric_minutes.kind,
         date_trunc('hour', metric_minutes.observed_at),
         metric_minutes.observed_at DESC
ON CONFLICT (machine_id, kind, observed_at) DO UPDATE SET data = EXCLUDED.data;

-- name: PruneOldMetrics :exec
DELETE FROM metrics
WHERE observed_at < $1;

-- name: PruneOldMetricMinutes :exec
DELETE FROM metric_minutes
WHERE observed_at < $1;

-- BMC polling target list
-- name: ListMachinesWithBMC :many
SELECT id, name, bmc_config, bmc_secret_enc
FROM machines
WHERE deleted_at IS NULL AND bmc_config IS NOT NULL;

-- Unread machine events (excluding cleared and dismissed entries)
-- name: ListUnreadMachineEvents :many
SELECT me.id, me.machine_id, me.seq, me.at, me.level, me.source, me.code, me.instance, me.params
FROM machine_events me
LEFT JOIN message_clears mc ON mc.machine_id = me.machine_id
WHERE me.machine_id = $1
  AND (mc.cleared_at IS NULL OR me.at > mc.cleared_at)
  AND NOT EXISTS (
      SELECT 1 FROM message_dismissals md
      WHERE md.machine_id = me.machine_id AND md.message_key = me.id::text
  )
ORDER BY me.at DESC
LIMIT $2;

-- Single deployment version record on apply success
-- name: InsertDeploymentVersion :exec
INSERT INTO deployment_versions (id, job_id, machine_id, sheet_id, snapshot)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (job_id, machine_id) DO UPDATE
SET sheet_id = EXCLUDED.sheet_id,
    snapshot = EXCLUDED.snapshot;
