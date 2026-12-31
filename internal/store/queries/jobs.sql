-- Jobs
-- name: CreateJob :one
INSERT INTO jobs (id, actor_id, actor_name, kind, action, request_hash, idempotency_key, status, concurrency, canary, cancel_requested, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, false, $11)
RETURNING id, actor_id, actor_name, kind, action, request_hash, idempotency_key, status, concurrency, canary, cancel_requested, created_at, finished_at;

-- name: GetJobByID :one
SELECT id, actor_id, actor_name, kind, action, request_hash, idempotency_key, status, concurrency, canary, cancel_requested, created_at, finished_at
FROM jobs
WHERE id = $1;

-- name: GetJobByIdempotencyKey :one
SELECT id, actor_id, actor_name, kind, action, request_hash, idempotency_key, status, concurrency, canary, cancel_requested, created_at, finished_at
FROM jobs
WHERE actor_id = $1 AND idempotency_key = $2;

-- name: ListJobs :many
SELECT id, actor_id, actor_name, kind, action, request_hash, idempotency_key, status, concurrency, canary, cancel_requested, created_at, finished_at
FROM jobs
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: RequestCancelJob :one
UPDATE jobs
SET cancel_requested = true
WHERE id = $1 AND status IN ('queued', 'running')
RETURNING id, actor_id, actor_name, kind, action, request_hash, idempotency_key, status, concurrency, canary, cancel_requested, created_at, finished_at;

-- name: UpdateJobStatus :exec
UPDATE jobs
SET status = $2,
    finished_at = $3
WHERE id = $1;

-- Batch UNNEST inserts
-- name: InsertJobTargetsBatch :exec
INSERT INTO job_targets (id, job_id, machine_id, machine_name, ordinal, operation_id, status)
SELECT unnest(@ids::uuid[]), @job_id::uuid, unnest(@machine_ids::uuid[]),
       unnest(@machine_names::text[]), unnest(@ordinals::int[]),
       unnest(@operation_ids::uuid[]), unnest(@statuses::text[]);

-- name: InsertDeploymentVersionsBatch :exec
INSERT INTO deployment_versions (id, job_id, machine_id, sheet_id, snapshot)
SELECT unnest(@ids::uuid[]), @job_id::uuid, unnest(@machine_ids::uuid[]),
       unnest(@sheet_ids::uuid[]), unnest(@snapshots::jsonb[]);

-- Job targets & lock-free scheduling (FOR UPDATE SKIP LOCKED + machine_locks)
-- name: ListJobTargetsByJob :many
SELECT id, job_id, machine_id, machine_name, ordinal, operation_id, status,
       lease_id, lease_until, output, output_truncated, result, error, started_at, finished_at
FROM job_targets
WHERE job_id = $1
ORDER BY ordinal ASC, id ASC;

-- name: GetJobTargetByID :one
SELECT id, job_id, machine_id, machine_name, ordinal, operation_id, status,
       lease_id, lease_until, output, output_truncated, result, error, started_at, finished_at
FROM job_targets
WHERE id = $1;

-- name: ClaimNextQueuedTarget :one
SELECT jt.id, jt.job_id, jt.machine_id, jt.machine_name, jt.ordinal, jt.operation_id, jt.status
FROM job_targets jt
JOIN jobs j ON j.id = jt.job_id
WHERE jt.status = 'queued'
  AND NOT EXISTS (SELECT 1 FROM machine_locks ml WHERE ml.machine_id = jt.machine_id)
  AND (
    SELECT count(*) FROM job_targets r
    WHERE r.job_id = jt.job_id AND r.status IN ('running', 'reconciling')
  ) < j.concurrency
ORDER BY jt.ordinal ASC, jt.id ASC
FOR UPDATE OF jt SKIP LOCKED
LIMIT 1;

-- name: AcquireMachineLock :execrows
INSERT INTO machine_locks (machine_id, target_id, acquired_at)
VALUES ($1, $2, $3)
ON CONFLICT (machine_id) DO NOTHING;

-- name: ReleaseMachineLock :exec
DELETE FROM machine_locks WHERE machine_id = $1 AND target_id = $2;

-- name: ReleaseMachineLockByTarget :exec
DELETE FROM machine_locks WHERE target_id = $1;

-- name: ReleaseOrphanMachineLocks :execrows
DELETE FROM machine_locks ml
WHERE NOT EXISTS (
    SELECT 1 FROM job_targets jt
    WHERE jt.id = ml.target_id AND jt.status IN ('queued', 'running', 'reconciling', 'unknown')
);

-- name: MarkTargetRunning :execrows
UPDATE job_targets
SET status = 'running',
    lease_id = $2,
    lease_until = $3,
    started_at = COALESCE(started_at, $4)
WHERE id = $1 AND status = 'queued';

-- name: RenewTargetLease :execrows
UPDATE job_targets
SET lease_until = $3
WHERE id = $1 AND lease_id = $2 AND status = 'running';

-- name: FinishJobTarget :exec
UPDATE job_targets
SET status = $2,
    lease_id = NULL,
    lease_until = NULL,
    output = $3,
    output_truncated = $4,
    result = $5,
    error = $6,
    finished_at = $7
WHERE id = $1
  AND status NOT IN ('succeeded', 'failed', 'cancelled');

-- name: ExpireStaleLeases :many
UPDATE job_targets
SET status = 'reconciling',
    lease_id = NULL,
    lease_until = NULL
WHERE status = 'running' AND lease_until < $1
RETURNING id, job_id, machine_id, operation_id;

-- name: UnblockCanaryTargets :execrows
UPDATE job_targets
SET status = 'queued'
WHERE job_id = $1 AND status = 'blocked';

-- name: CancelPendingTargets :exec
UPDATE job_targets
SET status = 'cancelled',
    finished_at = $2
WHERE job_id = $1 AND status IN ('queued', 'blocked');

-- name: ListJobTargetsByMachine :many
SELECT jt.id, jt.job_id, jt.machine_id, jt.machine_name, jt.ordinal, jt.operation_id, jt.status,
       jt.output, jt.output_truncated, jt.result, jt.error, jt.started_at, jt.finished_at,
       j.kind, j.action, j.actor_name, j.created_at, j.cancel_requested
FROM job_targets jt
JOIN jobs j ON j.id = jt.job_id
WHERE jt.machine_id = $1
ORDER BY COALESCE(jt.finished_at, jt.started_at, j.created_at) DESC
LIMIT $2;
