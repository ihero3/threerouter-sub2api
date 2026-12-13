package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterProjectSyncRoutes 注册 P2-3 L2 云端同步与 P2-4 L3-A 成片库端点。
//
// 与审片同法：r 是 gin.Engine 根，不是 /api/v1 网关组——网关组的
// apiKeyAuth/bodyLimit 只挂在自己的精确路径上，不会传染这里。
// 全部端点要求 www 登录态（jwtAuth），非成员一律 404，不开匿名入口。
//
// 成片四个端点挂在同一组下（同一份成员判定），刻意不新开 /v1/project-media：
// 权限模型与项目完全一致，分两组只会让"谁是成员"出现两份实现。
func RegisterProjectSyncRoutes(
	r *gin.Engine,
	h *handler.ProjectSyncHandler,
	media *handler.ProjectMediaHandler,
	jwtAuth middleware2.JWTAuthMiddleware,
) {
	g := r.Group("/v1/projects", gin.HandlerFunc(jwtAuth))
	g.POST("", h.Create)
	g.GET("", h.List)
	// 额度查询必须在任何 :id 路由之前：静态段优先于通配段，
	// 注册顺序再兜一层，免得 /usage 被当成项目 id 找成员关系。
	g.GET("/usage", media.Usage)
	g.GET("/:id/sync", h.GetSync)
	g.PUT("/:id/sync", h.CommitSync)
	g.GET("/:id/revisions", h.Revisions)
	g.POST("/:id/members", h.AddMember)

	// P2-4 L3-A 成片库：申请直传地址 → 客户端 PUT → 确认 → 列表 / 删除。
	g.POST("/:id/media/upload-url", media.UploadURL)
	g.POST("/:id/media", media.Confirm)
	g.GET("/:id/media", media.List)
	g.DELETE("/:id/media/:mediaId", media.Delete)
}
