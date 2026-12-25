package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// newVideoWorstCaseTestDeps 构造一个最小可用的视频计费依赖：
// 分组定价卡上配置 grok-imagine-video 视频模式 0.5 USD/秒，分组倍率 1.0。
// multiplier 非 nil 时注入 worstCaseMultiplier（模拟配置 billing.media_video_worst_case_multiplier）。
func newVideoWorstCaseTestDeps(multiplier *float64) (*videoTaskBillingDeps, int64) {
	gid := int64(9)
	perSecond := 0.5
	apiKey := &APIKey{
		ID:      11,
		GroupID: &gid,
		Group: &Group{
			ID:             gid,
			RateMultiplier: 1.0,
			ModelPricing: []ChannelModelPricing{{
				Models:          []string{"grok-imagine-video"},
				BillingMode:     BillingModeVideo,
				PerRequestPrice: &perSecond,
			}},
		},
	}
	resolver := NewModelPricingResolver(nil, &BillingService{})
	deps := &videoTaskBillingDeps{
		billingService: &BillingService{},
		apiKeyService: &APIKeyService{
			apiKeyRepo: &staticAPIKeyRepo{key: apiKey},
		},
		openAIGatewayService: &OpenAIGatewayService{resolver: resolver},
	}
	if multiplier != nil {
		m := *multiplier
		deps.worstCaseMultiplier = func() float64 { return m }
	}
	return deps, apiKey.ID
}

func TestVideoTaskWorstCaseMultiplier(t *testing.T) {
	t.Parallel()
	require.InDelta(t, 2.0, videoTaskWorstCaseMultiplier(&videoTaskBillingDeps{}, true), 1e-9, "带参考视频按 2×")
	require.InDelta(t, 2.0, videoTaskWorstCaseMultiplier(&videoTaskBillingDeps{}, false), 1e-9, "默认 2.0")
	m := 2.0
	require.InDelta(t, 2.0, videoTaskWorstCaseMultiplier(&videoTaskBillingDeps{worstCaseMultiplier: func() float64 { return m }}, false), 1e-9)
	m = 1.5
	require.InDelta(t, 1.5, videoTaskWorstCaseMultiplier(&videoTaskBillingDeps{worstCaseMultiplier: func() float64 { return m }}, false), 1e-9)
	// 带参考视频恒为 2×，不受配置倍数影响
	require.InDelta(t, 2.0, videoTaskWorstCaseMultiplier(&videoTaskBillingDeps{worstCaseMultiplier: func() float64 { return 3 }}, true), 1e-9)
}

// 名义费用 = 0.5/秒 × 5 秒 = 2.5；最坏情况 = 名义 × 倍数（默认 2.0 → 5.0；1.5 → 3.75）。
func TestEstimateVideoTaskWorstCaseCost_ScalesNominalCost(t *testing.T) {
	t.Parallel()

	deps, keyID := newVideoWorstCaseTestDeps(nil)
	got := estimateVideoTaskWorstCaseCost(context.Background(), deps, keyID, "grok-imagine-video", "720p", 5, 0, false)
	require.InDelta(t, 5.0, got, 1e-9, "0.5*5 秒 * 默认 2.0 = 5.0")

	m15 := 1.5
	deps, keyID = newVideoWorstCaseTestDeps(&m15)
	got = estimateVideoTaskWorstCaseCost(context.Background(), deps, keyID, "grok-imagine-video", "720p", 5, 0, false)
	require.InDelta(t, 3.75, got, 1e-9, "0.5*5 秒 * 1.5 = 3.75")

	// 带参考视频：恒按 2×，即使配置为 1.5
	got = estimateVideoTaskWorstCaseCost(context.Background(), deps, keyID, "grok-imagine-video", "720p", 5, 0, true)
	require.InDelta(t, 5.0, got, 1e-9, "带参考视频恒 2×")
}

func TestEstimateVideoTaskWorstCaseCost_NilDepsReturnsZero(t *testing.T) {
	t.Parallel()
	require.Equal(t, 0.0, estimateVideoTaskWorstCaseCost(context.Background(), nil, 1, "m", "720p", 5, 0, false))
	require.Equal(t, 0.0, estimateVideoTaskWorstCaseCost(context.Background(), &videoTaskBillingDeps{}, 1, "m", "720p", 5, 0, false))
}

// 加载 API Key 失败（未知 keyID / 未装配 apiKeyService）→ fail-open 返回 0。
func TestEstimateVideoTaskWorstCaseCost_LoadFailureFailOpen(t *testing.T) {
	t.Parallel()
	// apiKeyService 未装配
	require.Equal(t, 0.0, estimateVideoTaskWorstCaseCost(context.Background(), &videoTaskBillingDeps{billingService: &BillingService{}}, 11, "grok-imagine-video", "720p", 5, 0, false))

	// key 查不到（stub 返回 nil）→ videoTaskLoadAPIKey 报 "has no group"
	deps, _ := newVideoWorstCaseTestDeps(nil)
	deps.apiKeyService = &APIKeyService{apiKeyRepo: &staticAPIKeyRepo{key: nil}}
	require.Equal(t, 0.0, estimateVideoTaskWorstCaseCost(context.Background(), deps, 11, "grok-imagine-video", "720p", 5, 0, false))
}

// 配置默认值：billing.media_video_worst_case_multiplier<=0 时 getter 回退 2.0。
func TestConfigBillingVideoWorstCaseMultiplierDefault(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	require.InDelta(t, 2.0, cfg.GetBillingMediaVideoWorstCaseMultiplier(), 1e-9)
	cfg.Billing.MediaVideoWorstCaseMultiplier = 1.5
	require.InDelta(t, 1.5, cfg.GetBillingMediaVideoWorstCaseMultiplier(), 1e-9)
}
