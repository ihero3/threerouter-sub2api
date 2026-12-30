package service

import (
	"context"
	"testing"
	"time"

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

// TestMediaPaidQuotaConfigParsing 覆盖倍数 1~10 边界、非法回退与 RFC3339 生效时间解析。
func TestMediaPaidQuotaConfigParsing(t *testing.T) {
	require.Equal(t, 1, NormalizeMediaPaidQuotaMultiplier(0))
	require.Equal(t, 1, NormalizeMediaPaidQuotaMultiplier(-5))
	require.Equal(t, 1, NormalizeMediaPaidQuotaMultiplier(1))
	require.Equal(t, 3, NormalizeMediaPaidQuotaMultiplier(3))
	require.Equal(t, 10, NormalizeMediaPaidQuotaMultiplier(10))
	require.Equal(t, 10, NormalizeMediaPaidQuotaMultiplier(99))

	effectiveAt, err := ParseMediaPaidOnlyEffectiveAt("")
	require.NoError(t, err)
	require.Nil(t, effectiveAt)

	effectiveAt, err = ParseMediaPaidOnlyEffectiveAt("2026-12-30T18:00:00Z")
	require.NoError(t, err)
	require.NotNil(t, effectiveAt)
	require.Equal(t, time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC), *effectiveAt)

	_, err = ParseMediaPaidOnlyEffectiveAt("not-a-timestamp")
	require.Error(t, err)

	ctx := context.Background()
	var nilSvc *SettingService
	require.Equal(t, 1, nilSvc.MediaPaidQuotaConfig(ctx).Multiplier)

	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	require.Equal(t, 1, settings.MediaPaidQuotaConfig(ctx).Multiplier)
	require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidQuotaMultiplier, "3"))
	require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidOnlyEffectiveAt, "2026-12-30T18:00:00Z"))
	settings.invalidateAllCachedSettingValues()
	cfg := settings.MediaPaidQuotaConfig(ctx)
	require.Equal(t, 3, cfg.Multiplier)
	require.NotNil(t, cfg.EffectiveAt)
	require.Equal(t, time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC), *cfg.EffectiveAt)

	require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidQuotaMultiplier, "99"))
	settings.invalidateAllCachedSettingValues()
	require.Equal(t, 10, settings.MediaPaidQuotaConfig(ctx).Multiplier)
}

// TestEffectiveMediaPaidQuotaMatrix 覆盖倍数 × 生效后消费 × 边界的状态矩阵。
func TestEffectiveMediaPaidQuotaMatrix(t *testing.T) {
	cases := []struct {
		name       string
		multiplier int
		paidSum    float64
		spent      float64
		wantPaid   float64
		wantSpent  float64
		wantRemain float64
	}{
		{"legacy_multiplier_1", 1, 10, 8, 10, 8, 2},
		{"multiplier_3", 3, 10, 8, 30, 8, 22},
		{"multiplier_3_overspent", 3, 10, 31, 30, 31, 0},
		{"zero_paid", 2, 0, 0, 0, 0, 0},
		{"negative_spent_clamped", 2, 5, -1, 10, 0, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paid, spent, remaining := EffectiveMediaPaidQuota(
				MediaPaidQuotaConfig{Multiplier: tc.multiplier}, tc.paidSum, tc.spent,
			)
			require.Equal(t, tc.wantPaid, paid)
			require.Equal(t, tc.wantSpent, spent)
			require.Equal(t, tc.wantRemain, remaining)
		})
	}
}

// TestMediaGenerationEligibilityMatrix_EffectiveAtAndMultiplier 验证生效时间点之后
// 无实付时，即使历史充过值（recharged=true）且余额充足，媒体请求仍被 402 拦下；
// 生效后实付 × 倍数足以覆盖生效后消费时放行。
func TestMediaGenerationEligibilityMatrix_EffectiveAtAndMultiplier(t *testing.T) {
	ctx := context.Background()
	user := &User{ID: 7, Balance: 100}
	apiKey := &APIKey{ID: 3, User: user, Group: &Group{ID: 5, Platform: "openai"}}
	effectiveAt := "2026-12-30T18:00:00Z"

	cases := []struct {
		name       string
		recharged  bool    // 历史是否充过值（HasPaidRecharge）
		paidTotal  float64 // MediaPaidQuota 折算后的媒体可用总额
		spent      float64 // 生效后账本消费
		multiplier int
		media      bool
		wantErr    error
	}{
		{"historical_paid_only_media_blocked", true, 0, 0, 2, true, ErrMediaRechargeRequired},
		{"historical_paid_only_text_passes", true, 0, 0, 2, false, nil},
		{"effective_paid_x2_media_passes", true, 20, 8, 2, true, nil},
		{"effective_paid_x2_media_exhausted", true, 20, 20, 2, true, ErrMediaPaidQuotaExceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newPromoSettingRepoStub()
			settings := &SettingService{settingRepo: repo}
			require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidOnlyEnabled, "true"))
			require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidQuotaMultiplier, "2"))
			require.NoError(t, repo.Set(ctx, SettingKeyMediaPaidOnlyEffectiveAt, effectiveAt))
			stub := &mediaPaidTestRechargeStub{
				recharged: tc.recharged,
				paidTotal: tc.paidTotal,
				spent:     tc.spent,
			}
			dailyCfg := settings.GetPromotionDailyCreditSettingsCached(ctx)
			dailyRepo := newPromoDailyCreditRepoStub()
			_, err := dailyRepo.ClaimGrant(ctx, 7, PromotionDailyCreditToday(dailyCfg), dailyCfg.AmountUSD)
			require.NoError(t, err)
			svc := &BillingCacheService{
				settingService:      settings,
				dailyCreditProvider: dailyRepo,
				cache:               &mediaPaidTestBalanceCache{balance: user.Balance},
			}
			svc.SetRechargeStatusProvider(stub)
			svc.SetMediaPaidQuotaProvider(stub)

			callCtx := ctx
			if tc.media {
				callCtx = WithMediaGeneration(ctx)
			}
			err = svc.CheckBillingEligibility(callCtx, user, apiKey, apiKey.Group, nil, "openai")
			if tc.wantErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}
