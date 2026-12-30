package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type usageBillingRepository struct {
	db *sql.DB
	// maxBalanceOverdraft 结算扣款允许的最大透支下限（>0 生效）；<=0 不做下限。
	// 由 wire 注入 cfg.Billing.MaxBalanceOverdraft；未注入时 0 = 沿用无下限扣款（旧行为）。
	maxBalanceOverdraft float64
	// mediaPaidOnlyEnabled 可选总开关读取器（wire 注入 settingService.IsMediaPaidOnlyEnabled）。
	// 关闭时批量图片预扣不写媒体账本，保持零行为变化。
	mediaPaidOnlyEnabled func(context.Context) bool
	// mediaPaidQuotaConfig 媒体实付额度倍数与生效时间读取器（wire 手工注入）。
	// 未注入时回退默认（倍数 1、不做时间过滤），保持旧 SQL 语义。
	mediaPaidQuotaConfig func(context.Context) service.MediaPaidQuotaConfig
}

// SetMediaPaidOnlyEnabledProvider 注入「媒体生成仅限真实充值额度」总开关读取器。
func (r *usageBillingRepository) SetMediaPaidOnlyEnabledProvider(fn func(context.Context) bool) {
	if r == nil {
		return
	}
	r.mediaPaidOnlyEnabled = fn
}

// SetMediaPaidQuotaConfigProvider 注入媒体实付额度倍数与生效时间读取器。
func (r *usageBillingRepository) SetMediaPaidQuotaConfigProvider(fn func(context.Context) service.MediaPaidQuotaConfig) {
	if r == nil {
		return
	}
	r.mediaPaidQuotaConfig = fn
}

func (r *usageBillingRepository) quotaConfig(ctx context.Context) service.MediaPaidQuotaConfig {
	if r == nil || r.mediaPaidQuotaConfig == nil {
		return service.DefaultMediaPaidQuotaConfig()
	}
	return r.mediaPaidQuotaConfig(ctx)
}

func NewUsageBillingRepository(_ *dbent.Client, sqlDB *sql.DB) service.UsageBillingRepository {
	return &usageBillingRepository{db: sqlDB}
}

// SetMaxBalanceOverdraft 注入结算扣款硬下限（wire_gen.go 手工同步调用；可选 setter
// 不进大接口，避免牵动 service.UsageBillingRepository 的所有实现与桩）。
func (r *usageBillingRepository) SetMaxBalanceOverdraft(v float64) {
	if r == nil || v < 0 {
		return
	}
	r.maxBalanceOverdraft = v
}

// SetUsageBillingBalanceOverdraft 可选配置注入入口：给实现了 SetMaxBalanceOverdraft 的
// UsageBillingRepository（当前只有 *usageBillingRepository）注入 billing.max_balance_overdraft。
// 走类型断言而非改接口，避免牵动 service.UsageBillingRepository 的所有实现与测试桩。
func SetUsageBillingBalanceOverdraft(repo service.UsageBillingRepository, cfg interface {
	GetBillingMaxBalanceOverdraft() float64
}) {
	setter, ok := repo.(interface{ SetMaxBalanceOverdraft(float64) })
	if !ok || cfg == nil {
		return
	}
	setter.SetMaxBalanceOverdraft(cfg.GetBillingMaxBalanceOverdraft())
}

