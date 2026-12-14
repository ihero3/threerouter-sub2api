package repository

import (
	"context"
	"fmt"
	"time"
)

// sharedIPRiskCandidatesSQL 单次扫描同时判定「快速档」与「长期档」，只扫一次最长窗口。
//
// B4（注册 IP 关联）与 B5（共享 IP 扫描）的统一查询口径：
//   - 注册维度：users.register_ip（窗口内注册的新号）
//   - 使用维度：usage_logs.ip_address（窗口内有 API 调用的账号）
//   - UNION ALL 合并后按 IP 聚合，两档各自统计不同用户数
//
// 两档口径（用户拍板 2026-11-20；2026-12-14 合并为单条条件聚合）：
//   - 快速档：$2 之后同 IP ≥ $1 个用户（默认 24h ≥3，抓短时间批量注册的团伙）
//   - 长期档：$4 之后同 IP ≥ $3 个用户（默认 10d ≥5，与管理端展示口径一致）
//
// recent 只物化一次 10 天窗口；ip_stats 用条件聚合同时算出两档人数，避免两条全表扫描。
// 返回行带 short_tier 标记，供调用方分别记录档位；两档用户集合按各自窗口过滤，
// 不会把快速档用户按 10 天窗口额外扩大处置范围。
const sharedIPRiskCandidatesSQL = `
WITH recent AS MATERIALIZED (
    SELECT id AS user_id, register_ip AS ip_address, created_at
    FROM users
    WHERE register_ip IS NOT NULL
      AND register_ip <> ''
      AND deleted_at IS NULL
      AND created_at >= $4
    UNION ALL
    SELECT user_id, ip_address, MAX(created_at) AS created_at
    FROM usage_logs
    WHERE ip_address IS NOT NULL
      AND ip_address <> ''
      AND created_at >= $4
    GROUP BY user_id, ip_address
),
ip_stats AS (
    SELECT ip_address,
           COUNT(DISTINCT user_id) FILTER (WHERE created_at >= $2) AS short_users,
           COUNT(DISTINCT user_id) AS long_users
    FROM recent
    GROUP BY ip_address
    HAVING COUNT(DISTINCT user_id) FILTER (WHERE created_at >= $2) >= $1
        OR COUNT(DISTINCT user_id) >= $3
)
SELECT DISTINCT r.user_id, TRUE AS short_tier
FROM recent r
JOIN ip_stats s ON s.ip_address = r.ip_address
JOIN users u ON u.id = r.user_id
WHERE s.short_users >= $1
  AND r.created_at >= $2
  AND u.deleted_at IS NULL
UNION
SELECT DISTINCT r.user_id, FALSE AS short_tier
FROM recent r
JOIN ip_stats s ON s.ip_address = r.ip_address
JOIN users u ON u.id = r.user_id
WHERE s.long_users >= $3
  AND u.deleted_at IS NULL
`

// ListSharedIPRiskCandidates 一次查询返回快速档与长期档命中的用户 ID。
// shortIDs 对应 24h 窗口内的命中用户，longIDs 对应长期窗口内的全部关联用户；
// 同一用户可能同时出现在两档（处置内核会去重并共用幂等键）。
func (r *usageLogRepository) ListSharedIPRiskCandidates(
	ctx context.Context,
	shortMin int,
	shortWindow time.Duration,
	longMin int,
	longWindow time.Duration,
) ([]int64, []int64, error) {
	if r == nil || r.sql == nil {
		return nil, nil, fmt.Errorf("sql executor is not configured")
	}
	if shortMin < 2 {
		shortMin = 2
	}
	if longMin < shortMin {
		longMin = shortMin
	}
	if shortWindow <= 0 {
		shortWindow = 24 * time.Hour
	}
	if longWindow < shortWindow {
		longWindow = shortWindow
	}
	now := time.Now()
	shortSince := now.Add(-shortWindow)
	longSince := now.Add(-longWindow)

	rows, err := r.sql.QueryContext(ctx, sharedIPRiskCandidatesSQL, shortMin, shortSince, longMin, longSince)
	if err != nil {
		return nil, nil, fmt.Errorf("list shared ip risk candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var shortIDs, longIDs []int64
	for rows.Next() {
		var (
			id        int64
			shortTier bool
		)
		if err := rows.Scan(&id, &shortTier); err != nil {
			return nil, nil, err
		}
		if shortTier {
			shortIDs = append(shortIDs, id)
			continue
		}
		longIDs = append(longIDs, id)
	}
	return shortIDs, longIDs, rows.Err()
}
