-- Machines CRUD & optimistic locking
-- name: CreateMachine :one
INSERT INTO machines (
    id, farm_id, name, host, port, username, host_key, group_name, tags,
    is_controller, bmc_config, policy, oc_template_id, oc_profile, autofan, agent_token_hash,
    ssh_secret_enc, bmc_secret_enc
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9,
    $10, $11, $12, $13, $14, $15, $16,
    $17, $18
)
RETURNING id, name, host, port, username, host_key, group_name, tags,
          is_controller, bmc_config, policy, agent_token_hash,
          ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
          farm_id, oc_template_id, oc_profile, autofan;

-- name: InitMachineStatus :exec
INSERT INTO machine_status (machine_id, online, offline_reason, updated_at)
VALUES ($1, false, 'never_connected', $2)
ON CONFLICT (machine_id) DO NOTHING;

-- name: GetMachineByID :one
SELECT id, name, host, port, username, host_key, group_name, tags,
       is_controller, bmc_config, policy, agent_token_hash,
       ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
       farm_id, oc_template_id, oc_profile, autofan
FROM machines
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetMachineByName :one
SELECT id, name, host, port, username, host_key, group_name, tags,
       is_controller, bmc_config, policy, agent_token_hash,
       ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
       farm_id, oc_template_id, oc_profile, autofan
FROM machines
WHERE name = $1 AND deleted_at IS NULL;

-- name: GetMachineByAgentTokenHash :one
SELECT id, name, host, port, username, host_key, group_name, tags,
       is_controller, bmc_config, policy, agent_token_hash,
       ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
       farm_id, oc_template_id, oc_profile, autofan
FROM machines
WHERE agent_token_hash = $1 AND deleted_at IS NULL;

-- name: ListMachinesWithStatus :many
SELECT m.id, m.farm_id, m.name, m.host, m.port, m.username, m.host_key, m.group_name, m.tags,
       m.is_controller, m.bmc_config, m.policy, m.oc_template_id, m.oc_profile, m.autofan,
       (m.agent_token_hash IS NOT NULL)::boolean AS has_agent_token,
       (m.ssh_secret_enc IS NOT NULL)::boolean AS has_ssh_secret,
       (m.bmc_secret_enc IS NOT NULL)::boolean AS has_bmc_secret,
       m.version, m.created_at,
       COALESCE(ms.online, false)::boolean AS online,
       ms.last_online_at, ms.offline_since,
       CASE WHEN COALESCE(ms.online, false) THEN '' ELSE COALESCE(ms.offline_reason, 'never_connected') END::text AS offline_reason,
       ms.last_heartbeat_at, ms.agent_version, ms.boot_id,
       COALESCE(ms.last_event_seq, 0)::bigint AS last_event_seq,
       ms.hardware, ms.system, ms.mining, ms.power,
       COALESCE(ms.sensor_count, 0)::int AS sensor_count,
       ms.system_observed_at, ms.mining_observed_at, ms.power_observed_at, ms.sensors_observed_at,
       ms.last_error, ms.last_error_at, ms.updated_at AS status_updated_at
FROM machines m
LEFT JOIN machine_status ms ON ms.machine_id = m.id
WHERE m.deleted_at IS NULL
ORDER BY m.name ASC;

-- name: GetMachineWithStatus :one
SELECT m.id, m.farm_id, m.name, m.host, m.port, m.username, m.host_key, m.group_name, m.tags,
       m.is_controller, m.bmc_config, m.policy, m.oc_template_id, m.oc_profile, m.autofan,
       (m.agent_token_hash IS NOT NULL)::boolean AS has_agent_token,
       (m.ssh_secret_enc IS NOT NULL)::boolean AS has_ssh_secret,
       (m.bmc_secret_enc IS NOT NULL)::boolean AS has_bmc_secret,
       m.version, m.created_at,
       COALESCE(ms.online, false)::boolean AS online,
       ms.last_online_at, ms.offline_since,
       CASE WHEN COALESCE(ms.online, false) THEN '' ELSE COALESCE(ms.offline_reason, 'never_connected') END::text AS offline_reason,
       ms.last_heartbeat_at, ms.agent_version, ms.boot_id,
       COALESCE(ms.last_event_seq, 0)::bigint AS last_event_seq,
       ms.hardware, ms.system, ms.mining, ms.power, ms.sensors,
       COALESCE(ms.sensor_count, 0)::int AS sensor_count,
       ms.system_observed_at, ms.mining_observed_at, ms.power_observed_at, ms.sensors_observed_at,
       ms.last_error, ms.last_error_at, ms.updated_at AS status_updated_at
