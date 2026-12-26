package server

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/routes"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/web"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const frameSrcRefreshTimeout = 5 * time.Second

// SetupRouter 配置路由器中间件和路由
func SetupRouter(
	r *gin.Engine,
	handlers *handler.Handlers,
	jwtAuth middleware2.JWTAuthMiddleware,
	optionalJWTAuth middleware2.OptionalJWTAuthMiddleware,
	adminAuth middleware2.AdminAuthMiddleware,
	apiKeyAuth middleware2.APIKeyAuthMiddleware,
	auditLog middleware2.AuditLogMiddleware,
	stepUpAuth middleware2.StepUpAuthMiddleware,
	apiKeyService *service.APIKeyService,
	subscriptionService *service.SubscriptionService,
	opsService *service.OpsService,
	settingService *service.SettingService,
	compositeResolver *service.CompositeRouteResolver,
	cfg *config.Config,
	redisClient *redis.Client,
	teamMemberRepo service.TeamMemberRepository,
	reviewHandler *handler.ReviewHandler,
	projectSyncHandler *handler.ProjectSyncHandler,
	projectMediaHandler *handler.ProjectMediaHandler,
	ipConsistencyService *service.IPConsistencyService,
	geoIPService *service.GeoIPService,
) *gin.Engine {
	middleware2.SetIngressRejectRecorder(opsService)
	// 缓存 iframe 页面的 origin 列表，用于动态注入 CSP frame-src
	var cachedFrameOrigins atomic.Pointer[[]string]
	emptyOrigins := []string{}
	cachedFrameOrigins.Store(&emptyOrigins)

	refreshFrameOrigins := func() {
		ctx, cancel := context.WithTimeout(context.Background(), frameSrcRefreshTimeout)
		defer cancel()
		origins, err := settingService.GetFrameSrcOrigins(ctx)
		if err != nil {
			// 获取失败时保留已有缓存，避免 frame-src 被意外清空
			return
		}
		cachedFrameOrigins.Store(&origins)
	}
	refreshFrameOrigins() // 启动时初始化

	// 应用中间件
	r.Use(middleware2.RequestLogger())
	// 将客户端 IP + UA 注入 request context，供 token 签发/会话绑定/审计日志统一读取。
	// 解析模式按请求快照：兼容开关开启时信任原始转发头，关闭时使用 server.trusted_proxies。
	r.Use(middleware2.SessionBindingContext(cfg))
	// 全站 IP 黑名单：命中即 403，覆盖注册/登录面板与模型网关两个入口。
	// 必须挂在 SessionBindingContext 之后（读取其注入的客户端 IP 快照）；
	// 管理端 API / 支付 webhook / 静态前端豁免（见 ip_blacklist.go 注释）。
	r.Use(middleware2.NewIPBlacklistGuard(settingService, opsService).Middleware())
	// 全站国家/地区封禁：按安全客户端 IP 解析 GeoLite2-Country，命中名单即 403。
	// 覆盖所有路径（含首页/静态前端/SPA），仅豁免 admin API 与健康检查；与 IP 黑名单
	// 的作用范围刻意区分。GeoIP 未就绪 / 解析失败一律 fail-open 放行。
	// 默认关闭，功能关闭时热路径完全不触碰 GeoIP。
	r.Use(middleware2.NewCountryGuard(settingService, geoIPService, opsService).Middleware())
	r.Use(middleware2.Logger())
	r.Use(middleware2.CORS(cfg.CORS))
	r.Use(middleware2.SecurityHeaders(cfg.Security.CSP, func() []string {
		if p := cachedFrameOrigins.Load(); p != nil {
			return *p
		}
		return nil
	}))
	r.Use(middleware2.ServerTiming(cfg.Server.EnableServerTiming))

	// Serve embedded frontend with settings injection if available
	if web.HasEmbeddedFrontend() {
		frontendServer, err := web.NewFrontendServer(settingService) //nolint:staticcheck // SA4023: the !embed stub always errors; embed builds can return nil
		if err != nil {                                              //nolint:staticcheck // SA4023: see above
			log.Printf("Warning: Failed to create frontend server with settings injection: %v, using legacy mode", err)
			r.Use(web.ServeEmbeddedFrontend())
			settingService.SetOnUpdateCallback(refreshFrameOrigins)
		} else {
			// Register combined callback: invalidate HTML cache + refresh frame origins
			settingService.SetOnUpdateCallback(func() {
				frontendServer.InvalidateCache()
				refreshFrameOrigins()
			})
			r.Use(frontendServer.Middleware())
		}
	} else {
		settingService.SetOnUpdateCallback(refreshFrameOrigins)
	}

	// 注册路由
	registerRoutes(r, handlers, jwtAuth, optionalJWTAuth, adminAuth, apiKeyAuth, auditLog, stepUpAuth, apiKeyService, subscriptionService, opsService, settingService, compositeResolver, cfg, redisClient, teamMemberRepo, reviewHandler, projectSyncHandler, projectMediaHandler, handlers.SkillLibrary, ipConsistencyService)

	return r
}

