-- Supports newest-first usage-log pages filtered by account_id without a sort.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_account_created_id_desc
    ON usage_logs (account_id, created_at DESC, id DESC);