FROM machines m
LEFT JOIN machine_status ms ON ms.machine_id = m.id
WHERE m.id = $1 AND m.deleted_at IS NULL;

-- name: GetMachineSummaryWithStatus :one
SELECT m.id, m.farm_id, m.name, m.host, m.port, m.username, m.host_key, m.group_name, m.tags,
       m.is_controller, m.bmc_config, m.policy, m.oc_template_id, m.oc_profile, m.autofan,
       (m.agent_token_hash IS NOT NULL)::boolean AS has_agent_token,
       (m.ssh_secret_enc IS NOT NULL)::boolean AS has_ssh_secret,
       (m.bmc_secret_enc IS NOT NULL)::boolean AS has_bmc_secret,
       m.version, m.created_at,
       COALESCE(ms.online, false)::boolean AS online,
       ms.last_online_at, ms.offline_since,
       CASE WHEN COALESCE(ms.online, false) THEN '' ELSE COALESCE(ms.offline_reason, 'never_connected') END::text AS offline_reason,
       ms.last_heartbeat_at, ms.agent_version, ms.boot_id,
       COALESCE(ms.last_event_seq, 0)::bigint AS last_event_seq,
       ms.hardware, ms.system, ms.mining, ms.power,
       COALESCE(ms.sensor_count, 0)::int AS sensor_count,
       ms.system_observed_at, ms.mining_observed_at, ms.power_observed_at, ms.sensors_observed_at,
       ms.last_error, ms.last_error_at, ms.updated_at AS status_updated_at
FROM machines m
LEFT JOIN machine_status ms ON ms.machine_id = m.id
WHERE m.id = $1 AND m.deleted_at IS NULL;

-- name: UpdateMachine :one
UPDATE machines
SET farm_id        = COALESCE(sqlc.narg('farm_id')::uuid, farm_id),
    name           = $3,
    host           = $4,
    port           = $5,
    username       = $6,
    host_key       = $7,
    group_name     = $8,
    tags           = $9,
    is_controller  = $10,
    bmc_config     = $11,
    policy         = $12,
    ssh_secret_enc = $13,
    bmc_secret_enc = $14,
    version        = version + 1
WHERE id = $1 AND version = $2 AND deleted_at IS NULL
RETURNING id, name, host, port, username, host_key, group_name, tags,
          is_controller, bmc_config, policy, agent_token_hash,
          ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
          farm_id, oc_template_id, oc_profile, autofan;

-- name: UpdateMachineOC :one
UPDATE machines
SET oc_template_id = $2,
    oc_profile     = $3,
    version        = version + 1
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, name, host, port, username, host_key, group_name, tags,
          is_controller, bmc_config, policy, agent_token_hash,
          ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
          farm_id, oc_template_id, oc_profile, autofan;

-- name: UpdateMachineAutofan :one
UPDATE machines
SET autofan = $2,
    version = version + 1
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, name, host, port, username, host_key, group_name, tags,
          is_controller, bmc_config, policy, agent_token_hash,
          ssh_secret_enc, bmc_secret_enc, version, created_at, deleted_at,
          farm_id, oc_template_id, oc_profile, autofan;

