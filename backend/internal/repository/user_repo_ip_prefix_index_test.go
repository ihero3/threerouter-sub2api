package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

// TestRegistrationPrefixQueriesHitExpressionIndex 锁定注册网段统计 SQL 必须与迁移 288
// 的表达式索引口径一致：用 split_part 等值谓词，而不是 register_ip LIKE。
//
// 背景：迁移 288 建的是 (split_part(register_ip,'.',1)||...||split_part(...), created_at)
// 表达式索引。若查询退回 register_ip LIKE 'x.y.z.%'（裸列），索引永久失效，注册预检与
// 团伙回溯在百万级 users 表上退化为全表扫描——在批量注册攻击下会放大成 DB 过载。
func TestRegistrationPrefixQueriesHitExpressionIndex(t *testing.T) {
	ctx := context.Background()
	since := time.Now().Add(-24 * time.Hour)

	t.Run("count /24 uses expression equality", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		mock.ExpectQuery(regexp.QuoteMeta("split_part(register_ip, '.', 3)) = $1")).
			WithArgs("209.50.1", since).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

		repo := newUserRepositoryWithSQL(nil, db)
		got, err := repo.CountUsersByRegisterIPPrefix(ctx, "209.50.1.0/24", since)
		require.NoError(t, err)
		require.Equal(t, 3, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("count /16 uses two-part expression", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		mock.ExpectQuery(regexp.QuoteMeta("split_part(register_ip, '.', 2)) = $1")).
			WithArgs("209.50", since).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

		repo := newUserRepositoryWithSQL(nil, db)
		_, err = repo.CountUsersByRegisterIPPrefix(ctx, "209.50.0.0/16", since)
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("list /24 uses expression equality", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		mock.ExpectQuery(regexp.QuoteMeta("split_part(register_ip, '.', 3)) = $1")).
			WithArgs("209.50.1", since).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))

		repo := newUserRepositoryWithSQL(nil, db)
		ids, err := repo.ListUserIDsByRegisterIPPrefix(ctx, "209.50.1.0/24", since)
		require.NoError(t, err)
		require.Equal(t, []int64{7}, ids)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("ipv6 prefix skips query entirely", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })

		repo := newUserRepositoryWithSQL(nil, db)
		got, err := repo.CountUsersByRegisterIPPrefix(ctx, "2001:db8::/48", since)
		require.NoError(t, err)
		require.Zero(t, got)
		// 无任何 ExpectQuery：发生查询会直接报错，这里只断言没有未满足的预期。
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
