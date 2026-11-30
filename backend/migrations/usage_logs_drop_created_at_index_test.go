package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageLogsDropCreatedAtIndexMigration(t *testing.T) {
	content, err := FS.ReadFile("259_drop_usage_logs_created_at_index_notx.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "DROP INDEX CONCURRENTLY IF EXISTS idx_usage_logs_created_at")
}
