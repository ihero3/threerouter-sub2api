-- Cleanup task lists use ID order; pending workers use either FIFO pending rows
-- or stale running rows. Replace the redundant created-at indexes.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_cleanup_tasks_created_id
    ON usage_cleanup_tasks (created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_cleanup_tasks_status_created_id
    ON usage_cleanup_tasks (status, created_at, id);

DROP INDEX CONCURRENTLY IF EXISTS idx_usage_cleanup_tasks_created_at;
DROP INDEX CONCURRENTLY IF EXISTS idx_usage_cleanup_tasks_status_created_at;
