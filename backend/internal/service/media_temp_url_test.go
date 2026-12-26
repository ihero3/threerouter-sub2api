package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const mediaTempTestBase = "https://gw.example.com"

func TestMediaTempURLStore_MaterializeDataURI(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	store := NewMediaTempURLStore(dir, mediaTempTestBase+"/v1")
	store.now = func() time.Time { return now }

	payload := []byte("fake-jpeg-bytes")
	dataURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(payload)

	url, changed, err := store.Materialize(dataURI, "")
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, strings.HasPrefix(url, mediaTempTestBase+MediaTempURLPathPrefix))
	require.NotContains(t, url, "com/v1/", "baseURL 误带的 /v1 必须剥掉")

	name := strings.TrimPrefix(url, mediaTempTestBase+MediaTempURLPathPrefix)
	require.True(t, strings.HasSuffix(name, ".jpg"))
	got, err := os.ReadFile(filepath.Join(dir, "uploads", "media-temp", name))
	require.NoError(t, err)
	require.Equal(t, payload, got)

	// 同内容重复提交复用同一文件名，并把 mtime 刷新到本次使用时间（保留期重新计算）。
	now = now.Add(6 * time.Hour)
	url2, changed2, err := store.Materialize(dataURI, "")
	require.NoError(t, err)
	require.True(t, changed2)
	require.Equal(t, url, url2)
	info, err := os.Stat(filepath.Join(dir, "uploads", "media-temp", name))
	require.NoError(t, err)
	require.True(t, info.ModTime().Equal(now))

	// 文件可被公开下载路由解析。
	resolved, ok := store.ResolveFile(name)
	require.True(t, ok)
	require.Equal(t, filepath.Join(dir, "uploads", "media-temp", name), resolved)
}

func TestMediaTempURLStore_PassthroughHTTPURL(t *testing.T) {
	store := NewMediaTempURLStore(t.TempDir(), mediaTempTestBase)
	url, changed, err := store.Materialize("https://cdn.example.com/a.png", "")
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, "https://cdn.example.com/a.png", url)
	_, statErr := os.Stat(store.Dir())
	require.True(t, os.IsNotExist(statErr), "http(s) URL 不应触发落盘目录创建")
}

func TestMediaTempURLStore_RejectsUnsupportedInlineMedia(t *testing.T) {
	store := NewMediaTempURLStore(t.TempDir(), mediaTempTestBase)
	cases := map[string]string{
		"svg xss":          "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte("<svg/>")),
		"html":             "data:text/html;base64," + base64.StdEncoding.EncodeToString([]byte("<h1>x</h1>")),
		"bad base64":       "data:image/png;base64,@@@not-base64@@@",
		"empty payload":    "data:image/png;base64,",
		"not base64 flag":  "data:image/png;utf8,abc",
		"missing comma":    "data:image/png;base64",
		"missing mimetype": "data:;base64,AAAA",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, err := store.Materialize(raw, "")
			require.Error(t, err)
			var inv *MediaInvalidRequestError
			require.ErrorAs(t, err, &inv)
		})
	}
}

func TestMediaTempURLStore_MaterializeRequiresBaseURL(t *testing.T) {
	store := NewMediaTempURLStore(t.TempDir())
	_, _, err := store.Materialize("data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("x")), "")
	require.Error(t, err)
	var inv *MediaInvalidRequestError
	require.ErrorAs(t, err, &inv)

	// 未配置 baseURL 时退回请求 origin。
	url, changed, err := store.Materialize("data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("x")), mediaTempTestBase+"/")
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, strings.HasPrefix(url, mediaTempTestBase+MediaTempURLPathPrefix))
}

func TestMediaTempURLStore_CleanupExpiredDeletesOldFiles(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "uploads", "media-temp"), 0o755)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	store := NewMediaTempURLStore(dir, mediaTempTestBase)
	store.now = func() time.Time { return now }

	oldURL, _, err := store.Materialize("data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("old")), "")
	require.NoError(t, err)
	freshURL, _, err := store.Materialize("data:image/png;base64,"+base64.StdEncoding.EncodeToString([]byte("fresh")), "")
	require.NoError(t, err)

	oldName := strings.TrimPrefix(oldURL, mediaTempTestBase+MediaTempURLPathPrefix)
	freshName := strings.TrimPrefix(freshURL, mediaTempTestBase+MediaTempURLPathPrefix)
	oldTime := now.Add(-25 * time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "uploads", "media-temp", oldName), oldTime, oldTime))

	removed, err := store.CleanupExpired(now)
	require.NoError(t, err)
	require.Equal(t, 1, removed)

	_, oldErr := os.Stat(filepath.Join(dir, "uploads", "media-temp", oldName))
	require.True(t, os.IsNotExist(oldErr), "超过 24 小时的临时素材必须被删除")
	_, freshErr := os.Stat(filepath.Join(dir, "uploads", "media-temp", freshName))
	require.NoError(t, freshErr, "24 小时内的临时素材必须保留")

	// 过期文件不再被公开路由解析。
	_, ok := store.ResolveFile(oldName)
	require.False(t, ok, "已过期文件即使尚未清理也不应再对外提供")
}

