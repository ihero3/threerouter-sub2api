//go:build localpgverify

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func openLocalVerifyDB(t *testing.T, env string) *sql.DB {
	t.Helper()
	dsn := os.Getenv(env)
	require.NotEmpty(t, dsn)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	require.NoError(t, db.PingContext(ctx))
	require.NoError(t, ApplyMigrations(ctx, db))
	require.NoError(t, ApplyMigrations(ctx, db))
	_, err = db.ExecContext(ctx, `
INSERT INTO users (id,email,password_hash) SELECT g,'load_'||g||'@example.com','x' FROM generate_series(1,200) g ON CONFLICT DO NOTHING;
INSERT INTO accounts (id,name,platform,type) SELECT g,'load_'||g,'openai','apikey' FROM generate_series(1,100) g ON CONFLICT DO NOTHING;
INSERT INTO groups (id,name) SELECT g,'load_'||g FROM generate_series(1,20) g ON CONFLICT DO NOTHING;
INSERT INTO api_keys (id,user_id,key,name) SELECT g,(g%200)+1,'sk_load_'||g,'load_'||g FROM generate_series(1,500) g ON CONFLICT DO NOTHING;
`)
	require.NoError(t, err)
	return db
}

func explainPlan(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN (ANALYZE, BUFFERS) "+query, args...)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var out strings.Builder
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		out.WriteString(line)
		out.WriteByte('\n')
	}
	require.NoError(t, rows.Err())
	return out.String()
}

func runMigrationPreparation(t *testing.T, db *sql.DB, migration string) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	require.NoError(t, prepareNonTransactionalMigration(ctx, conn, migration))
}

func createInvalidIndex(t *testing.T, db *sql.DB, ddl string) {
	t.Helper()
	tx, err := db.Begin()
	require.NoError(t, err)
	var backendPID int
	require.NoError(t, tx.QueryRow("SELECT pg_backend_pid()").Scan(&backendPID))
	_, err = tx.Exec(ddl)
	require.NoError(t, err)
	var relation string
	require.NoError(t, tx.QueryRow(`SELECT COALESCE(to_regclass($1)::text, '')`, indexNameFromDDL(ddl)).Scan(&relation))
	require.NoError(t, tx.Rollback())
	t.Logf("invalid index tx backend=%d relation_in_tx=%q ddl=%s", backendPID, relation, ddl)
}

func indexValidWithFreshConnection(t *testing.T, dsn, index string) (bool, bool) {
	t.Helper()
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	var valid bool
	err = db.QueryRow(`SELECT i.indisvalid FROM pg_class c JOIN pg_index i ON i.indexrelid=c.oid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=$1`, index).Scan(&valid)
	if err == sql.ErrNoRows {
		return false, false
	}
	require.NoError(t, err)
	return valid, true
}

func migrationApplied(t *testing.T, db *sql.DB, migration string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, db.QueryRow(`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE filename=$1)`, migration).Scan(&exists))
	return exists
}

