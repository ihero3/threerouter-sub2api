package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 每日充值引导邮件的收件人查询。
//
// 口径（2026-12-25 用户拍板）：
//   - 「当天用过 API」= usage_logs 在运营日 [start, end) 内有记录；
//   - 「从未充值过」= payment_orders 无真实支付成功订单（paid_at 非空 +
//     PAID/RECHARGING/COMPLETED + balance/subscription，口径与 HasPaidRecharge 一致；
//     兑换码、管理员调账、邀请返利提现不算充值）；
//   - 排除软删除用户、管理员、无邮箱用户。
//
// 走 (user_id, created_at) 相关子查询，命中 idx_usage_logs_user_created_id_desc。
const dailyUnpaidAPIUsersSQL = `
SELECT u.id, u.email
FROM users u
WHERE u.deleted_at IS NULL
  AND COALESCE(u.role, '') <> 'admin'
  AND COALESCE(u.email, '') <> ''
  AND EXISTS (
      SELECT 1 FROM usage_logs l
      WHERE l.user_id = u.id AND l.created_at >= $1 AND l.created_at < $2
  )
  AND NOT EXISTS (
      SELECT 1 FROM payment_orders po
      WHERE po.user_id = u.id
        AND po.paid_at IS NOT NULL
        AND po.status IN ('PAID', 'RECHARGING', 'COMPLETED')
        AND po.order_type IN ('balance', 'subscription')
  )
ORDER BY u.id
`

// ListDailyUnpaidAPIUsers 返回运营日窗口内用过 API 且从未真实付费的用户。
// 实现 TopupReminderEmailService 的窄接口（在 service 包内定义）。
func (r *usageLogRepository) ListDailyUnpaidAPIUsers(ctx context.Context, start, end time.Time) ([]service.TopupReminderEmailRecipient, error) {
	rows, err := r.sql.QueryContext(ctx, dailyUnpaidAPIUsersSQL, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []service.TopupReminderEmailRecipient
	for rows.Next() {
		var item service.TopupReminderEmailRecipient
		if err := rows.Scan(&item.UserID, &item.Email); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
