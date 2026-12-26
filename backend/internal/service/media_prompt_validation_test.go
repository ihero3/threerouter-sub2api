package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestValidateMediaPromptRequired 锁定 fix A：空 prompt 在选号 / 打上游之前被拦成
// 400（*MediaInvalidRequestError），且音频带参考素材时可省略 prompt。
func TestValidateMediaPromptRequired(t *testing.T) {
	cases := []struct {
		name    string
		kind    MediaKind
		req     *MediaCreateRequest
		wantErr bool
	}{
		{"image empty", MediaKindImage, &MediaCreateRequest{}, true},
		{"image with prompt", MediaKindImage, &MediaCreateRequest{Prompt: "a cat"}, false},
		{"video empty", MediaKindVideo, &MediaCreateRequest{}, true},
		{"video with prompt", MediaKindVideo, &MediaCreateRequest{Prompt: "explosion"}, false},
		{"audio empty no ref", MediaKindAudio, &MediaCreateRequest{}, true},
		{"audio empty with media ref", MediaKindAudio, &MediaCreateRequest{Media: []VideoMediaInput{{Type: "audio", URL: "http://x/a.mp3"}}}, false},
		{"audio empty with audio ref url", MediaKindAudio, &MediaCreateRequest{AudioRefURLs: []string{"http://x/a.mp3"}}, false},
		{"audio with prompt", MediaKindAudio, &MediaCreateRequest{Prompt: "hello"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateMediaPromptRequired(c.kind, c.req)
			if c.wantErr {
				require.Error(t, err)
				var inv *MediaInvalidRequestError
				require.ErrorAs(t, err, &inv)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestParseMediaCreateRequest_NestedInputPrompt 锁定 fix B：阿里 DashScope 原生
// 异步协议把 prompt 放在 input.prompt，顶层无 prompt 时必须回落到这里，
// 否则上游会回 "Field required: input.prompt"。
func TestParseMediaCreateRequest_NestedInputPrompt(t *testing.T) {
	body := map[string]any{
		"model": "qwen-image-3.0",
		"input": map[string]any{
			"prompt": "a red apple",
		},
	}
	req, err := parseMediaCreateRequest(MediaKindImage, "qwen-image-3.0", body)
	require.NoError(t, err)
	require.Equal(t, "a red apple", req.Prompt)
}

// TestSanitizeMediaUpstreamErrorMessage 锁定媒体链路对调用方的错误文案口径
// （2026-12-26 用户拍板）：优先把上游给出的真实原因整理后返回给调用方，
// 让用户知道怎么改参数；提取不到可读原因时才按状态码回退平台统一话术。
func TestSanitizeMediaUpstreamErrorMessage(t *testing.T) {
	// OpenAI 风格 error 对象：返回上游 message
	openaiBody := []byte(`{"error":{"message":"Invalid prompt","code":"invalid_request_error","type":"invalid_request_error"}}`)
	got := sanitizeMediaUpstreamErrorMessage(400, openaiBody)
	require.Equal(t, "Invalid prompt", got)

	// DashScope / MiniMax 顶层 code + message：返回 message
	dashBody := []byte(`{"code":"InvalidParameter","message":"Field required: input.prompt"}`)
	got = sanitizeMediaUpstreamErrorMessage(400, dashBody)
	require.Equal(t, "Field required: input.prompt", got)

	// 空体 / 无 message 的体：仍按状态码给平台统一话术
	require.Equal(t, "Upstream request failed", sanitizeMediaUpstreamErrorMessage(400, []byte("")))
	require.Equal(t, "Upstream request failed", sanitizeMediaUpstreamErrorMessage(400, []byte(`{"code":"invalid_request"}`)))
	require.Equal(t, "Upstream request failed", sanitizeMediaUpstreamErrorMessage(400, []byte("<html><body>502 Bad Gateway</body></html>")))

	// 非 JSON 纯文本：作为上游原因返回并截断长度，不整段无界回显
	long := []byte("some raw text longer than two hundred fifty six characters " + strings.Repeat("x", 2000))
	got = sanitizeMediaUpstreamErrorMessage(500, long)
	require.True(t, strings.HasPrefix(got, "some raw text longer than two hundred fifty six characters"))
	require.LessOrEqual(t, len([]rune(got)), 403)
	require.Contains(t, got, "...")

	// 状态码兜底映射（空体时）
	require.Equal(t, "Upstream authentication failed", sanitizeMediaUpstreamErrorMessage(401, nil))
	require.Equal(t, "Upstream access denied", sanitizeMediaUpstreamErrorMessage(403, nil))
	require.Equal(t, "Upstream resource not found", sanitizeMediaUpstreamErrorMessage(404, nil))
	require.Equal(t, "Upstream rate limit exceeded", sanitizeMediaUpstreamErrorMessage(429, nil))
	require.Equal(t, "Upstream service temporarily unavailable", sanitizeMediaUpstreamErrorMessage(500, nil))
}
