package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 公开模型广场的价格必须来自渠道配置本身：同一模型在多个渠道出现时取最低价，
// 禁用渠道照样贡献价格（展示口径只看报价，不参与路由/计费），通配符条目不直接作为卡片价格。
func TestAggregatePublicModelPricing_PicksLowestAcrossChannels(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	cache := &channelCache{
		byID: map[int64]*Channel{
			1: {
				ID: 1, Status: StatusActive,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformDeepseek, Models: []string{"deepseek-v4-pro", "deepseek-v4-flash"}, BillingMode: BillingModeToken,
						InputPrice: ptr(3e-8), OutputPrice: ptr(1e-7), CacheReadPrice: ptr(3e-8)},
					{Platform: PlatformOpenAI, Models: []string{"gpt-*"}, BillingMode: BillingModeToken, InputPrice: ptr(1e-6)},
				},
			},
			2: {
				ID: 2, Status: StatusActive,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformDeepseek, Models: []string{"deepseek-v4-pro"}, BillingMode: BillingModeToken,
						InputPrice: ptr(2e-8), OutputPrice: ptr(9e-8), CacheReadPrice: ptr(2e-8)},
				},
			},
			3: {
				ID: 3, Status: StatusDisabled,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformDeepseek, Models: []string{"deepseek-v4-pro"}, BillingMode: BillingModeToken, InputPrice: ptr(1e-9)},
				},
			},
		},
	}
	svc := &ChannelService{}
	svc.cache.Store(cache)

	got := svc.AggregatePublicModelPricing()

	pro, ok := got["deepseek-v4-pro"]
	require.True(t, ok)
	require.Equal(t, BillingModeToken, pro.BillingMode)
	require.NotNil(t, pro.InputPrice)
	require.InDelta(t, 1e-9, *pro.InputPrice, 1e-15, "disabled channels also contribute their configured price")
	require.NotNil(t, pro.OutputPrice)
	require.InDelta(t, 9e-8, *pro.OutputPrice, 1e-15)

	flash, ok := got["deepseek-v4-flash"]
	require.True(t, ok)
	require.InDelta(t, 3e-8, *flash.InputPrice, 1e-15)

	_, hasWildcard := got["gpt-*"]
	require.False(t, hasWildcard, "wildcard patterns must not become standalone cards")
}

// 只有一个禁用渠道时（B站现状），展示价也必须能出来，否则广场整片空白。
func TestAggregatePublicModelPricing_DisabledOnlyChannelStillPriced(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	cache := &channelCache{
		byID: map[int64]*Channel{
			2: {
				ID: 2, Status: StatusDisabled,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformOpenAI, Models: []string{"gpt-5.6-luna"}, BillingMode: BillingModeToken,
						InputPrice: ptr(2e-7), OutputPrice: ptr(1.2e-6)},
				},
			},
		},
	}
	svc := &ChannelService{}
	svc.cache.Store(cache)

	got := svc.AggregatePublicModelPricing()
	luna, ok := got["gpt-5.6-luna"]
	require.True(t, ok, "disabled-only channel must still expose its configured price")
	require.InDelta(t, 2e-7, *luna.InputPrice, 1e-15)
	require.InDelta(t, 1.2e-6, *luna.OutputPrice, 1e-15)
}

// 视频/图片档位价必须随公开聚合一起下发：同一模型多渠道同一分辨率取最低价，
// 档位按 tier_label 去重，video 模式下 per_request_input_price（输入/秒或输入图/张）
// 与 per_request_output_price（输出/秒）都要保留，否则非管理员看不到分辨率档与输入价。
func TestAggregatePublicModelPricing_CarriesVideoTierIntervals(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	cache := &channelCache{
		byID: map[int64]*Channel{
			1: {
				ID: 1, Status: StatusActive,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformOpenAI, Models: []string{"MiniMax-H3"}, BillingMode: BillingModeVideo,
						Intervals: []PricingInterval{
							{TierLabel: "768p", PerRequestInputPrice: ptr(0.5), PerRequestOutputPrice: ptr(0.5), SortOrder: 1},
							{TierLabel: "2K", PerRequestInputPrice: ptr(0.8), PerRequestOutputPrice: ptr(0.8), SortOrder: 2},
						}},
				},
			},
			2: {
				ID: 2, Status: StatusDisabled,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformOpenAI, Models: []string{"minimax-h3"}, BillingMode: BillingModeVideo,
						Intervals: []PricingInterval{
							{TierLabel: "768P", PerRequestInputPrice: ptr(0.4), PerRequestOutputPrice: ptr(0.45), SortOrder: 1},
							{TierLabel: "480p", PerRequestInputPrice: ptr(0.26), PerRequestOutputPrice: ptr(0.26), SortOrder: 0},
						}},
				},
			},
		},
	}
	svc := &ChannelService{}
	svc.cache.Store(cache)

	got := svc.AggregatePublicModelPricing()
	h3, ok := got["minimax-h3"]
	require.True(t, ok)
	require.Equal(t, BillingModeVideo, h3.BillingMode)
	require.Len(t, h3.Intervals, 3)

	byTier := map[string]PublicModelPricingInterval{}
	for _, iv := range h3.Intervals {
		byTier[iv.TierLabel] = iv
	}
	// 大小写不同的同一档位（768p / 768P）必须聚合为一条，逐字段取最低；
	// 规范化后档位标签统一小写。
	require.Contains(t, byTier, "768p")
	require.NotContains(t, byTier, "768P")
	require.NotNil(t, byTier["768p"].PerRequestInputPrice)
	require.InDelta(t, 0.4, *byTier["768p"].PerRequestInputPrice, 1e-9)
	require.NotNil(t, byTier["768p"].PerRequestOutputPrice)
	require.InDelta(t, 0.45, *byTier["768p"].PerRequestOutputPrice, 1e-9)
	require.NotNil(t, byTier["2k"].PerRequestOutputPrice)
	require.InDelta(t, 0.8, *byTier["2k"].PerRequestOutputPrice, 1e-9)
	require.NotNil(t, byTier["480p"].PerRequestInputPrice)
	require.InDelta(t, 0.26, *byTier["480p"].PerRequestInputPrice, 1e-9)
}

// 纯倍率区间（没有任何价格字段）不应出现在公开档位里。
func TestAggregatePublicModelPricing_SkipsPricelessIntervals(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	ptrInt := func(v int) *int { return &v }
	cache := &channelCache{
		byID: map[int64]*Channel{
			1: {
				ID: 1, Status: StatusActive,
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformOpenAI, Models: []string{"glm-5.3"}, BillingMode: BillingModeToken,
						InputPrice: ptr(1e-6),
						Intervals: []PricingInterval{
							{MinTokens: 0, MaxTokens: ptrInt(128000), InputMultiplier: ptr(1.0)},
							{MinTokens: 128000, MaxTokens: ptrInt(1000000), InputMultiplier: ptr(2.0)},
						}},
				},
			},
		},
	}
	svc := &ChannelService{}
	svc.cache.Store(cache)

	got := svc.AggregatePublicModelPricing()
	glm, ok := got["glm-5.3"]
	require.True(t, ok)
	require.Empty(t, glm.Intervals, "multiplier-only intervals carry no displayable price")
}
