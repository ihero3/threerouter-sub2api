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
