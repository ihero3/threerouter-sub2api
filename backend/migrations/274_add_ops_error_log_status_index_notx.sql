-- Match the displayed status expression used by ops filters and latest-first sorting.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ops_error_logs_status_refined_created
    ON ops_error_logs ((COALESCE(upstream_status_code, status_code, 0)), created_at DESC);
