package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDescendingUsageIndexMigrations(t *testing.T) {
	cases := []struct {
		file  string
		index string
		on    string
	}{
		{"267_desc_usage_log_user_created_id_notx.sql", "idx_usage_logs_user_created_id_desc", "ON usage_logs (user_id, created_at DESC, id DESC)"},
		{"268_desc_usage_log_api_key_created_id_notx.sql", "idx_usage_logs_api_key_created_id_desc", "ON usage_logs (api_key_id, created_at DESC, id DESC)"},
		{"269_desc_usage_log_account_created_id_notx.sql", "idx_usage_logs_account_created_id_desc", "ON usage_logs (account_id, created_at DESC, id DESC)"},
		{"270_desc_usage_log_user_created_notx.sql", "idx_usage_logs_user_created_desc", "ON usage_logs (user_id, created_at DESC)"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			content, err := FS.ReadFile(tc.file)
			require.NoError(t, err)
			sql := strings.Join(strings.Fields(string(content)), " ")
			require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+tc.index)
			require.Contains(t, sql, tc.on)
			require.NotContains(t, sql, "DROP INDEX")
		})
	}
}

func TestDescendingUsageIndexesAreRegisteredForInvalidIndexCleanup(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "internal", "repository", "migrations_runner.go"))
	require.NoError(t, err)
	runner := string(content)
	for _, want := range []string{
		"usageLogUserCreatedIndexMigration",
		"usageLogAPIKeyCreatedIndexMigration",
		"usageLogAccountCreatedIndexMigration",
		"usageLogUserCreatedDescIndexMigration",
		"usageLogDescendingIndexes",
		"opsErrorCreatedIDIndexMigration",
		"opsErrorAPIKeyIndexMigration",
		"affiliateLedgerActionCreatedIndexMigration",
		"opsErrorListIndexes",
		"affiliateLedgerActionCreatedIndexes",
	} {
		require.Contains(t, runner, want)
	}
}

func TestSearchMigrationsRegisterInvalidIndexCleanup(t *testing.T) {
	for _, tc := range []struct {
		file  string
		index string
		on    string
	}{
		{"272_add_usage_log_ip_created_notx.sql", "idx_usage_logs_ip_created", "ON usage_logs (ip_address, created_at DESC)"},
		{"273_add_ops_error_log_search_indexes_notx.sql", "idx_ops_error_logs_requested_model_created", "ON ops_error_logs ((COALESCE(NULLIF(BTRIM(requested_model), ''), model)), created_at DESC)"},
		{"274_add_ops_error_log_status_index_notx.sql", "idx_ops_error_logs_status_refined_created", "ON ops_error_logs ((COALESCE(upstream_status_code, status_code, 0)), created_at DESC)"},
		{"275_add_ops_error_log_created_id_index_notx.sql", "idx_ops_error_logs_created_id", "ON ops_error_logs (created_at DESC, id DESC)"},
		{"276_add_ops_error_log_api_key_index_notx.sql", "idx_ops_error_logs_api_key_created_id", "ON ops_error_logs (api_key_id, created_at DESC, id DESC)"},
		{"277_add_affiliate_ledger_action_created_index_notx.sql", "idx_user_affiliate_ledger_action_created_id", "ON user_affiliate_ledger (action, created_at DESC, id DESC)"},
	} {
		t.Run(tc.index, func(t *testing.T) {
			content, err := FS.ReadFile(tc.file)
			require.NoError(t, err)
			sql := strings.Join(strings.Fields(string(content)), " ")
			require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+tc.index)
			require.Contains(t, sql, tc.on)
		})
	}
}
