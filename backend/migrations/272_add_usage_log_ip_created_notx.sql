-- Accelerates the admin IP -> users lookup. The existing ip_address-only index
-- still needs a heap visit for every historical row before grouping by user.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_ip_created
    ON usage_logs (ip_address, created_at DESC);
