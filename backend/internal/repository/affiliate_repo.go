package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const (
	affiliateCodeLength      = 12
	affiliateCodeMaxAttempts = 12
)

var affiliateCodeCharset = []byte("ABCDEFGHJKLMNPQRSTUVWXYZ23456789")

const affiliateUserOverviewSQL = `
SELECT ua.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ua.aff_code,
       COALESCE(ua.aff_rebate_rate_percent, 0)::double precision,
       (ua.aff_rebate_rate_percent IS NOT NULL) AS has_custom_rate,
       ua.aff_count,
       COALESCE(rebated.rebated_invitee_count, 0),
       (ua.aff_quota + COALESCE(matured.matured_frozen_quota, 0))::double precision,
       ua.aff_history_quota::double precision
FROM user_affiliates ua
JOIN users u ON u.id = ua.user_id
LEFT JOIN (
    SELECT user_id, COUNT(DISTINCT source_user_id)::integer AS rebated_invitee_count
    FROM user_affiliate_ledger
    WHERE action IN ('` + service.AffiliateLedgerActionAccrue + `', '` + service.AffiliateLedgerActionRegisterReward + `') AND source_user_id IS NOT NULL
    GROUP BY user_id
) rebated ON rebated.user_id = ua.user_id
LEFT JOIN (
    SELECT user_id, COALESCE(SUM(amount), 0)::double precision AS matured_frozen_quota
    FROM user_affiliate_ledger
    WHERE action = 'accrue' AND frozen_until IS NOT NULL AND frozen_until <= NOW()
    GROUP BY user_id
) matured ON matured.user_id = ua.user_id
WHERE ua.user_id = $1
LIMIT 1`

type affiliateQueryExecer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type affiliateRepository struct {
	client *dbent.Client
}

func NewAffiliateRepository(client *dbent.Client, _ *sql.DB) service.AffiliateRepository {
	return &affiliateRepository{client: client}
}

func (r *affiliateRepository) EnsureUserAffiliate(ctx context.Context, userID int64) (*service.AffiliateSummary, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	client := clientFromContext(ctx, r.client)
	return ensureUserAffiliateWithClient(ctx, client, userID)
}

func (r *affiliateRepository) GetAffiliateByCode(ctx context.Context, code string) (*service.AffiliateSummary, error) {
	client := clientFromContext(ctx, r.client)
	return queryAffiliateByCode(ctx, client, code)
}

func (r *affiliateRepository) BindInviter(ctx context.Context, userID, inviterID int64) (bool, error) {
	var bound bool
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, inviterID); err != nil {
			return err
		}

		res, err := txClient.ExecContext(txCtx,
			"UPDATE user_affiliates SET inviter_id = $1, updated_at = NOW() WHERE user_id = $2 AND inviter_id IS NULL",
			inviterID, userID,
		)
		if err != nil {
			return fmt.Errorf("bind inviter: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			bound = false
			return nil
		}

		if _, err = txClient.ExecContext(txCtx,
			"UPDATE user_affiliates SET aff_count = aff_count + 1, updated_at = NOW() WHERE user_id = $1",
			inviterID,
		); err != nil {
			return fmt.Errorf("increment inviter aff_count: %w", err)
		}
		bound = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return bound, nil
}

func (r *affiliateRepository) AccrueQuota(ctx context.Context, inviterID, inviteeUserID int64, amount float64, freezeHours int, sourceOrderID *int64) (bool, error) {
	if amount <= 0 {
		return false, nil
	}

	var applied bool
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		// freezeHours > 0: add to frozen quota; == 0: add to available quota directly
		var updateSQL string
		if freezeHours > 0 {
			updateSQL = "UPDATE user_affiliates SET aff_frozen_quota = aff_frozen_quota + $1, aff_history_quota = aff_history_quota + $1, updated_at = NOW() WHERE user_id = $2"
		} else {
			updateSQL = "UPDATE user_affiliates SET aff_quota = aff_quota + $1, aff_history_quota = aff_history_quota + $1, updated_at = NOW() WHERE user_id = $2"
		}
		res, err := txClient.ExecContext(txCtx, updateSQL, amount, inviterID)
		if err != nil {
			return err
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			applied = false
			return nil
		}

		if freezeHours > 0 {
			if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, source_user_id, source_order_id, frozen_until, created_at, updated_at)
VALUES ($1, '`+service.AffiliateLedgerActionAccrue+`', $2, $3, $4, NOW() + make_interval(hours => $5), NOW(), NOW())`,
				inviterID, amount, inviteeUserID, nullableInt64Arg(sourceOrderID), freezeHours); err != nil {
				return fmt.Errorf("insert affiliate accrue ledger: %w", err)
			}
		} else {
			if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, source_user_id, source_order_id, created_at, updated_at)
VALUES ($1, '`+service.AffiliateLedgerActionAccrue+`', $2, $3, $4, NOW(), NOW())`, inviterID, amount, inviteeUserID, nullableInt64Arg(sourceOrderID)); err != nil {
				return fmt.Errorf("insert affiliate accrue ledger: %w", err)
			}
		}

		applied = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return applied, nil
}

// ClawbackQuotaByOrder 按充值订单扣回已计提的充值返利（用户退款/冲正场景）。
//
// 设计要点：
//   - 用 source_order_id 精准定位该订单 accrue 出来的账本行，不按「邀请人+被邀请人」全量扣，
//     避免把其它订单的返利也扣掉；
//   - 先调用 thawFrozenQuotaTx 把已到期冻结额度解冻，保证扣回优先落在可用额度上；
//   - 扣回额 = 该订单 accrue 合计 * ratio，再受邀请人当前 aff_quota 上限约束（不扣成负数，
//     已转出/已消费的部分不再追偿）；
//   - 写一条 action='clawback' 的账本，amount 记正数，方向由 action 表达。
//
// 幂等由调用方的 payment_audit_logs(order_id, action) 唯一索引负责，这里不重复实现。
func (r *affiliateRepository) ClawbackQuotaByOrder(ctx context.Context, orderID int64, ratio float64) (float64, error) {
	if orderID <= 0 || ratio <= 0 || ratio > 1 {
		return 0, nil
	}

	var clawed float64
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		// 聚合该订单 accrue 出来的返利，按邀请人分组（正常只有一个邀请人）。
		rows, err := txClient.QueryContext(txCtx, `
SELECT user_id, COALESCE(SUM(amount), 0)::double precision
FROM user_affiliate_ledger
WHERE source_order_id = $1 AND action = '`+service.AffiliateLedgerActionAccrue+`'
GROUP BY user_id`, orderID)
		if err != nil {
			return fmt.Errorf("query accrued rebate by order: %w", err)
		}
		type accrual struct {
			inviterID int64
			amount    float64
		}
		var accruals []accrual
		for rows.Next() {
			var a accrual
			if err := rows.Scan(&a.inviterID, &a.amount); err != nil {
				_ = rows.Close()
				return err
			}
			accruals = append(accruals, a)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(accruals) == 0 {
			return nil
		}

		for _, a := range accruals {
			want := a.amount * ratio
			if want <= 0 || a.inviterID <= 0 {
				continue
			}
			// 解冻已到期冻结额度，使扣回优先落在可用额度。
			if _, err := thawFrozenQuotaTx(txCtx, txClient, a.inviterID); err != nil {
				return fmt.Errorf("thaw before clawback: %w", err)
			}
			// 事务内锁行读取当前可用额度，扣回额不超过它（不扣成负数；已转出/已消费部分不追偿）。
			var available float64
			quotaRows, err := txClient.QueryContext(txCtx,
				`SELECT aff_quota::double precision FROM user_affiliates WHERE user_id = $1 FOR UPDATE`,
				a.inviterID)
			if err != nil {
				return fmt.Errorf("lock inviter quota for clawback: %w", err)
			}
			if !quotaRows.Next() {
				_ = quotaRows.Close()
				return fmt.Errorf("lock inviter quota for clawback: inviter %d not found", a.inviterID)
			}
			if err := quotaRows.Scan(&available); err != nil {
				_ = quotaRows.Close()
				return fmt.Errorf("lock inviter quota for clawback: %w", err)
			}
			_ = quotaRows.Close()
			clawedBack := want
			if clawedBack > available {
				clawedBack = available
			}
			if clawedBack <= 0 {
				continue
			}
			if _, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota - $1, updated_at = NOW()
WHERE user_id = $2`, clawedBack, a.inviterID); err != nil {
				return fmt.Errorf("claw back quota: %w", err)
			}
			if _, err := txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, source_user_id, source_order_id, created_at, updated_at)
SELECT $1, '`+service.AffiliateLedgerActionClawback+`', $2, NULL, $3, NOW(), NOW()
WHERE EXISTS (SELECT 1 FROM user_affiliates WHERE user_id = $1)`,
				a.inviterID, clawedBack, orderID); err != nil {
				return fmt.Errorf("insert affiliate clawback ledger: %w", err)
			}
			clawed += clawedBack
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return clawed, nil
}

// AccrueRegistrationReward 发放邀请注册奖励：被邀请人成功注册后，立即计入邀请人的
// 可用 affiliate 配额（aff_quota，冻结 0 小时），并记录一条 action='register_reward' 的账本。
// amount <= 0 时直接跳过（视为未启用）。该操作在 BindInviterByCode 绑定成功后调用，
// 每个被邀请人仅触发一次（邀请关系绑定是一次性的）。
func (r *affiliateRepository) AccrueRegistrationReward(ctx context.Context, inviterID, inviteeUserID int64, amount float64) (bool, error) {
	if amount <= 0 {
		return false, nil
	}
	if inviterID <= 0 || inviteeUserID <= 0 {
		return false, nil
	}

	var applied bool
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, inviterID); err != nil {
			return fmt.Errorf("ensure inviter affiliate profile: %w", err)
		}
		res, err := txClient.ExecContext(txCtx,
			"UPDATE user_affiliates SET aff_quota = aff_quota + $1, aff_history_quota = aff_history_quota + $1, updated_at = NOW() WHERE user_id = $2",
			amount, inviterID)
		if err != nil {
			return err
		}
		if affected, _ := res.RowsAffected(); affected == 0 {
			applied = false
			return nil
		}
		if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, source_user_id, created_at, updated_at)
