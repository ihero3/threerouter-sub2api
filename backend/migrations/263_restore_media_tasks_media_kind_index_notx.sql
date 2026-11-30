-- Migration 260 replaced (media_kind, status, created_at) with
-- (status, created_at, id), dropping media_kind as a leading column. The admin
-- task list filters by media_kind alone ("Kind" filter), which would otherwise
-- fall back to a sequential scan. Restore a media_kind-leading covering index
-- that also supports the (created_at DESC, id DESC) ordering.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_media_tasks_media_kind_status_created_id
    ON media_tasks (media_kind, status, created_at, id);