func (r *usageBillingRepository) Apply(ctx context.Context, cmd *service.UsageBillingCommand) (_ *service.UsageBillingApplyResult, err error) {
	if cmd == nil {
		return &service.UsageBillingApplyResult{}, nil
	}
	if r == nil || r.db == nil {
		return nil, errors.New("usage billing repository db is nil")
	}

	cmd.Normalize()
	if cmd.RequestID == "" {
		return nil, service.ErrUsageBillingRequestIDRequired
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	applied, err := r.claimUsageBillingKey(ctx, tx, cmd)
	if err != nil {
		return nil, err
	}
	if !applied {
		return &service.UsageBillingApplyResult{Applied: false}, nil
	}

	result := &service.UsageBillingApplyResult{Applied: true}
	if err := r.applyUsageBillingEffects(ctx, tx, cmd, result); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return result, nil
}

func (r *usageBillingRepository) claimUsageBillingKey(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) (bool, error) {
	return r.claimUsageBillingRequest(ctx, tx, cmd.RequestID, cmd.APIKeyID, cmd.RequestFingerprint)
}

func (r *usageBillingRepository) claimUsageBillingRequest(ctx context.Context, tx *sql.Tx, requestID string, apiKeyID int64, requestFingerprint string) (bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO usage_billing_dedup (request_id, api_key_id, request_fingerprint)
		VALUES ($1, $2, $3)
		ON CONFLICT (request_id, api_key_id) DO NOTHING
		RETURNING id
	`, requestID, apiKeyID, requestFingerprint).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var existingFingerprint string
		if err := tx.QueryRowContext(ctx, `
			SELECT request_fingerprint
			FROM usage_billing_dedup
			WHERE request_id = $1 AND api_key_id = $2
		`, requestID, apiKeyID).Scan(&existingFingerprint); err != nil {
			return false, err
		}
		if strings.TrimSpace(existingFingerprint) != strings.TrimSpace(requestFingerprint) {
			return false, service.ErrUsageBillingRequestConflict
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var archivedFingerprint string
	err = tx.QueryRowContext(ctx, `
		SELECT request_fingerprint
		FROM usage_billing_dedup_archive
		WHERE request_id = $1 AND api_key_id = $2
	`, requestID, apiKeyID).Scan(&archivedFingerprint)
	if err == nil {
		if strings.TrimSpace(archivedFingerprint) != strings.TrimSpace(requestFingerprint) {
			return false, service.ErrUsageBillingRequestConflict
		}
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return true, nil
}

func (r *usageBillingRepository) ReserveBatchImageBalance(ctx context.Context, cmd *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error) {
	return r.applyBatchImageBalanceHold(ctx, cmd, reserveUsageBillingBatchImageBalance)
}

func (r *usageBillingRepository) CaptureBatchImageBalance(ctx context.Context, cmd *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error) {
	return r.applyBatchImageBalanceHold(ctx, cmd, captureUsageBillingBatchImageBalance)
}

func (r *usageBillingRepository) ReleaseBatchImageBalance(ctx context.Context, cmd *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error) {
	return r.applyBatchImageBalanceHold(ctx, cmd, releaseUsageBillingBatchImageBalance)
}

func (r *usageBillingRepository) applyBatchImageBalanceHold(
	ctx context.Context,
	cmd *service.BatchImageBalanceHoldCommand,
	apply func(context.Context, *sql.Tx, *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error),
) (_ *service.BatchImageBalanceHoldResult, err error) {
	if cmd == nil {
		return &service.BatchImageBalanceHoldResult{}, nil
	}
	if r == nil || r.db == nil {
		return nil, errors.New("usage billing repository db is nil")
	}
	cmd.Normalize()
	if cmd.RequestID == "" {
		return nil, service.ErrUsageBillingRequestIDRequired
	}
	cmd.MediaPaidOnly = r.mediaPaidOnlyEnabled != nil && r.mediaPaidOnlyEnabled(ctx)
	if cmd.MediaPaidOnly {
		quotaCfg := r.quotaConfig(ctx)
		cmd.MediaPaidQuotaMultiplier = quotaCfg.Multiplier
		cmd.MediaPaidQuotaEffectiveAt = quotaCfg.EffectiveAt
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	applied, err := r.claimUsageBillingRequest(ctx, tx, cmd.RequestID, cmd.APIKeyID, cmd.RequestFingerprint)
	if err != nil {
		return nil, err
	}
	if !applied {
		return &service.BatchImageBalanceHoldResult{Applied: false}, nil
	}

	result, err := apply(ctx, tx, cmd)
	if err != nil {
		return nil, err
	}
	if result == nil {
		result = &service.BatchImageBalanceHoldResult{}
	}
	result.Applied = true

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return result, nil
}

func (r *usageBillingRepository) applyUsageBillingEffects(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, result *service.UsageBillingApplyResult) error {
	// 媒体生成硬上限：与扣款同事务原子校验并累加 user_media_paid_usage.spent_usd。
	// 放在所有扣款之前，超额直接回滚（含幂等 claim），不扣余额、不扣订阅档位。
	if cmd.IsMediaGeneration {
		mediaCost := cmd.BalanceCost + cmd.SubscriptionCost - result.DailyCreditCost
		if err := consumeMediaPaidQuota(ctx, tx, cmd.UserID, mediaCost, r.quotaConfig(ctx)); err != nil {
			return err
		}
	}

	if cmd.SubscriptionCost > 0 && cmd.SubscriptionID != nil {
		if err := incrementUsageBillingSubscription(ctx, tx, *cmd.SubscriptionID, cmd.SubscriptionCost); err != nil {
			return err
		}
	}

	// 运营推广每日赠送金额：在同一个幂等计费事务里先扣赠送金额，再扣真实余额。
	// 扣不完的部分才落到 users.balance，避免「余额为 0 但有赠送金额」被重复扣成负数。
	balanceCost := cmd.BalanceCost
	if balanceCost > 0 && cmd.DailyCreditDate != "" && !cmd.IsMediaGeneration {
		covered, err := deductDailyCreditGrant(ctx, tx, cmd.UserID, cmd.DailyCreditDate, balanceCost)
		if err != nil {
			return err
		}
		if covered > 0 {
			// 逐请求抵扣流水：与扣减赠送金额同事务，失败即整体回滚，不会出现
			// 「额度扣了但流水丢了」导致用量页对不上账的情况。
			if err := insertDailyCreditRedemption(ctx, tx, cmd.UserID, cmd.DailyCreditDate, cmd.RequestID, covered); err != nil {
				return err
			}
		}
		result.DailyCreditCost = covered
		balanceCost -= covered
	}

	if balanceCost > 0 {
		newBalance, sufficient, writeOff, err := deductUsageBillingBalance(ctx, tx, cmd.UserID, balanceCost, r.maxBalanceOverdraft)
		if err != nil {
			return err
		}
		result.NewBalance = &newBalance
		result.BalanceOverdrafted = !sufficient
		result.BalanceWriteOff = writeOff
	}

	// Key 已不存在时跳过其自身的额度/限速计数，其余结算项不受影响。
	if cmd.APIKeyQuotaCost > 0 {
		exhausted, err := incrementUsageBillingAPIKeyQuota(ctx, tx, cmd.APIKeyID, cmd.APIKeyQuotaCost)
		if err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
			return err
		}
		result.APIKeyQuotaExhausted = exhausted
	}

	if cmd.APIKeyRateLimitCost > 0 {
		if err := incrementUsageBillingAPIKeyRateLimit(ctx, tx, cmd.APIKeyID, cmd.APIKeyRateLimitCost); err != nil && !errors.Is(err, service.ErrAPIKeyNotFound) {
			return err
		}
	}

	// 账号已不存在时跳过其配额计数，其余结算项不受影响。
	if cmd.AccountQuotaCost > 0 && service.AccountTypeSupportsQuota(cmd.AccountType) {
		quotaState, err := incrementUsageBillingAccountQuota(ctx, tx, cmd.AccountID, cmd.AccountQuotaCost, cmd.AccountQuotaHasDailyLimit, cmd.AccountQuotaHasWeeklyLimit)
		if err != nil && !errors.Is(err, service.ErrAccountNotFound) {
			return err
		}
		result.QuotaState = quotaState
	}

	// 在计费事务内读取该请求完成时的用户真实总余额快照（balance + frozen_balance）。
	// 无论是否扣了 balance（赠送全额抵扣 / 订阅计费 / 零费用），都记录当时真实余额。
	// 快照读取失败绝不能让原本成功的计费回滚，故只记日志、保留 nil（前端显示「—」）。
	if cmd.UserID > 0 {
		var balance, frozen float64
		err := tx.QueryRowContext(ctx, readUserBalanceAfterSQL, cmd.UserID).Scan(&balance, &frozen)
		if err != nil {
			logger.LegacyPrintf("repository.usage_billing", "[BalanceAfter] read failed: user=%d err=%v", cmd.UserID, err)
		} else {
			total := balance + frozen
			result.BalanceAfter = &total
		}
	}

	return nil
}

// readUserBalanceAfterSQL 在计费事务内读取该请求完成后的用户总余额快照。
// 不带 deleted_at 条件：用户软删时仍能读到余额，不因快照失败回滚计费。
const readUserBalanceAfterSQL = `
	SELECT balance, COALESCE(frozen_balance, 0)
	FROM users
	WHERE id = $1
`

func incrementUsageBillingSubscription(ctx context.Context, tx *sql.Tx, subscriptionID int64, costUSD float64) error {
	const updateSQL = `
		UPDATE user_subscriptions us
		SET
			daily_usage_usd = us.daily_usage_usd + $1,
			weekly_usage_usd = us.weekly_usage_usd + $1,
			monthly_usage_usd = us.monthly_usage_usd + $1,
			updated_at = NOW()
		FROM groups g
		WHERE us.id = $2
			AND us.deleted_at IS NULL
			AND us.group_id = g.id
			AND g.deleted_at IS NULL
	`
	res, err := tx.ExecContext(ctx, updateSQL, costUSD, subscriptionID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	return service.ErrSubscriptionNotFound
}

// deductDailyCreditGrantSQL 在计费事务内原子抵扣当日赠送金额。
// CTE 的 FOR UPDATE 串行化同一用户同一天的并发请求，LEAST 保证不会扣成负数。
//
// 旧写法在 RETURNING 里用子查询回读 CTE 的旧值再减去更新后的 remaining_usd；
// PostgreSQL 在本语句更新同一行后，RETURNING 阶段回读 CTE 得到的 locked 行数为 0，
// 表达式结果为 NULL，Scan(&float64) 报 "converting NULL to float64 is unsupported"，
// 最终整笔计费事务回滚、usage_logs.actual_cost 被写成 0。
// 现在把锁定行通过 FROM locked 带出，SET 与 RETURNING 都直接读旧值，避免回读。
const deductDailyCreditGrantSQL = `
	WITH locked AS MATERIALIZED (
		SELECT user_id, grant_date, remaining_usd
		FROM user_daily_credit_grants
		WHERE user_id = $1 AND grant_date = $2
		FOR UPDATE
	)
	UPDATE user_daily_credit_grants AS g
	SET remaining_usd = locked.remaining_usd - LEAST(locked.remaining_usd, $3),
		updated_at = NOW()
	FROM locked
	WHERE g.user_id = locked.user_id
		AND g.grant_date = locked.grant_date
		AND locked.remaining_usd > 0
	RETURNING LEAST(locked.remaining_usd, $3) AS covered
`

func deductDailyCreditGrant(ctx context.Context, tx *sql.Tx, userID int64, grantDate string, amount float64) (float64, error) {
	if amount <= 0 || userID <= 0 || grantDate == "" {
		return 0, nil
	}
	var covered float64
	err := tx.QueryRowContext(ctx, deductDailyCreditGrantSQL, userID, grantDate, amount).Scan(&covered)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return covered, nil
}

// insertDailyCreditRedemptionSQL 写入一条「本次请求由每日赠送金额抵扣了多少」的流水。
// 不写 user_daily_credit_redemptions.usage_log_id：usage_log 在事务提交后才落库，
// 关联时用 user_id + request_id 回查 usage_logs。
// 幂等由调用方保证：同一 request_id 的重放会在 claimUsageBillingRequest 处提前返回。
const insertDailyCreditRedemptionSQL = `
	INSERT INTO user_daily_credit_redemptions (user_id, grant_date, request_id, covered_amount)
	VALUES ($1, $2, $3, $4)
`

func insertDailyCreditRedemption(ctx context.Context, tx *sql.Tx, userID int64, grantDate, requestID string, covered float64) error {
	if covered <= 0 || userID <= 0 || grantDate == "" || strings.TrimSpace(requestID) == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, insertDailyCreditRedemptionSQL, userID, grantDate, strings.TrimSpace(requestID), covered)
	return err
}

// deductUsageBillingBalance 从 users.balance 扣款。
//
// 两条 SQL：
//  1. 足额守卫：balance >= amount 时直接扣（无透支，走 RETURNING balance）；
//  2. 透支兜底：守卫未命中（余额不足）时，最多扣到 -maxBalanceOverdraft 下限，
//     返回 (newBalance, writeOff)。writeOff = 因下限而未写入余额的透支超出部分
//     （用于审计日志「billing balance overdraft capped」；0 表示未触发下限）。
//
// 第二条用 CTE 锁定旧值（MATERIALIZED）后按 GREATEST 截断，避免 UPDATE 后回读
// 新值导致 write_off 算错：write_off = GREATEST(amount - (locked.balance - u.balance), 0)。
// 该写法的坑与 deductDailyCreditGrantSQL 一致（见该常量注释）。
// 返回值第二项 sufficient 仍为「是否走足额守卫」，调用方据此标记 BalanceOverdrafted。
// maxBalanceOverdraft <= 0 表示不做下限（沿用无下限扣款，旧行为）。
//
// 注意：$3 必须显式 ::numeric —— lib/pq 以未知类型发送 float64 参数，
// 一元负号 `-$3` 会让 Postgres 无法推断操作数类型并报
// `pq: operator is not unique: - unknown`（2026-12-26 线上实测，余额不足时必炸）。
func deductUsageBillingBalance(ctx context.Context, tx *sql.Tx, userID int64, amount, maxBalanceOverdraft float64) (newBalance float64, sufficient bool, writeOff float64, err error) {
	err = tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance - $1,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL AND balance >= $1
		RETURNING balance
	`, amount, userID).Scan(&newBalance)
	if err == nil {
		return newBalance, true, 0, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, false, 0, err
	}

	floor := maxBalanceOverdraft
	if floor > 0 {
		err = tx.QueryRowContext(ctx, `
			WITH locked AS MATERIALIZED (
				SELECT balance FROM users WHERE id = $2 AND deleted_at IS NULL FOR UPDATE
			)
			UPDATE users AS u
			SET balance = GREATEST(locked.balance - $1, ($3::numeric) * -1),
				updated_at = NOW()
			FROM locked
			WHERE u.id = locked.id AND u.deleted_at IS NULL
			RETURNING u.balance, GREATEST($1 - (locked.balance - u.balance), 0) AS write_off
		`, amount, userID, floor).Scan(&newBalance, &writeOff)
	} else {
		err = tx.QueryRowContext(ctx, `
			UPDATE users
			SET balance = balance - $1,
				updated_at = NOW()
			WHERE id = $2 AND deleted_at IS NULL
			RETURNING balance
		`, amount, userID).Scan(&newBalance)
		writeOff = 0
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, 0, service.ErrUserNotFound
	}
	if err != nil {
		return 0, false, 0, err
	}
	return newBalance, false, writeOff, nil
}

