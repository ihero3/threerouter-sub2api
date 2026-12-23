package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApplyPromotionDailyCreditToCommand(t *testing.T) {
	ctx := context.Background()
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(ctx, &PromotionDailyCreditSettings{
		Enabled: true, AmountUSD: 1, Timezone: "UTC",
	}))
	deps := &billingDeps{billingCacheService: &BillingCacheService{settingService: settings}}

	baseParams := func() *postUsageBillingParams {
		return &postUsageBillingParams{
			Cost:    &CostBreakdown{ActualCost: 0.5, TotalCost: 0.5},
			User:    &User{ID: 7},
			APIKey:  &APIKey{ID: 3},
			Account: &Account{ID: 11},
		}
	}

	cmd := &UsageBillingCommand{UserID: 7, BalanceCost: 0.5}
	cmd.Normalize()
	fingerprintBefore := cmd.RequestFingerprint
	applyPromotionDailyCreditToCommand(cmd, baseParams(), deps)
	require.Equal(t, PromotionDailyCreditToday(PromotionDailyCreditSettings{Enabled: true, AmountUSD: 1, Timezone: "UTC"}), cmd.DailyCreditDate)
	require.Equal(t, fingerprintBefore, cmd.RequestFingerprint, "赠送金额拆分不能改变请求幂等指纹")

	subscription := baseParams()
	subscription.IsSubscriptionBill = true
	subCmd := &UsageBillingCommand{UserID: 7, BalanceCost: 0.5}
	applyPromotionDailyCreditToCommand(subCmd, subscription, deps)
	require.Empty(t, subCmd.DailyCreditDate, "订阅计费不走余额赠送金额")

	simple := baseParams()
	simple.SimpleModeKeyRateLimitOnly = true
	simpleCmd := &UsageBillingCommand{UserID: 7, BalanceCost: 0.5}
	applyPromotionDailyCreditToCommand(simpleCmd, simple, deps)
	require.Empty(t, simpleCmd.DailyCreditDate, "simple mode 不允许扣余额或赠送金额")

	require.NoError(t, settings.SetPromotionDailyCreditSettings(ctx, &PromotionDailyCreditSettings{
		Enabled: false, AmountUSD: 1, Timezone: "UTC",
	}))
	disabledCmd := &UsageBillingCommand{UserID: 7, BalanceCost: 0.5}
	applyPromotionDailyCreditToCommand(disabledCmd, baseParams(), deps)
	require.Empty(t, disabledCmd.DailyCreditDate, "活动默认关闭时不能启用赠送金额")
}

func TestBalanceChargeFromResultExcludesDailyCredit(t *testing.T) {
	p := &postUsageBillingParams{Cost: &CostBreakdown{ActualCost: 1}}
	require.Equal(t, float64(1), balanceChargeFromResult(p, &UsageBillingApplyResult{}))

	covered := balanceChargeFromResult(p, &UsageBillingApplyResult{DailyCreditCost: 0.4})
	require.InDelta(t, 0.6, covered, 1e-9)

	full := balanceChargeFromResult(p, &UsageBillingApplyResult{DailyCreditCost: 1})
	require.Equal(t, float64(0), full, "赠送金额全额抵扣时不能再扣余额缓存")
}

type dailyCreditResultBillingRepoStub struct {
	UsageBillingRepository
	result *UsageBillingApplyResult
}

func (s *dailyCreditResultBillingRepoStub) Apply(context.Context, *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	return s.result, nil
}

func TestApplyUsageBillingRecordsDailyCreditCostOnUsageLog(t *testing.T) {
	repo := &dailyCreditResultBillingRepoStub{
		result: &UsageBillingApplyResult{Applied: true, DailyCreditCost: 0.4},
	}
	log := &UsageLog{RequestID: "req-daily-credit-log", UserID: 7, ActualCost: 1}
	p := &postUsageBillingParams{
		Cost:    &CostBreakdown{ActualCost: 1, TotalCost: 1},
		User:    &User{ID: 7},
		APIKey:  &APIKey{ID: 3},
		Account: &Account{ID: 11},
	}
	deps := &billingDeps{deferredService: &DeferredService{}}

	applied, err := applyUsageBilling(context.Background(), log.RequestID, log, p, deps, repo)
	require.NoError(t, err)
	require.True(t, applied)
	require.InDelta(t, 0.4, log.DailyCreditCost, 1e-9, "usage_log 必须记下赠送金额抵扣额，余额倒推才能排除")
}

// --- 每日赠送抵扣流水（逐请求） ---

func TestBuildUsageBillingCommandCarriesUsageLogID(t *testing.T) {
	log := &UsageLog{ID: 123, Model: "gpt-5", RequestID: "req-1"}
	p := &postUsageBillingParams{
		Cost:    &CostBreakdown{ActualCost: 0.5, TotalCost: 0.5},
		User:    &User{ID: 7},
		APIKey:  &APIKey{ID: 3},
		Account: &Account{ID: 11},
	}
	cmd := buildUsageBillingCommand("req-1", log, p)
	require.NotNil(t, cmd)
	require.Equal(t, int64(123), cmd.UsageLogID, "usage log 主键要带进计费命令，方便流水对账")
}

func TestBuildUsageBillingFingerprintIgnoresUsageLogID(t *testing.T) {
	base := &UsageBillingCommand{UserID: 1, APIKeyID: 2, AccountID: 3, BalanceCost: 1}
	withID := *base
	withID.UsageLogID = 999
	require.Equal(t, buildUsageBillingFingerprint(base), buildUsageBillingFingerprint(&withID),
		"usage_log_id 不参与幂等指纹，避免升级前后同 request_id 被判 fingerprint conflict")
}

func TestApplyUsageBillingRecordsBalanceAfterOnUsageLog(t *testing.T) {
	balanceAfter := 208.72
	repo := &dailyCreditResultBillingRepoStub{
		result: &UsageBillingApplyResult{Applied: true, DailyCreditCost: 0.3, BalanceAfter: &balanceAfter},
	}
	log := &UsageLog{RequestID: "req-balance-after-log", UserID: 7, ActualCost: 0.3}
	p := &postUsageBillingParams{
		Cost:    &CostBreakdown{ActualCost: 0.3, TotalCost: 0.3},
		User:    &User{ID: 7},
		APIKey:  &APIKey{ID: 3},
		Account: &Account{ID: 11},
	}
	deps := &billingDeps{deferredService: &DeferredService{}}

	applied, err := applyUsageBilling(context.Background(), log.RequestID, log, p, deps, repo)
	require.NoError(t, err)
	require.True(t, applied)
	require.NotNil(t, log.BalanceAfter)
	require.InDelta(t, 208.72, *log.BalanceAfter, 1e-9, "usage_log 必须落库当时真实总余额快照")
}
