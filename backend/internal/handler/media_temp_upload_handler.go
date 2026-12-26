package handler

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// media_temp_upload_handler.go — 临时参考素材的公开只读下载路由。
//
// GET /api/v1/public/uploads/media-temp/:filename
//
// 由 service.MediaTempURLStore 在提交上游前把用户请求里的 data: base64 素材
// （参考图 / 参考视频 / 参考音频）落盘并生成 24 小时有效的公网 URL，上游
// （火山 Seedance 等只接受公网 URL 的接口）凭该 URL 拉取素材。文件 24 小时后
// 由后台清理任务自动删除。
//
// 无需鉴权：上游服务器拉取素材时不会带用户令牌，URL 本身就是不可枚举的
// 内容哈希（与博客图片库公开路由同口径）。
func RegisterMediaTempUploadRoutes(v1 *gin.RouterGroup) {
	v1.GET("/public/uploads/media-temp/:filename", ServeMediaTempUpload)
}

// ServeMediaTempUpload 读取并返回临时素材文件。
func ServeMediaTempUpload(c *gin.Context) {
	store := service.CurrentMediaTempURLStore()
	if store == nil {
		c.Status(http.StatusNotFound)
		return
	}
	filename := strings.TrimSpace(c.Param("filename"))
	path, ok := store.ResolveFile(filename)
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	// 临时素材 24 小时后会被删除：不让客户端/中间层长缓存，最多缓存 1 小时。
	c.Header("Cache-Control", "public, max-age=3600")
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(path)
}
