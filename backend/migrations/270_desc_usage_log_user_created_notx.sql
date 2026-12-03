-- Accelerates per-user MAX(created_at) used by the admin newest-usage sort and
-- the latest-usage lateral lookup.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_user_created_desc
    ON usage_logs (user_id, created_at DESC);
