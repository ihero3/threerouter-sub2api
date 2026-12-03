-- Match the model expression used by the ops error-list filter and default sort.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_ops_error_logs_requested_model_created
    ON ops_error_logs ((COALESCE(NULLIF(BTRIM(requested_model), ''), model)), created_at DESC);
