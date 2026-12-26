package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

// TestDeductUsageBillingBalance_OverdraftSQLCastsMaxOverdraft 锁死透支扣费 SQL 的参数类型。
//
// lib/pq 以「未知类型」发送 float64 参数；原 SQL 写成 `GREATEST(locked.balance - $1, -$3)`，
// Postgres 无法推断一元负号操作数类型，会报：
//
//	pq: operator is not unique: - unknown
//
// 2026-12-26 线上实测（余额 3.975 < 单条视频 5）触发：applyUsageBilling 失败 →
// 预扣保留 + usage_logs.actual_cost 写成 0，成功视频实际未扣费。SQL 必须显式 ::numeric。
// 若有人把 cast 改回 `-$3`，这里的查询正则不匹配会让测试立刻变红。
func TestDeductUsageBillingBalance_OverdraftSQLCastsMaxOverdraft(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	mock.ExpectQuery(`(?s)UPDATE users\s+SET balance = balance - \$1,\s+updated_at = NOW\(\)\s+WHERE id = \$2 AND deleted_at IS NULL AND balance >= \$1\s+RETURNING balance`).
		WithArgs(5.0, int64(384)).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(`(?s)WITH locked AS MATERIALIZED \(\s+SELECT balance FROM users WHERE id = \$2 AND deleted_at IS NULL FOR UPDATE\s+\)\s+UPDATE users AS u\s+SET balance = GREATEST\(locked\.balance - \$1, \(\$3::numeric\) \* -1\),\s+updated_at = NOW\(\)\s+FROM locked\s+WHERE u\.id = locked\.id AND u\.deleted_at IS NULL\s+RETURNING u\.balance, GREATEST\(\$1 - \(locked\.balance - u\.balance\), 0\) AS write_off`).
		WithArgs(5.0, int64(384), 1.0).
		WillReturnRows(sqlmock.NewRows([]string{"balance", "write_off"}).AddRow(-1.0, 0.025))
	mock.ExpectCommit()

	newBalance, sufficient, writeOff, err := deductUsageBillingBalance(ctx, tx, 384, 5.0, 1.0)
	require.NoError(t, err)
	require.False(t, sufficient)
	require.InDelta(t, -1.0, newBalance, 1e-6)
	require.InDelta(t, 0.025, writeOff, 1e-6)
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}
