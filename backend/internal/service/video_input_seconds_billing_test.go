package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// 带 reference_video 的视频任务按「输入秒 × 输入视频每秒单价 + 输出秒 × 输出每秒单价」计费，
// 其中输出秒 = 上游回传总秒 - 输入秒（最低 0）；不带 reference_video 的任务维持原口径
// （输入参考图张数 × 输入价 + 总秒 × 输出每秒单价）。见 video_task_billing.go。

func floatPtrForVideoTest(v float64) *float64 { return &v }

func newVideoReferenceBillingFixture(t *testing.T, inputSecPrice, outputSecPrice *float64, groupMultiplier float64) (*videoTaskBillingDeps, *APIKey) {
	t.Helper()
	gid := int64(19)
	apiKey := &APIKey{
		ID:      77,
		GroupID: &gid,
		Group: &Group{
			ID:             gid,
			RateMultiplier: groupMultiplier,
			ModelPricing: []ChannelModelPricing{{
				Models:      []string{"wan3.0-video"},
				BillingMode: BillingModeVideo,
				Intervals: []PricingInterval{{
					TierLabel:             "480p",
					PerRequestInputPrice:  inputSecPrice,
					PerRequestOutputPrice: outputSecPrice,
				}},
			}},
		},
	}
	resolver := NewModelPricingResolver(nil, &BillingService{})
	deps := &videoTaskBillingDeps{
		billingService:       &BillingService{},
		openAIGatewayService: &OpenAIGatewayService{resolver: resolver},
	}
	return deps, apiKey
}