func TestMediaTempURLStore_ResolveFileRejectsTraversal(t *testing.T) {
	store := NewMediaTempURLStore(t.TempDir(), mediaTempTestBase)
	for _, name := range []string{"", "../secret.png", "a/b.png", "a\\b.png", "short.png", "zz.png", "abcdef0123456789.svg"} {
		_, ok := store.ResolveFile(name)
		require.False(t, ok, "name=%q", name)
	}
}

func TestMaterializeMediaCreateRefs_ReplacesAllInlineSlots(t *testing.T) {
	prev := CurrentMediaTempURLStore()
	store := NewMediaTempURLStore(t.TempDir(), mediaTempTestBase)
	ConfigureMediaTempURLStore(store)
	defer ConfigureMediaTempURLStore(prev)

	imgData := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("img"))
	vidData := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString([]byte("vid"))
	audData := "data:audio/mpeg;base64," + base64.StdEncoding.EncodeToString([]byte("aud"))
	httpURL := "https://cdn.example.com/keep.png"

	req := &MediaCreateRequest{
		Media:        []VideoMediaInput{{Type: "first_frame", URL: imgData}, {Type: "reference_video", URL: vidData}, {Type: "reference_image", URL: httpURL}},
		ImageRefURLs: []string{imgData},
		VideoRefURLs: []string{vidData},
		AudioRefURLs: []string{audData},
	}
	start := time.Now()
	replacements, err := MaterializeMediaCreateRefs(context.Background(), req, "")
	require.NoError(t, err)
	require.Len(t, replacements, 3, "三份不同的 data URI 各生成一个临时 URL")

	require.Equal(t, replacements[imgData], req.Media[0].URL)
	require.Equal(t, replacements[vidData], req.Media[1].URL)
	require.Equal(t, httpURL, req.Media[2].URL, "http(s) URL 必须原样透传")
	require.Equal(t, replacements[imgData], req.ImageRefURLs[0])
	require.Equal(t, replacements[vidData], req.VideoRefURLs[0])
	require.Equal(t, replacements[audData], req.AudioRefURLs[0])
	for _, url := range replacements {
		require.True(t, strings.HasPrefix(url, mediaTempTestBase+MediaTempURLPathPrefix))
	}
	// 文件真实落盘。
	name := strings.TrimPrefix(replacements[vidData], mediaTempTestBase+MediaTempURLPathPrefix)
	require.True(t, strings.HasSuffix(name, ".mp4"))
	info, err := os.Stat(filepath.Join(store.Dir(), name))
	require.NoError(t, err)
	require.False(t, info.ModTime().Before(start.Add(-time.Second)))
}

