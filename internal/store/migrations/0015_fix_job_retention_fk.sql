-- Fix job retention FK violation inside create_metric_partitions_utc():
-- deployment_versions.job_id references jobs(id), so deleting old jobs that still
-- have deployment_versions raised SQLSTATE 23503 and rolled back daily partition
-- creation and retention pruning for all tables.

CREATE OR REPLACE FUNCTION create_metric_partitions_utc() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    base_day date := (now() AT TIME ZONE 'UTC')::date;
    d        date;
    tab      text;
    lo       timestamptz;
    hi       timestamptz;
    part     record;
    part_dt  date;
BEGIN
    -- Create only a small rolling window of daily partitions in current_schema().
    FOR d IN SELECT generate_series(base_day - 1, base_day + 3, interval '1 day')::date LOOP
        tab := 'metrics_' || to_char(d, 'YYYYMMDD');
        lo  := (d::timestamp) AT TIME ZONE 'UTC';
        hi  := ((d + 1)::timestamp) AT TIME ZONE 'UTC';
        IF to_regclass(format('%I.%I', current_schema(), tab)) IS NULL THEN
            EXECUTE format(
                'CREATE TABLE IF NOT EXISTS %I.%I PARTITION OF %I.metrics FOR VALUES FROM (%L) TO (%L)',
                current_schema(), tab, current_schema(), lo, hi
            );
        END IF;
    END LOOP;

    -- Ensure the catch-all default partition exists in current_schema().
    IF to_regclass(format('%I.metrics_default', current_schema())) IS NULL THEN
        EXECUTE format(
            'CREATE TABLE IF NOT EXISTS %I.metrics_default PARTITION OF %I.metrics DEFAULT',
            current_schema(), current_schema()
        );
    END IF;

    -- Drop stale daily metric partitions older than 2 days (never touches metrics_default).
    FOR part IN
        SELECT c.relname
        FROM pg_inherits i
        JOIN pg_class c ON c.oid = i.inhrelid
        JOIN pg_class p ON p.oid = i.inhparent
        JOIN pg_namespace n ON n.oid = p.relnamespace
        WHERE n.nspname = current_schema()
          AND p.relname = 'metrics'
          AND c.relname ~ '^metrics_[0-9]{8}$'
    LOOP
        part_dt := to_date(substring(part.relname FROM 9 FOR 8), 'YYYYMMDD');
        IF part_dt < base_day - 2 THEN
            EXECUTE format('DROP TABLE IF EXISTS %I.%I', current_schema(), part.relname);
        END IF;
    END LOOP;

    -- Cap operational and rollup tables so disk usage stays bounded indefinitely.
    DELETE FROM machine_events WHERE at < now() - interval '30 days';
    DELETE FROM audit_events WHERE created_at < now() - interval '30 days';
    DELETE FROM alert_deliveries WHERE created_at < now() - interval '30 days';
    DELETE FROM metric_blocks WHERE bucket_hour < now() - interval '30 days';
    DELETE FROM metric_hours WHERE observed_at < now() - interval '90 days';
    DELETE FROM jobs j
    WHERE j.finished_at IS NOT NULL
      AND j.finished_at < now() - interval '90 days'
      AND NOT EXISTS (SELECT 1 FROM deployment_versions dv WHERE dv.job_id = j.id);
    DELETE FROM device_sessions WHERE (revoked_at IS NOT NULL AND revoked_at < now() - interval '30 days') OR expires_at < now() - interval '30 days';
    DELETE FROM message_dismissals WHERE dismissed_at < now() - interval '30 days';
END $$;