// mediaPaidQuotaConsumeSQL 原子校验并累加媒体实付消费。
// INSERT 与 ON CONFLICT UPDATE 两条路径都带同一上限条件，靠 user_id 主键行锁
// 串行化并发请求，杜绝「先查后写」的超额竞态。
// $3 为规则生效时间（NULL = 全历史口径，消费走 spent_usd；非 NULL = 新充值新规则，消费走 spent_since_effective_at），
// $4 为实付额度倍数（1~10）：上限 = SUM(pay_amount) × 倍数。
const mediaPaidQuotaConsumeSQL = `
INSERT INTO user_media_paid_usage (user_id, spent_usd, spent_since_effective_at)
SELECT $1, $2, CASE WHEN $3::timestamptz IS NOT NULL THEN $2 ELSE 0 END
WHERE $2 <= COALESCE((
	SELECT SUM(pay_amount) FROM payment_orders
	WHERE user_id = $1
	  AND paid_at IS NOT NULL
	  AND ($3::timestamptz IS NULL OR paid_at >= $3::timestamptz)
	  AND status IN ('PAID', 'RECHARGING', 'COMPLETED')
	  AND order_type IN ('balance', 'subscription')
), 0) * $4 + 0.00000001
ON CONFLICT (user_id) DO UPDATE
	SET spent_usd = user_media_paid_usage.spent_usd + EXCLUDED.spent_usd,
		spent_since_effective_at = user_media_paid_usage.spent_since_effective_at + EXCLUDED.spent_since_effective_at,
		updated_at = NOW()
	WHERE (CASE WHEN $3::timestamptz IS NULL THEN user_media_paid_usage.spent_usd
	            ELSE user_media_paid_usage.spent_since_effective_at END) + EXCLUDED.spent_usd
	      <= COALESCE((
		SELECT SUM(pay_amount) FROM payment_orders
		WHERE user_id = $1
		  AND paid_at IS NOT NULL
		  AND ($3::timestamptz IS NULL OR paid_at >= $3::timestamptz)
		  AND status IN ('PAID', 'RECHARGING', 'COMPLETED')
		  AND order_type IN ('balance', 'subscription')
	), 0) * $4 + 0.00000001
RETURNING spent_usd`

