package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 公开模型广场的价格必须来自渠道配置本身：同一模型在多个渠道出现时取最低价，
// 禁用渠道不参与，通配符条目不直接作为卡片价格。这是展示口径，不影响计费。
func TestAggregatePublicModelPricing_PicksLowestAcrossActiveChannels(t *testing.T) {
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
	require.InDelta(t, 2e-8, *pro.InputPrice, 1e-15, "must use the lowest price across active channels")
	require.NotNil(t, pro.OutputPrice)
	require.InDelta(t, 9e-8, *pro.OutputPrice, 1e-15)

	flash, ok := got["deepseek-v4-flash"]
	require.True(t, ok)
	require.InDelta(t, 3e-8, *flash.InputPrice, 1e-15)

	_, hasWildcard := got["gpt-*"]
	require.False(t, hasWildcard, "wildcard patterns must not become standalone cards")
}
