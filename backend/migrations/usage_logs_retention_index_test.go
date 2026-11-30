package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageLogsRetentionIndexMigration(t *testing.T) {
	content, err := FS.ReadFile("257_add_usage_logs_retention_index_notx.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_retention_expires")
	require.Contains(t, sql, "ON usage_logs (retention_expires_at, id)")
	require.Contains(t, sql, "WHERE retention_expires_at IS NOT NULL")
}
