package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterSkillLibraryRoutes 注册云端技能库端点（B1 只读 + B4 订阅同步）。
//
// 挂在面板前缀 /api/v1/skills/*，全部要求登录：技能库是"给已登录用户发条目"，
// 没有匿名需求，认证也顺便给了可见性过滤所需的身份。
//
// 写端点（Save*）本轮先不开放 HTTP 入口：官方库由 B2 的种子程序直接调用 service，
// 用户投稿要走 B5 的待审流（建包 → 团队审核 → 提升为官方），那套状态机没做之前
// 挂个裸的"任意写"只会让人把私货塞进官方库。service 层的写入能力已经齐了。
//
// 订阅端点只动"我的订阅关系"（skill_subscriptions 一行），不碰条目本身，
// 所以可以开放：它写的是调用者自己的数据，越权订阅别人的包会被可见性拦成 404。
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
	g.POST("/subscribe", skillLibraryHandler.Subscribe)
	g.GET("/sync", skillLibraryHandler.Sync)
}