func mediaQuotaEffectiveArg(effectiveAt *time.Time) any {
	if effectiveAt == nil {
		return nil
	}
	return *effectiveAt
}

func consumeMediaPaidQuota(ctx context.Context, tx *sql.Tx, userID int64, cost float64, cfg service.MediaPaidQuotaConfig) error {
	if userID <= 0 || cost <= 0 {
		return nil
	}
	multiplier := service.NormalizeMediaPaidQuotaMultiplier(cfg.Multiplier)
	effectiveAt := mediaQuotaEffectiveArg(cfg.EffectiveAt)
	var spent float64
	err := tx.QueryRowContext(ctx, mediaPaidQuotaConsumeSQL, userID, cost, effectiveAt, multiplier).Scan(&spent)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	paidTotal, err := paidRechargeTotalForMediaQuota(ctx, tx, userID, multiplier, effectiveAt)
	if err != nil {
		return err
	}
	if paidTotal <= 0 {
		return service.ErrMediaRechargeRequired
	}
	return service.ErrMediaPaidQuotaExceeded
}

func refundMediaPaidQuota(ctx context.Context, tx *sql.Tx, userID int64, amount float64, cfg service.MediaPaidQuotaConfig) error {
	if userID <= 0 || amount <= 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE user_media_paid_usage
		SET spent_usd = GREATEST(0, spent_usd - $1),
			spent_since_effective_at = GREATEST(0, spent_since_effective_at - CASE WHEN $3::timestamptz IS NOT NULL THEN $1 ELSE 0 END),
			updated_at = NOW()
		WHERE user_id = $2
	`, amount, userID, mediaQuotaEffectiveArg(cfg.EffectiveAt))
	return err
}

func paidRechargeTotalForMediaQuota(ctx context.Context, tx *sql.Tx, userID int64, multiplier int, effectiveAt any) (float64, error) {
	var paidTotal float64
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(pay_amount), 0) * $2
		FROM payment_orders
		WHERE user_id = $1
		  AND paid_at IS NOT NULL
		  AND ($3::timestamptz IS NULL OR paid_at >= $3::timestamptz)
		  AND status IN ('PAID', 'RECHARGING', 'COMPLETED')
		  AND order_type IN ('balance', 'subscription')
	`, userID, multiplier, effectiveAt).Scan(&paidTotal)
	return paidTotal, err
}

