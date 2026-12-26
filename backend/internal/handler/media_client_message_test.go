package handler

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMediaTaskClientErrorNeverLeaksUpstreamText 锁死媒体/视频/生图任务对调用方的错误文案。
//
// media_vendor_image_adapter.go 在「HTTP 200 带业务错误码」等分支会把上游
// message / status_msg 拼进 ErrorMessage 落库（运营排障需要，保留在 UpstreamRaw
// 与库内供排障），但 handler 原样把 record.ErrorMessage 塞进 response.Error 或
// 错误响应体返回终端用户，与 media_upstream_failure.go「媒体链路对调用方一律用
// 平台统一话术」冲突（mandate①：客户端永不可见上游原文）。
func TestMediaTaskClientErrorNeverLeaksUpstreamText(t *testing.T) {
	for _, file := range []string{"media_gateway_handler.go", "video_gateway_handler.go", "media_gateway_images.go"} {
		t.Run(file, func(t *testing.T) {
			src, err := os.ReadFile(file)
			require.NoError(t, err)
			body := string(src)
			require.NotContains(t, body, "response.Error = record.ErrorMessage",
				"客户端可见错误不得直接回显落库的上游原文")
			require.NotContains(t, body, "strings.TrimSpace(record.ErrorMessage)",
				"失败响应消息不得取自落库的上游原文")
			require.Contains(t, body, "service.MediaUpstreamClientMessage(",
				"必须改用平台统一文案")
		})
	}
}

// TestOpenAIImagesHandlerErrorPathsNeverLeakUpstreamText 锁死生图端点（OpenAI ImagesResponse
// 适配层）的两处上游原文泄露点：failed 分支的 record.ErrorMessage 与 b64 转码失败时的
// err.Error()（可能带上游 URL / 响应状态）。完整细节只进日志。
func TestOpenAIImagesHandlerErrorPathsNeverLeakUpstreamText(t *testing.T) {
	src, err := os.ReadFile("media_gateway_images.go")
	require.NoError(t, err)
	body := string(src)
	require.NotContains(t, body, `" payload: "+err.Error()`,
		"生图响应体构造失败不得把内部错误原文拼给客户端")
	require.Contains(t, body, `service.MediaUpstreamClientMessage(0)`,
		"生图 failed 分支必须回平台统一话术")
}
