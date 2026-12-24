-- Seed a locked, unloginable system actor user for automated control-plane jobs
-- (cron schedules, 3-tier BMC out-of-band self-healer) that enqueue jobs with uuid.Nil.
INSERT INTO users (id, username, password_hash)
VALUES ('00000000-0000-0000-0000-000000000000', '__oasis_system__', '!locked-system-actor!')
ON CONFLICT (id) DO NOTHING;
