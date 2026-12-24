-- Farms CRUD
-- name: ListFarms :many
SELECT id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at
FROM farms
ORDER BY created_at ASC, name ASC;

-- name: GetFarmByID :one
SELECT id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at
FROM farms
WHERE id = $1;

-- name: GetFarmByHash :one
SELECT id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at
FROM farms
WHERE farm_hash = $1;

-- name: CreateFarm :one
INSERT INTO farms (id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
RETURNING id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at;

-- name: UpdateFarm :one
UPDATE farms
SET name                  = $2,
    timezone              = $3,
    electricity_price_kwh = $4,
    currency              = $5,
    updated_at            = $6
WHERE id = $1
RETURNING id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at;

-- name: RotateFarmHash :one
UPDATE farms
SET farm_hash  = $2,
    updated_at = $3
WHERE id = $1
RETURNING id, name, farm_hash, timezone, electricity_price_kwh, currency, created_at, updated_at;

-- name: DeleteFarm :execrows
DELETE FROM farms
WHERE id = $1;

-- OC Templates CRUD
-- name: ListOCTemplates :many
SELECT id, farm_id, name, description, config, version, created_at, updated_at
FROM oc_templates
WHERE (sqlc.narg('farm_id')::uuid IS NULL OR farm_id = sqlc.narg('farm_id')::uuid)
ORDER BY name ASC;

-- name: GetOCTemplateByID :one
SELECT id, farm_id, name, description, config, version, created_at, updated_at
FROM oc_templates
WHERE id = $1;

-- name: CreateOCTemplate :one
INSERT INTO oc_templates (id, farm_id, name, description, config, version, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, 1, $6, $6)
RETURNING id, farm_id, name, description, config, version, created_at, updated_at;

-- name: UpdateOCTemplate :one
UPDATE oc_templates
SET name        = $3,
    description = $4,
    config      = $5,
    version     = version + 1,
    updated_at  = $6
WHERE id = $1 AND version = $2
RETURNING id, farm_id, name, description, config, version, created_at, updated_at;

-- name: DeleteOCTemplate :execrows
DELETE FROM oc_templates
WHERE id = $1;

-- Schedules CRUD
-- name: ListSchedules :many
SELECT id, farm_id, name, enabled, cron_expr, action_kind, action, target_machine_ids,
       last_run_at, last_job_id, last_status, last_error, created_at, updated_at
FROM schedules
WHERE (sqlc.narg('farm_id')::uuid IS NULL OR farm_id = sqlc.narg('farm_id')::uuid)
ORDER BY created_at DESC;

-- name: ListEnabledSchedules :many
SELECT id, farm_id, name, enabled, cron_expr, action_kind, action, target_machine_ids,
       last_run_at, last_job_id, last_status, last_error, created_at, updated_at
FROM schedules
WHERE enabled = true
ORDER BY created_at ASC;

-- name: GetScheduleByID :one
SELECT id, farm_id, name, enabled, cron_expr, action_kind, action, target_machine_ids,
       last_run_at, last_job_id, last_status, last_error, created_at, updated_at
FROM schedules
WHERE id = $1;

-- name: CreateSchedule :one
INSERT INTO schedules (
    id, farm_id, name, enabled, cron_expr, action_kind, action, target_machine_ids, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
RETURNING id, farm_id, name, enabled, cron_expr, action_kind, action, target_machine_ids,
          last_run_at, last_job_id, last_status, last_error, created_at, updated_at;

-- name: UpdateSchedule :one
UPDATE schedules
SET name               = $2,
    enabled            = $3,
    cron_expr          = $4,
    action_kind        = $5,
    action             = $6,
    target_machine_ids = $7,
    updated_at         = $8
WHERE id = $1
RETURNING id, farm_id, name, enabled, cron_expr, action_kind, action, target_machine_ids,
          last_run_at, last_job_id, last_status, last_error, created_at, updated_at;

-- name: RecordScheduleRun :exec
UPDATE schedules
SET last_run_at = $2,
    last_job_id = $3,
    last_status = $4,
    last_error  = $5,
    updated_at  = $2
WHERE id = $1;

-- name: DeleteSchedule :execrows
DELETE FROM schedules
WHERE id = $1;