func TestVideoTaskCostBreakdownBillsInputVideoSecondsWithOutputSeconds(t *testing.T) {
	t.Parallel()
	// 输入 0.6/s、输出 0.3/s；带 reference_video 时请求 4 秒、上游回传 8 秒
	// （总时长已含输入段）→ 4×0.6 + (8-4)×0.3 = 3.6。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.6), floatPtrForVideoTest(0.3), 1.0)
	ctx := context.Background()

	withRef, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 8, 4, 0, true)
	require.InDelta(t, 3.6, withRef.TotalCost, 1e-9)
	require.InDelta(t, 3.6, withRef.ActualCost, 1e-9)
	require.Equal(t, string(BillingModeVideo), withRef.BillingMode)

	// 同样参数但不带 reference_video：整段 8 秒都算输出，8×0.3 = 2.4（旧口径不变）。
	withoutRef, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 8, 4, 0, false)
	require.InDelta(t, 2.4, withoutRef.TotalCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsFallsBackToOutputOnlyWhenInputPriceMissing(t *testing.T) {
	t.Parallel()
	// 只配了输出每秒单价（没配输入价）时不拆时长，整段按输出价收，避免配置缺失导致少收。
	deps, apiKey := newVideoReferenceBillingFixture(t, nil, floatPtrForVideoTest(0.3), 1.0)
	ctx := context.Background()

	cost, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 8, 4, 0, true)
	require.InDelta(t, 2.4, cost.TotalCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsHonorsGroupMultiplier(t *testing.T) {
	t.Parallel()
	// 输入与输出两段都要乘分组/用户倍率（1.3），不能只乘一段。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.3), floatPtrForVideoTest(0.3), 1.3)
	ctx := context.Background()

	cost, multiplier := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 8, 4, 0, true)
	require.InDelta(t, 1.3, multiplier, 1e-9)
	require.InDelta(t, 2.4, cost.TotalCost, 1e-9)
	require.InDelta(t, 3.12, cost.ActualCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsExplicitZeroInputPrice(t *testing.T) {
	t.Parallel()
	// 输入价显式配 0（输入免费）→ 只收输出段；与「未配输入价」不同，这里会拆时长。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0), floatPtrForVideoTest(0.6), 1.0)
	ctx := context.Background()

	cost, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 8, 4, 0, true)
	require.InDelta(t, 4*0.6, cost.TotalCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsUsesRequestedSecondsAsInputDuration(t *testing.T) {
	t.Parallel()
	// 输入秒数取用户请求时长（requestedSec），不是上游回传的输出时长（actualSec）。
	// 上游对带参考视频的任务回传总时长是请求的 2 倍：请求 6 秒 → 回传 12 秒，
	// 输入按 6 秒、输出按 12-6=6 秒。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.3), floatPtrForVideoTest(0.6), 1.0)
	ctx := context.Background()

	cost, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 12, 6, 0, true)
	require.InDelta(t, 6*0.3+6*0.6, cost.TotalCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsClampsOutputAtZero(t *testing.T) {
	t.Parallel()
	// 上游回传总时长小于请求时长：输出秒钳到 0，只收输入段，不出现负数。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.6), floatPtrForVideoTest(0.3), 1.0)
	ctx := context.Background()

	cost, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 3, 4, 0, true)
	require.InDelta(t, 4*0.6, cost.TotalCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsStillBillsInputImages(t *testing.T) {
	t.Parallel()
	// 同时带参考视频与参考图：输入秒按输入价 + 输出秒按输出价 + 参考图张数按输入价，
	// 不静默丢掉既有的输入参考图计费。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.6), floatPtrForVideoTest(0.3), 1.0)
	ctx := context.Background()

	cost, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 8, 4, 2, true)
	require.InDelta(t, 4*0.6+4*0.3+2*0.6, cost.TotalCost, 1e-9)
}

func TestVideoTaskCostBreakdownInputVideoSecondsWithInputImageOnlyKeepsLegacyPath(t *testing.T) {
	t.Parallel()
	// 只带参考图、不带参考视频：维持迁移 292 口径（输入图张数 × 输入价 + 总秒 × 输出价）。
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.01), floatPtrForVideoTest(0.30), 1.0)
	ctx := context.Background()

	cost, _ := videoTaskCostBreakdown(ctx, deps, apiKey, "wan3.0-video", "480p", 5, 5, 2, false)
	require.InDelta(t, 2*0.01+5*0.30, cost.TotalCost, 1e-9)
}

func TestVideoTaskSplitBilledSeconds(t *testing.T) {
	t.Parallel()
	deps, apiKey := newVideoReferenceBillingFixture(t, floatPtrForVideoTest(0.3), floatPtrForVideoTest(0.3), 1.0)
	ctx := context.Background()
	resolved := resolveVideoTaskPricing(ctx, deps, apiKey, "wan3.0-video")
	require.NotNil(t, resolved)
	resolver := deps.openAIGatewayService.resolver

	// 配了输入价：总 8 秒拆成 4 秒输入 + 4 秒输出。
	outputSec, inputSec := videoTaskSplitBilledSeconds(resolver, resolved, "480p", 8, 4)
	require.Equal(t, 4, outputSec)
	require.Equal(t, 4, inputSec)

	// 上游回传总时长小于请求时长：输出秒钳到 0，不出现负数。
	outputSec, inputSec = videoTaskSplitBilledSeconds(resolver, resolved, "480p", 3, 4)
	require.Equal(t, 0, outputSec)
	require.Equal(t, 4, inputSec)

	// 没有输入秒（不带参考视频 / 请求时长无效）：整段都是输出。
	outputSec, inputSec = videoTaskSplitBilledSeconds(resolver, resolved, "480p", 8, 0)
	require.Equal(t, 8, outputSec)
	require.Equal(t, 0, inputSec)

	// 没配输入价：整段按输出价收，不拆。
	depsNoInput, apiKeyNoInput := newVideoReferenceBillingFixture(t, nil, floatPtrForVideoTest(0.3), 1.0)
	resolvedNoInput := resolveVideoTaskPricing(ctx, depsNoInput, apiKeyNoInput, "wan3.0-video")
	require.NotNil(t, resolvedNoInput)
	outputSec, inputSec = videoTaskSplitBilledSeconds(depsNoInput.openAIGatewayService.resolver, resolvedNoInput, "480p", 8, 4)
	require.Equal(t, 8, outputSec)
	require.Equal(t, 0, inputSec)
}

func TestVideoTaskHasVideoReference(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		body map[string]any
		want bool
	}{
		{"nil body", nil, false},
		{"prompt only", map[string]any{"prompt": "a cat"}, false},
		{"video_url string", map[string]any{"video_url": "https://cdn/x.mp4"}, true},
		{"video_url blank", map[string]any{"video_url": "  "}, false},
		{"video_urls string array", map[string]any{"video_urls": []any{"https://cdn/a.mp4"}}, true},
		{"video_urls blank", map[string]any{"video_urls": []any{"  "}}, false},
		{"video_urls object", map[string]any{"video_urls": []any{map[string]any{"url": "https://cdn/a.mp4"}}}, true},
		{"video_url object", map[string]any{"video_url": map[string]any{"url": "https://cdn/a.mp4"}}, true},
		{"media reference_video", map[string]any{"media": []any{
			map[string]any{"type": "reference_image", "url": "https://cdn/i.png"},
			map[string]any{"type": "reference_video", "url": "https://cdn/v.mp4"},
		}}, true},
		{"media reference_video without url", map[string]any{"media": []any{
			map[string]any{"type": "reference_video", "url": " "},
		}}, false},
		{"media reference_image only", map[string]any{"media": []any{
			map[string]any{"type": "reference_image", "url": "https://cdn/i.png"},
		}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, videoTaskHasVideoReference(tc.body))
			require.Equal(t, tc.want, VideoTaskHasVideoReference(tc.body))
		})
	}
}

func TestVideoTaskWorstCaseCostReferenceVideoUsesSplit(t *testing.T) {
	t.Parallel()
	// 带参考视频：按 worstSec = 请求 × 2 作为假定总时长拆分计费（不再叠加第二次倍数）。
	// 输入 0.6/s、输出 0.3/s，请求 10s → worstSec 20s → 10×0.6 + 10×0.3 = 9.0。
	inputPrice, outputPrice := 0.6, 0.3
	deps, apiKey := newVideoReferenceBillingFixture(t, &inputPrice, &outputPrice, 1.0)
	deps.apiKeyService = &APIKeyService{apiKeyRepo: &staticAPIKeyRepo{key: apiKey}}

	got := estimateVideoTaskWorstCaseCost(context.Background(), deps, apiKey.ID, "wan3.0-video", "480p", 10, 0, true)
	require.InDelta(t, 9.0, got, 1e-9)
}