VALUES ($1, '`+service.AffiliateLedgerActionRegisterReward+`', $2, $3, NOW(), NOW())`,
			inviterID, amount, inviteeUserID); err != nil {
			return fmt.Errorf("insert register reward ledger: %w", err)
		}
		applied = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return applied, nil
}

func (r *affiliateRepository) GetAccruedRebateFromInvitee(ctx context.Context, inviterID, inviteeUserID int64) (float64, error) {
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx,
		`SELECT COALESCE(SUM(amount), 0)::double precision FROM user_affiliate_ledger WHERE user_id = $1 AND source_user_id = $2 AND action = 'accrue'`,
		inviterID, inviteeUserID)
	if err != nil {
		return 0, fmt.Errorf("query accrued rebate from invitee: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var total float64
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	return total, rows.Close()
}

func (r *affiliateRepository) GetCompletedRechargeTotal(ctx context.Context, userID int64) (float64, error) {
	if userID <= 0 {
		return 0, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
SELECT COALESCE(SUM(
    CASE
        WHEN order_type = 'balance' AND bonus_amount >= amount THEN 0
        WHEN order_type = 'balance' AND bonus_amount > 0 THEN amount - bonus_amount
        ELSE amount
    END
), 0)::double precision
FROM payment_orders
WHERE user_id = $1
  AND status = 'COMPLETED'
  AND paid_at IS NOT NULL
  AND order_type IN ('balance', 'subscription')`, userID)
	if err != nil {
		return 0, fmt.Errorf("query completed recharge total: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var total float64
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	return total, rows.Close()
}

func (r *affiliateRepository) GetAccruedRebateTotal(ctx context.Context, inviterID int64) (float64, error) {
	if inviterID <= 0 {
		return 0, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx,
		`SELECT COALESCE(SUM(amount), 0)::double precision FROM user_affiliate_ledger WHERE user_id = $1 AND action = 'accrue'`,
		inviterID)
	if err != nil {
		return 0, fmt.Errorf("query accrued rebate total: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var total float64
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	return total, rows.Close()
}

func (r *affiliateRepository) ThawFrozenQuota(ctx context.Context, userID int64) (float64, error) {
	var thawed float64
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		var err error
		thawed, err = thawFrozenQuotaTx(txCtx, txClient, userID)
		return err
	})
	return thawed, err
}

// thawFrozenQuotaTx moves matured frozen quota to available quota within an existing tx.
func thawFrozenQuotaTx(txCtx context.Context, txClient *dbent.Client, userID int64) (float64, error) {
	rows, err := txClient.QueryContext(txCtx, `
WITH matured AS (
    UPDATE user_affiliate_ledger
    SET frozen_until = NULL, updated_at = NOW()
    WHERE user_id = $1
      AND frozen_until IS NOT NULL
      AND frozen_until <= NOW()
    RETURNING amount
)
SELECT COALESCE(SUM(amount), 0) FROM matured`, userID)
	if err != nil {
		return 0, fmt.Errorf("thaw frozen quota: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var thawed float64
	if rows.Next() {
		if err := rows.Scan(&thawed); err != nil {
			return 0, err
		}
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if thawed <= 0 {
		return 0, nil
	}

	_, err = txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota + $1,
    aff_frozen_quota = GREATEST(aff_frozen_quota - $1, 0),
    updated_at = NOW()
WHERE user_id = $2`, thawed, userID)
	if err != nil {
		return 0, fmt.Errorf("move thawed quota: %w", err)
	}
	return thawed, nil
}

func (r *affiliateRepository) TransferQuotaToBalance(ctx context.Context, userID int64) (float64, float64, error) {
	var transferred float64
	var newBalance float64

	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}

		// Thaw any matured frozen quota before transfer.
		if _, err := thawFrozenQuotaTx(txCtx, txClient, userID); err != nil {
			return fmt.Errorf("thaw before transfer: %w", err)
		}

		rows, err := txClient.QueryContext(txCtx, `
WITH claimed AS (
	SELECT aff_quota::double precision AS amount
	FROM user_affiliates
	WHERE user_id = $1
	  AND aff_quota > 0
	FOR UPDATE
),
cleared AS (
	UPDATE user_affiliates ua
	SET aff_quota = 0,
	    updated_at = NOW()
	FROM claimed c
	WHERE ua.user_id = $1
	RETURNING c.amount
)
SELECT amount
FROM cleared`, userID)
		if err != nil {
			return fmt.Errorf("claim affiliate quota: %w", err)
		}

		if !rows.Next() {
			_ = rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			return service.ErrAffiliateQuotaEmpty
		}
		if err := rows.Scan(&transferred); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if transferred <= 0 {
			return service.ErrAffiliateQuotaEmpty
		}

		// 邀请返利提现只是把已赚取的佣金转到余额，不是用户充值：
		// 不要累加到 total_recharged，否则会被误判为「充过值」。
		affected, err := txClient.User.Update().
			Where(user.IDEQ(userID)).
			AddBalance(transferred).
			Save(txCtx)
		if err != nil {
			return fmt.Errorf("credit user balance by affiliate quota: %w", err)
		}
		if affected == 0 {
			return service.ErrUserNotFound
		}

		newBalance, err = queryUserBalance(txCtx, txClient, userID)
		if err != nil {
			return err
		}

		snapshot, err := queryAffiliateTransferSnapshot(txCtx, txClient, userID)
		if err != nil {
			return err
		}

		if _, err = txClient.ExecContext(txCtx, `
INSERT INTO user_affiliate_ledger (
    user_id,
    action,
    amount,
    source_user_id,
    balance_after,
    aff_quota_after,
    aff_frozen_quota_after,
    aff_history_quota_after,
    created_at,
    updated_at
)
VALUES ($1, 'transfer', $2, NULL, $3, $4, $5, $6, NOW(), NOW())`,
			userID,
			transferred,
			snapshot.BalanceAfter,
			snapshot.AvailableQuotaAfter,
			snapshot.FrozenQuotaAfter,
			snapshot.HistoryQuotaAfter,
		); err != nil {
			return fmt.Errorf("insert affiliate transfer ledger: %w", err)
		}

		return nil
	})
	if err != nil {
		return 0, 0, err
	}

	return transferred, newBalance, nil
}

// WithdrawQuota 登记一笔线下提现。operationID 标识一次登记：同一事务内先以
// operation_id 唯一约束写入占位流水，同标识的流水已存在时不重复扣减，用户与金额
// 一致则返回该流水记录的结果（Replayed=true），不一致返回
// ErrIdempotencyKeyConflict。占位成功后先解冻已到期的冻结额度，再以
// aff_quota >= amount 为条件原子扣减并补写额度快照。可提取额度不足或用户没有
// 返利档案时返回 ErrAffiliateQuotaInsufficient，占位随事务回滚，不占用该标识。
func (r *affiliateRepository) WithdrawQuota(ctx context.Context, userID int64, amount float64, operationID string) (*service.AffiliateWithdrawResult, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	if amount <= 0 {
		return nil, service.ErrAffiliateWithdrawAmountInvalid
	}
	if operationID == "" {
		return nil, service.ErrIdempotencyKeyRequired
	}

	var result *service.AffiliateWithdrawResult
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		ledgerID, claimed, err := claimAffiliateWithdrawLedger(txCtx, txClient, userID, amount, operationID)
		if err != nil {
			return err
		}
		if !claimed {
			result, err = findAffiliateWithdrawByOperation(txCtx, txClient, userID, amount, operationID)
			return err
		}

		if _, err := thawFrozenQuotaTx(txCtx, txClient, userID); err != nil {
			return fmt.Errorf("thaw before withdraw: %w", err)
		}

		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_quota = aff_quota - $1,
    updated_at = NOW()
WHERE user_id = $2
  AND aff_quota >= $1`, amount, userID)
		if err != nil {
			return fmt.Errorf("deduct affiliate quota: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("deduct affiliate quota: %w", err)
		}
		if affected == 0 {
			return service.ErrAffiliateQuotaInsufficient
		}

		snapshot, err := queryAffiliateTransferSnapshot(txCtx, txClient, userID)
		if err != nil {
			return err
		}

		if _, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliate_ledger
SET balance_after = $1,
    aff_quota_after = $2,
    aff_frozen_quota_after = $3,
    aff_history_quota_after = $4,
    updated_at = NOW()
WHERE id = $5`,
			snapshot.BalanceAfter,
			snapshot.AvailableQuotaAfter,
			snapshot.FrozenQuotaAfter,
			snapshot.HistoryQuotaAfter,
			ledgerID,
		); err != nil {
			return fmt.Errorf("record affiliate withdraw snapshot: %w", err)
		}

		result = &service.AffiliateWithdrawResult{
			LedgerID:            ledgerID,
			UserID:              userID,
			Amount:              amount,
			AvailableQuotaAfter: snapshot.AvailableQuotaAfter,
			FrozenQuotaAfter:    snapshot.FrozenQuotaAfter,
			HistoryQuotaAfter:   snapshot.HistoryQuotaAfter,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// claimAffiliateWithdrawLedger 为有返利档案的用户写入一条带 operation_id 的
// withdraw 占位流水。同标识的流水已存在或用户没有返利档案时 claimed 为 false。
// 同标识的并发事务在唯一索引上等待先写入者结束：先写入者提交后返回 claimed=false，
// 回滚后本事务继续写入。
func claimAffiliateWithdrawLedger(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64, operationID string) (int64, bool, error) {
	rows, err := client.QueryContext(ctx, `
INSERT INTO user_affiliate_ledger (user_id, action, amount, operation_id, created_at, updated_at)
SELECT ua.user_id, 'withdraw', $2, $3, NOW(), NOW()
FROM user_affiliates ua
WHERE ua.user_id = $1
ON CONFLICT (operation_id) WHERE operation_id IS NOT NULL DO NOTHING
RETURNING id`, userID, amount, operationID)
	if err != nil {
		return 0, false, fmt.Errorf("claim affiliate withdraw ledger: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, false, fmt.Errorf("claim affiliate withdraw ledger: %w", err)
		}
		return 0, false, nil
	}
	var ledgerID int64
	if err := rows.Scan(&ledgerID); err != nil {
		return 0, false, err
	}
	return ledgerID, true, rows.Close()
}

// findAffiliateWithdrawByOperation 读取 operation_id 已对应的线下提现流水，
// 用户与金额一致时返回该流水记录的登记结果（Replayed=true），不一致返回
// ErrIdempotencyKeyConflict；没有对应流水说明用户没有返利档案，返回
// ErrAffiliateQuotaInsufficient。
func findAffiliateWithdrawByOperation(ctx context.Context, client affiliateQueryExecer, userID int64, amount float64, operationID string) (*service.AffiliateWithdrawResult, error) {
	rows, err := client.QueryContext(ctx, `
SELECT id,
       user_id = $2 AND action = 'withdraw' AND amount = CAST($3 AS DECIMAL(20,8)),
       user_id,
       amount::double precision,
       COALESCE(aff_quota_after, 0)::double precision,
       COALESCE(aff_frozen_quota_after, 0)::double precision,
       COALESCE(aff_history_quota_after, 0)::double precision
FROM user_affiliate_ledger
WHERE operation_id = $1`, operationID, userID, amount)
	if err != nil {
		return nil, fmt.Errorf("query affiliate withdraw by operation: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("query affiliate withdraw by operation: %w", err)
		}
		return nil, service.ErrAffiliateQuotaInsufficient
	}
	var sameRequest bool
	result := &service.AffiliateWithdrawResult{Replayed: true}
	if err := rows.Scan(
		&result.LedgerID,
		&sameRequest,
		&result.UserID,
		&result.Amount,
		&result.AvailableQuotaAfter,
		&result.FrozenQuotaAfter,
		&result.HistoryQuotaAfter,
	); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if !sameRequest {
		return nil, service.ErrIdempotencyKeyConflict
	}
	return result, nil
}

// ListInvitees 返回邀请人从各被邀请人处获得的**逐笔返利记录**（不是每人一行汇总）。
//
// 粒度：一条 user_affiliate_ledger = 一行，因此同一个被邀请人可能出现多行
// ——注册时的邀请返利（action='register_reward'）+ 每次充值的充值返利（action='accrue'）。
//
// 过滤：JOIN 条件 `ua.inviter_id = ual.user_id` 同时保证
//  1. 只取当前邀请人（ual.user_id）名下的账本；
//  2. 账本的 source_user_id 确实绑定在邀请人名下（邀请关系未被解绑/改写）；
//  3. 从未产生返利的被邀请人不会出现（inner join 天然排除，无需额外 having 判断）。
//
// 排除项：action='transfer'（提现到余额）不是返利，且 source_user_id 为 NULL。
func (r *affiliateRepository) ListInvitees(ctx context.Context, inviterID int64, limit int) ([]service.AffiliateInvitee, error) {
	if limit <= 0 {
		// 复用 service 侧同一个常量，避免两处各写一个数字后悄悄漂移。
		limit = service.AffiliateInviteeRecordLimit
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
SELECT u.id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ual.id,
       ual.action,
       ual.amount::double precision,
       ual.created_at,
       COALESCE(u.created_at, ua.created_at) AS joined_at
FROM user_affiliate_ledger ual
JOIN user_affiliates ua
       ON ua.user_id = ual.source_user_id
      AND ua.inviter_id = ual.user_id
JOIN users u ON u.id = ua.user_id
WHERE ual.user_id = $1
  AND ual.source_user_id IS NOT NULL
  AND ual.action IN ('`+service.AffiliateLedgerActionAccrue+`', '`+service.AffiliateLedgerActionRegisterReward+`')
ORDER BY ual.created_at DESC, ual.id DESC
LIMIT $2`, inviterID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	invitees := make([]service.AffiliateInvitee, 0)
	for rows.Next() {
		var item service.AffiliateInvitee
		var action string
		if err := rows.Scan(&item.UserID, &item.Email, &item.Username, &item.LedgerID, &action, &item.Amount, &item.CreatedAt, &item.JoinedAt); err != nil {
			return nil, err
		}
		// 未知 action 理论上不会出现（SQL 已过滤），保留防御：无类型的记录不展示。
		if rebateType := service.AffiliateLedgerRebateType(action); rebateType != "" {
			item.RebateType = rebateType
		} else {
			continue
		}
		invitees = append(invitees, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return invitees, nil
}

func (r *affiliateRepository) ListAffiliateInviteRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateInviteRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "ua.created_at", []string{
		"inviter.email", "inviter.username", "invitee.email", "invitee.username",
		"ua.inviter_id::text", "ua.user_id::text", "inviter_aff.aff_code",
	})

	total, err := queryAffiliateRecordCount(ctx, client, `
SELECT COUNT(*)
FROM user_affiliates ua
JOIN users invitee ON invitee.id = ua.user_id
JOIN users inviter ON inviter.id = ua.inviter_id
JOIN user_affiliates inviter_aff ON inviter_aff.user_id = ua.inviter_id
`+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"inviter":      "inviter.email",
		"invitee":      "invitee.email",
		"aff_code":     "inviter_aff.aff_code",
		"total_rebate": "total_rebate",
		"created_at":   "ua.created_at",
		// 一行 = (邀请人, 被邀请人) 一对，两个 id 合起来才唯一
	}, "ua.created_at", "ua.inviter_id DESC, ua.user_id DESC")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT ua.inviter_id,
       COALESCE(inviter.email, ''),
       COALESCE(inviter.username, ''),
       ua.user_id,
       COALESCE(invitee.email, ''),
       COALESCE(invitee.username, ''),
       COALESCE(inviter_aff.aff_code, ''),
       COALESCE(SUM(ual.amount) FILTER (WHERE ual.action = '`+service.AffiliateLedgerActionRegisterReward+`'), 0)::double precision AS invite_rebate,
       COALESCE(SUM(ual.amount) FILTER (WHERE ual.action = '`+service.AffiliateLedgerActionAccrue+`'), 0)::double precision AS recharge_rebate,
       COALESCE(SUM(ual.amount), 0)::double precision AS total_rebate,
       ua.created_at
FROM user_affiliates ua
JOIN users invitee ON invitee.id = ua.user_id
JOIN users inviter ON inviter.id = ua.inviter_id
JOIN user_affiliates inviter_aff ON inviter_aff.user_id = ua.inviter_id
LEFT JOIN user_affiliate_ledger ual
       ON ual.user_id = ua.inviter_id
      AND ual.source_user_id = ua.user_id
      AND ual.action IN ('`+service.AffiliateLedgerActionAccrue+`', '`+service.AffiliateLedgerActionRegisterReward+`')
`+where+`
GROUP BY ua.inviter_id, inviter.email, inviter.username, ua.user_id, invitee.email, invitee.username, inviter_aff.aff_code, ua.created_at
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateInviteRecord, 0)
	for rows.Next() {
		var item service.AffiliateInviteRecord
		if err := rows.Scan(
			&item.InviterID,
			&item.InviterEmail,
			&item.InviterUsername,
			&item.InviteeID,
			&item.InviteeEmail,
			&item.InviteeUsername,
			&item.AffCode,
			&item.InviteRebate,
			&item.RechargeRebate,
			&item.TotalRebate,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *affiliateRepository) ListAffiliateRebateRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateRebateRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "ual.created_at", []string{
		"inviter.email", "inviter.username", "invitee.email", "invitee.username",
		"po.id::text", "po.out_trade_no", "po.payment_type", "po.status",
	})
	// 邀请返利（注册奖励）没有 source_order_id，因此这里用 LEFT JOIN：
	// 订单相关列对注册奖励为 NULL，前端按 rebate_type 展示占位符。
	// 被邀请人账号删除后 source_user_id 可能为 NULL，这两类行都保留。
	// 排序统一走 buildAffiliateRecordOrderBy，已带 NULLS LAST，不会让空订单行浮到顶部。
	baseJoin := `
FROM user_affiliate_ledger ual
JOIN users inviter ON inviter.id = ual.user_id
LEFT JOIN users invitee ON invitee.id = ual.source_user_id
LEFT JOIN payment_orders po ON po.id = ual.source_order_id
WHERE ual.action IN ('` + service.AffiliateLedgerActionAccrue + `', '` + service.AffiliateLedgerActionRegisterReward + `')`
	if where != "" {
		where = strings.Replace(where, "WHERE ", " AND ", 1)
	}

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"order":         "po.id",
		"inviter":       "inviter.email",
		"invitee":       "invitee.email",
		"order_amount":  "po.amount",
		"pay_amount":    "po.pay_amount",
		"rebate_amount": "ual.amount",
		"payment_type":  "po.payment_type",
		"order_status":  "po.status",
		"created_at":    "ual.created_at",
	}, "ual.created_at", "ual.id DESC")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT po.id,
       COALESCE(po.out_trade_no, ''),
       ual.user_id,
       COALESCE(inviter.email, ''),
       COALESCE(inviter.username, ''),
       ual.source_user_id,
       COALESCE(invitee.email, ''),
       COALESCE(invitee.username, ''),
       po.amount::double precision,
       po.pay_amount::double precision,
       ual.amount::double precision,
       COALESCE(po.payment_type, ''),
       COALESCE(po.status, ''),
       ual.action,
       ual.created_at
`+baseJoin+where+`
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateRebateRecord, 0)
	for rows.Next() {
		var item service.AffiliateRebateRecord
		var orderID sql.NullInt64
		var inviteeID sql.NullInt64
		var orderAmount sql.NullFloat64
		var payAmount sql.NullFloat64
		var action string
		if err := rows.Scan(
			&orderID,
			&item.OutTradeNo,
			&item.InviterID,
			&item.InviterEmail,
			&item.InviterUsername,
			&inviteeID,
			&item.InviteeEmail,
			&item.InviteeUsername,
			&orderAmount,
			&payAmount,
			&item.RebateAmount,
			&item.PaymentType,
			&item.OrderStatus,
			&action,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.OrderID = nullableInt64Ptr(orderID)
		item.InviteeID = nullableInt64Ptr(inviteeID)
		item.OrderAmount = nullableFloat64Ptr(orderAmount)
		item.PayAmount = nullableFloat64Ptr(payAmount)
		item.RebateType = service.AffiliateLedgerRebateType(action)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *affiliateRepository) ListAffiliateTransferRecords(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateTransferRecord, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "ual.created_at", []string{
		"u.email", "u.username", "u.id::text",
	})
	baseJoin := `
FROM user_affiliate_ledger ual
JOIN users u ON u.id = ual.user_id
WHERE ual.action IN ('transfer', 'withdraw')`
	if where != "" {
		where = strings.Replace(where, "WHERE ", " AND ", 1)
	}

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"user":                  "u.email",
		"action":                "ual.action",
		"amount":                "ual.amount",
		"balance_after":         "ual.balance_after",
		"available_quota_after": "ual.aff_quota_after",
		"frozen_quota_after":    "ual.aff_frozen_quota_after",
		"history_quota_after":   "ual.aff_history_quota_after",
		"created_at":            "ual.created_at",
	}, "ual.created_at", "ual.id DESC")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT ual.id,
       ual.action,
       ual.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ual.amount::double precision,
       ual.balance_after::double precision,
       ual.aff_quota_after::double precision,
       ual.aff_frozen_quota_after::double precision,
       ual.aff_history_quota_after::double precision,
       ual.created_at
