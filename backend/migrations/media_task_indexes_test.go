package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaTaskIndexesMigration(t *testing.T) {
	content, err := FS.ReadFile("260_optimize_media_task_indexes_notx.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(string(content)), " ")
	for _, index := range []string{
		"idx_media_tasks_created_id",
		"idx_media_tasks_status_created_id",
		"idx_video_tasks_created_id",
		"idx_video_tasks_status_created_id",
	} {
		require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+index)
	}
}

func TestRestoreMediaTaskMediaKindIndexMigration(t *testing.T) {
	content, err := FS.ReadFile("263_restore_media_tasks_media_kind_index_notx.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_media_tasks_media_kind_status_created_id")
	require.Contains(t, sql, "ON media_tasks (media_kind, status, created_at, id)")
}
