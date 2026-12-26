package handler

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBillingErrorDetailsMediaPaidQuota(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		lang     string
		wantCode string
		wantMsg  string
	}{
		{
			"recharge_required_en", service.ErrMediaRechargeRequired, "en",
			"payment_required",
			"A completed recharge is required to use image, video, and audio generation models. Bonus credit applies to text models only.",
		},
		{
			"recharge_required_zh", service.ErrMediaRechargeRequired, "zh-CN",
			"payment_required",
			"使用图片、视频、音频生成模型需要先完成充值；赠送额度仅限文本模型使用。",
		},
		{
			"quota_exceeded_en", service.ErrMediaPaidQuotaExceeded, "en",
			"media_paid_quota_exceeded",
			"Media generation quota reached: image, video, and audio models can only use your paid recharge balance. Bonus credit applies to text models only. Top up to continue.",
		},
		{
			"quota_exceeded_zh", service.ErrMediaPaidQuotaExceeded, "zh",
			"media_paid_quota_exceeded",
			"媒体生成额度已用完：图片、视频、音频模型仅可使用真实充值额度，赠送额度仅限文本模型。请充值后继续使用。",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, code, message, retryAfter := billingErrorDetails(tc.err, tc.lang)
			require.Equal(t, http.StatusPaymentRequired, status)
			require.Equal(t, tc.wantCode, code)
			require.Equal(t, tc.wantMsg, message)
			require.Zero(t, retryAfter)
		})
	}
}
