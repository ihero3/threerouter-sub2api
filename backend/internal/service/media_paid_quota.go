package service

import (
	"context"
	"net/http"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 媒体生成（图片 / 视频 / 音频）仅限真实充值额度规则的核心错误与纯判定。
//
// 「真实充值」口径与 HasPaidRecharge / SumPaidRechargeAmount 一致：
// payment_orders 中 paid_at 非空且状态为 PAID/RECHARGING/COMPLETED 的余额充值或订阅购买；
// 管理员调账、兑换码、邀请返利不计入。充值赠送 bonus_amount 已计入 payment_order.amount
// 并混进 users.balance，所以不能从 users.balance 反推真实充值，必须用累计实付 pay_amount
// 与 user_media_paid_usage.spent_usd 做硬上限。
var (
	ErrMediaRechargeRequired  = infraerrors.New(http.StatusPaymentRequired, "payment_required", "A completed recharge is required to use image, video, and audio generation models. Bonus credit applies to text models only.")
	ErrMediaPaidQuotaExceeded = infraerrors.New(http.StatusPaymentRequired, "media_paid_quota_exceeded", "Media generation quota reached: image, video, and audio models can only use your paid recharge balance. Bonus credit applies to text models only. Top up to continue.")
)

// mediaPaidQuotaEpsilon 容忍 NUMERIC(20,8) 与 float64 的 8 位量化误差。
const mediaPaidQuotaEpsilon = 1e-8

// MediaPaidQuotaProvider 查询用户「真实充值累计 / 媒体累计消费 / 媒体剩余可用额度」。
// 与 RechargeStatusProvider 一样作为可选能力注入，避免改动 UserRepository 主接口影响所有测试桩。
type MediaPaidQuotaProvider interface {
	MediaPaidQuota(ctx context.Context, userID int64) (paidTotal, spent, remaining float64, err error)
}

// mediaGenerationContextKey 用于在请求 context 中标记「本次是媒体生成请求」。
// 路由层统一打标，BillingCacheService 在唯一准入门据此切换到媒体规则，
// 避免逐个 handler 复制判断而漏掉入口。
type mediaGenerationContextKey struct{}

// WithMediaGeneration 返回标记了媒体生成的 context。
func WithMediaGeneration(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, mediaGenerationContextKey{}, true)
}

// IsMediaGenerationContext 判断 context 是否标记了媒体生成请求。
func IsMediaGenerationContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(mediaGenerationContextKey{}).(bool)
	return v
}

// CheckMediaPaidQuota 纯判定：本次媒体费用是否仍在真实充值总额内。
// paidTotal 为累计实付（不含 bonus_amount），spent 为已累计媒体消费。
func CheckMediaPaidQuota(paidTotal, spent, cost float64) error {
	if cost <= 0 {
		return nil
	}
	if paidTotal <= 0 {
		return ErrMediaRechargeRequired
	}
	if spent+cost > paidTotal+mediaPaidQuotaEpsilon {
		return ErrMediaPaidQuotaExceeded
	}
	return nil
}