func TestReplaceInlineMediaRefsInBody(t *testing.T) {
	body := map[string]any{
		"model":  "seedance-2.0-mini",
		"prompt": "hello",
		"image":  "data:image/png;base64,AAAA",
		"media": []any{
			map[string]any{"type": "first_frame", "url": "data:image/png;base64,AAAA"},
			map[string]any{"type": "reference_video", "url": "https://cdn.example.com/v.mp4"},
		},
	}
	out := ReplaceInlineMediaRefsInBody(body, map[string]string{"data:image/png;base64,AAAA": mediaTempTestBase + "/x.png"})
	require.Equal(t, mediaTempTestBase+"/x.png", out["image"])
	media := out["media"].([]any)
	require.Equal(t, mediaTempTestBase+"/x.png", media[0].(map[string]any)["url"])
	require.Equal(t, "https://cdn.example.com/v.mp4", media[1].(map[string]any)["url"])
	// 原始请求体不被就地修改。
	require.Equal(t, "data:image/png;base64,AAAA", body["image"])
}

func TestMaterializeInlineMediaRefsInJSONBody_RewritesSeedanceContent(t *testing.T) {
	prev := CurrentMediaTempURLStore()
	ConfigureMediaTempURLStore(NewMediaTempURLStore(t.TempDir(), mediaTempTestBase))
	defer ConfigureMediaTempURLStore(prev)

	imgData := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("seedance-img"))
	videoData := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString([]byte("seedance-video"))
	raw := map[string]any{
		"model": "seedance-2.0-mini",
		"content": []any{
			map[string]any{"type": "text", "text": "a cat"},
			map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]any{"url": imgData}},
			map[string]any{"type": "video_url", "role": "reference_video", "video_url": map[string]any{"url": videoData}},
			map[string]any{"type": "image_url", "role": "reference_image", "image_url": map[string]any{"url": "https://cdn.example.com/keep.png"}},
		},
	}
	encoded, _ := json.Marshal(raw)
	rewritten, changed, err := MaterializeInlineMediaRefsInJSONBody(encoded, "")
	require.NoError(t, err)
	require.True(t, changed)

	var out map[string]any
	require.NoError(t, json.Unmarshal(rewritten, &out))
	content := out["content"].([]any)
	imgURL := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	videoURL := content[2].(map[string]any)["video_url"].(map[string]any)["url"].(string)
	require.True(t, strings.HasPrefix(imgURL, mediaTempTestBase+MediaTempURLPathPrefix))
	require.True(t, strings.HasSuffix(imgURL, ".png"))
	require.True(t, strings.HasPrefix(videoURL, mediaTempTestBase+MediaTempURLPathPrefix))
	require.True(t, strings.HasSuffix(videoURL, ".mp4"))
	require.Equal(t, "https://cdn.example.com/keep.png", content[3].(map[string]any)["image_url"].(map[string]any)["url"])

	// 没有 data: URI 的请求体原封不动。
	plain := []byte(`{"model":"seedance-2.0-mini","content":[{"type":"text","text":"x"}]}`)
	outPlain, changedPlain, err := MaterializeInlineMediaRefsInJSONBody(plain, "")
	require.NoError(t, err)
	require.False(t, changedPlain)
	require.Equal(t, plain, outPlain)

	// 嵌套非法 data URI 返回 400 类错误。
	bad := []byte(`{"content":[{"type":"image_url","image_url":{"url":"data:image/svg+xml;base64,PHN2Zy8+"}}]}`)
	_, _, err = MaterializeInlineMediaRefsInJSONBody(bad, "")
	require.Error(t, err)
	var inv *MediaInvalidRequestError
	require.ErrorAs(t, err, &inv)
}

func TestMediaTempFallbackBaseURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "http://gw.example.com/v1/media/generations", nil)
	c.Request.Host = "gw.example.com"
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	require.Equal(t, mediaTempTestBase, MediaTempFallbackBaseURL(c))
}