func reserveUsageBillingBatchImageBalance(ctx context.Context, tx *sql.Tx, cmd *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error) {
	if cmd.HoldAmount <= 0 {
		return &service.BatchImageBalanceHoldResult{}, nil
	}
	var balance, frozen float64
	err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance - $1,
			frozen_balance = COALESCE(frozen_balance, 0) + $1,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL AND balance >= $1
		RETURNING balance, frozen_balance
	`, cmd.HoldAmount, cmd.UserID).Scan(&balance, &frozen)
	if err == nil {
		if cmd.MediaPaidOnly {
			cfg := service.MediaPaidQuotaConfig{Multiplier: cmd.MediaPaidQuotaMultiplier, EffectiveAt: cmd.MediaPaidQuotaEffectiveAt}
			if err := consumeMediaPaidQuota(ctx, tx, cmd.UserID, cmd.HoldAmount, cfg); err != nil {
				return nil, err
			}
		}
		return &service.BatchImageBalanceHoldResult{NewBalance: &balance, FrozenBalance: &frozen}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if exists, existsErr := userExistsForBilling(ctx, tx, cmd.UserID); existsErr != nil {
		return nil, existsErr
	} else if !exists {
		return nil, service.ErrUserNotFound
	}
	return nil, service.ErrBatchImageInsufficientBalance
}

func captureUsageBillingBatchImageBalance(ctx context.Context, tx *sql.Tx, cmd *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error) {
	if cmd.HoldAmount <= 0 && cmd.ActualAmount <= 0 {
		return &service.BatchImageBalanceHoldResult{}, nil
	}
	if cmd.ActualAmount-cmd.HoldAmount > 0.00000001 {
		return nil, service.ErrBatchImageSettlementCostExceedsHold
	}
	var balance, frozen float64
	err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance
				+ CASE WHEN $1 > $2 THEN $1 - $2 ELSE 0 END
				- CASE WHEN $2 > $1 THEN $2 - $1 ELSE 0 END,
			frozen_balance = COALESCE(frozen_balance, 0) - $1,
			updated_at = NOW()
		WHERE id = $3 AND deleted_at IS NULL AND COALESCE(frozen_balance, 0) >= $1
		RETURNING balance, frozen_balance
	`, cmd.HoldAmount, cmd.ActualAmount, cmd.UserID).Scan(&balance, &frozen)
	if err == nil {
		if cmd.MediaPaidOnly && cmd.HoldAmount > cmd.ActualAmount {
			cfg := service.MediaPaidQuotaConfig{Multiplier: cmd.MediaPaidQuotaMultiplier, EffectiveAt: cmd.MediaPaidQuotaEffectiveAt}
			if err := refundMediaPaidQuota(ctx, tx, cmd.UserID, cmd.HoldAmount-cmd.ActualAmount, cfg); err != nil {
				return nil, err
			}
		}
		return &service.BatchImageBalanceHoldResult{NewBalance: &balance, FrozenBalance: &frozen}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if exists, existsErr := userExistsForBilling(ctx, tx, cmd.UserID); existsErr != nil {
		return nil, existsErr
	} else if !exists {
		return nil, service.ErrUserNotFound
	}
	return nil, errors.New("batch image frozen balance is insufficient")
}

