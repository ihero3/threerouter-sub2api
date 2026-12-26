package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMediaTaskLocalIDFromRequestID(t *testing.T) {
	cases := []struct {
		in     string
		wantID string
		wantOK bool
	}{
		{"media-image:img_abc", "img_abc", true},
		{"video-task:vid_x1", "vid_x1", true},
		{"media-audio:aud_9", "aud_9", true},
		{" video-task:vid_x1 ", "vid_x1", true},
		{"req_123456", "", false},
		{"video-task:", "", false},
		{"", "", false},
		{"media-image-:x", "", false},
	}
	for _, tc := range cases {
		gotID, gotOK := MediaTaskLocalIDFromRequestID(tc.in)
		require.Equal(t, tc.wantID, gotID, tc.in)
		require.Equal(t, tc.wantOK, gotOK, tc.in)
	}
}

func TestMediaTaskURLsDedupAndOrder(t *testing.T) {
	require.Equal(t,
		[]string{"https://a/1.mp4", "https://a/2.mp4"},
		MediaTaskURLs("https://a/1.mp4", []string{"https://a/1.mp4", "https://a/2.mp4"}))
	require.Equal(t,
		[]string{"https://a/1.mp4"},
		MediaTaskURLs("https://a/1.mp4", nil))
	require.Empty(t, MediaTaskURLs("", nil))
}

func TestMediaTaskPromptVariants(t *testing.T) {
	require.Equal(t, "hello", MediaTaskPrompt(MediaKindVideo, map[string]any{"prompt": "hello"}))
	require.Equal(t, "p2", MediaTaskPrompt(MediaKindImage, map[string]any{"input": map[string]any{"prompt": "p2"}}))
	// 音频兼容 input.text / text
	require.Equal(t, "tts text", MediaTaskPrompt(MediaKindAudio, map[string]any{"input": map[string]any{"text": "tts text"}}))
	require.Equal(t, "raw", MediaTaskPrompt(MediaKindAudio, map[string]any{"text": "raw"}))
	// 非音频不读 text（避免把 prompt 以外的字段误当提示词）
	require.Equal(t, "", MediaTaskPrompt(MediaKindVideo, map[string]any{"text": "raw"}))
	// 疑似密钥按 request_preview 同口径打码
	require.Equal(t, "use Bearer *** here", MediaTaskPrompt(MediaKindVideo, map[string]any{"prompt": "use Bearer abcdefghijklmnop123 here"}))
}

func TestFormatMediaTaskParamsFiltersAndOrder(t *testing.T) {
	body := map[string]any{
		"model":               "seedance-2.0-mini",
		"prompt":              "long prompt",
		"duration":            float64(15),
		"aspect_ratio":        "16:9",
		"resolution":          "auto",
		"watermark":           false,
		"seed":                float64(42),
		"image":               "data:image/png;base64," + string(make([]byte, 4096)),
		"request_id":          "should-not-appear",
		"generation_settings": "duplicate prompt text",
		"media":               []any{map[string]any{"type": "reference_image", "url": "https://cdn/x.png"}},
	}
	params := FormatMediaTaskParams(body, []string{"model", "prompt", "duration", "aspect_ratio", "resolution", "watermark", "seed"})
	keys := make([]string, 0, len(params))
	for _, kv := range params {
		keys = append(keys, kv.Key)
	}
	// 提示词/model/幂等键/generation_settings 都被过滤；其余按 rawOrder 在前、字典序在后
	require.Equal(t, []string{"duration", "aspect_ratio", "resolution", "watermark", "seed", "image", "media"}, keys)
	require.Equal(t, "15", params[0].Value)
	require.Equal(t, "false", params[3].Value)
	require.Contains(t, params[5].Value, "data:image/png;base64")
	require.Contains(t, params[5].Value, "KB")
	require.NotContains(t, params[5].Value, "data:image/png;base64,iVBOR")
	// 嵌套对象 JSON 化
	require.Equal(t, `[{"type":"reference_image","url":"https://cdn/x.png"}]`, params[6].Value)
}

func TestMediaTaskDetailFromRecord(t *testing.T) {
	rec := &MediaTaskRecord{
		ID:          7,
		LocalID:     "vid_7",
		MediaKind:   MediaKindVideo,
		PublicModel: "seedance-2.0-mini",
		Status:      "succeeded",
		Resolution:  "1080p",
		DurationSec: 15,
		MediaURL:    "https://cdn/v.mp4",
		RequestBody: map[string]any{
			"model":        "seedance-2.0-mini",
			"prompt":       "prompt text",
			"duration":     float64(15),
			"aspect_ratio": "16:9",
		},
	}
	detail := MediaTaskDetailFromRecord(rec, nil)
	require.NotNil(t, detail)
	require.Equal(t, []string{"https://cdn/v.mp4"}, detail.URLs)
	require.Equal(t, "prompt text", detail.Prompt)
	require.Equal(t, 15, detail.DurationSec)
	require.Len(t, detail.Params, 2)
	require.Equal(t, "aspect_ratio", detail.Params[0].Key)
	require.Equal(t, "duration", detail.Params[1].Key)
}

// TestFailedMediaTaskDetailHasEmptyURLs 锁死失败任务（media_url 为空/NULL）的详情折叠：
// 正常返回 notFound=false、URLs 为空切片、err=nil，不能因可空列导致整条详情报错。
func TestFailedMediaTaskDetailHasEmptyURLs(t *testing.T) {
	rec := &MediaTaskRecord{
		ID:           8,
		LocalID:      "vid_failed",
		MediaKind:    MediaKindVideo,
		UserID:       7,
		PublicModel:  "seedance-2.0-mini",
		Status:       "failed",
		MediaURL:     "",
		MediaURLs:    nil,
		ErrorMessage: "upstream task timed out",
		RequestBody: map[string]any{
			"model":  "seedance-2.0-mini",
			"prompt": "p",
		},
	}
	svc := &MediaTaskService{mediaTaskRepo: &fakeMediaTaskRepoForWait{record: rec}}

	detail, notFound, err := svc.GetTaskDetailByLocalID(context.Background(), "vid_failed", 7)
	require.NoError(t, err)
	require.False(t, notFound)
	require.NotNil(t, detail)
	require.Empty(t, detail.URLs)
}

func TestMediaTaskRequestBodyOrderKeepsTopLevelOnly(t *testing.T) {
	raw := []byte(`{"model":"m","prompt":"p","input":{"prompt":"inner","voice":"v"},"duration":15}`)
	order := MediaTaskRequestBodyOrder(raw)
	require.Equal(t, []string{"model", "prompt", "input", "duration"}, order)
}

func TestMediaTaskRequestBodyOrderNestedArraysAndObjects(t *testing.T) {
	raw := []byte(`{"a":1,"arr":[{"x":1},[2,3]],"b":"v","nested":{"k":"v","m":[1]},"c":true}`)
	require.Equal(t, []string{"a", "arr", "b", "nested", "c"}, MediaTaskRequestBodyOrder(raw))
	require.Nil(t, MediaTaskRequestBodyOrder([]byte(`[1,2]`)))
	require.Nil(t, MediaTaskRequestBodyOrder(nil))
}
