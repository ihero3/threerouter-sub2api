package handler

import (
	"context"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// TestUsageRecordContextPropagatesMediaGenerationMarker 锁死「媒体生成」context 标记
// 必须跨异步用量记录任务传递：usageRecordContext 只复制必要字段，若丢掉该标记，
// OpenAI 兼容媒体（图片/视频/语音）的 applyUsageBilling 会把 IsMediaGeneration 判成
// false，导致媒体实付额度账本漏记、每日赠送仍可抵扣媒体费用（2026-12-26 审查发现）。
func TestUsageRecordContextPropagatesMediaGenerationMarker(t *testing.T) {
	base := context.Background()
	require.False(t, service.IsMediaGenerationContext(usageRecordContext(base, context.Background())))

	marked := service.WithMediaGeneration(base)
	require.True(t, service.IsMediaGenerationContext(usageRecordContext(marked, context.Background())),
		"媒体标记必须从请求 context 复制到计费任务 context")
	// 二次包装（任务执行时再以 worker ctx 为 base）同样保留标记。
	first := usageRecordContext(marked, context.Background())
	require.True(t, service.IsMediaGenerationContext(usageRecordContext(first, context.Background())))
}

// TestGrokMediaAndVoiceUsageMarkMediaGeneration 锁死 Grok 媒体 / Seedance 原生 /
// Grok Voice 的计费任务显式打媒体标记：这些链路可能在 GET 轮询（状态查询）或
// GET /v1/realtime 时结算，不在 mediaGenerationContext 中间件的 POST 白名单里。
func TestGrokMediaAndVoiceUsageMarkMediaGeneration(t *testing.T) {
	for _, file := range []string{"grok_media.go", "grok_audio.go"} {
		t.Run(file, func(t *testing.T) {
			src, err := os.ReadFile(file)
			require.NoError(t, err)
			body := string(src)
			require.Contains(t, body, "service.WithMediaGeneration(c.Request.Context())",
				"计费任务提交前必须显式打媒体生成标记")
		})
	}
}
