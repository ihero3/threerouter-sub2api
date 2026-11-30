-- Default usage-log lists order by (created_at DESC, id DESC). Build the
-- covering index before dropping the redundant single-column index. Keeping
-- this in a new migration avoids changing the checksum of migration 256 on
-- installations where it has already been applied.
--
-- The runner removes an INVALID concurrent index before retrying this file, so
-- a failed build cannot be mistaken for a completed index.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_created_id
    ON usage_logs (created_at, id);
