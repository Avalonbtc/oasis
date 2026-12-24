-- Oasis (绿洲) HiveOS Core Schema: Multi-Farms, Overclock Templates, AutoFan & Schedules

CREATE TABLE IF NOT EXISTS farms (
    id                    uuid PRIMARY KEY,
    name                  text NOT NULL UNIQUE,
    farm_hash             text NOT NULL UNIQUE,
    timezone              text NOT NULL DEFAULT 'Asia/Shanghai',
    electricity_price_kwh double precision NOT NULL DEFAULT 0.56,
    currency              text NOT NULL DEFAULT 'CNY',
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);

INSERT INTO farms (id, name, farm_hash, timezone, electricity_price_kwh, currency)
VALUES (
    '00000000-0000-0000-0000-000000000001',
    '默认矿场',
    encode(sha256(convert_to('oasis-default-farm:' || gen_random_uuid()::text, 'UTF8')), 'hex'),
    'Asia/Shanghai',
    0.56,
    'CNY'
)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS oc_templates (
    id          uuid PRIMARY KEY,
    farm_id     uuid NOT NULL REFERENCES farms(id) ON DELETE CASCADE,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    config      jsonb NOT NULL DEFAULT '{}',
    version     int  NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (farm_id, name)
);
CREATE INDEX IF NOT EXISTS oc_templates_farm_idx ON oc_templates(farm_id);

ALTER TABLE machines
    ADD COLUMN IF NOT EXISTS farm_id uuid REFERENCES farms(id) ON DELETE SET NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    ADD COLUMN IF NOT EXISTS oc_template_id uuid REFERENCES oc_templates(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS oc_profile jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS autofan jsonb NOT NULL DEFAULT '{}';

UPDATE machines
SET farm_id = '00000000-0000-0000-0000-000000000001'
WHERE farm_id IS NULL;

CREATE INDEX IF NOT EXISTS machines_farm_idx
    ON machines(farm_id) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS schedules (
    id                 uuid PRIMARY KEY,
    farm_id            uuid NOT NULL REFERENCES farms(id) ON DELETE CASCADE,
    name               text NOT NULL,
    enabled            boolean NOT NULL DEFAULT true,
    cron_expr          text NOT NULL,
    action_kind        text NOT NULL CHECK (action_kind IN ('apply','oc','miner','power','command')),
    action             jsonb NOT NULL DEFAULT '{}',
    target_machine_ids uuid[] NOT NULL DEFAULT '{}',
    last_run_at        timestamptz,
    last_job_id        uuid,
    last_status        text,
    last_error         text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS schedules_farm_idx ON schedules(farm_id);
CREATE INDEX IF NOT EXISTS schedules_enabled_idx ON schedules(enabled) WHERE enabled;