`+baseJoin+where+`
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateTransferRecord, 0)
	for rows.Next() {
		var item service.AffiliateTransferRecord
		var balanceAfter sql.NullFloat64
		var availableQuotaAfter sql.NullFloat64
		var frozenQuotaAfter sql.NullFloat64
		var historyQuotaAfter sql.NullFloat64
		if err := rows.Scan(
			&item.LedgerID,
			&item.Action,
			&item.UserID,
			&item.UserEmail,
			&item.Username,
			&item.Amount,
			&balanceAfter,
			&availableQuotaAfter,
			&frozenQuotaAfter,
			&historyQuotaAfter,
			&item.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		item.BalanceAfter = nullableFloat64Ptr(balanceAfter)
		item.AvailableQuotaAfter = nullableFloat64Ptr(availableQuotaAfter)
		item.FrozenQuotaAfter = nullableFloat64Ptr(frozenQuotaAfter)
		item.HistoryQuotaAfter = nullableFloat64Ptr(historyQuotaAfter)
		item.SnapshotAvailable = balanceAfter.Valid &&
			availableQuotaAfter.Valid &&
			frozenQuotaAfter.Valid &&
			historyQuotaAfter.Valid
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *affiliateRepository) GetAffiliateUserOverview(ctx context.Context, userID int64) (*service.AffiliateUserOverview, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, affiliateUserOverviewSQL, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrUserNotFound
	}

	var overview service.AffiliateUserOverview
	var customRate float64
	var hasCustomRate bool
	if err := rows.Scan(
		&overview.UserID,
		&overview.Email,
		&overview.Username,
		&overview.AffCode,
		&customRate,
		&hasCustomRate,
		&overview.InvitedCount,
		&overview.RebatedInviteeCount,
		&overview.AvailableQuota,
		&overview.HistoryQuota,
	); err != nil {
		return nil, err
	}
	if hasCustomRate {
		overview.RebateRatePercent = customRate
		overview.RebateRateCustom = true
	}
	return &overview, rows.Err()
}

