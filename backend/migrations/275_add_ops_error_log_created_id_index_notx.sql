-- Cover the default latest-first ordering (created_at DESC, id DESC) used by the
-- ops error list and request-details queries. The legacy idx_ops_error_logs_created_at
-- only covers created_at, forcing an extra sort on the id tiebreaker.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ops_error_logs_created_id
    ON ops_error_logs (created_at DESC, id DESC);
