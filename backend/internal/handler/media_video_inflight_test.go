package handler

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// stubVideoWorstCaseEstimator 固定返回 amount；调用次数可断言。
type stubVideoWorstCaseEstimator struct {
	amount float64
	calls  atomic.Int32
	args   struct {
		model, resolution string
		requestedSec      int
		inputImageCount   int
		hasVideoReference bool
	}
}

func (s *stubVideoWorstCaseEstimator) EstimateVideoWorstCaseCost(_ context.Context, _ int64, model, resolution string, requestedSec, inputImageCount int, hasVideoReference bool) float64 {
	s.calls.Add(1)
	s.args.model = model
	s.args.resolution = resolution
	s.args.requestedSec = requestedSec
	s.args.inputImageCount = inputImageCount
	s.args.hasVideoReference = hasVideoReference
	return s.amount
}

func newVideoInflightHandler(cache *handlerInflightCache, est videoWorstCaseEstimator) (*MediaGatewayHandler, *service.BillingCacheService) {
	cfg := &config.Config{}
	cfg.Billing.InflightReservation = config.InflightReservationConfig{Enabled: true, TTLSeconds: 60}
	billing := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, cfg, nil, nil)
	h := NewMediaGatewayHandler(nil, billing)
	h.videoWorstCaseEstimator = est
	return h, billing
}

// reserveVideoInflight 余额不足 → ErrInsufficientBalance；金额足够 → 登记预留 + 返回参考释放。
func TestReserveVideoInflight_RejectsWhenInflightExceedsBalance(t *testing.T) {
	cache := newHandlerInflightCache(1.5)
	est := &stubVideoWorstCaseEstimator{amount: 2.0}
	h, billing := newVideoInflightHandler(cache, est)
	t.Cleanup(billing.Stop)

	groupID := int64(3)
	apiKey := &service.APIKey{
		ID: 9, User: &service.User{ID: 42, Balance: 1.5}, GroupID: &groupID,
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, RateMultiplier: 1},
	}
	body := map[string]any{"model": "wan3.0-video", "prompt": "x", "resolution": "720p", "duration": 5}
	c := newInflightTestGinContext()
	c.Request.Header.Set("Accept-Language", "en-US")

	// 已有在途 $1，余额 1.5，预估 2.0 → 1.5 - 1 - 2.0 < 0 → 拒绝。
	held, err := billing.ReserveInflight(context.Background(), apiKey.User, apiKey.Group, nil, 1.0)
	require.NoError(t, err)
	defer held.HandlerDone()

	_, _, err = h.reserveVideoInflight(c, apiKey, nil, "wan3.0-video", body)
	require.ErrorIs(t, err, service.ErrInsufficientBalance)

	// 错误体必须纯英文（billingErrorDetails 的 402 文案）。
	status, code, msg, _ := billingErrorDetails(err, "en-US")
	require.Equal(t, 402, status)
	require.Equal(t, "billing_error", code)
	require.NotContains(t, msg, "余额")
}

func TestReserveVideoInflight_SuccessReservesAndReleases(t *testing.T) {
	cache := newHandlerInflightCache(10)
	est := &stubVideoWorstCaseEstimator{amount: 2.0}
	h, billing := newVideoInflightHandler(cache, est)
	t.Cleanup(billing.Stop)

	groupID := int64(3)
	apiKey := &service.APIKey{
		ID: 9, User: &service.User{ID: 42, Balance: 10}, GroupID: &groupID,
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, RateMultiplier: 1},
	}
	body := map[string]any{
		"model": "wan3.0-video", "prompt": "x", "resolution": "720p",
		"duration": 5, "image_urls": []any{"https://a.example/1.png", "https://a.example/2.png"},
		"video_url": "https://a.example/ref.mp4",
	}
	c := newInflightTestGinContext()

	done, release, err := h.reserveVideoInflight(c, apiKey, nil, "wan3.0-video", body)
	require.NoError(t, err)
	require.Equal(t, 1, cache.count(), "应登记一条在途预留")
	require.Equal(t, "720p", est.args.resolution)
	require.Equal(t, 5, est.args.requestedSec)
	require.Equal(t, 2, est.args.inputImageCount)
	require.True(t, est.args.hasVideoReference)

	// 异步引用仍持有时，handler 结束（done）不释放。
	done()
	require.Equal(t, 1, cache.count())
	release()
	require.Equal(t, 0, cache.count())
	release() // 幂等
	require.Equal(t, 0, cache.count())
}

func TestReserveVideoInflight_SkipsWhenDisabledSubscriptionOrUnpriced(t *testing.T) {
	cache := newHandlerInflightCache(10)
	groupID := int64(3)
	apiKey := &service.APIKey{
		ID: 9, User: &service.User{ID: 42}, GroupID: &groupID,
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, RateMultiplier: 1},
	}
	body := map[string]any{"model": "wan3.0-video", "resolution": "720p", "duration": 5}

	// 未注入估算器 → fail-open
	h, billing := newVideoInflightHandler(cache, nil)
	t.Cleanup(billing.Stop)
	done, release, err := h.reserveVideoInflight(newInflightTestGinContext(), apiKey, nil, "wan3.0-video", body)
	require.NoError(t, err)
	done()
	release()
	require.Equal(t, 0, cache.count())

	// 估算值为 0（无法定价）→ fail-open
	est := &stubVideoWorstCaseEstimator{amount: 0}
	h.videoWorstCaseEstimator = est
	done, release, err = h.reserveVideoInflight(newInflightTestGinContext(), apiKey, nil, "wan3.0-video", body)
	require.NoError(t, err)
	done()
	release()
	require.Equal(t, 0, cache.count())

	// 订阅模式 + 有效订阅 → 跳过登记（不预留）
	est.amount = 2.0
	subKey := *apiKey
	subKey.Group = &service.Group{ID: groupID, Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeSubscription, RateMultiplier: 1}
	done, release, err = h.reserveVideoInflight(newInflightTestGinContext(), &subKey, &service.UserSubscription{ID: 77}, "wan3.0-video", body)
	require.NoError(t, err)
	done()
	release()
	require.Equal(t, 0, cache.count(), "订阅模式不应登记余额预留")
}

func TestVideoInflightEstimate_ParsesBodyLikeBilling(t *testing.T) {
	res, sec, imgs, hasRef := videoInflightEstimate(map[string]any{
		"resolution": "1920x1080", "duration": 6.0,
		"image": "https://x.example/first.png", "media": []any{map[string]any{"type": "last_frame", "url": "https://x.example/last.png"}},
	})
	require.Equal(t, "1920x1080", res)
	require.Equal(t, 6, sec)
	require.Equal(t, 2, imgs)
	require.False(t, hasRef)

	// auto 视为未指定；时长缺失 = 0。
	_, sec, _, hasRef = videoInflightEstimate(map[string]any{"size": "auto", "video_urls": []any{"https://x.example/v.mp4"}})
	require.Equal(t, 0, sec)
	require.True(t, hasRef)
}
