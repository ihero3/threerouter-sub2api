package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// dailyCreditRepository 实现运营推广每日赠送金额的领取与查询。
// 扣减发生在 usage_billing_repo 的同一事务里，这里只负责读取与领取。
type dailyCreditRepository struct {
	db *sql.DB
}

func NewDailyCreditRepository(sqlDB *sql.DB) service.DailyCreditRepository {
	return &dailyCreditRepository{db: sqlDB}
}

func (r *dailyCreditRepository) GetGrant(ctx context.Context, userID int64, grantDate string) (*service.DailyCreditGrant, error) {
	if r == nil || r.db == nil || userID <= 0 || grantDate == "" {
		return nil, nil
	}
	var grant service.DailyCreditGrant
	var claimedAt time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT grant_date::text, amount_usd, remaining_usd, claimed_at
		FROM user_daily_credit_grants
		WHERE user_id = $1 AND grant_date = $2
	`, userID, grantDate).Scan(&grant.Date, &grant.AmountUSD, &grant.RemainingUSD, &claimedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	grant.ClaimedAt = &claimedAt
	return &grant, nil
}

// claimDailyCreditGrantSQL 用主键冲突实现「同一运营日只领取一次」。
const claimDailyCreditGrantSQL = `
	INSERT INTO user_daily_credit_grants (user_id, grant_date, amount_usd, remaining_usd)
	VALUES ($1, $2, $3, $3)
	ON CONFLICT (user_id, grant_date) DO NOTHING
	RETURNING grant_date::text, amount_usd, remaining_usd, claimed_at
`

// ClaimGrant 当日首次领取插入一行；重复领取返回既有记录，绝不叠加金额。
func (r *dailyCreditRepository) ClaimGrant(ctx context.Context, userID int64, grantDate string, amountUSD float64) (*service.DailyCreditGrant, error) {
	if r == nil || r.db == nil || userID <= 0 || grantDate == "" || amountUSD <= 0 {
		return nil, errors.New("invalid daily credit claim")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var grant service.DailyCreditGrant
	var claimedAt time.Time
	err = tx.QueryRowContext(ctx, claimDailyCreditGrantSQL, userID, grantDate, amountUSD).Scan(&grant.Date, &grant.AmountUSD, &grant.RemainingUSD, &claimedAt)
	if errors.Is(err, sql.ErrNoRows) {
		// 同一天已领过：保持首次领取的金额与剩余额度不变。
		if err := tx.QueryRowContext(ctx, `
			SELECT grant_date::text, amount_usd, remaining_usd, claimed_at
			FROM user_daily_credit_grants
			WHERE user_id = $1 AND grant_date = $2
		`, userID, grantDate).Scan(&grant.Date, &grant.AmountUSD, &grant.RemainingUSD, &claimedAt); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	grant.ClaimedAt = &claimedAt
	return &grant, nil
}

// RemainingUSD 返回指定运营日尚未消费的赠送金额；未领取或已过期返回 0。
func (r *dailyCreditRepository) RemainingUSD(ctx context.Context, userID int64, grantDate string) (float64, error) {
	if r == nil || r.db == nil || userID <= 0 || grantDate == "" {
		return 0, nil
	}
	var remaining float64
	err := r.db.QueryRowContext(ctx, `
		SELECT remaining_usd
		FROM user_daily_credit_grants
		WHERE user_id = $1 AND grant_date = $2
	`, userID, grantDate).Scan(&remaining)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return remaining, nil
}
