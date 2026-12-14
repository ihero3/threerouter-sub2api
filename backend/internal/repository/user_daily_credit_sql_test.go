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
	require.Contains(t, sql, "least(remaining_usd, $3)", "抵扣额不能超过当日剩余赠送金额")
	require.Contains(t, sql, "remaining_usd > 0")
	require.NotContains(t, sql, "users", "赠送金额扣减不能动 users.balance")
}
