package handler

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestApplyDefaultVideoModelToJSONBody 缺省 model 补默认视频模型，非字符串 / 畸形体原样交给下游拒绝。
func TestApplyDefaultVideoModelToJSONBody(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"missing model", `{"content":[{"type":"text","text":"x"}]}`, `{"content":[{"type":"text","text":"x"}],"model":"` + DefaultVideoModel + `"}`},
		{"blank model", `{"model":"  ","content":[]}`, `{"content":[],"model":"` + DefaultVideoModel + `"}`},
		{"explicit model kept", `{"model":"doubao-seedance","content":[]}`, `{"model":"doubao-seedance","content":[]}`},
		{"non-string model unchanged", `{"model":123,"content":[]}`, `{"model":123,"content":[]}`},
		{"non-object unchanged", `[1,2,3]`, `[1,2,3]`},
		{"non-json unchanged", `not json`, `not json`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(applyDefaultVideoModelToJSONBody([]byte(tc.body), DefaultVideoModel))
			if tc.name == "missing model" || tc.name == "blank model" {
				// sjson 的字段顺序不保证，按解析结果断言。
				var gotMap, wantMap map[string]any
				require.NoError(t, json.Unmarshal([]byte(got), &gotMap))
				require.NoError(t, json.Unmarshal([]byte(tc.want), &wantMap))
				require.Equal(t, wantMap, gotMap)
				return
			}
			require.Equal(t, tc.want, got)
		})
	}
}

// TestRewriteSeedanceCreateBody_RewritesInlineMediaToTempURL：Seedance 原生入口把
// content[].image_url.url 的 data: base64 落盘为临时公网 URL 后放回请求体；
// 非法内联类型直接 400，不转发上游（rewrite 返回 false）。
func TestRewriteSeedanceCreateBody_RewritesInlineMediaToTempURL(t *testing.T) {
	withConfiguredTempStore(t, mediaTempUploadTestBase)
	gin.SetMode(gin.TestMode)
	h := &OpenAIGatewayHandler{}

	imgData := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("seedance-native-img"))
	raw, _ := json.Marshal(map[string]any{
		"model": "seedance-2.0-mini",
		"content": []any{
			map[string]any{"type": "text", "text": "a cat"},
			map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]any{"url": imgData}},
		},
	})

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(string(raw)))
	require.True(t, h.rewriteSeedanceCreateBody(c))

	rewritten, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(rewritten, &out))
	content := out["content"].([]any)
	gotURL := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	require.True(t, strings.HasPrefix(gotURL, mediaTempUploadTestBase+service.MediaTempURLPathPrefix), "got=%q", gotURL)
	require.True(t, strings.HasSuffix(gotURL, ".jpg"))
	require.NotContains(t, string(rewritten), "data:image")

	// 非法内联类型（svg）→ 400，请求不交给下游。
	bad := `{"model":"seedance-2.0-mini","content":[{"type":"image_url","image_url":{"url":"data:image/svg+xml;base64,PHN2Zy8+"}}]}`
	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v3/contents/generations/tasks", strings.NewReader(bad))
	require.False(t, h.rewriteSeedanceCreateBody(c))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "unsupported inline media type")
}

// TestMediaBodyErrorMessage 读体失败文案：超过 32MB 给出可操作指引，其余保持通用文案。
func TestMediaBodyErrorMessage(t *testing.T) {
	require.Equal(t, "", mediaBodyErrorMessage(nil))
	require.Equal(t, 32*1024*1024, maxMediaBodySize)
	got := mediaBodyErrorMessage(&http.MaxBytesError{Limit: maxMediaBodySize})
	require.Contains(t, got, "32 MB")
	require.Contains(t, got, "http(s) URL")
	require.Equal(t, "Failed to read request body", mediaBodyErrorMessage(errors.New("boom")))
}