-- name: UpdateMachineFarm :execrows
UPDATE machines
SET farm_id = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateMachineAgentToken :execrows
UPDATE machines
SET agent_token_hash = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: HasActiveJobTargetsForMachine :one
SELECT EXISTS (
    SELECT 1
    FROM job_targets
    WHERE machine_id = $1 AND status IN ('queued', 'running', 'reconciling')
)::boolean AS has_active;

-- name: SoftDeleteMachine :execrows
UPDATE machines
SET deleted_at = $2,
    agent_token_hash = NULL
WHERE id = $1 AND deleted_at IS NULL;

-- First-class machine_status state machine
-- name: GetMachineStatus :one
SELECT machine_id, online, last_online_at, offline_since, offline_reason,
       last_heartbeat_at, agent_version, boot_id, last_event_seq,
       hardware, system, mining, power, sensors,
       system_observed_at, mining_observed_at, power_observed_at, sensors_observed_at,
       last_error, last_error_at, updated_at
FROM machine_status
WHERE machine_id = $1;

-- name: MarkMachineOnline :exec
UPDATE machine_status
SET online            = true,
    last_online_at    = $2,
    offline_since     = NULL,
    offline_reason    = NULL,
    last_heartbeat_at = $2,
    agent_version     = $3,
    boot_id           = $4,
    hardware          = COALESCE(sqlc.narg('hardware'), hardware),
    updated_at        = $2
WHERE machine_id = $1;

-- name: MarkMachineOffline :exec
-- IMPORTANT: never modifies hardware, system, mining, power, sensors, or *_observed_at.
UPDATE machine_status
SET online         = false,
    offline_since  = $2,
    offline_reason = $3,
    updated_at     = $4
WHERE machine_id = $1;

-- name: UpdateMachineHeartbeat :exec
UPDATE machine_status
SET last_heartbeat_at = $2,
    last_online_at    = $2,
    updated_at        = $2
WHERE machine_id = $1;

-- name: UpdateMachineTelemetry :exec
UPDATE machine_status
SET system             = $2,
    mining             = $3,
    system_observed_at = $4,
    mining_observed_at = $4,
    last_heartbeat_at  = $5,
    last_online_at     = $5,
    updated_at         = $5
WHERE machine_id = $1;

-- name: UpdateMachineLastEventSeq :exec
UPDATE machine_status
SET last_event_seq = GREATEST(last_event_seq, $2),
    updated_at     = $3
WHERE machine_id = $1;

-- Structured machine events & raw metrics
-- name: InsertMachineEvent :exec
INSERT INTO machine_events (id, machine_id, seq, at, level, source, code, instance, params)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (id) DO NOTHING;

-- name: ListMachineEvents :many
SELECT id, machine_id, seq, at, level, source, code, instance, params
FROM machine_events
WHERE machine_id = $1
ORDER BY at DESC
LIMIT $2;

-- name: InsertMetric :exec
INSERT INTO metrics (machine_id, kind, observed_at, data)
VALUES ($1, $2, $3, $4);

-- name: BatchUpdateMachineTelemetry :exec
UPDATE machine_status AS ms
SET system             = v.system,
    mining             = v.mining,
    system_observed_at = v.observed_at,
    mining_observed_at = v.observed_at,
    last_heartbeat_at  = v.heartbeat_at,
    last_online_at     = v.heartbeat_at,
    updated_at         = v.heartbeat_at
FROM unnest(
    @machine_ids::uuid[],
    @systems::jsonb[],
    @minings::jsonb[],
    @observed_ats::timestamptz[],
    @heartbeat_ats::timestamptz[]
) AS v(machine_id, system, mining, observed_at, heartbeat_at)
WHERE ms.machine_id = v.machine_id;

-- name: InsertMetricsBatch :exec
INSERT INTO metrics (machine_id, kind, observed_at, data)
SELECT unnest(@machine_ids::uuid[]),
       unnest(@kinds::text[]),
       unnest(@observed_ats::timestamptz[]),
       unnest(@datas::jsonb[]);
