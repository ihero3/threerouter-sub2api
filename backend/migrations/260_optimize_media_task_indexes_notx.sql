-- Support newest-first task lists and the worker's oldest-processing scan.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_media_tasks_created_id
    ON media_tasks (created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_media_tasks_status_created_id
    ON media_tasks (status, created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_media_tasks_user_created_id
    ON media_tasks (user_id, created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_video_tasks_created_id
    ON video_tasks (created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_video_tasks_status_created_id
    ON video_tasks (status, created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_video_tasks_user_created_id
    ON video_tasks (user_id, created_at, id);

-- The new user/status indexes have the old indexes as prefixes.
DROP INDEX CONCURRENTLY IF EXISTS idx_media_tasks_status_created;
DROP INDEX CONCURRENTLY IF EXISTS idx_media_tasks_user_created;
DROP INDEX CONCURRENTLY IF EXISTS idx_video_tasks_status_created;
DROP INDEX CONCURRENTLY IF EXISTS idx_video_tasks_user_created;
