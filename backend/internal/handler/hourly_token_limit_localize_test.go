package handler

import (
	"testing"

	pkgerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// 未充值限额提示：默认英文，按 Accept-Language 切中文；额度取 metadata 并千分位格式化。
func TestHourlyTokenLimitMessageLocalization(t *testing.T) {
	err := service.ErrHourlyTokenLimitExceeded.WithMetadata(map[string]string{
		service.HourlyTokenLimitMetadataKey: "6000000",
	})
	const en = "6,000,000 free tokens per hour for non-recharged users. Quota refreshes hourly."
	const zh = "未充值用户每小时免费额度 6,000,000 tokens，每小时刷新。"

	tests := []struct {
		name     string
		lang     string
		expected string
	}{
		{"default english", "", en},
		{"explicit english", "en-US,en;q=0.9", en},
		{"english wins on higher weight", "en;q=0.9,zh;q=0.8", en},
		{"chinese plain", "zh", zh},
		{"chinese with region", "zh-CN,zh;q=0.9,en;q=0.8", zh},
		{"underscore locale", "zh_CN", zh},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.expected, hourlyTokenLimitMessage(err, tt.lang))
		})
	}
}

// 额度随后台配置变化，文案数字跟着变（不写死 6M）。
func TestHourlyTokenLimitMessageDynamicQuota(t *testing.T) {
	err := service.ErrHourlyTokenLimitExceeded.WithMetadata(map[string]string{
		service.HourlyTokenLimitMetadataKey: "1000000",
	})
	require.Equal(t, "1,000,000 free tokens per hour for non-recharged users. Quota refreshes hourly.",
		hourlyTokenLimitMessage(err, "en"))
	require.Equal(t, "未充值用户每小时免费额度 1,000,000 tokens，每小时刷新。",
		hourlyTokenLimitMessage(err, "zh"))
}

// metadata 缺失或非法时退回原始文案，不展示错误数字。
func TestHourlyTokenLimitMessageFallback(t *testing.T) {
	original := pkgerrors.Message(service.ErrHourlyTokenLimitExceeded)
	require.Equal(t, original, hourlyTokenLimitMessage(service.ErrHourlyTokenLimitExceeded, "zh"))

	for _, raw := range []string{"not-a-number", "-1"} {
		err := service.ErrHourlyTokenLimitExceeded.WithMetadata(map[string]string{
			service.HourlyTokenLimitMetadataKey: raw,
		})
		require.Equal(t, original, hourlyTokenLimitMessage(err, "en"), "raw=%s", raw)
	}
}

// 错误映射集成：402 / 错误码 / 无 Retry-After，message 按语言切换，省略语言默认英文。
func TestBillingErrorDetailsHourlyTokenLimitLocalized(t *testing.T) {
	err := service.ErrHourlyTokenLimitExceeded.WithMetadata(map[string]string{
		service.HourlyTokenLimitMetadataKey: "6000000",
	})

	status, code, message, retryAfter := billingErrorDetails(err, "zh-CN")
	require.Equal(t, 402, status)
	require.Equal(t, "hourly_token_limit_exceeded", code)
	require.Zero(t, retryAfter, "402 不再下发 Retry-After，避免工具据此重试")
	require.Contains(t, message, "未充值用户每小时免费额度 6,000,000 tokens")

	_, _, messageEn, _ := billingErrorDetails(err, "en")
	require.Contains(t, messageEn, "6,000,000 free tokens per hour")

	_, _, messageDefault, _ := billingErrorDetails(err)
	require.Equal(t, messageEn, messageDefault, "省略语言参数时默认英文")
}

// 新文案不含旧英文短语，管理员错误日志过滤必须同时覆盖中英文版本。
func TestMatchesHourlyTokenLimitKeywordLocalized(t *testing.T) {
	for _, text := range []string{
		"6,000,000 free tokens per hour for non-recharged users. Quota refreshes hourly.",
		"未充值用户每小时免费额度 6,000,000 tokens，每小时刷新。",
		"Hourly token quota exceeded: free-tier hourly token limit reached.",
	} {
		require.True(t, matchesHourlyTokenLimitKeyword(text), "text=%s", text)
		require.True(t, shouldSkipHourlyTokenLimitExceeded(text, "", ""), "text=%s", text)
	}
	require.False(t, matchesHourlyTokenLimitKeyword("upstream connection reset"))
}
