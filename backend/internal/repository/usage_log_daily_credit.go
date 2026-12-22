package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// dailyCreditUsageReader 是「每日赠送」明细查询的可选扩展接口。
// 不塞进 UsageLogRepository 大接口：只有用量页「每日赠送」tab 需要它，单测替身
// 不必为了它逐个补方法。
type dailyCreditUsageReader interface {
	ListDailyCreditUsage(ctx context.Context, userID int64, startTime, endTime time.Time, params pagination.PaginationParams) ([]service.UsageLog, *pagination.PaginationResult, error)
	AggregateDailyCreditUsage(ctx context.Context, userID int64, startTime, endTime time.Time) (count int64, coveredTotal float64, err error)
}

var _ dailyCreditUsageReader = (*usageLogRepository)(nil)

// appendDailyCreditWhere 把「当天该用户、确实被每日赠送抵扣过」的条件拼进 WHERE。
// daily_credit_cost > 0 才是真正拿到赠送抵扣的请求（0 表示全额扣余额）。
func appendDailyCreditWhere(conditions []string, args []any, userID int64, startTime, endTime time.Time) ([]string, []any) {
	if userID > 0 {
		conditions = append(conditions, fmt.Sprintf("user_id = $%d", len(args)+1))
		args = append(args, userID)
	}
	conditions = append(conditions, fmt.Sprintf("created_at >= $%d", len(args)+1))
	args = append(args, startTime)
	conditions = append(conditions, fmt.Sprintf("created_at < $%d", len(args)+1))
	args = append(args, endTime)
	conditions = append(conditions, "daily_credit_cost > 0")
	return conditions, args
}

// ListDailyCreditUsage 返回某用户在 [startTime, endTime) 内由每日赠送金额抵扣过的请求，
// 按 created_at 倒序、id 倒序分页。关联数据（API Key 名称等）与用量明细同款补齐。
func (r *usageLogRepository) ListDailyCreditUsage(ctx context.Context, userID int64, startTime, endTime time.Time, params pagination.PaginationParams) ([]service.UsageLog, *pagination.PaginationResult, error) {
	conditions, args := appendDailyCreditWhere(nil, nil, userID, startTime, endTime)
	whereClause := buildWhere(conditions)

	var total int64
	countQuery := "SELECT COUNT(*) FROM usage_logs " + whereClause
	if err := scanSingleRow(ctx, r.sql, countQuery, args, &total); err != nil {
		return nil, nil, err
	}

	limitPos := len(args) + 1
	offsetPos := len(args) + 2
	listArgs := append(append([]any{}, args...), params.Limit(), params.Offset())
	query := fmt.Sprintf(
		"SELECT %s FROM usage_logs %s ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d",
		usageLogSelectColumns, whereClause, limitPos, offsetPos,
	)
	logs, err := r.queryUsageLogs(ctx, query, listArgs...)
	if err != nil {
		return nil, nil, err
	}
	if err := r.hydrateUsageLogAssociations(ctx, logs); err != nil {
		return nil, nil, err
	}

	pages := int((total + int64(params.Limit()) - 1) / int64(params.Limit()))
	return logs, &pagination.PaginationResult{
		Total:    total,
		Page:     params.Page,
		PageSize: params.Limit(),
		Pages:    pages,
	}, nil
}

// AggregateDailyCreditUsage 汇总当天由每日赠送抵扣的请求数与总抵扣金额。
// 「总抵扣金额」按 daily_credit_cost 求和，与逐请求列表同源，不会与分页数据对不上。
func (r *usageLogRepository) AggregateDailyCreditUsage(ctx context.Context, userID int64, startTime, endTime time.Time) (int64, float64, error) {
	conditions, args := appendDailyCreditWhere(nil, nil, userID, startTime, endTime)
	query := "SELECT COUNT(*), COALESCE(SUM(daily_credit_cost), 0) FROM usage_logs " + buildWhere(conditions)
	var (
		count        int64
		coveredTotal float64
	)
	if err := scanSingleRow(ctx, r.sql, query, args, &count, &coveredTotal); err != nil {
		return 0, 0, err
	}
	return count, coveredTotal, nil
}