func releaseUsageBillingBatchImageBalance(ctx context.Context, tx *sql.Tx, cmd *service.BatchImageBalanceHoldCommand) (*service.BatchImageBalanceHoldResult, error) {
	if cmd.HoldAmount <= 0 {
		return &service.BatchImageBalanceHoldResult{}, nil
	}
	// 释放前校验该 job 确实预留过 hold（hold request id 已被 claim），
	// 防止从未成功冻结的 job 触发"幻影释放"，从其他用户的冻结资金池中凭空生成余额。
	held, heldErr := batchImageHoldClaimExists(ctx, tx, service.BatchImageHoldRequestID(cmd.BatchID), cmd.APIKeyID)
	if heldErr != nil {
		return nil, heldErr
	}
	if !held {
		logger.LegacyPrintf("repository.usage_billing", "[BatchImage] release skipped, hold was never reserved: batch=%s", cmd.BatchID)
		return &service.BatchImageBalanceHoldResult{}, nil
	}
	var balance, frozen float64
	err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance + $1,
			frozen_balance = COALESCE(frozen_balance, 0) - $1,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL AND COALESCE(frozen_balance, 0) >= $1
		RETURNING balance, frozen_balance
	`, cmd.HoldAmount, cmd.UserID).Scan(&balance, &frozen)
	if err == nil {
		if cmd.MediaPaidOnly {
			cfg := service.MediaPaidQuotaConfig{Multiplier: cmd.MediaPaidQuotaMultiplier, EffectiveAt: cmd.MediaPaidQuotaEffectiveAt}
			if err := refundMediaPaidQuota(ctx, tx, cmd.UserID, cmd.HoldAmount, cfg); err != nil {
				return nil, err
			}
		}
		return &service.BatchImageBalanceHoldResult{NewBalance: &balance, FrozenBalance: &frozen}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if exists, existsErr := userExistsForBilling(ctx, tx, cmd.UserID); existsErr != nil {
		return nil, existsErr
	} else if !exists {
		return nil, service.ErrUserNotFound
	}
	return nil, errors.New("batch image frozen balance is insufficient")
}

// batchImageHoldClaimExists 检查 hold request id 是否已在 dedup（或归档）表中被 claim，
// 即该 batch 的冻结操作确实成功提交过。
func batchImageHoldClaimExists(ctx context.Context, tx *sql.Tx, holdRequestID string, apiKeyID int64) (bool, error) {
	var exists int
	err := tx.QueryRowContext(ctx, `
		SELECT 1
		FROM usage_billing_dedup
		WHERE request_id = $1 AND api_key_id = $2
	`, holdRequestID, apiKeyID).Scan(&exists)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT 1
		FROM usage_billing_dedup_archive
		WHERE request_id = $1 AND api_key_id = $2
	`, holdRequestID, apiKeyID).Scan(&exists)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, err
}

