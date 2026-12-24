-- Coins
-- name: CreateCoin :one
INSERT INTO coins (id, name, symbol, revision)
VALUES ($1, $2, $3, 1)
RETURNING id, name, symbol, revision;

-- name: GetCoinByID :one
SELECT id, name, symbol, revision FROM coins WHERE id = $1;

-- name: GetCoinBySymbol :one
SELECT id, name, symbol, revision FROM coins WHERE symbol = $1;

-- name: ListCoins :many
SELECT id, name, symbol, revision FROM coins ORDER BY symbol ASC;

-- name: UpdateCoin :one
UPDATE coins
SET name = $3,
    symbol = $4,
    revision = revision + 1
WHERE id = $1 AND revision = $2
RETURNING id, name, symbol, revision;

-- name: DeleteCoin :execrows
DELETE FROM coins WHERE id = $1;

-- Wallets
-- name: CreateWallet :one
INSERT INTO wallets (id, name, coin_id, address, extra, revision)
VALUES ($1, $2, $3, $4, $5, 1)
RETURNING id, name, coin_id, address, extra, revision;

-- name: GetWalletByID :one
SELECT id, name, coin_id, address, extra, revision FROM wallets WHERE id = $1;

-- name: ListWallets :many
SELECT id, name, coin_id, address, extra, revision FROM wallets ORDER BY name ASC;

-- name: UpdateWallet :one
UPDATE wallets
SET name = $3,
    coin_id = $4,
    address = $5,
    extra = $6,
    revision = revision + 1
WHERE id = $1 AND revision = $2
RETURNING id, name, coin_id, address, extra, revision;

-- name: DeleteWallet :execrows
DELETE FROM wallets WHERE id = $1;

-- Flight sheets (strict optimistic locking, never upserts/resurrects deleted rows)
-- name: CreateFlightSheet :one
INSERT INTO flight_sheets (id, name, version, updated_at)
VALUES ($1, $2, 1, $3)
RETURNING id, name, version, updated_at;

-- name: GetFlightSheetByID :one
SELECT id, name, version, updated_at FROM flight_sheets WHERE id = $1;

-- name: ListFlightSheets :many
SELECT id, name, version, updated_at FROM flight_sheets ORDER BY name ASC;

-- name: UpdateFlightSheet :one
UPDATE flight_sheets
SET name = $3,
    version = version + 1,
    updated_at = $4
WHERE id = $1 AND version = $2
RETURNING id, name, version, updated_at;

-- name: DeleteFlightSheet :execrows
DELETE FROM flight_sheets WHERE id = $1;

-- Flight tasks
-- name: DeleteFlightTasksBySheet :exec
DELETE FROM flight_tasks WHERE sheet_id = $1;

-- name: InsertFlightTask :exec
INSERT INTO flight_tasks (sheet_id, instance, ordinal, wallet_id, miner, pool_urls, config)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListFlightTasksBySheet :many
SELECT sheet_id, instance, ordinal, wallet_id, miner, pool_urls, config
FROM flight_tasks
WHERE sheet_id = $1
ORDER BY ordinal ASC, instance ASC;

-- name: ListAllFlightTasks :many
SELECT sheet_id, instance, ordinal, wallet_id, miner, pool_urls, config
FROM flight_tasks
ORDER BY sheet_id ASC, ordinal ASC, instance ASC;

-- name: ListMachineIDsBoundToSheet :many
SELECT DISTINCT m.id
FROM machines m
WHERE m.deleted_at IS NULL
  AND (
      SELECT dv.sheet_id
      FROM deployment_versions dv
      WHERE dv.machine_id = m.id
      ORDER BY dv.created_at DESC
      LIMIT 1
  ) = $1;
