package repository

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var (
	consumeMediaPaidQuotaSQLPattern  = regexp.QuoteMeta(mediaPaidQuotaConsumeSQL)
	mediaPaidBalanceDeductSQLPattern = regexp.MustCompile(`(?s)UPDATE users\s+SET balance = balance - \$1,\s+updated_at = NOW\(\)\s+WHERE id = \$2 AND deleted_at IS NULL AND balance >= \$1\s+RETURNING balance`)
	mediaPaidPaidSumSQLPattern       = regexp.MustCompile(`(?s)SELECT COALESCE\(SUM\(pay_amount\), 0\).*FROM payment_orders`)
)

// TestConsumeMediaPaidQuota_AtomicInsertAndUpdate SQL 契约：
// INSERT 与 ON CONFLICT UPDATE 两条路径都必须带生效时间过滤、倍数上限与双账本列。
func TestConsumeMediaPaidQuota_AtomicInsertAndUpdate(t *testing.T) {
	ctx := context.Background()
	effectiveAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	cases := []struct {
		name     string
		cfg      service.MediaPaidQuotaConfig
		wantEff  any
		wantMult int
	}{
		{"legacy_all_history", service.DefaultMediaPaidQuotaConfig(), nil, 1},
		{"effective_at_with_multiplier", service.MediaPaidQuotaConfig{Multiplier: 3, EffectiveAt: &effectiveAt}, effectiveAt, 3},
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
				WithArgs(int64(42), 1.25, tc.wantEff, tc.wantMult).
				WillReturnRows(sqlmock.NewRows([]string{"spent_usd"}).AddRow(1.25))
			mock.ExpectCommit()
			require.NoError(t, consumeMediaPaidQuota(ctx, tx, 42, 1.25, tc.cfg))
			require.NoError(t, tx.Commit())
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestConsumeMediaPaidQuota_ExceededAndUnpaid(t *testing.T) {
	ctx := context.Background()
	effectiveAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	cases := []struct {
		name      string
		cfg       service.MediaPaidQuotaConfig
		paidTotal float64
		wantErr   error
		wantEff   any
		wantMult  int
	}{
		{"unpaid", service.DefaultMediaPaidQuotaConfig(), 0, service.ErrMediaRechargeRequired, nil, 1},
		{"exceeded", service.DefaultMediaPaidQuotaConfig(), 10, service.ErrMediaPaidQuotaExceeded, nil, 1},
		{"historical_only_paid_after_multiplier", service.MediaPaidQuotaConfig{Multiplier: 2, EffectiveAt: &effectiveAt}, 0, service.ErrMediaRechargeRequired, effectiveAt, 2},
		{"effective_at_exceeded", service.MediaPaidQuotaConfig{Multiplier: 3, EffectiveAt: &effectiveAt}, 12, service.ErrMediaPaidQuotaExceeded, effectiveAt, 3},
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
				WithArgs(int64(42), 5.0, tc.wantEff, tc.wantMult).
				WillReturnError(sql.ErrNoRows)
			mock.ExpectQuery(mediaPaidPaidSumSQLPattern.String()).
				WithArgs(int64(42), tc.wantMult, tc.wantEff).
				WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(tc.paidTotal))
			mock.ExpectRollback()
			err = consumeMediaPaidQuota(ctx, tx, 42, 5.0, tc.cfg)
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
		WithArgs(int64(42), 1.5, nil, 1).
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
		WithArgs(int64(42), 5.0, nil, 1).
		WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(mediaPaidPaidSumSQLPattern.String()).
		WithArgs(int64(42), 1, nil).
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

// TestRefundMediaPaidQuota_EffectiveAt 规则生效后退款必须同时回退双账本列。
func TestRefundMediaPaidQuota_EffectiveAt(t *testing.T) {
	ctx := context.Background()
	effectiveAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	mock.ExpectExec(`spent_since_effective_at = GREATEST\(0, spent_since_effective_at - CASE WHEN \$3::timestamptz IS NOT NULL THEN \$1 ELSE 0 END\)`).
		WithArgs(2.5, int64(42), effectiveAt).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, refundMediaPaidQuota(ctx, tx, 42, 2.5, service.MediaPaidQuotaConfig{Multiplier: 2, EffectiveAt: &effectiveAt}))
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestUserRepositoryMediaPaidQuota_MultiplierAndEffectiveAt 验证生效时间过滤实付、
// 双账本列选择与倍数折算。
func TestUserRepositoryMediaPaidQuota_MultiplierAndEffectiveAt(t *testing.T) {
	ctx := context.Background()
	effectiveAt := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	repo := &userRepository{sql: db}
	repo.SetMediaPaidQuotaConfigProvider(func(context.Context) service.MediaPaidQuotaConfig {
		return service.MediaPaidQuotaConfig{Multiplier: 3, EffectiveAt: &effectiveAt}
	})
	mock.ExpectQuery(`(?s)SELECT COALESCE\(SUM\(pay_amount\), 0\).*FROM payment_orders`).
		WithArgs(int64(42), effectiveAt).
		WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(10.0))
	mock.ExpectQuery(`(?s)SELECT COALESCE\(CASE WHEN \$2::timestamptz IS NULL THEN spent_usd ELSE spent_since_effective_at END, 0\)`).
		WithArgs(int64(42), effectiveAt).
		WillReturnRows(sqlmock.NewRows([]string{"spent"}).AddRow(12.0))

	paidTotal, spent, remaining, err := repo.MediaPaidQuota(ctx, 42)
	require.NoError(t, err)
	require.Equal(t, 30.0, paidTotal)
	require.Equal(t, 12.0, spent)
	require.Equal(t, 18.0, remaining)
	require.NoError(t, mock.ExpectationsWereMet())
}
