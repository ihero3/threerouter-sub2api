-- Supports newest-first usage-log pages filtered by api_key_id without a sort.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_api_key_created_id_desc
    ON usage_logs (api_key_id, created_at DESC, id DESC);
