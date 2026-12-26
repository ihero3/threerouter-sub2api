package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// mediaPaidTestRechargeStub 同时提供真实支付状态、实付总额与媒体账本查询。
type mediaPaidTestRechargeStub struct {
	recharged bool
	paidTotal float64
	spent     float64
}

func (s *mediaPaidTestRechargeStub) HasPaidRecharge(_ context.Context, _ int64) (bool, error) {
	return s.recharged, nil
}

func (s *mediaPaidTestRechargeStub) SumPaidRechargeAmount(_ context.Context, _ int64) (float64, error) {
	return s.paidTotal, nil
}

func (s *mediaPaidTestRechargeStub) MediaPaidQuota(_ context.Context, _ int64) (float64, float64, float64, error) {
	remaining := s.paidTotal - s.spent
	if remaining < 0 {
		remaining = 0
	}
	return s.paidTotal, s.spent, remaining, nil
}

type mediaPaidTestBalanceCache struct {
	BillingCache
	balance float64
}

func (c *mediaPaidTestBalanceCache) GetUserBalance(_ context.Context, _ int64) (float64, error) {
	return c.balance, nil
}

func newMediaPaidTestService(t *testing.T, enabled bool, recharged bool, paidTotal, spent, balance float64) *BillingCacheService {
	t.Helper()
	ctx := context.Background()
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(ctx, &PromotionDailyCreditSettings{
		Enabled: true, AmountUSD: 5, Timezone: "UTC",
	}))
	require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidOnlyEnabled, boolToString(enabled)))

	stub := &mediaPaidTestRechargeStub{recharged: recharged, paidTotal: paidTotal, spent: spent}
	dailyCfg := settings.GetPromotionDailyCreditSettingsCached(ctx)
	dailyRepo := newPromoDailyCreditRepoStub()
	_, err := dailyRepo.ClaimGrant(ctx, 7, PromotionDailyCreditToday(dailyCfg), dailyCfg.AmountUSD)
	require.NoError(t, err)
	svc := &BillingCacheService{
		settingService:      settings,
		dailyCreditProvider: dailyRepo,
		cache:               &mediaPaidTestBalanceCache{balance: balance},
	}
	svc.SetRechargeStatusProvider(stub)
	svc.SetMediaPaidQuotaProvider(stub)
	return svc
}

func boolToString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// TestCheckMediaPaidQuotaMatrix 纯判定状态矩阵：真实充值 / 已消费 / 本次费用。
func TestCheckMediaPaidQuotaMatrix(t *testing.T) {
	cases := []struct {
		name      string
		paidTotal float64
		spent     float64
		cost      float64
		wantErr   error
	}{
		{"no_paid_recharge", 0, 0, 1, ErrMediaRechargeRequired},
		{"zero_cost_allowed", 10, 10, 0, nil},
		{"exact_quota_boundary", 10, 9, 1, nil},
		{"epsilon_quantization_tolerance", 10, 8, 2 + 1e-9, nil},
		{"over_quota", 10, 9.5, 1, ErrMediaPaidQuotaExceeded},
		{"fully_consumed", 10, 10, 0.01, ErrMediaPaidQuotaExceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckMediaPaidQuota(tc.paidTotal, tc.spent, tc.cost)
			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}

func TestMediaGenerationContextRoundtrip(t *testing.T) {
	require.False(t, IsMediaGenerationContext(nil))
	require.False(t, IsMediaGenerationContext(context.Background()))
	require.True(t, IsMediaGenerationContext(WithMediaGeneration(context.Background())))
	require.True(t, IsMediaGenerationContext(WithMediaGeneration(nil)))
}

// TestMediaGenerationEligibilityMatrix 开关 × 充值 × 媒体余量 × 每日赠送 × 文本/媒体 状态矩阵。
func TestMediaGenerationEligibilityMatrix(t *testing.T) {
	ctx := context.Background()
	user := &User{ID: 7, Balance: 0}
	apiKey := &APIKey{ID: 3, User: user, Group: &Group{ID: 5, Platform: "openai"}}

	cases := []struct {
		name        string
		enabled     bool
		recharged   bool
		paidTotal   float64
		spent       float64
		balance     float64
		media       bool
		wantErr     error
		wantAllowed bool
	}{
		{"switch_off_unpaid_text_passes", false, false, 0, 0, 2, false, nil, true},
		{"switch_off_unpaid_media_passes", false, false, 0, 0, 2, true, nil, true},
		{"switch_on_unpaid_media_blocked_even_with_balance", true, false, 0, 0, 50, true, ErrMediaRechargeRequired, false},
		{"switch_on_unpaid_text_passes_with_balance", true, false, 0, 0, 50, false, nil, true},
		{"switch_on_paid_media_quota_exhausted", true, true, 10, 10, 50, true, ErrMediaPaidQuotaExceeded, false},
		{"switch_on_paid_media_quota_remaining", true, true, 10, 8, 50, true, nil, true},
		{"switch_on_text_saved_by_daily_credit", true, true, 10, 10, 0, false, nil, true},
		{"switch_on_media_not_saved_by_daily_credit", true, true, 10, 8, 0, true, ErrInsufficientBalance, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			user.Balance = tc.balance
			svc := newMediaPaidTestService(t, tc.enabled, tc.recharged, tc.paidTotal, tc.spent, tc.balance)
			callCtx := ctx
			if tc.media {
				callCtx = WithMediaGeneration(ctx)
			}
			err := svc.CheckBillingEligibility(callCtx, user, apiKey, apiKey.Group, nil, "openai")
			if tc.wantErr == nil {
				require.NoError(t, err)
				require.True(t, tc.wantAllowed)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
				require.False(t, tc.wantAllowed)
			}
		})
	}
}

// TestApplyPromotionDailyCreditSkippedForMedia 媒体请求不设置 DailyCreditDate，
// 保证赠送金额不会在计费事务里被优先抵扣。
func TestApplyPromotionDailyCreditSkippedForMedia(t *testing.T) {
	ctx := context.Background()
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(ctx, &PromotionDailyCreditSettings{
		Enabled: true, AmountUSD: 1, Timezone: "UTC",
	}))
	deps := &billingDeps{billingCacheService: &BillingCacheService{settingService: settings}}
	p := &postUsageBillingParams{
		Cost:              &CostBreakdown{ActualCost: 0.5},
		User:              &User{ID: 7},
		APIKey:            &APIKey{ID: 3},
		Account:           &Account{ID: 11},
		IsMediaGeneration: true,
	}
	cmd := &UsageBillingCommand{UserID: 7, BalanceCost: 0.5, IsMediaGeneration: true}
	cmd.Normalize()
	applyPromotionDailyCreditToCommand(cmd, p, deps)
	require.Empty(t, cmd.DailyCreditDate, "媒体生成禁止使用每日赠送金额")
}
