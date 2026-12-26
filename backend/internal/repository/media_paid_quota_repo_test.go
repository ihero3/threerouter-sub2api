package repository

import (
	"context"
	"database/sql"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var (
	consumeMediaPaidQuotaSQLPattern  = regexp.QuoteMeta(mediaPaidQuotaConsumeSQL)
	mediaPaidBalanceDeductSQLPattern = regexp.MustCompile(`(?s)UPDATE users\s+SET balance = balance - \$1,\s+updated_at = NOW\(\)\s+WHERE id = \$2 AND deleted_at IS NULL AND balance >= \$1\s+RETURNING balance`)
)

// TestConsumeMediaPaidQuota_AtomicInsertAndUpdate SQL 契约：
// INSERT 与 ON CONFLICT UPDATE 两条路径都必须带真实充值总额上限条件。
func TestConsumeMediaPaidQuota_AtomicInsertAndUpdate(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	mock.ExpectQuery(consumeMediaPaidQuotaSQLPattern).
		WithArgs(int64(42), 1.25).
		WillReturnRows(sqlmock.NewRows([]string{"spent_usd"}).AddRow(1.25))
	mock.ExpectCommit()
	require.NoError(t, consumeMediaPaidQuota(ctx, tx, 42, 1.25))
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestConsumeMediaPaidQuota_ExceededAndUnpaid(t *testing.T) {
	ctx := context.Background()
	paidTotalSQL := `(?s)SELECT COALESCE\(SUM\(pay_amount\), 0\).*FROM payment_orders`

	cases := []struct {
		name      string
		paidTotal float64
		wantErr   error
	}{
		{"unpaid", 0, service.ErrMediaRechargeRequired},
		{"exceeded", 10, service.ErrMediaPaidQuotaExceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()

			mock.ExpectBegin()
			tx, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			mock.ExpectQuery(consumeMediaPaidQuotaSQLPattern).
				WithArgs(int64(42), 5.0).
				WillReturnError(sql.ErrNoRows)
			mock.ExpectQuery(paidTotalSQL).
				WithArgs(int64(42)).
				WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(tc.paidTotal))
			mock.ExpectRollback()
			err = consumeMediaPaidQuota(ctx, tx, 42, 5.0)
			require.ErrorIs(t, err, tc.wantErr)
			require.NoError(t, tx.Rollback())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// TestApplyUsageBillingEffects_MediaSkipsDailyCredit 媒体计费事务内先做硬上限校验，
// 且绝不执行每日赠送抵扣 SQL。
func TestApplyUsageBillingEffects_MediaSkipsDailyCredit(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	mock.ExpectQuery(consumeMediaPaidQuotaSQLPattern).
		WithArgs(int64(42), 1.5).
		WillReturnRows(sqlmock.NewRows([]string{"spent_usd"}).AddRow(1.5))
	mock.ExpectQuery(mediaPaidBalanceDeductSQLPattern.String()).
		WithArgs(1.5, int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"balance"}).AddRow(8.5))
	mock.ExpectQuery(`(?s)SELECT balance, COALESCE\(frozen_balance, 0\)\s+FROM users\s+WHERE id = \$1`).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"balance", "frozen_balance"}).AddRow(8.5, 0.0))
	mock.ExpectCommit()

	cmd := &service.UsageBillingCommand{
		UserID:            42,
		BalanceCost:       1.5,
		DailyCreditDate:   "2026-12-26", // 即便误传也必须被硬上限路径绕过赠送抵扣
		IsMediaGeneration: true,
	}
	result := &service.UsageBillingApplyResult{}
	require.NoError(t, (&usageBillingRepository{}).applyUsageBillingEffects(ctx, tx, cmd, result))
	require.Zero(t, result.DailyCreditCost, "媒体生成禁止抵扣每日赠送")
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestApplyUsageBillingEffects_MediaQuotaExceededRollsBack 超额时余额扣款 SQL 绝不执行。
func TestApplyUsageBillingEffects_MediaQuotaExceededRollsBack(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	mock.ExpectQuery(consumeMediaPaidQuotaSQLPattern).
		WithArgs(int64(42), 5.0).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(`(?s)SELECT COALESCE\(SUM\(pay_amount\), 0\).*FROM payment_orders`).
		WithArgs(int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(10.0))
	mock.ExpectRollback()

	cmd := &service.UsageBillingCommand{
		UserID:            42,
		BalanceCost:       5.0,
		IsMediaGeneration: true,
	}
	err = (&usageBillingRepository{}).applyUsageBillingEffects(ctx, tx, cmd, &service.UsageBillingApplyResult{})
	require.ErrorIs(t, err, service.ErrMediaPaidQuotaExceeded)
	require.NoError(t, tx.Rollback())
	require.NoError(t, mock.ExpectationsWereMet())
}
