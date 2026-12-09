package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterSkillLibraryRoutes 注册云端技能库端点（B1 只读 + B4 订阅同步 + B5 投稿审核）。
//
// 挂在面板前缀 /api/v1/skills/*，全部要求登录：技能库是"给已登录用户发条目"，
// 没有匿名需求，认证也顺便给了可见性过滤所需的身份。
//
// 写入口只有投稿与审核两条：
//   - /submit 写的是**待审包**（visibility=private），投完不等于进团队库；
//   - /review、/promote 是状态机推进，权限在 service 里按团队角色与平台角色现查。
//
// 没有任何"直接写官方库"的裸端点：官方内容只能由种子程序或管理员 promote 产生。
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

	// 投稿与审核（B5）。
	g.POST("/submit", skillLibraryHandler.Submit)
	g.GET("/submissions", skillLibraryHandler.ListSubmissions)
	g.GET("/submissions/:id", skillLibraryHandler.GetSubmission)
	g.POST("/review", skillLibraryHandler.Review)
	g.POST("/promote", skillLibraryHandler.Promote)
}