func indexNameFromDDL(ddl string) string {
	fields := strings.Fields(ddl)
	for i, field := range fields {
		if strings.EqualFold(field, "INDEX") && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

func TestLocalPostgresQueryPlansAndIndexValidity(t *testing.T) {
	db := openLocalVerifyDB(t, "SUB2API_EXPLAIN_DSN")
	for _, index := range append(append(append(append(mediaTaskIndexes, paymentOrderIndexes...), usageCleanupTaskIndexes...), mediaTaskMediaKindIndex), usageLogsRetentionIndex, usageLogsDefaultSortIndex, usageLogsCreatedIPUserIndex) {
		var valid bool
		require.NoError(t, db.QueryRow(`
SELECT i.indisvalid FROM pg_class c JOIN pg_index i ON i.indexrelid=c.oid
JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname=$1`, index).Scan(&valid), index)
		require.True(t, valid, index)
	}

	_, err := db.Exec(`
INSERT INTO usage_logs (user_id, api_key_id, account_id, request_id, model, requested_model, ip_address, created_at)
SELECT
  (g % 200) + 1,
  (g % 500) + 1,
  (g % 100) + 1,
  'req_' || g,
  'gpt-5',
  'gpt-5',
  CASE WHEN g % 10 = 0 THEN '198.51.100.' || ((g % 200) + 1)::text ELSE '203.0.113.' || ((g % 250) + 1)::text END,
  NOW() - ((g % 300) * interval '1 hour')
FROM generate_series(1, 200000) g
`)
	require.NoError(t, err)
	_, err = db.Exec(`ANALYZE usage_logs`)
	require.NoError(t, err)

	sharedPlan := explainPlan(t, db, `
WITH recent AS MATERIALIZED (
 SELECT DISTINCT user_id, ip_address FROM usage_logs
 WHERE ip_address IS NOT NULL AND ip_address <> '' AND created_at >= $1
), shared_ips AS (
 SELECT ip_address FROM recent GROUP BY ip_address HAVING COUNT(*) >= $2
)
SELECT DISTINCT r.user_id FROM recent r JOIN shared_ips s USING (ip_address)
JOIN users u ON u.id=r.user_id WHERE u.deleted_at IS NULL`, time.Now().Add(-10*24*time.Hour), 5)
	// At 10 days this fixture touches about 80% of the table, so PostgreSQL may
	// correctly prefer a one-pass sequential scan. The index must still be valid
	// and must beat the scan on a short recent window.
	shortSharedPlan := explainPlan(t, db, `
SELECT user_id, ip_address
FROM usage_logs
WHERE ip_address IS NOT NULL AND ip_address <> '' AND created_at >= $1
GROUP BY user_id, ip_address`, time.Now().Add(-2*time.Hour))
	require.Contains(t, shortSharedPlan, "Index Scan using")

	defaultPlan := explainPlan(t, db, `SELECT id FROM usage_logs ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET 0`)
	require.Contains(t, defaultPlan, "idx_usage_logs_created_id")
	userPlan := explainPlan(t, db, `SELECT id FROM usage_logs WHERE user_id=$1 ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET 0`, 1)
	require.Contains(t, userPlan, "idx_usage_logs_user_created_id")

	_, err = db.Exec(`INSERT INTO media_tasks (local_id,user_id,public_model,upstream_model,account_id,status,created_at)
SELECT 'load_'||g,(g%100)+1,'seedance','seedance',1,'processing',NOW()-((g%500)*interval '1 minute') FROM generate_series(1,100000) g`)
	require.NoError(t, err)
	_, err = db.Exec(`ANALYZE media_tasks`)
	require.NoError(t, err)
	mediaPlan := explainPlan(t, db, `SELECT id FROM media_tasks WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 20`, 1)
	require.Contains(t, mediaPlan, "idx_media_tasks_user_created_id")

	_, err = db.Exec(`INSERT INTO usage_cleanup_tasks(status,filters,created_by,created_at)
SELECT CASE WHEN g%3=0 THEN 'pending' ELSE 'succeeded' END,'{}',1,NOW()-((g%500)*interval '1 minute') FROM generate_series(1,50000) g`)
	require.NoError(t, err)
	_, err = db.Exec(`ANALYZE usage_cleanup_tasks`)
	require.NoError(t, err)
	cleanupPlan := explainPlan(t, db, `SELECT id FROM usage_cleanup_tasks ORDER BY id ASC LIMIT 20`)
	require.Contains(t, cleanupPlan, "usage_cleanup_tasks_pkey")

	t.Logf("shared plan:\n%s", sharedPlan)
	t.Logf("short shared plan:\n%s", shortSharedPlan)
	t.Logf("default plan:\n%s", defaultPlan)
	t.Logf("user plan:\n%s", userPlan)
	t.Logf("media plan:\n%s", mediaPlan)
	t.Logf("cleanup plan:\n%s", cleanupPlan)
}

func TestLocalPostgresInvalidConcurrentIndexRecovery(t *testing.T) {
	dsn := os.Getenv("SUB2API_INVALID_DSN")
	require.NotEmpty(t, dsn)
	db := openLocalVerifyDB(t, "SUB2API_INVALID_DSN")
	ctx := context.Background()

	for _, tc := range []struct {
		migration string
		index     string
		ddl       string
	}{
		{usageLogsDefaultSortIndexMigration, usageLogsDefaultSortIndex, "CREATE INDEX idx_usage_logs_created_id ON usage_logs(created_at,id)"},
		{mediaTaskIndexesMigration, "idx_media_tasks_user_created_id", "CREATE INDEX idx_media_tasks_user_created_id ON media_tasks(user_id,created_at,id)"},
		{paymentOrderIndexesMigration, "idx_payment_orders_type_paid_id", "CREATE INDEX idx_payment_orders_type_paid_id ON payment_orders(payment_type,paid_at,id)"},
		{usageCleanupTaskIndexesMigration, "idx_usage_cleanup_tasks_status_created_id", "CREATE INDEX idx_usage_cleanup_tasks_status_created_id ON usage_cleanup_tasks(status,created_at,id)"},
		{mediaTaskMediaKindIndexMigration, mediaTaskMediaKindIndex, "CREATE INDEX idx_media_tasks_media_kind_status_created_id ON media_tasks(media_kind,status,created_at,id)"},
		{userAffiliateInviterCreatedIndexMigration, userAffiliateInviterCreatedIndex, "CREATE INDEX idx_user_affiliates_inviter_created ON user_affiliates(inviter_id,created_at)"},
		{hotQueryIndexesMigration, "idx_usage_logs_group_created_id", "CREATE INDEX idx_usage_logs_group_created_id ON usage_logs(group_id,created_at,id)"},
	} {
		_, err := db.ExecContext(ctx, fmt.Sprintf("DROP INDEX IF EXISTS %s", tc.index))
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "DELETE FROM schema_migrations WHERE filename=$1", tc.migration)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "DROP INDEX IF EXISTS "+tc.index)
		require.NoError(t, err)
		_ = db.PingContext(ctx)
		createInvalidIndex(t, db, tc.ddl)
		valid, exists := indexValidWithFreshConnection(t, dsn, tc.index)
		require.False(t, migrationApplied(t, db, tc.migration), "preparation must not record migration")
		require.True(t, exists, tc.index)
		require.False(t, valid)
		require.NoError(t, ApplyMigrations(ctx, db))
		valid, exists = indexValidWithFreshConnection(t, dsn, tc.index)
		require.True(t, exists, tc.index)
		require.True(t, valid)
	}
}
