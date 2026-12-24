CREATE INDEX IF NOT EXISTS idx_metric_minutes_observed_at ON metric_minutes (observed_at);
CREATE INDEX IF NOT EXISTS idx_alert_deliveries_user_created ON alert_deliveries (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user_active ON api_tokens (user_id) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_lower ON users (lower(username));
DELETE FROM alert_rules a USING alert_rules b WHERE a.user_id = b.user_id AND a.id < b.id;
CREATE UNIQUE INDEX IF NOT EXISTS idx_alert_rules_user_id ON alert_rules (user_id);
