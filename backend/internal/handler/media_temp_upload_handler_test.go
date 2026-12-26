package handler

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const mediaTempUploadTestBase = "https://gw.example.com"

func withConfiguredTempStore(t *testing.T, baseURL string) *service.MediaTempURLStore {
	t.Helper()
	prev := service.CurrentMediaTempURLStore()
	store := service.NewMediaTempURLStore(t.TempDir(), baseURL)
	service.ConfigureMediaTempURLStore(store)
	t.Cleanup(func() { service.ConfigureMediaTempURLStore(prev) })
	return store
}

// TestServeMediaTempUpload_PublicRoute 锁定临时参考素材的公开只读路由：
// 上游（火山 Seedance 等）不带令牌拉取 URL，必须能直接 200 拿到字节；
// 不存在的文件名 / 路径穿越必须 404。
func TestServeMediaTempUpload_PublicRoute(t *testing.T) {
	withConfiguredTempStore(t, mediaTempUploadTestBase)
	gin.SetMode(gin.TestMode)

	png := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	url, changed, err := service.CurrentMediaTempURLStore().Materialize(
		"data:image/png;base64,"+base64.StdEncoding.EncodeToString(png), "")
	require.NoError(t, err)
	require.True(t, changed)
	name := strings.TrimPrefix(url, mediaTempUploadTestBase+service.MediaTempURLPathPrefix)

	engine := gin.New()
	RegisterMediaTempUploadRoutes(engine.Group("/api/v1"))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/uploads/media-temp/"+name, nil)
	engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, png, rec.Body.Bytes())
	require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	require.Contains(t, rec.Header().Get("Cache-Control"), "max-age=3600")

	for _, bad := range []string{"missing.png", "abcdef0123456789abcdef.png", "..%2F..%2Fetc%2Fpasswd", "short.png"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/uploads/media-temp/"+bad, nil)
		engine.ServeHTTP(rec, req)
		require.Equal(t, http.StatusNotFound, rec.Code, "bad=%s", bad)
	}
}

// TestServeMediaTempUpload_NoStoreConfigured 未配置存储时公开路由返回 404（不 panic）。
func TestServeMediaTempUpload_NoStoreConfigured(t *testing.T) {
	prev := service.CurrentMediaTempURLStore()
	service.ConfigureMediaTempURLStore(nil)
	t.Cleanup(func() { service.ConfigureMediaTempURLStore(prev) })

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	RegisterMediaTempUploadRoutes(engine.Group("/api/v1"))
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/uploads/media-temp/abcdef0123456789abcdef.png", nil))
	require.Equal(t, http.StatusNotFound, rec.Code)
}
