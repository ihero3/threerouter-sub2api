package service

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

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

// MediaPaidQuotaConfig 是「仅实付可用媒体」的计算参数（与后台设置同源）。
//   - Multiplier：媒体可用额度倍数，范围 [MediaPaidQuotaMultiplierMin, MediaPaidQuotaMultiplierMax]，默认 1；
//   - EffectiveAt：新充值新规则生效时间点（UTC）。nil 表示不做时间过滤，
//     计入全部历史实付、消费走 user_media_paid_usage.spent_usd 旧账本；
//     非 nil 时只计 paid_at >= EffectiveAt 的实付，消费走 spent_since_effective_at。
type MediaPaidQuotaConfig struct {
	Multiplier  int
	EffectiveAt *time.Time
}

// MediaPaidQuotaConfigProvider 提供媒体实付额度的实时配置。
type MediaPaidQuotaConfigProvider interface {
	MediaPaidQuotaConfig(ctx context.Context) MediaPaidQuotaConfig
}

func DefaultMediaPaidQuotaConfig() MediaPaidQuotaConfig {
	return MediaPaidQuotaConfig{Multiplier: MediaPaidQuotaMultiplierDefault}
}

// NormalizeMediaPaidQuotaMultiplier 把异常/越界倍数收敛到 [1,10]。
func NormalizeMediaPaidQuotaMultiplier(value int) int {
	if value < MediaPaidQuotaMultiplierMin {
		return MediaPaidQuotaMultiplierDefault
	}
	if value > MediaPaidQuotaMultiplierMax {
		return MediaPaidQuotaMultiplierMax
	}
	return value
}

func parseMediaPaidQuotaMultiplier(raw string) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return MediaPaidQuotaMultiplierDefault
	}
	return NormalizeMediaPaidQuotaMultiplier(value)
}

// ParseMediaPaidOnlyEffectiveAt 解析后台填写的规则生效时间点（RFC3339 / RFC3339Nano）。
// 空串表示不设时间过滤（全历史计入）。
func ParseMediaPaidOnlyEffectiveAt(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(MediaPaidOnlyEffectiveAtLayout, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return nil, fmt.Errorf("invalid media paid only effective time %q: expected RFC3339", raw)
		}
	}
	t = t.UTC()
	return &t, nil
}

// MediaPaidQuotaConfig 从 60s 进程内设置缓存读取倍数与生效时间；
// 查询失败或非法值回退默认（倍数 1、不做时间过滤），保持向后兼容。
func (s *SettingService) MediaPaidQuotaConfig(ctx context.Context) MediaPaidQuotaConfig {
	cfg := DefaultMediaPaidQuotaConfig()
	if s == nil {
		return cfg
	}
	if raw, found := s.getCachedSettingValue(ctx, SettingKeyMediaPaidQuotaMultiplier); found {
		cfg.Multiplier = parseMediaPaidQuotaMultiplier(raw)
	}
	if raw, found := s.getCachedSettingValue(ctx, SettingKeyMediaPaidOnlyEffectiveAt); found {
		if effectiveAt, err := ParseMediaPaidOnlyEffectiveAt(raw); err == nil {
			cfg.EffectiveAt = effectiveAt
		}
	}
	return cfg
}

// EffectiveMediaPaidQuota 按配置把「过滤后的实付合计」和「对应账本消费」折算成媒体额度三元组。
// paidSum 为 SUM(pay_amount)（已按 EffectiveAt 过滤、不含 bonus_amount），尚未乘倍数。
func EffectiveMediaPaidQuota(cfg MediaPaidQuotaConfig, paidSum, spent float64) (paidTotal, spentTotal, remaining float64) {
	paidTotal = paidSum * float64(NormalizeMediaPaidQuotaMultiplier(cfg.Multiplier))
	if paidTotal < 0 {
		paidTotal = 0
	}
	if spent < 0 {
		spent = 0
	}
	remaining = paidTotal - spent
	if remaining < 0 {
		remaining = 0
	}
	return paidTotal, spent, remaining
}

// MediaPaidQuotaProvider 查询用户「真实充值累计 / 媒体累计消费 / 媒体剩余可用额度」。
// 与 RechargeStatusProvider 一样作为可选能力注入，避免改动 UserRepository 主接口影响所有测试桩。
// 返回的 paidTotal 已按倍数与生效时间折算为媒体可用总额（不再是原始实付合计），
// spent 为对应账本列，remaining = max(0, paidTotal - spent)。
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
