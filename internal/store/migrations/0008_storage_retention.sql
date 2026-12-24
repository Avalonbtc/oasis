-- Compact storage retention: keep only 5 daily metric partitions (today-1 .. today+3),
-- drop expired metrics_YYYYMMDD partitions automatically, and prune old event/audit/alert logs.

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
    -- Create only a small rolling window of daily partitions.
    FOR d IN SELECT generate_series(base_day - 1, base_day + 3, interval '1 day')::date LOOP
        tab := 'metrics_' || to_char(d, 'YYYYMMDD');
        lo  := (d::timestamp) AT TIME ZONE 'UTC';
        hi  := ((d + 1)::timestamp) AT TIME ZONE 'UTC';
        IF to_regclass(tab) IS NULL THEN
            EXECUTE format(
                'CREATE TABLE IF NOT EXISTS %I PARTITION OF metrics FOR VALUES FROM (%L) TO (%L)',
                tab, lo, hi
            );
        END IF;
    END LOOP;

    -- Drop stale daily metric partitions older than 2 days (minute rollups cover >24h history).
    FOR part IN
        SELECT c.relname
        FROM pg_inherits i
        JOIN pg_class c ON c.oid = i.inhrelid
        JOIN pg_class p ON p.oid = i.inhparent
        WHERE p.relname = 'metrics' AND c.relname ~ '^metrics_[0-9]{8}$'
    LOOP
        part_dt := to_date(substring(part.relname FROM 9 FOR 8), 'YYYYMMDD');
        IF part_dt < base_day - 2 THEN
            EXECUTE format('DROP TABLE IF EXISTS %I', part.relname);
        END IF;
    END LOOP;

    -- Cap operational log tables to 30 days.
    DELETE FROM machine_events WHERE at < now() - interval '30 days';
    DELETE FROM audit_events WHERE created_at < now() - interval '30 days';
    DELETE FROM alert_deliveries WHERE created_at < now() - interval '30 days';
END $$;

SELECT create_metric_partitions_utc();
