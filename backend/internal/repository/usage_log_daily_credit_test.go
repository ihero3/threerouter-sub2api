//go:build unit

package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestAggregateDailyCreditUsageFiltersUserDayAndCoveredRows(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	start := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*), COALESCE(SUM(daily_credit_cost), 0) FROM usage_logs WHERE user_id = $1 AND created_at >= $2 AND created_at < $3 AND daily_credit_cost > 0")).
		WithArgs(int64(7), start, end).
		WillReturnRows(sqlmock.NewRows([]string{"count", "covered"}).AddRow(3, 0.42))

	count, covered, err := repo.AggregateDailyCreditUsage(context.Background(), 7, start, end)
	require.NoError(t, err)
	require.Equal(t, int64(3), count)
	require.InDelta(t, 0.42, covered, 1e-9)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestListDailyCreditUsageFiltersByDayAndPages(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}
	start := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM usage_logs WHERE user_id = $1 AND created_at >= $2 AND created_at < $3 AND daily_credit_cost > 0")).
		WithArgs(int64(7), start, end).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	mock.ExpectQuery(regexp.QuoteMeta("ORDER BY created_at DESC, id DESC LIMIT $4 OFFSET $5")).
		WithArgs(int64(7), start, end, 20, 20).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	logs, page, err := repo.ListDailyCreditUsage(context.Background(), 7, start, end, pagination.PaginationParams{Page: 2, PageSize: 20})
	require.NoError(t, err)
	require.Empty(t, logs)
	require.NotNil(t, page)
	require.Equal(t, int64(0), page.Total)
	require.Equal(t, 2, page.Page)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestAppendDailyCreditWhereAlwaysRequiresPositiveCoveredCost(t *testing.T) {
	start := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	conditions, args := appendDailyCreditWhere(nil, nil, 7, start, end)
	require.Equal(t, []string{"user_id = $1", "created_at >= $2", "created_at < $3", "daily_credit_cost > 0"}, conditions)
	require.Len(t, args, 3)
}
