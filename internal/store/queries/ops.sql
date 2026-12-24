-- BIOS snapshots
-- name: UpsertBIOSSnapshot :exec
INSERT INTO bios_snapshots (machine_id, revision, licenses, settings, pending, observed_at, last_operation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (machine_id) DO UPDATE
SET revision = COALESCE(EXCLUDED.revision, bios_snapshots.revision),
    licenses = CASE WHEN cardinality(EXCLUDED.licenses) > 0 THEN EXCLUDED.licenses ELSE bios_snapshots.licenses END,
    settings = EXCLUDED.settings,
    pending = EXCLUDED.pending,
    observed_at = EXCLUDED.observed_at,
    last_operation_id = EXCLUDED.last_operation_id;

-- name: GetBIOSSnapshot :one
SELECT machine_id, revision, licenses, settings, pending, observed_at, last_operation_id
FROM bios_snapshots
WHERE machine_id = $1;

-- BMC power & sensor snapshots on machine_status
-- name: UpdateMachinePowerSnapshot :exec
UPDATE machine_status
SET power = $2,
    power_observed_at = $3,
    updated_at = $3
WHERE machine_id = $1;

-- name: UpdateMachineSensorsSnapshot :exec
UPDATE machine_status
SET sensors = $2,
    sensor_count = CASE
        WHEN $2 IS NULL THEN 0
        WHEN jsonb_typeof($2) = 'array' THEN jsonb_array_length($2)
        WHEN jsonb_typeof($2->'items') = 'array' THEN jsonb_array_length($2->'items')
        ELSE 0
    END,
    sensors_observed_at = $3,
    updated_at = $3
WHERE machine_id = $1;

-- name: UpdateMachineBMCSnapshot :exec
UPDATE machine_status
SET power = $2,
    power_observed_at = $3,
    sensors = CASE WHEN $5::boolean THEN $4 ELSE sensors END,
    sensor_count = CASE
        WHEN NOT $5::boolean THEN sensor_count
        WHEN $4 IS NULL THEN 0
        WHEN jsonb_typeof($4) = 'array' THEN jsonb_array_length($4)
        WHEN jsonb_typeof($4->'items') = 'array' THEN jsonb_array_length($4->'items')
        ELSE 0
    END,
    sensors_observed_at = CASE WHEN $5::boolean THEN $3 ELSE sensors_observed_at END,
    updated_at = $3
WHERE machine_id = $1;

-- History metrics (fetch latest N rows in window, returned chronologically ASC)
-- name: ListMetricsRange :many
SELECT machine_id, kind, observed_at, data
FROM (
    SELECT machine_id, kind, observed_at, data
    FROM metrics
    WHERE machine_id = $1 AND kind = $2 AND observed_at >= $3 AND observed_at <= $4
    ORDER BY observed_at DESC
    LIMIT $5
) sub
ORDER BY observed_at ASC;

-- name: ListMetricMinutesRange :many
SELECT machine_id, kind, observed_at, data
FROM (
    SELECT machine_id, kind, observed_at, data
    FROM metric_minutes
    WHERE machine_id = $1 AND kind = $2 AND observed_at >= $3 AND observed_at <= $4
    ORDER BY observed_at DESC
    LIMIT $5
) sub
ORDER BY observed_at ASC;

-- name: ListMetricHoursRange :many
SELECT machine_id, kind, observed_at, data
FROM (
    SELECT machine_id, kind, observed_at, data
    FROM metric_hours
    WHERE machine_id = $1 AND kind = $2 AND observed_at >= $3 AND observed_at <= $4
    ORDER BY observed_at DESC
    LIMIT $5
) sub
ORDER BY observed_at ASC;

-- Hourly compressed metric blocks
-- name: GetMetricBlock :one
SELECT payload
FROM metric_blocks
WHERE machine_id = $1 AND kind = $2 AND bucket_hour = $3;

-- name: UpsertMetricBlock :exec
INSERT INTO metric_blocks (machine_id, kind, bucket_hour, codec, sample_count, payload)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (machine_id, kind, bucket_hour) DO UPDATE
SET codec = EXCLUDED.codec,
    sample_count = EXCLUDED.sample_count,
    payload = EXCLUDED.payload;

-- name: ListMetricBlocksRange :many
SELECT bucket_hour, payload
FROM metric_blocks
WHERE machine_id = $1 AND kind = $2 AND bucket_hour >= $3 AND bucket_hour <= $4
ORDER BY bucket_hour ASC;

-- Messages clear & dismissal
-- name: GetMessageClear :one
SELECT machine_id, cleared_at FROM message_clears WHERE machine_id = $1;

-- name: UpsertMessageClear :exec
INSERT INTO message_clears (machine_id, cleared_at)
VALUES ($1, $2)
ON CONFLICT (machine_id) DO UPDATE SET cleared_at = EXCLUDED.cleared_at;

-- name: ListMessageDismissals :many
SELECT machine_id, message_key, dismissed_at
FROM message_dismissals
WHERE machine_id = $1;

-- name: InsertMessageDismissal :exec
INSERT INTO message_dismissals (machine_id, message_key, dismissed_at)
VALUES ($1, $2, $3)
ON CONFLICT (machine_id, message_key) DO NOTHING;

-- name: ListAuditEventsByTarget :many
SELECT id, actor, action, target, detail, created_at
FROM audit_events
WHERE target = $1
ORDER BY created_at DESC
LIMIT $2;
