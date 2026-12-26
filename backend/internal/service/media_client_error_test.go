package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaTaskClientErrorMessage_ReturnsUpstreamReason(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "seedance 嵌套 details/error/JSON 字符串",
			raw:  `Creation generation failed: {"status":400,"statusText":"Bad Request","details":"{\"status\":\"failed\",\"error\":\"long-polling wait failed: Error: Task create error! {\\\"code\\\":\\\"invalid_request\\\",\\\"message\\\":\\\"base64 image is not supported for video submission; please provide a public image URL\\\",\\\"data\\\":null}\",\"updated_at\":1798284779302}"}`,
			want: "base64 image is not supported for video submission; please provide a public image URL",
		},
		{
			name: "minimax 时长越界（Recovered upstream error 包装）",
			raw:  `Recovered upstream error 400: {"type":"error","error":{"type":"bad_request_error","message":"invalid params, model MiniMax-H3 does not support duration 3s, supported durations: 4s, 5s, 6s, 7s, 8s, 9s, 10s, 11s, 12s, 13s, 14s, 15s (2013)","http_code":"400"},"request_id":"077eb0ee55b3f88bb368ccb267343cbb"}`,
			want: "invalid params, model MiniMax-H3 does not support duration 3s, supported durations: 4s, 5s, 6s, 7s, 8s, 9s, 10s, 11s, 12s, 13s, 14s, 15s (2013)",
		},
		{
			name: "DashScope 顶层 message",
			raw:  `{"code":"InvalidParameter","message":"Field required: input.prompt","request_id":"abc"}`,
			want: "Field required: input.prompt",
		},
		{
			name: "OpenAI 风格 error.message",
			raw:  `{"error":{"message":"Invalid prompt","code":"invalid_request_error","type":"invalid_request_error"}}`,
			want: "Invalid prompt",
		},
		{
			name: "旧记录里的通用话术原样返回",
			raw:  "Upstream request failed",
			want: "Upstream request failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, MediaTaskClientErrorMessage(tc.raw))
		})
	}
}

func TestMediaTaskClientErrorMessage_FallsBackOnlyWhenNoReason(t *testing.T) {
	for _, raw := range []string{
		"",
		"   ",
		"<html><body>502 Bad Gateway</body></html>",
		`{"code":"invalid_request"}`,
	} {
		require.Equal(t, "Upstream request failed", MediaTaskClientErrorMessage(raw), "raw=%q", raw)
	}
}

func TestMediaTaskClientErrorMessage_RedactsSecretsAndInlineMedia(t *testing.T) {
	got := MediaTaskClientErrorMessage(`{"error":{"message":"Rejected Authorization: Bearer sk-1234567890abcdef1234567890 and api_key=super-secret-value data:image/jpeg;base64,AAAA////"}}`)
	require.Contains(t, got, "Rejected")
	require.NotContains(t, got, "1234567890abcdef")
	require.NotContains(t, got, "super-secret-value")
	require.NotContains(t, got, "AAAA////")
	require.Contains(t, got, "[inline media omitted]")
}

func TestMediaUpstreamRequestErrorKeepsReadableReason(t *testing.T) {
	err := &MediaUpstreamRequestError{StatusCode: 400, Message: "invalid params, model MiniMax-H3 does not support duration 3s"}
	require.Contains(t, err.Error(), "does not support duration 3s")
}
