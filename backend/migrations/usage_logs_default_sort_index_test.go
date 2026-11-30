package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageLogsDefaultSortIndexMigration(t *testing.T) {
	content, err := FS.ReadFile("258_optimize_usage_logs_default_sort_notx.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_created_id")
	require.Contains(t, sql, "ON usage_logs (created_at, id)")
	require.NotContains(t, sql, "DROP INDEX", "each concurrent migration keeps one DDL statement")
}
