package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterSkillLibraryRoutes 注册云端技能库端点（B1）。
//
// 挂在面板前缀 /api/v1/skills/*，全部要求登录：技能库是"给已登录用户发条目"，
// 没有匿名需求，认证也顺便给了可见性过滤所需的身份。
//
// 写端点（Save*）本轮先不开放 HTTP 入口：官方库由 B2 的种子程序直接调用 service，
// 用户投稿要走 B5 的待审流（建包 → 团队审核 → 提升为官方），那套状态机没做之前
// 挂个裸的"任意写"只会让人把私货塞进官方库。service 层的写入能力已经齐了。
func RegisterSkillLibraryRoutes(
	v1 *gin.RouterGroup,
	skillLibraryHandler *handler.SkillLibraryHandler,
	jwtAuth middleware2.JWTAuthMiddleware,
) {
	g := v1.Group("/skills", gin.HandlerFunc(jwtAuth))
	g.GET("/definitions", skillLibraryHandler.ListDefinitions)
	g.GET("/presets", skillLibraryHandler.ListPresets)
	g.GET("/workflows", skillLibraryHandler.ListWorkflows)
	g.GET("/packs", skillLibraryHandler.ListPacks)
	g.GET("/packs/:id", skillLibraryHandler.GetPack)
}
