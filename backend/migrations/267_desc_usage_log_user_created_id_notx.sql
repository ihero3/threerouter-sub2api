-- Supports newest-first usage-log pages filtered by user_id without a sort.
-- Keep the existing generated index name so repeated startup cannot recreate
-- the old ASC definition alongside this one.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_user_created_id_desc
    ON usage_logs (user_id, created_at DESC, id DESC);