func userExistsForBilling(ctx context.Context, tx *sql.Tx, userID int64) (bool, error) {
	var exists int
	err := tx.QueryRowContext(ctx, `
		SELECT 1
		FROM users
		WHERE id = $1 AND deleted_at IS NULL
	`, userID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func incrementUsageBillingAPIKeyQuota(ctx context.Context, tx *sql.Tx, apiKeyID int64, amount float64) (bool, error) {
	var exhausted bool
	err := tx.QueryRowContext(ctx, `
		UPDATE api_keys
		SET quota_used = quota_used + $1,
			status = CASE
				WHEN quota > 0
					AND status = $3
					AND quota_used < quota
					AND quota_used + $1 >= quota
				THEN $4
				ELSE status
			END,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
		RETURNING quota > 0 AND quota_used >= quota AND quota_used - $1 < quota
	`, amount, apiKeyID, service.StatusAPIKeyActive, service.StatusAPIKeyQuotaExhausted).Scan(&exhausted)
	if errors.Is(err, sql.ErrNoRows) {
		return false, service.ErrAPIKeyNotFound
	}
	if err != nil {
		return false, err
	}
	return exhausted, nil
}

func incrementUsageBillingAPIKeyRateLimit(ctx context.Context, tx *sql.Tx, apiKeyID int64, cost float64) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE api_keys SET
			usage_5h = CASE WHEN window_5h_start IS NOT NULL AND window_5h_start + INTERVAL '5 hours' <= NOW() THEN $1 ELSE usage_5h + $1 END,
			usage_1d = CASE WHEN window_1d_start IS NOT NULL AND window_1d_start + INTERVAL '24 hours' <= NOW() THEN $1 ELSE usage_1d + $1 END,
			usage_7d = CASE WHEN window_7d_start IS NOT NULL AND window_7d_start + INTERVAL '7 days' <= NOW() THEN $1 ELSE usage_7d + $1 END,
			window_5h_start = CASE WHEN window_5h_start IS NULL OR window_5h_start + INTERVAL '5 hours' <= NOW() THEN NOW() ELSE window_5h_start END,
			window_1d_start = CASE WHEN window_1d_start IS NULL OR window_1d_start + INTERVAL '24 hours' <= NOW() THEN date_trunc('day', NOW()) ELSE window_1d_start END,
			window_7d_start = CASE WHEN window_7d_start IS NULL OR window_7d_start + INTERVAL '7 days' <= NOW() THEN date_trunc('day', NOW()) ELSE window_7d_start END,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
	`, cost, apiKeyID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrAPIKeyNotFound
	}
	return nil
}

// accountQuotaTotalIncrementExpr 累加总额度已用量。
const accountQuotaTotalIncrementExpr = `COALESCE(extra, '{}'::jsonb)
			|| jsonb_build_object('quota_used', COALESCE((extra->>'quota_used')::numeric, 0) + $1)`

// accountQuotaDailyIncrementExpr 在库中设置了日上限时累加日用量，周期过期时从本次金额重新计数。
const accountQuotaDailyIncrementExpr = `
			|| CASE WHEN COALESCE((extra->>'quota_daily_limit')::numeric, 0) > 0 THEN
				jsonb_build_object(
					'quota_daily_used',
					CASE WHEN ` + dailyExpiredExpr + `
					THEN $1
					ELSE COALESCE((extra->>'quota_daily_used')::numeric, 0) + $1 END,
					'quota_daily_start',
					CASE WHEN ` + dailyExpiredExpr + `
					THEN ` + nowUTC + `
					ELSE COALESCE(extra->>'quota_daily_start', ` + nowUTC + `) END
				)
				|| CASE WHEN ` + dailyExpiredExpr + ` AND ` + nextDailyResetAtExpr + ` IS NOT NULL
				   THEN jsonb_build_object('quota_daily_reset_at', ` + nextDailyResetAtExpr + `)
				   ELSE '{}'::jsonb END
			ELSE '{}'::jsonb END`

// accountQuotaWeeklyIncrementExpr 在库中设置了周上限时累加周用量，周期过期时从本次金额重新计数。
const accountQuotaWeeklyIncrementExpr = `
			|| CASE WHEN COALESCE((extra->>'quota_weekly_limit')::numeric, 0) > 0 THEN
				jsonb_build_object(
					'quota_weekly_used',
					CASE WHEN ` + weeklyExpiredExpr + `
					THEN $1
					ELSE COALESCE((extra->>'quota_weekly_used')::numeric, 0) + $1 END,
					'quota_weekly_start',
					CASE WHEN ` + weeklyExpiredExpr + `
					THEN ` + nowUTC + `
					ELSE COALESCE(extra->>'quota_weekly_start', ` + nowUTC + `) END
				)
				|| CASE WHEN ` + weeklyExpiredExpr + ` AND ` + nextWeeklyResetAtExpr + ` IS NOT NULL
				   THEN jsonb_build_object('quota_weekly_reset_at', ` + nextWeeklyResetAtExpr + `)
				   ELSE '{}'::jsonb END
			ELSE '{}'::jsonb END`

// accountQuotaExtraIsObjectCond 要求 extra 为 JSON 对象：省略某个维度的语句只在对象上与完整语句等价。
//
// accountQuotaDailyLimitUnsetCond / accountQuotaWeeklyLimitUnsetCond 在库中未设置日/周上限时为真：
// 键不存在、值为 JSON null 或不大于 0 的数字。其他取值一律为假，交给包含该维度的语句处理。
// 三个条件都只使用 ->、jsonb_typeof 与 jsonb 比较，对任何行求值都不会报错。
const (
	accountQuotaExtraIsObjectCond   = `jsonb_typeof(extra) = 'object'`
	accountQuotaDailyLimitUnsetCond = `(extra->'quota_daily_limit' IS NULL
			OR jsonb_typeof(extra->'quota_daily_limit') = 'null'
			OR (jsonb_typeof(extra->'quota_daily_limit') = 'number' AND extra->'quota_daily_limit' <= '0'::jsonb))`
	accountQuotaWeeklyLimitUnsetCond = `(extra->'quota_weekly_limit' IS NULL
			OR jsonb_typeof(extra->'quota_weekly_limit') = 'null'
			OR (jsonb_typeof(extra->'quota_weekly_limit') = 'number' AND extra->'quota_weekly_limit' <= '0'::jsonb))`
)

const accountQuotaIncrementReturning = `
		RETURNING
			COALESCE((extra->>'quota_used')::numeric, 0),
			COALESCE((extra->>'quota_limit')::numeric, 0),
			COALESCE((extra->>'quota_daily_used')::numeric, 0),
			COALESCE((extra->>'quota_daily_limit')::numeric, 0),
			COALESCE((extra->>'quota_weekly_used')::numeric, 0),
			COALESCE((extra->>'quota_weekly_limit')::numeric, 0)`

// accountQuotaIncrementSQLs 按 accountQuotaIncrementSQLIndex 存放账号配额累加语句。省略日或周维度的语句
// 在 WHERE 中附加 accountQuotaExtraIsObjectCond 与被省略维度的未设置条件，条件不成立时命中 0 行；
// 同时包含日、周维度的语句不附加这些条件，对任何账号配置都给出完整的累加结果。
var accountQuotaIncrementSQLs = buildAccountQuotaIncrementSQLs()

func accountQuotaIncrementSQLIndex(daily, weekly bool) int {
	index := 0
	if daily {
		index |= 1
	}
	if weekly {
		index |= 2
	}
	return index
}

func buildAccountQuotaIncrementSQLs() [4]string {
	var sqls [4]string
	for _, daily := range []bool{false, true} {
		for _, weekly := range []bool{false, true} {
			set := accountQuotaTotalIncrementExpr
			where := "id = $2 AND deleted_at IS NULL"
			if !daily || !weekly {
				where += "\n\t\t\tAND " + accountQuotaExtraIsObjectCond
			}
			if daily {
				set += accountQuotaDailyIncrementExpr
			} else {
				where += "\n\t\t\tAND " + accountQuotaDailyLimitUnsetCond
			}
			if weekly {
				set += accountQuotaWeeklyIncrementExpr
			} else {
				where += "\n\t\t\tAND " + accountQuotaWeeklyLimitUnsetCond
			}
			sqls[accountQuotaIncrementSQLIndex(daily, weekly)] = "UPDATE accounts SET extra = (\n\t\t\t" + set +
				"\n\t\t), updated_at = NOW()\n\t\tWHERE " + where + accountQuotaIncrementReturning
		}
	}
	return sqls
}

// incrementUsageBillingAccountQuota 累加账号配额并返回累加后的状态。hasDaily/hasWeekly 是调用方所见的
// 账号日/周上限设置，只决定先执行哪条语句；该语句的附加条件不成立而命中 0 行时，再执行同时包含日、周维度的语句。
func incrementUsageBillingAccountQuota(ctx context.Context, tx *sql.Tx, accountID int64, amount float64, hasDaily, hasWeekly bool) (*service.AccountQuotaState, error) {
	index := accountQuotaIncrementSQLIndex(hasDaily, hasWeekly)
	fullIndex := accountQuotaIncrementSQLIndex(true, true)
	state, err := execAccountQuotaIncrement(ctx, tx, accountQuotaIncrementSQLs[index], accountID, amount)
	if err != nil {
		return nil, err
	}
	if state == nil && index != fullIndex {
		state, err = execAccountQuotaIncrement(ctx, tx, accountQuotaIncrementSQLs[fullIndex], accountID, amount)
		if err != nil {
			return nil, err
		}
	}
	if state == nil {
		return nil, service.ErrAccountNotFound
	}
	// 任意维度额度在本次递增中从"未超"跨越到"已超"时，必须刷新调度快照，
	// 否则 Redis 中缓存的 Account 仍显示旧的 used 值，后续请求会继续选中本账号，
	// 最终观察到 daily_used / weekly_used 大幅超过配置的 limit。
	// 对于日/周额度，即使本次触发了周期重置（pre=0、post=amount），
	// 判定式 (post-amount) < limit 同样成立，逻辑与总额度保持一致。
	crossedTotal := state.TotalLimit > 0 && state.TotalUsed >= state.TotalLimit && (state.TotalUsed-amount) < state.TotalLimit
	crossedDaily := state.DailyLimit > 0 && state.DailyUsed >= state.DailyLimit && (state.DailyUsed-amount) < state.DailyLimit
	crossedWeekly := state.WeeklyLimit > 0 && state.WeeklyUsed >= state.WeeklyLimit && (state.WeeklyUsed-amount) < state.WeeklyLimit
	if crossedTotal || crossedDaily || crossedWeekly {
		if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &accountID, nil, nil); err != nil {
			logger.LegacyPrintf("repository.usage_billing", "[SchedulerOutbox] enqueue quota exceeded failed: account=%d err=%v", accountID, err)
			return nil, err
		}
	}
	return state, nil
}

// execAccountQuotaIncrement 执行一条账号配额累加语句，未命中任何行时返回 nil 状态。
func execAccountQuotaIncrement(ctx context.Context, tx *sql.Tx, query string, accountID int64, amount float64) (*service.AccountQuotaState, error) {
	rows, err := tx.QueryContext(ctx, query, amount, accountID)
	if err != nil {
		return nil, err
	}

	var state *service.AccountQuotaState
	if rows.Next() {
		state = &service.AccountQuotaState{}
		if err := rows.Scan(
			&state.TotalUsed, &state.TotalLimit,
			&state.DailyUsed, &state.DailyLimit,
			&state.WeeklyUsed, &state.WeeklyLimit,
		); err != nil {
			_ = rows.Close()
			return nil, err
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	// 必须在执行下一条 SQL 前显式关闭 rows：pq 驱动在同一连接上
	// 不允许前一条查询的结果集未耗尽时启动新查询，否则会返回
	// "unexpected Parse response" 错误。
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return state, nil
}
