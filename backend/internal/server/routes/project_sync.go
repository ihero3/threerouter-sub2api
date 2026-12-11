package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterProjectSyncRoutes 注册 P2-3 L2 云端同步端点。
//
// 与审片同法：r 是 gin.Engine 根，不是 /api/v1 网关组——网关组的
// apiKeyAuth/bodyLimit 只挂在自己的精确路径上，不会传染这里。
// 六个端点全部要求 www 登录态（jwtAuth），非成员一律 404，不开匿名入口。
func RegisterProjectSyncRoutes(r *gin.Engine, h *handler.ProjectSyncHandler, jwtAuth middleware2.JWTAuthMiddleware) {
	g := r.Group("/v1/projects", gin.HandlerFunc(jwtAuth))
	g.POST("", h.Create)
	g.GET("", h.List)
	g.GET("/:id/sync", h.GetSync)
	g.PUT("/:id/sync", h.CommitSync)
	g.GET("/:id/revisions", h.Revisions)
	g.POST("/:id/members", h.AddMember)
}
