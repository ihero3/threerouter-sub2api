-- ops_error_logs has no index on api_key_id today; the per-key error lookups
-- (user "my errors" and admin filtering by key) degrade to a sequential scan.
-- Partial on NOT NULL to keep the index small, ordered to match latest-first listing.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ops_error_logs_api_key_created_id
    ON ops_error_logs (api_key_id, created_at DESC, id DESC)
    WHERE api_key_id IS NOT NULL;