// registerRoutes 注册所有 HTTP 路由
func registerRoutes(
	r *gin.Engine,
	h *handler.Handlers,
	jwtAuth middleware2.JWTAuthMiddleware,
	optionalJWTAuth middleware2.OptionalJWTAuthMiddleware,
	adminAuth middleware2.AdminAuthMiddleware,
	apiKeyAuth middleware2.APIKeyAuthMiddleware,
	auditLog middleware2.AuditLogMiddleware,
	stepUpAuth middleware2.StepUpAuthMiddleware,
	apiKeyService *service.APIKeyService,
	subscriptionService *service.SubscriptionService,
	opsService *service.OpsService,
	settingService *service.SettingService,
	compositeResolver *service.CompositeRouteResolver,
	cfg *config.Config,
	redisClient *redis.Client,
	teamMemberRepo service.TeamMemberRepository,
	reviewHandler *handler.ReviewHandler,
	projectSyncHandler *handler.ProjectSyncHandler,
	projectMediaHandler *handler.ProjectMediaHandler,
	skillLibraryHandler *handler.SkillLibraryHandler,
	ipConsistencyService *service.IPConsistencyService,
) {
	// 通用路由（健康检查、状态等）
	routes.RegisterCommonRoutes(r)

	// API v1
	v1 := r.Group("/api/v1")

	// 面板 API 限流器：认证接口按用户 ID、公开接口按安全客户端 IP，
	// 防止高频刷管理面接口打爆数据库（阈值可在系统设置中调整）。
	panelRateLimiter := middleware2.NewPanelRateLimiter(redisClient, settingService)
	// 网关 API 按客户端 IP 限流器：作用于模型转发链路（默认关闭，系统设置中开启）。
	gatewayIPRateLimiter := middleware2.NewGatewayIPRateLimiter(redisClient, settingService)

	// 注册各模块路由
	routes.RegisterAuthRoutes(v1, h, jwtAuth, auditLog, redisClient, settingService, panelRateLimiter, opsService)
	routes.RegisterUserRoutes(v1, h, jwtAuth, auditLog, settingService, panelRateLimiter, teamMemberRepo)
	routes.RegisterModelPlazaRoutes(v1, h, optionalJWTAuth, settingService, panelRateLimiter)
	routes.RegisterAdminRoutes(v1, h, adminAuth, auditLog, stepUpAuth, settingService, panelRateLimiter)
	routes.RegisterMCPRoutes(v1, h, auditLog, stepUpAuth, settingService, panelRateLimiter, cfg.CORS.AllowedOrigins, redisClient)
	routes.RegisterMCPOAuthRoutes(r, v1, h, redisClient)
	routes.RegisterGatewayRoutes(r, h, apiKeyAuth, apiKeyService, subscriptionService, opsService, settingService, compositeResolver, cfg, gatewayIPRateLimiter, ipConsistencyService)
	routes.RegisterPaymentRoutes(v1, h.Payment, h.PaymentWebhook, h.Admin.Payment, jwtAuth, adminAuth, auditLog, settingService, panelRateLimiter, redisClient)

	// 审片端点挂在 /v1/reviews（网关 /v1 下是精确路由，不冲突）；建包走登录态。
	routes.RegisterReviewRoutes(r, reviewHandler, jwtAuth)
	routes.RegisterReviewPanelRoutes(v1, reviewHandler, jwtAuth, teamMemberRepo)

	// P2-3 L2 云端项目同步：挂根 /v1/projects（插件直连，吃同一个 jwtAuth）。
	routes.RegisterProjectSyncRoutes(r, projectSyncHandler, projectMediaHandler, jwtAuth)

	// 云端技能库（B1）：只读端点，写入口留给 B2 种子与 B5 投稿流。
	routes.RegisterSkillLibraryRoutes(v1, skillLibraryHandler, jwtAuth)

	handler.RegisterPageRoutes(v1, cfg.Pricing.DataDir, gin.HandlerFunc(jwtAuth), gin.HandlerFunc(adminAuth), settingService)

	// 博客图片上传（管理端上传 + 公开静态访问）
	handler.RegisterBlogUploadRoutes(v1, cfg.Pricing.DataDir, gin.HandlerFunc(adminAuth), gin.HandlerFunc(auditLog), settingService)

	// 临时参考素材（内联 base64 → 24 小时有效的公网 URL，供上游拉取）
	handler.RegisterMediaTempUploadRoutes(v1)
}
