-- Alert rules
-- name: GetAlertRuleByUser :one
SELECT id, user_id, machine_offline_sec, notify_online_recover, gpu_temp_limit_c,
       miner_fault_enabled, cooldown_sec, quiet_hours_start, quiet_hours_end,
       timezone, enabled
FROM alert_rules
WHERE user_id = $1
LIMIT 1;

-- name: ListEnabledAlertRules :many
SELECT id, user_id, machine_offline_sec, notify_online_recover, gpu_temp_limit_c,
       miner_fault_enabled, cooldown_sec, quiet_hours_start, quiet_hours_end,
       timezone, enabled
FROM alert_rules
WHERE enabled = true;

-- name: CreateAlertRule :one
INSERT INTO alert_rules (
    id, user_id, machine_offline_sec, notify_online_recover, gpu_temp_limit_c,
    miner_fault_enabled, cooldown_sec, quiet_hours_start, quiet_hours_end,
    timezone, enabled
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, user_id, machine_offline_sec, notify_online_recover, gpu_temp_limit_c,
          miner_fault_enabled, cooldown_sec, quiet_hours_start, quiet_hours_end,
          timezone, enabled;

-- name: UpdateAlertRule :one
UPDATE alert_rules
SET machine_offline_sec   = $3,
    notify_online_recover = $4,
    gpu_temp_limit_c      = $5,
    miner_fault_enabled   = $6,
    cooldown_sec          = $7,
    quiet_hours_start     = $8,
    quiet_hours_end       = $9,
    timezone              = $10,
    enabled               = $11
WHERE id = $1 AND user_id = $2
RETURNING id, user_id, machine_offline_sec, notify_online_recover, gpu_temp_limit_c,
          miner_fault_enabled, cooldown_sec, quiet_hours_start, quiet_hours_end,
          timezone, enabled;

-- Alert deliveries
-- name: InsertAlertDelivery :one
INSERT INTO alert_deliveries (id, user_id, platform, code, machine_ids, payload, status, error, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, user_id, platform, code, machine_ids, payload, status, error, created_at;

-- name: ListAlertDeliveriesByUser :many
SELECT id, user_id, platform, code, machine_ids, payload, status, error, created_at
FROM alert_deliveries
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;