// TestSeedanceAndMiniMaxBodyUseTempURLAfterMaterialize 端到端（解析 → 落地 → 构造上游请求体）：
// 用户以 data: base64 提交参考图/参考视频后，Seedance（只认公网 URL）收到的
// content[].image_url/video_url 必须是临时公网 URL，不再是 data URI；
// MiniMax 等原生支持 data URI 的厂商保持原样。
func TestSeedanceAndMiniMaxBodyUseTempURLAfterMaterialize(t *testing.T) {
	prev := CurrentMediaTempURLStore()
	ConfigureMediaTempURLStore(NewMediaTempURLStore(t.TempDir(), mediaTempTestBase))
	defer ConfigureMediaTempURLStore(prev)

	imgData := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("ref-image"))
	videoData := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString([]byte("ref-video"))
	body := map[string]any{
		"model":  "seedance-2.0-mini",
		"prompt": "街口夜景",
		"media": []any{
			map[string]any{"type": "first_frame", "url": imgData},
			map[string]any{"type": "reference_video", "url": videoData},
		},
	}
	req, err := parseMediaCreateRequest(MediaKindVideo, "seedance-2.0-mini", body)
	require.NoError(t, err)

	// MiniMax 路径不做物化：data URI 原样进入请求体。
	minimaxReq := *req
	minimaxBody := buildMiniMaxVideoCreateBody(VideoCreateRequest{
		PublicModel:   minimaxReq.PublicModel,
		UpstreamModel: minimaxReq.UpstreamModel,
		Prompt:        minimaxReq.Prompt,
		Media:         minimaxReq.Media,
		Ratio:         "16:9",
	})
	var minimax map[string]any
	require.NoError(t, json.Unmarshal(minimaxBody, &minimax))
	mcontent := minimax["content"].([]any)
	require.Equal(t, imgData, mcontent[1].(map[string]any)["image_url"].(map[string]any)["url"], "MiniMax 原生支持 data URI，不转换")

	// Seedance 路径物化后：上游收到临时公网 URL。
	replacements, err := MaterializeMediaCreateRefs(context.Background(), req, "")
	require.NoError(t, err)
	require.Len(t, replacements, 2)
	seedanceBody := buildSeedanceVideoCreateBody(VideoCreateRequest{
		PublicModel:   req.PublicModel,
		UpstreamModel: req.UpstreamModel,
		Prompt:        req.Prompt,
		Media:         req.Media,
		Ratio:         "16:9",
	})
	var seedance map[string]any
	require.NoError(t, json.Unmarshal(seedanceBody, &seedance))
	content := seedance["content"].([]any)
	imageURL := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	videoURL := content[2].(map[string]any)["video_url"].(map[string]any)["url"].(string)
	require.True(t, strings.HasPrefix(imageURL, mediaTempTestBase+MediaTempURLPathPrefix), "imageURL=%q", imageURL)
	require.True(t, strings.HasSuffix(imageURL, ".jpg"))
	require.True(t, strings.HasPrefix(videoURL, mediaTempTestBase+MediaTempURLPathPrefix), "videoURL=%q", videoURL)
	require.True(t, strings.HasSuffix(videoURL, ".mp4"))
}

// TestMediaAdapterNeedsPublicMediaURL 锁死「只有 Seedance / ZeroCut（Ark 协议）才转公网 URL」：
// MiniMax / 万相(happywan、wan) / 千问 原生支持 data URI，不做转换。
func TestMediaAdapterNeedsPublicMediaURL(t *testing.T) {
	require.True(t, MediaAdapterNeedsPublicMediaURL(NewVideoAsMediaAdapter(NewSeedanceVideoAdapter())),
		"火山 Seedance（含 ZeroCut 等 seedance 形式中转）必须转公网 URL")
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewVideoAsMediaAdapter(NewMiniMaxVideoAdapter())),
		"MiniMax 原生支持 data URI，不转换")
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewVideoAsMediaAdapter(NewWanVideoAdapter())),
		"万相 / happywan 原生支持 data URI，不转换")
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewVideoAsMediaAdapter(NewOpenAIVideoAdapter())))
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewWanImageAdapter()))
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewMiniMaxImageAdapter()))
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewSeedanceImageAdapter()))
	require.False(t, MediaAdapterNeedsPublicMediaURL(NewMiniMaxTTSAdapter()))

	require.True(t, VideoAdapterNeedsPublicMediaURL(NewSeedanceVideoAdapter()))
	require.False(t, VideoAdapterNeedsPublicMediaURL(NewMiniMaxVideoAdapter()))
	require.False(t, VideoAdapterNeedsPublicMediaURL(NewWanVideoAdapter()))
	require.False(t, VideoAdapterNeedsPublicMediaURL(NewOpenAIVideoAdapter()))
}
