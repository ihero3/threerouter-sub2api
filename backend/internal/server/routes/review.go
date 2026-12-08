package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterReviewRoutes 注册审片端点。
//
// 路径沿用本地插件已有的 /v1/reviews/*：网关在 /v1 下注册的是精确路径
// （/v1/chat/completions 等），没有 catch-all，所以 /v1/reviews 不冲突。
// 这样插件只改 base URL 到 www.threevideo.com/api，不用改任何路径常量。
//
// 鉴权分三层：
//   - 建包：jwtAuth（插件已登录 www）
//   - 作者写操作（字幕 / finalize / import / 删除）：manageToken，handler 内校验
//   - 评审人读与留言：公开
func RegisterReviewRoutes(r *gin.Engine, reviewHandler *handler.ReviewHandler, jwtAuth middleware2.JWTAuthMiddleware) {
	g := r.Group("/v1/reviews")

	g.POST("", gin.HandlerFunc(jwtAuth), reviewHandler.Create)
	g.GET("/:id", reviewHandler.Get)
	g.GET("/:id/notes.json", reviewHandler.ListNotes)
	g.POST("/:id/notes", reviewHandler.PostNote)

	g.PUT("/:id/subtitle", reviewHandler.PutSubtitle)
	g.POST("/:id/notes:import", reviewHandler.ImportNotes)
	g.POST("/:id/finalize", reviewHandler.Finalize)
	g.DELETE("/:id", reviewHandler.Delete)
}
