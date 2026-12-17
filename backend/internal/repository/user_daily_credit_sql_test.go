package repository

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDailyCreditClaimSQLIsIdempotent(t *testing.T) {
	sql := strings.ToLower(claimDailyCreditGrantSQL)
	require.Contains(t, sql, "on conflict (user_id, grant_date) do nothing")
	require.Contains(t, sql, "values ($1, $2, $3, $3)", "首次领取的金额与初始剩余额度必须一致")
	require.NotContains(t, sql, "update users")
}

func TestDailyCreditDeductSQLIsAtomicAndCapped(t *testing.T) {
	sql := strings.ToLower(deductDailyCreditGrantSQL)
	require.Contains(t, sql, "for update", "并发请求必须串行化，防止超扣")
	require.Contains(t, sql, "least(locked.remaining_usd, $3)", "抵扣额不能超过锁定行的当日剩余赠送金额")
	require.Contains(t, sql, "set remaining_usd = locked.remaining_usd - least(locked.remaining_usd, $3)", "必须用锁定行的旧值计算，不能依赖 RETURNING 回读")
	require.Contains(t, sql, "from locked", "旧值必须由 FROM locked 带出")
	require.Contains(t, sql, "remaining_usd > 0")
	require.NotContains(t, sql, "users", "赠送金额扣减不能动 users.balance")
	require.NotContains(t, sql, "(select remaining_usd from locked) - remaining_usd", "RETURNING 回读 CTE 会得到 NULL，已证明会导致整笔计费回滚")
}
