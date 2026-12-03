//go:build unit

package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestUserRepositoryLatestUsageMetaUsesOneQueryPerBatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectQuery(`COALESCE\(latest_ip\.ip_address, ''\)`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "ip_address"}).
			AddRow(int64(7), time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC), "203.0.113.7").
			AddRow(int64(8), time.Date(2026, 12, 3, 7, 0, 0, 0, time.UTC), ""))

	repo := &userRepository{sql: db}
	got, err := repo.GetLatestUsageMetaByUserIDs(context.Background(), []int64{7, 8, 9})
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "203.0.113.7", got[7].LastUsedIP)
	require.NotNil(t, got[7].LastUsedAt)
	require.Empty(t, got[8].LastUsedIP)
	require.NotNil(t, got[8].LastUsedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

// 没有任何 usage_logs 的用户：epoch 哨兵不应被当成「最后使用时间」。
func TestUserRepositoryLatestUsageMetaSkipsEpochSentinel(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectQuery(`LEFT JOIN LATERAL`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "ip_address"}).
			AddRow(int64(11), time.Unix(0, 0).UTC(), ""))

	repo := &userRepository{sql: db}
	got, err := repo.GetLatestUsageMetaByUserIDs(context.Background(), []int64{11})
	require.NoError(t, err)
	require.Nil(t, got[11].LastUsedAt)
	require.Empty(t, got[11].LastUsedIP)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUserRepositoryLatestUsageMetaSkipsEmptyInput(t *testing.T) {
	repo := &userRepository{sql: (*sql.DB)(nil)}
	got, err := repo.GetLatestUsageMetaByUserIDs(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, got)
}