func buildAffiliateRecordWhere(filter service.AffiliateRecordFilter, timeColumn string, searchColumns []string) (string, []any) {
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if filter.StartAt != nil {
		args = append(args, *filter.StartAt)
		clauses = append(clauses, fmt.Sprintf("%s >= $%d", timeColumn, len(args)))
	}
	if filter.EndAt != nil {
		args = append(args, *filter.EndAt)
		clauses = append(clauses, fmt.Sprintf("%s <= $%d", timeColumn, len(args)))
	}
	search := strings.TrimSpace(filter.Search)
	if search != "" && len(searchColumns) > 0 {
		args = append(args, "%"+escapeLikeWildcards(strings.ToLower(search))+"%")
		parts := make([]string, 0, len(searchColumns))
		for _, col := range searchColumns {
			parts = append(parts, fmt.Sprintf("LOWER(%s) LIKE $%d ESCAPE '\\'", col, len(args)))
		}
		clauses = append(clauses, "("+strings.Join(parts, " OR ")+")")
	}
	if len(clauses) == 0 {
		return "", args
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

// buildAffiliateRecordOrderBy 生成 ORDER BY 子句。
//
// tiebreaker 必须传，且必须是结果集里唯一的列（通常是主键），
// 需自带排序方向（按原样拼接，不额外追加 DESC）：
// 排序键天然可能重复（同一秒写入的多条账本、同一天的多个用户），而 Postgres
// **不保证**等值排序键内部的顺序稳定——大表走并行计划时（Gather Merge + Sort）
// 每次执行的行序都可能不同，LIMIT/OFFSET 翻页就会出现「同一行出现在两页」和
// 「另一行永远取不到」。实测 5000 行 created_at 完全相同的账本，按 100 行/页
// 取 50 页：无 tiebreaker 只拿到 4977 个不同 id（丢 23 行），加上 ual.id 后 5000 行完整。
func buildAffiliateRecordOrderBy(filter service.AffiliateRecordFilter, sortColumns map[string]string, fallbackColumn, tiebreaker string) string {
	column := sortColumns[filter.SortBy]
	if column == "" {
		column = fallbackColumn
	}
	direction := "DESC"
	if !filter.SortDesc {
		direction = "ASC"
	}
	orderBy := "ORDER BY " + column + " " + direction + " NULLS LAST"
	if tb := strings.TrimSpace(tiebreaker); tb != "" {
		orderBy += ", " + tb
	}
	return orderBy
}

func queryAffiliateRecordCount(ctx context.Context, client affiliateQueryExecer, query string, args ...any) (int64, error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

// affiliateRelationDescendantRowCap 下游结果行数上限：一个头部邀请人可能有成百上千后代，
// 全量返回既拖慢页面也没有可读性，超出即置 ChainTruncated 提示管理员缩小范围。
const affiliateRelationDescendantRowCap = 500

// GetInviteRelations 追溯一个用户的完整邀请关系：上游链路 + 下游后代。
//
// 数据模型只有 user_affiliates.inviter_id 一个单亲指针，所以两个方向都靠
// WITH RECURSIVE 拼接：
//   - 上溯：从直接邀请人一路走到链路顶端，depth 递增，最多 maxDepth 层（防脏数据成环）；
//   - 下溯：从直接邀请的人一层层往下，最多 maxDepth 层，行数另受 cap 限制。
//
// 金额口径：RebateAmount 是该用户给**直接上级**贡献的返利合计。返利只向上走一级，
// 所以只有 depth=1 的金额才真正进了查询用户的口袋，深层节点的金额归属各自的直接上级。
func (r *affiliateRepository) GetInviteRelations(ctx context.Context, userID int64, maxDepth int) (*service.AffiliateInviteRelation, error) {
	if userID <= 0 {
		return nil, service.ErrUserNotFound
	}
	if maxDepth <= 0 {
		maxDepth = service.AffiliateInviteRelationMaxDepth
	}
	client := clientFromContext(ctx, r.client)

	rel := &service.AffiliateInviteRelation{
		Ancestors:   make([]service.AffiliateRelationNode, 0),
		Descendants: make([]service.AffiliateRelationNode, 0),
	}

	// 查询用户本人 + 直接邀请人 + 档案建立时间（档案是懒创建的，可能不存在）。
	var (
		inviterID     sql.NullInt64
		inviterEmail  sql.NullString
		inviterName   sql.NullString
		inviterJoined sql.NullTime
		inviterDelAt  sql.NullTime
		inviterLastAt sql.NullTime
		inviterLooked sql.NullInt64
		boundAt       sql.NullTime
	)
	var userDelAt sql.NullTime
	var userLastAt sql.NullTime
	var userRecharged, inviterRecharged sql.NullBool
	rows, err := client.QueryContext(ctx, `
SELECT u.id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       u.created_at,
       (SELECT MAX(ul.created_at) FROM usage_logs ul WHERE ul.user_id = u.id),
       u.deleted_at,
       u.looked_count,
       u.total_recharged::double precision,
       EXISTS (SELECT 1 FROM payment_orders po WHERE po.user_id = u.id AND po.paid_at IS NOT NULL AND po.status IN ('PAID', 'RECHARGING', 'COMPLETED')) AS recharged,
       ua.inviter_id,
       ua.created_at,
       iu.email,
       iu.username,
       iu.created_at,
       (SELECT MAX(il.created_at) FROM usage_logs il WHERE il.user_id = iu.id),
       iu.deleted_at,
       iu.looked_count,
       EXISTS (SELECT 1 FROM payment_orders po WHERE po.user_id = iu.id AND po.paid_at IS NOT NULL AND po.status IN ('PAID', 'RECHARGING', 'COMPLETED')) AS inviter_recharged
FROM users u
LEFT JOIN user_affiliates ua ON ua.user_id = u.id
LEFT JOIN users iu ON iu.id = ua.inviter_id
WHERE u.id = $1
LIMIT 1`, userID)
	if err != nil {
		return nil, err
	}
	found := rows.Next()
	if found {
		err = rows.Scan(
			&rel.User.UserID, &rel.User.Email, &rel.User.Username, &rel.User.CreatedAt, &userLastAt, &userDelAt,
			&rel.User.LookedCount, &rel.User.TotalRecharged, &userRecharged,
			&inviterID, &boundAt, &inviterEmail, &inviterName, &inviterJoined, &inviterLastAt, &inviterDelAt,
			&inviterLooked, &inviterRecharged,
		)
		if userRecharged.Valid {
			rel.User.Recharged = userRecharged.Bool
		}
	}
	scanErr := rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	if scanErr != nil {
		return nil, scanErr
	}
	if !found {
		return nil, service.ErrUserNotFound
	}
	if userLastAt.Valid {
		t := userLastAt.Time
		rel.User.LastUsedAt = &t
	}
	if userDelAt.Valid {
		t := userDelAt.Time
		rel.User.DeletedAt = &t
	}
	if boundAt.Valid {
		v := boundAt.Time
		rel.BoundAt = &v
	}
	if inviterID.Valid && inviterID.Int64 > 0 {
		var delPtr *time.Time
		if inviterDelAt.Valid {
			t := inviterDelAt.Time
			delPtr = &t
		}
		var lastPtr *time.Time
		if inviterLastAt.Valid {
			t := inviterLastAt.Time
			lastPtr = &t
		}
		rel.Inviter = &service.AffiliateRelationUser{
			UserID:      inviterID.Int64,
			Email:       inviterEmail.String,
			Username:    inviterName.String,
			CreatedAt:   inviterJoined.Time,
			LastUsedAt:  lastPtr,
			DeletedAt:   delPtr,
			LookedCount: int(inviterLooked.Int64),
			Recharged:   inviterRecharged.Bool,
		}
	}

	// 上溯：链路顶端 → 直接邀请人（ORDER BY depth DESC 让最远祖排在最前）。
	ancestorRows, err := client.QueryContext(ctx, `
WITH RECURSIVE up AS (
    SELECT ua.inviter_id AS user_id, 1 AS depth
    FROM user_affiliates ua
    WHERE ua.user_id = $1 AND ua.inviter_id IS NOT NULL
    UNION ALL
    SELECT ua.inviter_id, up.depth + 1
    FROM up
    JOIN user_affiliates ua ON ua.user_id = up.user_id
    WHERE up.depth < $2 AND ua.inviter_id IS NOT NULL
)
SELECT u.id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       u.created_at,
       (SELECT MAX(ul.created_at) FROM usage_logs ul WHERE ul.user_id = u.id),
       u.deleted_at,
       up.depth,
       u.looked_count,
       EXISTS (SELECT 1 FROM payment_orders po WHERE po.user_id = u.id AND po.paid_at IS NOT NULL AND po.status IN ('PAID', 'RECHARGING', 'COMPLETED')) AS recharged
FROM up
JOIN users u ON u.id = up.user_id
ORDER BY up.depth DESC`, userID, maxDepth)
	if err != nil {
		return nil, err
	}
	for ancestorRows.Next() {
		var node service.AffiliateRelationNode
		var delAt, lastAt sql.NullTime
		if err := ancestorRows.Scan(&node.UserID, &node.Email, &node.Username, &node.CreatedAt, &lastAt, &delAt, &node.Depth, &node.LookedCount, &node.Recharged); err != nil {
			_ = ancestorRows.Close()
			return nil, err
		}
		if lastAt.Valid {
			t := lastAt.Time
			node.LastUsedAt = &t
		}
		if delAt.Valid {
			t := delAt.Time
			node.DeletedAt = &t
		}
		rel.Ancestors = append(rel.Ancestors, node)
	}
	if err := ancestorRows.Close(); err != nil {
		return nil, err
	}
	if err := ancestorRows.Err(); err != nil {
		return nil, err
	}
	// 结果是按 depth DESC 排的：ancestors[0] 是链路最顶端（depth 最大）。
	// 它已经顶到深度上限 → 上面可能还有人没查出来。
	if n := len(rel.Ancestors); n > 0 && rel.Ancestors[0].Depth >= maxDepth {
		rel.ChainTruncated = true
	}

	// 下溯：直接邀请的人（depth=1）→ 逐层往下。
	// 返利金额子查询是整表按 source_user_id 聚合（不按后代集合裁剪，保持 SQL 简单且可预测），
	// 依赖迁移 239 的 (source_user_id, action) 索引走索引扫描，而不是全表堆扫描。
	descendantRows, err := client.QueryContext(ctx, `
WITH RECURSIVE down AS (
    SELECT ua.user_id, 1 AS depth
    FROM user_affiliates ua
    WHERE ua.inviter_id = $1
    UNION ALL
    SELECT ua.user_id, down.depth + 1
    FROM down
    JOIN user_affiliates ua ON ua.inviter_id = down.user_id
    WHERE down.depth < $2
)
SELECT u.id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       u.created_at,
       (SELECT MAX(ul.created_at) FROM usage_logs ul WHERE ul.user_id = u.id),
       u.deleted_at,
       d.depth,
       COALESCE(r.rebate_total, 0)::double precision,
       u.looked_count,
       EXISTS (SELECT 1 FROM payment_orders po WHERE po.user_id = u.id AND po.paid_at IS NOT NULL AND po.status IN ('PAID', 'RECHARGING', 'COMPLETED')) AS recharged
FROM down d
JOIN users u ON u.id = d.user_id
LEFT JOIN (
    SELECT source_user_id, SUM(amount) AS rebate_total
    FROM user_affiliate_ledger
    WHERE action IN ('`+service.AffiliateLedgerActionAccrue+`', '`+service.AffiliateLedgerActionRegisterReward+`')
      AND source_user_id IS NOT NULL
    GROUP BY source_user_id
) r ON r.source_user_id = d.user_id
ORDER BY d.depth ASC, u.created_at DESC
LIMIT $3`, userID, maxDepth, affiliateRelationDescendantRowCap)
	if err != nil {
		return nil, err
	}
	for descendantRows.Next() {
		var node service.AffiliateRelationNode
		var delAt, lastAt sql.NullTime
		if err := descendantRows.Scan(&node.UserID, &node.Email, &node.Username, &node.CreatedAt, &lastAt, &delAt, &node.Depth, &node.RebateAmount, &node.LookedCount, &node.Recharged); err != nil {
			_ = descendantRows.Close()
			return nil, err
		}
		if lastAt.Valid {
			t := lastAt.Time
			node.LastUsedAt = &t
		}
		if delAt.Valid {
			t := delAt.Time
			node.DeletedAt = &t
		}
		rel.Descendants = append(rel.Descendants, node)
	}
	if err := descendantRows.Close(); err != nil {
		return nil, err
	}
	if err := descendantRows.Err(); err != nil {
		return nil, err
	}
	rel.DescendantCount = len(rel.Descendants)
	// 两种截断都要报：行数撞到上限，或最深一层已经顶到 maxDepth（下面可能还有人）。
	if rel.DescendantCount >= affiliateRelationDescendantRowCap {
		rel.ChainTruncated = true
	}
	if n := rel.DescendantCount; n > 0 && rel.Descendants[n-1].Depth >= maxDepth {
		rel.ChainTruncated = true
	}
	return rel, nil
}

// ListUnsourcedUsers 列出没有邀请来源的账号（来路不明）。
// 口径：user_affiliates 无档案（邀请功能上线前的老账号为主）**或** 有档案但 inviter_id 为空。
func (r *affiliateRepository) ListUnsourcedUsers(ctx context.Context, filter service.AffiliateRecordFilter) ([]service.AffiliateUnsourcedUser, int64, error) {
	client := clientFromContext(ctx, r.client)
	where, args := buildAffiliateRecordWhere(filter, "u.created_at", []string{
		"u.email", "u.username", "u.id::text",
	})
	baseJoin := `
FROM users u
LEFT JOIN user_affiliates ua ON ua.user_id = u.id
WHERE ua.inviter_id IS NULL`
	if where != "" {
		where = strings.Replace(where, "WHERE ", " AND ", 1)
	}

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}

	orderBy := buildAffiliateRecordOrderBy(filter, map[string]string{
		"user_id":        "u.id",
		"email":          "u.email",
		"username":       "u.username",
		"balance":        "u.balance",
		"totalRecharged": "u.total_recharged",
		"created_at":     "u.created_at",
	}, "u.created_at", "u.id DESC")
	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, `
SELECT u.id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       u.created_at,
       u.balance::double precision,
       u.total_recharged::double precision,
       (ua.user_id IS NOT NULL) AS has_profile
`+baseJoin+where+`
`+orderBy+`
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateUnsourcedUser, 0)
	for rows.Next() {
		var item service.AffiliateUnsourcedUser
		if err := rows.Scan(
			&item.UserID,
			&item.Email,
			&item.Username,
			&item.CreatedAt,
			&item.Balance,
			&item.TotalRecharged,
			&item.HasAffiliateProfile,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// =========================
// 邀请注册 IP 关联风控
// =========================

// CountInviteesByInviterAndIP 统计某邀请人名下、注册 IP 等于 registerIP 的被邀请人数量。
// 口径：user_affiliates.inviter_id = $1 且 users.register_ip = $2（仅统计已绑定到该邀请人者）。
func (r *affiliateRepository) CountInviteesByInviterAndIP(ctx context.Context, inviterID int64, registerIP string) (int, error) {
	registerIP = strings.TrimSpace(registerIP)
	if inviterID <= 0 || registerIP == "" {
		return 0, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
SELECT COUNT(*)
FROM user_affiliates ua
JOIN users u ON u.id = ua.user_id
WHERE ua.inviter_id = $1
  AND u.register_ip = $2`, inviterID, registerIP)
	if err != nil {
		return 0, fmt.Errorf("count invitees by inviter and ip: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

// CreateAffiliateGuardEvent 记录一条待审核风控事件。invitee_id 唯一，重复触发时返回 false（幂等）。
func (r *affiliateRepository) CreateAffiliateGuardEvent(ctx context.Context, inviteeID, inviterID int64, registerIP, reason string) (bool, error) {
	if inviteeID <= 0 || inviterID <= 0 {
		return false, nil
	}
	if strings.TrimSpace(reason) == "" {
		reason = service.AffiliateGuardReasonIPShare
	}
	client := clientFromContext(ctx, r.client)
	res, err := client.ExecContext(ctx, `
INSERT INTO affiliate_guard_events (inviter_id, invitee_id, register_ip, reason, status, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
ON CONFLICT (invitee_id) DO NOTHING`,
		inviterID, inviteeID, strings.TrimSpace(registerIP), reason, service.AffiliateGuardEventStatusPending)
	if err != nil {
		return false, fmt.Errorf("create affiliate guard event: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

const affiliateGuardEventSelect = `
SELECT e.id,
       e.inviter_id,
       COALESCE(inviter.email, ''),
       COALESCE(inviter.username, ''),
       e.invitee_id,
       COALESCE(invitee.email, ''),
       COALESCE(invitee.username, ''),
       e.register_ip,
       e.reason,
       e.status,
       e.reward_amount::double precision,
       e.reviewed_by,
       e.reviewed_at,
       e.created_at,
       e.updated_at
FROM affiliate_guard_events e
LEFT JOIN users inviter ON inviter.id = e.inviter_id
LEFT JOIN users invitee ON invitee.id = e.invitee_id`

func scanAffiliateGuardEvent(rows *sql.Rows, item *service.AffiliateGuardEvent) error {
	return rows.Scan(
		&item.ID,
		&item.InviterID,
		&item.InviterEmail,
		&item.InviterUsername,
		&item.InviteeID,
		&item.InviteeEmail,
		&item.InviteeUsername,
		&item.RegisterIP,
		&item.Reason,
		&item.Status,
		&item.RewardAmount,
		&item.ReviewedBy,
		&item.ReviewedAt,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
}

// ListAffiliateGuardEvents 分页列出风控事件，支持按状态过滤与邮箱/用户名/IP 模糊搜索。
func (r *affiliateRepository) ListAffiliateGuardEvents(ctx context.Context, filter service.AffiliateGuardEventFilter) ([]service.AffiliateGuardEvent, int64, error) {
	client := clientFromContext(ctx, r.client)

	baseJoin := `
FROM affiliate_guard_events e
LEFT JOIN users inviter ON inviter.id = e.inviter_id
LEFT JOIN users invitee ON invitee.id = e.invitee_id`
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 4)
	if filter.Status != "" {
		args = append(args, filter.Status)
		clauses = append(clauses, fmt.Sprintf("e.status = $%d", len(args)))
	}
	if filter.Search != "" {
		args = append(args, "%"+strings.ToLower(filter.Search)+"%")
		p := len(args)
		clauses = append(clauses, fmt.Sprintf("(LOWER(inviter.email) LIKE $%d OR LOWER(inviter.username) LIKE $%d OR LOWER(invitee.email) LIKE $%d OR LOWER(invitee.username) LIKE $%d OR LOWER(e.register_ip) LIKE $%d)", p, p, p, p, p))
	}
	where := ""
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	total, err := queryAffiliateRecordCount(ctx, client, "SELECT COUNT(*) "+baseJoin+where, args...)
	if err != nil {
		return nil, 0, err
	}

	args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := client.QueryContext(ctx, affiliateGuardEventSelect+`
`+where+`
ORDER BY e.created_at DESC, e.id DESC
LIMIT $`+fmt.Sprint(len(args)-1)+` OFFSET $`+fmt.Sprint(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]service.AffiliateGuardEvent, 0)
	for rows.Next() {
		var item service.AffiliateGuardEvent
		if err := scanAffiliateGuardEvent(rows, &item); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetAffiliateGuardEvent 按 id 读取单条风控事件；不存在返回 (nil, nil)。
func (r *affiliateRepository) GetAffiliateGuardEvent(ctx context.Context, id int64) (*service.AffiliateGuardEvent, error) {
	if id <= 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, affiliateGuardEventSelect+`
WHERE e.id = $1
LIMIT 1`, id)
	if err != nil {
		return nil, fmt.Errorf("get affiliate guard event: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var item service.AffiliateGuardEvent
	if err := scanAffiliateGuardEvent(rows, &item); err != nil {
		return nil, err
	}
	return &item, rows.Err()
}

// MarkAffiliateGuardEventReviewed 将 pending 事件置为终态；仅当仍为 pending 时生效。
func (r *affiliateRepository) MarkAffiliateGuardEventReviewed(ctx context.Context, id int64, status string, reviewedBy int64, rewardAmount float64) (bool, error) {
	if id <= 0 {
		return false, nil
	}
	if rewardAmount < 0 {
		rewardAmount = 0
	}
	client := clientFromContext(ctx, r.client)
	res, err := client.ExecContext(ctx, `
UPDATE affiliate_guard_events
SET status = $1,
    reward_amount = $2,
    reviewed_by = $3,
    reviewed_at = NOW(),
    updated_at = NOW()
WHERE id = $4 AND status = $5`,
		status, rewardAmount, nullableInt64Arg(&reviewedBy), id, service.AffiliateGuardEventStatusPending)
	if err != nil {
		return false, fmt.Errorf("mark affiliate guard event reviewed: %w", err)
	}
	affected, _ := res.RowsAffected()
	return affected > 0, nil
}

func (r *affiliateRepository) withTx(ctx context.Context, fn func(txCtx context.Context, txClient *dbent.Client) error) error {
	if tx := dbent.TxFromContext(ctx); tx != nil {
		return fn(ctx, tx.Client())
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("begin affiliate transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	txCtx := dbent.NewTxContext(ctx, tx)
	if err := fn(txCtx, tx.Client()); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit affiliate transaction: %w", err)
	}
	return nil
}

func ensureUserAffiliateWithClient(ctx context.Context, client affiliateQueryExecer, userID int64) (*service.AffiliateSummary, error) {
	summary, err := queryAffiliateByUserID(ctx, client, userID)
	if err == nil {
		return summary, nil
	}
	if !errors.Is(err, service.ErrAffiliateProfileNotFound) {
		return nil, err
	}

	for i := 0; i < affiliateCodeMaxAttempts; i++ {
		code, codeErr := generateAffiliateCode()
		if codeErr != nil {
			return nil, codeErr
		}
		_, insertErr := client.ExecContext(ctx, `
INSERT INTO user_affiliates (user_id, aff_code, created_at, updated_at)
VALUES ($1, $2, NOW(), NOW())
ON CONFLICT (user_id) DO NOTHING`, userID, code)
		if insertErr == nil {
			break
		}
		if isAffiliateUniqueViolation(insertErr) {
			continue
		}
		return nil, insertErr
	}

	return queryAffiliateByUserID(ctx, client, userID)
}

func queryAffiliateByUserID(ctx context.Context, client affiliateQueryExecer, userID int64) (*service.AffiliateSummary, error) {
	rows, err := client.QueryContext(ctx, `
SELECT user_id,
       aff_code,
       aff_code_custom,
       aff_rebate_rate_percent,
       inviter_id,
       aff_count,
       aff_quota::double precision,
       aff_frozen_quota::double precision,
       aff_history_quota::double precision,
       created_at,
       updated_at
FROM user_affiliates
WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAffiliateProfileNotFound
	}

	var out service.AffiliateSummary
	var inviterID sql.NullInt64
	var rebateRate sql.NullFloat64
	if err := rows.Scan(
		&out.UserID,
		&out.AffCode,
		&out.AffCodeCustom,
		&rebateRate,
		&inviterID,
		&out.AffCount,
		&out.AffQuota,
		&out.AffFrozenQuota,
		&out.AffHistoryQuota,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if inviterID.Valid {
		out.InviterID = &inviterID.Int64
	}
	if rebateRate.Valid {
		v := rebateRate.Float64
		out.AffRebateRatePercent = &v
	}
	return &out, nil
}

func queryAffiliateByCode(ctx context.Context, client affiliateQueryExecer, code string) (*service.AffiliateSummary, error) {
	rows, err := client.QueryContext(ctx, `
SELECT user_id,
       aff_code,
       aff_code_custom,
       aff_rebate_rate_percent,
       inviter_id,
       aff_count,
       aff_quota::double precision,
       aff_frozen_quota::double precision,
       aff_history_quota::double precision,
       created_at,
       updated_at
FROM user_affiliates
WHERE aff_code = $1
LIMIT 1`, strings.ToUpper(strings.TrimSpace(code)))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAffiliateProfileNotFound
	}

	var out service.AffiliateSummary
	var inviterID sql.NullInt64
	var rebateRate sql.NullFloat64
	if err := rows.Scan(
		&out.UserID,
		&out.AffCode,
		&out.AffCodeCustom,
		&rebateRate,
		&inviterID,
		&out.AffCount,
		&out.AffQuota,
		&out.AffFrozenQuota,
		&out.AffHistoryQuota,
		&out.CreatedAt,
		&out.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if inviterID.Valid {
		out.InviterID = &inviterID.Int64
	}
	if rebateRate.Valid {
		v := rebateRate.Float64
		out.AffRebateRatePercent = &v
	}
	return &out, nil
}

func queryUserBalance(ctx context.Context, client affiliateQueryExecer, userID int64) (float64, error) {
	rows, err := client.QueryContext(ctx,
		"SELECT balance::double precision FROM users WHERE id = $1 LIMIT 1",
		userID,
	)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, service.ErrUserNotFound
	}
	var balance float64
	if err := rows.Scan(&balance); err != nil {
		return 0, err
	}
	return balance, nil
}

type affiliateTransferSnapshot struct {
	BalanceAfter        float64
	AvailableQuotaAfter float64
	FrozenQuotaAfter    float64
	HistoryQuotaAfter   float64
}

func queryAffiliateTransferSnapshot(ctx context.Context, client affiliateQueryExecer, userID int64) (*affiliateTransferSnapshot, error) {
	rows, err := client.QueryContext(ctx, `
SELECT u.balance::double precision,
       ua.aff_quota::double precision,
       ua.aff_frozen_quota::double precision,
       ua.aff_history_quota::double precision
FROM users u
JOIN user_affiliates ua ON ua.user_id = u.id
WHERE u.id = $1
LIMIT 1`, userID)
	if err != nil {
		return nil, fmt.Errorf("query affiliate transfer snapshot: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrUserNotFound
	}

	var snapshot affiliateTransferSnapshot
	if err := rows.Scan(
		&snapshot.BalanceAfter,
		&snapshot.AvailableQuotaAfter,
		&snapshot.FrozenQuotaAfter,
		&snapshot.HistoryQuotaAfter,
	); err != nil {
		return nil, err
	}
	return &snapshot, rows.Err()
}

func nullableFloat64Ptr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

func nullableInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func generateAffiliateCode() (string, error) {
	buf := make([]byte, affiliateCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate affiliate code: %w", err)
	}
	for i := range buf {
		buf[i] = affiliateCodeCharset[int(buf[i])%len(affiliateCodeCharset)]
	}
	return string(buf), nil
}

func isAffiliateUniqueViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return string(pqErr.Code) == "23505"
	}
	return false
}

// UpdateUserAffCode 改写用户的邀请码（自定义专属邀请码）。
// 唯一性冲突返回 ErrAffiliateCodeTaken。
func (r *affiliateRepository) UpdateUserAffCode(ctx context.Context, userID int64, newCode string) error {
	if userID <= 0 {
		return service.ErrUserNotFound
	}
	code := strings.ToUpper(strings.TrimSpace(newCode))
	if code == "" {
		return service.ErrAffiliateCodeInvalid
	}

	return r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_code = $1,
    aff_code_custom = true,
    updated_at = NOW()
WHERE user_id = $2`, code, userID)
		if err != nil {
			if isAffiliateUniqueViolation(err) {
				return service.ErrAffiliateCodeTaken
			}
			return fmt.Errorf("update aff_code: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return service.ErrUserNotFound
		}
		return nil
	})
}

// ResetUserAffCode 把 aff_code 还原为系统随机码，并清除 aff_code_custom 标记。
func (r *affiliateRepository) ResetUserAffCode(ctx context.Context, userID int64) (string, error) {
	if userID <= 0 {
		return "", service.ErrUserNotFound
	}
	var newCode string
	err := r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		for i := 0; i < affiliateCodeMaxAttempts; i++ {
			candidate, codeErr := generateAffiliateCode()
			if codeErr != nil {
				return codeErr
			}
			res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_code = $1,
    aff_code_custom = false,
    updated_at = NOW()
WHERE user_id = $2`, candidate, userID)
			if err != nil {
				if isAffiliateUniqueViolation(err) {
					continue
				}
				return fmt.Errorf("reset aff_code: %w", err)
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				return service.ErrUserNotFound
			}
			newCode = candidate
			return nil
		}
		return fmt.Errorf("reset aff_code: exhausted attempts")
	})
	if err != nil {
		return "", err
	}
	return newCode, nil
}

// SetUserRebateRate 设置或清除用户专属返利比例。ratePercent==nil 表示清除（沿用全局）。
func (r *affiliateRepository) SetUserRebateRate(ctx context.Context, userID int64, ratePercent *float64) error {
	if userID <= 0 {
		return service.ErrUserNotFound
	}
	return r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		if _, err := ensureUserAffiliateWithClient(txCtx, txClient, userID); err != nil {
			return err
		}
		// nullableArg lets us use a single UPDATE for both "set value" and
		// "clear" cases — database/sql converts nil interface{} to SQL NULL.
		res, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_rebate_rate_percent = $1,
    updated_at = NOW()
WHERE user_id = $2`, nullableArg(ratePercent), userID)
		if err != nil {
			return fmt.Errorf("set aff_rebate_rate_percent: %w", err)
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return service.ErrUserNotFound
		}
		return nil
	})
}

// BatchSetUserRebateRate 批量为多个用户设置专属比例（nil 清除）。
func (r *affiliateRepository) BatchSetUserRebateRate(ctx context.Context, userIDs []int64, ratePercent *float64) error {
	if len(userIDs) == 0 {
		return nil
	}
	return r.withTx(ctx, func(txCtx context.Context, txClient *dbent.Client) error {
		for _, uid := range userIDs {
			if uid <= 0 {
				continue
			}
			if _, err := ensureUserAffiliateWithClient(txCtx, txClient, uid); err != nil {
				return err
			}
		}
		_, err := txClient.ExecContext(txCtx, `
UPDATE user_affiliates
SET aff_rebate_rate_percent = $1,
    updated_at = NOW()
WHERE user_id = ANY($2)`, nullableArg(ratePercent), pq.Array(userIDs))
		if err != nil {
			return fmt.Errorf("batch set aff_rebate_rate_percent: %w", err)
		}
		return nil
	})
}

// nullableArg unwraps a *float64 into an interface{} suitable for SQL parameter
// binding: nil pointer → SQL NULL, non-nil → the float value.
func nullableArg(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInt64Arg(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

// ListUsersWithCustomSettings 列出有专属配置（自定义码或专属比例）的用户。
//
// 单一查询同时处理"无搜索"与"按邮箱/用户名模糊搜索"：
// 空 search 时拼接出的 LIKE 模式为 "%%"，匹配所有行；非空时按 ILIKE 子串匹配。
// 这避免了为两种情况维护两份 SQL 模板。
func (r *affiliateRepository) ListUsersWithCustomSettings(ctx context.Context, filter service.AffiliateAdminFilter) ([]service.AffiliateAdminEntry, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	likePattern := "%" + strings.TrimSpace(filter.Search) + "%"

	const baseFrom = `
FROM user_affiliates ua
JOIN users u ON u.id = ua.user_id
WHERE (ua.aff_code_custom = true OR ua.aff_rebate_rate_percent IS NOT NULL)
  AND (u.email ILIKE $1 OR u.username ILIKE $1)`

	client := clientFromContext(ctx, r.client)

	total, err := scanInt64(ctx, client, "SELECT COUNT(*)"+baseFrom, likePattern)
	if err != nil {
		return nil, 0, fmt.Errorf("count affiliate admin entries: %w", err)
	}

	listQuery := `
SELECT ua.user_id,
       COALESCE(u.email, ''),
       COALESCE(u.username, ''),
       ua.aff_code,
       ua.aff_code_custom,
       ua.aff_rebate_rate_percent,
       ua.aff_count` + baseFrom + `
ORDER BY ua.updated_at DESC
LIMIT $2 OFFSET $3`

	rows, err := client.QueryContext(ctx, listQuery, likePattern, pageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list affiliate admin entries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	entries := make([]service.AffiliateAdminEntry, 0)
	for rows.Next() {
		var e service.AffiliateAdminEntry
		var rebate sql.NullFloat64
		if err := rows.Scan(&e.UserID, &e.Email, &e.Username, &e.AffCode,
			&e.AffCodeCustom, &rebate, &e.AffCount); err != nil {
			return nil, 0, err
		}
		if rebate.Valid {
			v := rebate.Float64
			e.AffRebateRatePercent = &v
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// scanInt64 runs a query expected to return a single int64 column (e.g. COUNT).
func scanInt64(ctx context.Context, client affiliateQueryExecer, query string, args ...any) (int64, error) {
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, nil
	}
	var v int64
	if err := rows.Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

// =========================
// 邀请注册风险标记
// =========================

// CollectAffiliateRiskSignals 一次性聚合给定用户集合的全部风险原始信号。
//
// 一次查询算完所有规则所需的原始事实，判定逻辑全部放在 service 层，
// 保证实时注册路径与存量扫描走完全相同的判定口径。
//
// 参数：
//   - $1 目标用户 ID 数组
//   - $2 链深递归上限（防止异常数据形成环导致查询失控）
//   - $3 链路传染扫描半径（向上/向下各几跳）
func (r *affiliateRepository) CollectAffiliateRiskSignals(ctx context.Context, userIDs []int64) ([]service.AffiliateRiskSignal, error) {
	if len(userIDs) == 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
WITH RECURSIVE up AS (
    SELECT ua.user_id AS origin, ua.inviter_id AS node_id, 1 AS depth
    FROM user_affiliates ua
    WHERE ua.user_id = ANY($1) AND ua.inviter_id IS NOT NULL
    UNION ALL
    SELECT up.origin, ua.inviter_id, up.depth + 1
    FROM up
    JOIN user_affiliates ua ON ua.user_id = up.node_id
    WHERE up.depth < $2 AND ua.inviter_id IS NOT NULL
),
down AS (
    SELECT ua.inviter_id AS origin, ua.user_id AS node_id, 1 AS depth
    FROM user_affiliates ua
    WHERE ua.inviter_id = ANY($1)
    UNION ALL
    SELECT down.origin, ua.user_id, down.depth + 1
    FROM down
    JOIN user_affiliates ua ON ua.inviter_id = down.node_id
    WHERE down.depth < $2
),
contagion AS (
    SELECT DISTINCT x.origin
    FROM (
        SELECT origin, node_id FROM up WHERE depth <= $3
        UNION ALL
        SELECT origin, node_id FROM down WHERE depth <= $3
    ) x
    JOIN users nu ON nu.id = x.node_id AND nu.risk_level = 'abnormal'
),
burst AS (
    SELECT inviter_id, COUNT(*)::int AS cnt
    FROM user_affiliates
    WHERE inviter_id = ANY($1)
      AND created_at > NOW() - INTERVAL '24 hours'
    GROUP BY inviter_id
)
SELECT u.id,
       COALESCE(u.email, ''),
       COALESCE(u.password_hash, ''),
       COALESCE(up_agg.depth, 0),
       COALESCE(down_agg.depth, 0),
       (contagion.origin IS NOT NULL),
       COALESCE(burst.cnt, 0),
       (FLOOR(EXTRACT(EPOCH FROM NOW() - u.created_at) / 86400))::int
FROM users u
LEFT JOIN (SELECT origin, MAX(depth) AS depth FROM up GROUP BY origin) up_agg ON up_agg.origin = u.id
LEFT JOIN (SELECT origin, MAX(depth) AS depth FROM down GROUP BY origin) down_agg ON down_agg.origin = u.id
LEFT JOIN contagion ON contagion.origin = u.id
LEFT JOIN burst ON burst.inviter_id = u.id
WHERE u.id = ANY($1)`,
		pq.Array(userIDs),
		service.AffiliateRiskChainDepthMaxScan,
		service.AffiliateRiskContagionRadius,
	)
	if err != nil {
		return nil, fmt.Errorf("collect affiliate risk signals: %w", err)
	}
	defer func() { _ = rows.Close() }()

	signals := make([]service.AffiliateRiskSignal, 0, len(userIDs))
	for rows.Next() {
		var s service.AffiliateRiskSignal
		if err := rows.Scan(
			&s.UserID, &s.Email, &s.PasswordHash,
			&s.AncestorDepth, &s.DescendantDepth, &s.ChainContagion,
			&s.InvitesIn24h, &s.AccountAgeDays,
		); err != nil {
			return nil, err
		}
		signals = append(signals, s)
	}
	return signals, rows.Err()
}

// bumpUserRiskMarksSQL 批量写入风险标记，语义为「只升不降」：
// 仅当新等级不低于当前等级时才覆盖，绝不会把已标记的用户改回正常。
//
// 打标即停用：v.level = 'abnormal' 时把 status 置为 disabled，suspect 保持原 status。
// 管理员账号一律排除（WHERE 与 status CASE 两处都带 COALESCE(u.role,'') <> 'admin' 双保险）：
// 批量扫描绝不能把管理员停掉，否则会造成无法登录后台的事故。排除后 admin 也不会被
// 打上 abnormal 标记，避免其 status 被「禁止复活」保护长期锁死。
//
// 全局豁免：充过值支付过（payment_orders 真实支付成功，口径与 HasPaidRecharge
// 一致，兑换码/管理员调账/提现不算）、已人工复核放行（user_risk_review_exemptions）
// 的用户不再接受任何自动打标——这是运营尺度拍板结果，覆盖实时邀请绑定、
// 注册 IP 关联、全量扫描等所有走本 SQL 的自动链路。注意这里只挡「写标记」，
// 不撤销历史标记。提过工单不再是豁免条件：工单是任何人都能提交的动作，
// 不能作为逃避一切自动处罚的凭据。
//
// 抽成包级常量便于在不依赖真库的情况下对 SQL 安全契约做单元测试。
const bumpUserRiskMarksSQL = `
UPDATE users u
SET risk_level = v.level,
    risk_reasons = v.reasons,
    risk_updated_at = NOW(),
    status = CASE
        WHEN v.level = 'abnormal' AND COALESCE(u.role, '') <> 'admin' THEN 'disabled'
        ELSE u.status
    END
FROM unnest($1::bigint[], $2::text[], $3::text[]) AS v(id, level, reasons)
WHERE u.id = v.id
  AND v.level <> ''
  AND COALESCE(u.role, '') <> 'admin'
  AND NOT EXISTS (SELECT 1 FROM user_risk_review_exemptions e WHERE e.user_id = u.id)
  AND NOT EXISTS (SELECT 1 FROM payment_orders p
                  WHERE p.user_id = u.id AND p.paid_at IS NOT NULL
                    AND p.status IN ('PAID', 'RECHARGING', 'COMPLETED')
                    AND p.order_type IN ('balance', 'subscription'))
  AND CASE v.level WHEN 'abnormal' THEN 2 WHEN 'suspect' THEN 1 ELSE 0 END
      >= CASE COALESCE(u.risk_level, '') WHEN 'abnormal' THEN 2 WHEN 'suspect' THEN 1 ELSE 0 END`

// bumpUserRiskMarksReturningSQL 与 bumpUserRiskMarksSQL 等价，额外 RETURNING
// 「本次写入是否为新证据」的布尔标记，用于决定是否给账号发提示邮件。
//
// WHERE 已保证只有「等级严格提升 OR 原因集合新增」的行才会被更新，因此能进入
// RETURNING 的每一行都是新证据，布尔列恒为 TRUE。
//
// 注意：不能在 RETURNING 里拿 u.risk_level 与 v.level 比较来判断等级是否提升——
// PostgreSQL 的 RETURNING 看到的是 SET 之后的新值，此时 u.risk_level 已等于
// v.level，比较恒为 FALSE，会导致邮件不发、认证/余额缓存不失效、扫描计数恒 0。
// 此外 WHERE 的「原因新增」分支也不在该比较里，即使用旧值也会漏判 reasons_new。
// 只升不降由 WHERE 里的严格 ">"（对比主 SQL 的 ">="）保证，不依赖 RETURNING。
// 顺序里 reason 数组用 btrim 拆分，兼容 risk_reasons 里已有的空格。
const bumpUserRiskMarksReturningSQL = `
UPDATE users u
SET risk_level = v.level,
    risk_reasons = v.reasons,
    risk_updated_at = NOW(),
    status = CASE
        WHEN v.level = 'abnormal' AND COALESCE(u.role, '') <> 'admin' THEN 'disabled'
        ELSE u.status
    END
FROM unnest($1::bigint[], $2::text[], $3::text[]) AS v(id, level, reasons)
WHERE u.id = v.id
  AND v.level <> ''
  AND COALESCE(u.role, '') <> 'admin'
  AND NOT EXISTS (SELECT 1 FROM user_risk_review_exemptions e WHERE e.user_id = u.id)
  AND NOT EXISTS (SELECT 1 FROM payment_orders p
                  WHERE p.user_id = u.id AND p.paid_at IS NOT NULL
                    AND p.status IN ('PAID', 'RECHARGING', 'COMPLETED')
                    AND p.order_type IN ('balance', 'subscription'))
  AND (CASE v.level WHEN 'abnormal' THEN 2 WHEN 'suspect' THEN 1 ELSE 0 END >
       CASE COALESCE(u.risk_level, '') WHEN 'abnormal' THEN 2 WHEN 'suspect' THEN 1 ELSE 0 END
       OR EXISTS (
           SELECT 1
           FROM unnest(string_to_array(v.reasons, ',')) AS new_r
           WHERE btrim(new_r) <> ''
             AND btrim(new_r) NOT IN (
                 SELECT btrim(old_r)
                 FROM unnest(string_to_array(COALESCE(u.risk_reasons, ''), ',')) AS old_r
             )
       ))
RETURNING u.id, u.risk_level, u.risk_reasons, TRUE`

func (r *affiliateRepository) BumpUserRiskMarks(ctx context.Context, marks []service.UserRiskMark) (int, error) {
	applied, _, err := r.BumpUserRiskMarksNew(ctx, marks)
	return len(applied), err
}

// BumpUserRiskMarksNew 写入风险标记并区分「本次真正落库」的标记。
//
// 与 BumpUserRiskMarks 共用同一条 UPDATE，只在 RETURNING 里补充区分依据：
//   - applied  : 本次确实写入新证据（新建标记 / 等级提升 / 原因集合变化）的用户；
//   - skipping : 命中豁免或等级未提升且原因未变化的用户（实际未落库）。
//
// 区分口径（CASE 里统一判断）：
//
//	level_raised  新等级 > 旧等级
//	reasons_new   新原因集合不是旧原因集合的子集（新增了原因）
//	两者任一成立即视为新证据 → 发邮件；否则说明证据没变化，重复提醒只会变成骚扰。
func (r *affiliateRepository) BumpUserRiskMarksNew(ctx context.Context, marks []service.UserRiskMark) ([]service.UserRiskMark, map[int64]struct{}, error) {
	if len(marks) == 0 {
		return nil, nil, nil
	}
	ids := make([]int64, 0, len(marks))
	levels := make([]string, 0, len(marks))
	reasons := make([]string, 0, len(marks))
	for _, m := range marks {
		if m.UserID <= 0 || m.Level == "" || len(m.Reasons) == 0 {
			continue
		}
		ids = append(ids, m.UserID)
		levels = append(levels, m.Level)
		reasons = append(reasons, strings.Join(m.Reasons, ","))
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, bumpUserRiskMarksReturningSQL,
		pq.Array(ids), pq.Array(levels), pq.Array(reasons))
	if err != nil {
		return nil, nil, fmt.Errorf("bump user risk marks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	applied := make([]service.UserRiskMark, 0, len(ids))
	appliedSet := make(map[int64]struct{}, len(ids))
	for rows.Next() {
		var id int64
		var level, joined string
		var isNew bool
		if err := rows.Scan(&id, &level, &joined, &isNew); err != nil {
			return nil, nil, err
		}
		if isNew {
			appliedSet[id] = struct{}{}
			applied = append(applied, service.UserRiskMark{
				UserID:  id,
				Level:   level,
				Reasons: splitRiskReasons(joined),
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	skipping := make(map[int64]struct{}, len(ids)-len(applied))
	for _, id := range ids {
		if _, ok := appliedSet[id]; !ok {
			skipping[id] = struct{}{}
		}
	}
	return applied, skipping, nil
}

// splitRiskReasons 把逗号拼接的原因串还原成切片，空串返回 nil。
func splitRiskReasons(joined string) []string {
	if strings.TrimSpace(joined) == "" {
		return nil
	}
	parts := strings.Split(joined, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// listUserIDsForRiskScanSQL 全量风险扫描按 ID 游标分批取用户。
//
// 已人工复核放行的账号（迁移 253 的 user_risk_review_exemptions）与
// 充过值/支付过的付费用户（payment_orders 真实支付成功，口径与 HasPaidRecharge 一致）
// 直接跳过：前者管理员已经看过同一批静态证据并放行，扫描不该把它标回 suspect/abnormal，
// 让「复核通过」按钮反复出现；后者是真实付费支持者，同样不该被全量扫描与处罚命中。
//
// 豁免在全量扫描的候选集与 bumpUserRiskMarks* 的写入条件两处都生效：候选集过滤
// 避免扫描做无用功，写入条件保证实时路径（注册 IP 关联 / 邀请人首用评估）也无法
// 把已复核放行或已付费的账号重新标回 suspect/abnormal。
// 抽成常量便于在无真库的单测里对 SQL 契约做断言（见 user_risk_review_sql_test.go）。
const listUserIDsForRiskScanSQL = `
SELECT u.id FROM users u
WHERE u.deleted_at IS NULL AND u.id > $1
  AND NOT EXISTS (
      SELECT 1 FROM user_risk_review_exemptions e WHERE e.user_id = u.id
  )
  AND NOT EXISTS (
      SELECT 1 FROM payment_orders p
      WHERE p.user_id = u.id AND p.paid_at IS NOT NULL
        AND p.status IN ('PAID', 'RECHARGING', 'COMPLETED')
        AND p.order_type IN ('balance', 'subscription')
  )
ORDER BY u.id
LIMIT $2`

// ListUserIDsForRiskScan 按 ID 游标分批取待扫描的用户 ID（跳过软删除、人工放行与付费用户）。
func (r *affiliateRepository) ListUserIDsForRiskScan(ctx context.Context, afterID int64, limit int) ([]int64, error) {
	if limit <= 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, listUserIDsForRiskScanSQL, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list user ids for risk scan: %w", err)
	}
	defer func() { _ = rows.Close() }()

	ids := make([]int64, 0, limit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
