package repository

import (
	"strings"
	"testing"
)

// TestDailyUnpaidAPIUsersSQL_Contract 锁死「当天用过 API 且从未充值」的 SQL 口径：
//   - 当天：usage_logs 时间窗 [start, end)
//   - 用过 API：EXISTS usage_logs
//   - 从未充值：NOT EXISTS payment_orders 真实支付成功（与 HasPaidRecharge 口径一致）
//   - 排除软删除、管理员、空邮箱
func TestDailyUnpaidAPIUsersSQL_Contract(t *testing.T) {
	sql := dailyUnpaidAPIUsersSQL
	for _, want := range []string{
		"FROM users u",
		"u.deleted_at IS NULL",
		"COALESCE(u.role, '') <> 'admin'",
		"COALESCE(u.email, '') <> ''",
		"EXISTS (",
		"FROM usage_logs l",
		"l.user_id = u.id",
		"l.created_at >= $1",
		"l.created_at < $2",
		"NOT EXISTS (",
		"FROM payment_orders po",
		"po.paid_at IS NOT NULL",
		"po.status IN ('PAID', 'RECHARGING', 'COMPLETED')",
		"po.order_type IN ('balance', 'subscription')",
		"ORDER BY u.id",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("dailyUnpaidAPIUsersSQL missing %q\n---\n%s", want, sql)
		}
	}
	// 兑换码 / 管理员调账 / 返利提现不算充值：SQL 不得出现这些表或字段。
	for _, banned := range []string{"redeem", "affiliate", "balance_transactions"} {
		if strings.Contains(strings.ToLower(sql), banned) {
			t.Fatalf("dailyUnpaidAPIUsersSQL must not reference %q (only real paid orders count)", banned)
		}
	}
}
