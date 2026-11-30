-- idx_usage_logs_created_id from migration 258 is a covering superset of the
-- older single-column index. Drop the old index only after the replacement has
-- been successfully applied.
DROP INDEX CONCURRENTLY IF EXISTS idx_usage_logs_created_at;
