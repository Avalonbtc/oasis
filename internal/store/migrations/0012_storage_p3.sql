-- P3 Storage Tuning:
-- 1. Best-effort LZ4 TOAST compression on high-volume JSONB telemetry columns.
--    Wrapped in an exception handler so PostgreSQL builds without lz4 still migrate cleanly.
-- 2. Aggressive autovacuum and fillfactor=85 on metric_minutes and metric_hours to reduce bloat.

DO $$
BEGIN
    ALTER TABLE metrics ALTER COLUMN data SET COMPRESSION lz4;
    ALTER TABLE metric_minutes ALTER COLUMN data SET COMPRESSION lz4;
    ALTER TABLE metric_hours ALTER COLUMN data SET COMPRESSION lz4;
    ALTER TABLE machine_status ALTER COLUMN hardware SET COMPRESSION lz4;
    ALTER TABLE machine_status ALTER COLUMN system SET COMPRESSION lz4;
    ALTER TABLE machine_status ALTER COLUMN mining SET COMPRESSION lz4;
    ALTER TABLE machine_status ALTER COLUMN power SET COMPRESSION lz4;
    ALTER TABLE machine_status ALTER COLUMN sensors SET COMPRESSION lz4;
EXCEPTION WHEN OTHERS THEN
    NULL;
END $$;

ALTER TABLE metric_minutes SET (
    fillfactor = 85,
    autovacuum_vacuum_scale_factor = 0.05,
    autovacuum_analyze_scale_factor = 0.05
);

ALTER TABLE metric_hours SET (
    fillfactor = 85,
    autovacuum_vacuum_scale_factor = 0.05,
    autovacuum_analyze_scale_factor = 0.05
);
