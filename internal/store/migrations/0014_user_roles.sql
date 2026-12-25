-- Add RBAC role support to users so read-only viewer accounts (e.g. App Store / TestFlight review)
-- can inspect fleet status safely without any write, control, or terminal privileges.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS role text NOT NULL DEFAULT 'admin'
    CHECK (role IN ('admin', 'viewer'));
