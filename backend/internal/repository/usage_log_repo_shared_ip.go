package repository

import (
	"context"
	"fmt"
	"time"
)

// sharedIPAnySourceUserIDsSQL 合并「注册 IP」与「使用 IP」两个维度，查出命中共享 IP 风险的用户 ID。
//
// B4（注册 IP 关联）与 B5（共享 IP 扫描）的统一查询口径：
//   - 注册维度：users.register_ip（窗口内注册的新号）
//   - 使用维度：usage_logs.ip_address（窗口内有 API 调用的账号）
//   - UNION ALL 合并后按 IP 分组，任一维度达到阈值即命中
//
// 参数：
//   - $1: 最少不同用户数（阈值）
//   - $2: 统计时间窗口起点
const sharedIPAnySourceUserIDsSQL = `
WITH recent AS MATERIALIZED (
    SELECT id AS user_id, register_ip AS ip_address
    FROM users
    WHERE register_ip IS NOT NULL
      AND register_ip <> ''
      AND deleted_at IS NULL
      AND created_at >= $2
    UNION ALL
    SELECT DISTINCT user_id, ip_address
    FROM usage_logs
    WHERE ip_address IS NOT NULL
      AND ip_address <> ''
      AND created_at >= $2
),
shared_ips AS (
    SELECT ip_address
    FROM recent
    GROUP BY ip_address
    HAVING COUNT(DISTINCT user_id) >= $1
)
SELECT DISTINCT r.user_id
FROM recent r
JOIN shared_ips s ON s.ip_address = r.ip_address
JOIN users u ON u.id = r.user_id
WHERE u.deleted_at IS NULL
`

// ListUserIDsBySharedIPAnySource 返回命中共享 IP 风险的用户 ID 集合（注册 IP + 使用 IP 合并口径）。
// minUsers 是阈值，window 是统计窗口。B4/B5 统一使用此查询。
func (r *usageLogRepository) ListUserIDsBySharedIPAnySource(ctx context.Context, minUsers int, window time.Duration) ([]int64, error) {
	if r == nil || r.sql == nil {
		return nil, fmt.Errorf("sql executor is not configured")
	}
	if minUsers < 2 {
		minUsers = 2
	}
	if window <= 0 {
		window = 10 * 24 * time.Hour
	}
	since := time.Now().Add(-window)
	rows, err := r.sql.QueryContext(ctx, sharedIPAnySourceUserIDsSQL, minUsers, since)
	if err != nil {
		return nil, fmt.Errorf("list user ids by shared ip any source: %w", err)
	}
	defer func() { _ = rows.Close() }()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
