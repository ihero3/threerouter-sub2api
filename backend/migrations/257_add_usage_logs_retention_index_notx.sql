-- Bound the periodic retention cleanup to rows that have an expiry.
-- The partial predicate avoids indexing the common NULL case.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_retention_expires
    ON usage_logs (retention_expires_at, id)
    WHERE retention_expires_at IS NOT NULL;
