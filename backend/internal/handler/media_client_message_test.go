package handler

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMediaTaskClientErrorSurfacesUpstreamReason 锁死媒体/视频任务对调用方的错误文案口径
// （2026-12-26 用户拍板）：任务失败时把上游给出的真实原因整理后返回给调用方，
// 而不是一律回 "Upstream request failed" 这类统一话术；只有提取不到可读原因时
// 才由 MediaTaskClientErrorMessage 回退统一话术。
//
// 客户端可见文案必须经 service.MediaTaskClientErrorMessage 统一整理，不得直接把
// 落库的 record.ErrorMessage 原样塞进 response.Error（避免整段原始 JSON/密钥片段
// 透给终端用户）。
func TestMediaTaskClientErrorSurfacesUpstreamReason(t *testing.T) {
	for _, file := range []string{"media_gateway_handler.go", "video_gateway_handler.go"} {
		t.Run(file, func(t *testing.T) {
			src, err := os.ReadFile(file)
			require.NoError(t, err)
			body := string(src)
			require.NotContains(t, body, "response.Error = record.ErrorMessage",
				"客户端可见错误不得直接回显落库的上游原文")
			require.Contains(t, body, "service.MediaTaskClientErrorMessage(record.ErrorMessage)",
				"必须经统一整理后返回真实上游原因")
		})
	}
}

// 生图同步端点在任务 failed 时同样经 MediaTaskClientErrorMessage 返回整理后的真实原因；
// 只有 ErrorMessage 为空时才回退 "Image generation failed"。
func TestOpenAIImagesFailedBranchSurfacesUpstreamReason(t *testing.T) {
	src, err := os.ReadFile("media_gateway_images.go")
	require.NoError(t, err)
	body := string(src)
	require.NotContains(t, body, "message := strings.TrimSpace(record.ErrorMessage)",
		"失败分支不得把落库的 record.ErrorMessage 原样当作客户端文案")
	require.Contains(t, body, "service.MediaTaskClientErrorMessage(record.ErrorMessage)")
	// 响应体构造失败仍只回泛化话术，不拼接 err.Error()（内部路径/URL）。
	require.NotContains(t, body, `" payload: "+err.Error()`)
}
