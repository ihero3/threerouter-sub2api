package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterUserRoutes 注册用户相关路由（需要认证）
func RegisterUserRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
	teamMemberRepo service.TeamMemberRepository,
) {
	// 公开博客（游客可访问，仅展示已发布内容）
	publicBlogs := v1.Group("/public/blogs")
	{
		publicBlogs.GET("", h.Blog.List)
		publicBlogs.GET("/:id", h.Blog.GetByID)
	}

	authenticated := v1.Group("")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流：防止单个账号高频刷接口打爆数据库
	authenticated.Use(panelRateLimiter.Global())
	// 用户管理面变更类操作入审计（含 TOTP 启用/禁用、step-up 验证、密码修改等安全事件）
	authenticated.Use(gin.HandlerFunc(auditLog))
	{
		// 用户接口
		user := authenticated.Group("/user")
		{
			user.GET("/profile", h.User.GetProfile)
			if h.MCPOAuth != nil {
				user.GET("/mcp/config", h.MCPOAuth.ConnectionConfig)
				user.GET("/mcp/grants", h.MCPOAuth.ListGrants)
				user.DELETE("/mcp/grants/:id", h.MCPOAuth.RevokeGrant)
				user.GET("/mcp/authorize", h.MCPOAuth.Preview)
				user.POST("/mcp/authorize", h.MCPOAuth.Decide)
			}
			user.PUT("/password", h.User.ChangePassword)
			user.PUT("", h.User.UpdateProfile)
			user.GET("/aff", h.User.GetAffiliate)
			user.POST("/aff/transfer", h.User.TransferAffiliateQuota)
			user.POST("/account-bindings/email/send-code", h.User.SendEmailBindingCode)
			user.POST("/account-bindings/email", h.User.BindEmailIdentity)
			user.DELETE("/account-bindings/:provider", h.User.UnbindIdentity)
			user.POST("/auth-identities/bind/start", h.User.StartIdentityBinding)
			user.GET("/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
			user.GET("/platform-quotas", h.User.GetMyPlatformQuotas)

			// 运营推广：每日赠送金额（手动领取，仅用于网关按量消费）
			user.GET("/promotion/daily-credit", h.User.GetPromotionDailyCreditStatus)
			user.POST("/promotion/daily-credit/claim", h.User.ClaimPromotionDailyCredit)

			// 媒体生成「真实充值额度」余额展示（总开关驱动）
			user.GET("/media-paid-quota", h.User.GetMediaPaidQuota)

			// 通知邮箱管理
			notifyEmail := user.Group("/notify-email")
			{
				notifyEmail.POST("/send-code", h.User.SendNotifyEmailCode)
				notifyEmail.POST("/verify", h.User.VerifyNotifyEmail)
				notifyEmail.PUT("/toggle", h.User.ToggleNotifyEmail)
				notifyEmail.DELETE("", h.User.RemoveNotifyEmail)
			}

			// TOTP 双因素认证
			totp := user.Group("/totp")
			{
				totp.GET("/status", h.Totp.GetStatus)
				totp.GET("/verification-method", h.Totp.GetVerificationMethod)
				totp.POST("/send-code", h.Totp.SendVerifyCode)
				totp.POST("/setup", h.Totp.InitiateSetup)
				totp.POST("/enable", h.Totp.Enable)
				totp.POST("/disable", h.Totp.Disable)
				// 敏感操作二次验证：授予当前会话一段时间的 step-up 权限
				totp.POST("/step-up", h.Totp.StepUp)
			}

			passkeys := user.Group("/passkeys")
			{
				passkeys.GET("", h.Passkey.List)
				passkeys.POST("/register/begin", h.Passkey.BeginRegistration)
				passkeys.POST("/register/finish", h.Passkey.FinishRegistration)
				passkeys.PATCH("/:id", h.Passkey.Rename)
				passkeys.DELETE("/:id", h.Passkey.Delete)
			}
		}

		// API Key管理
		keys := authenticated.Group("/keys")
		{
			keys.GET("", h.APIKey.List)
			keys.GET("/:id", h.APIKey.GetByID)
			keys.POST("", h.APIKey.Create)
			keys.PUT("/:id", h.APIKey.Update)
			keys.DELETE("/:id", h.APIKey.Delete)
		}

		// 用户可用分组（非管理员接口）
		groups := authenticated.Group("/groups")
		{
			groups.GET("/available", h.APIKey.GetAvailableGroups)
			groups.GET("/rates", h.APIKey.GetUserGroupRates)
		}

		// 用户可用渠道（非管理员接口）
		channels := authenticated.Group("/channels")
		{
			channels.GET("/available", h.AvailableChannel.List)
		}

		// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
		usage := authenticated.Group("/usage")
		usage.Use(panelRateLimiter.Heavy())
		{
			usage.GET("", h.Usage.List)
			usage.GET("/errors", h.Usage.ListErrors)
			// 每小时赠送额度使用记录（旧接口，保留兼容；Usage 页 tab 已改为每日赠送）
			usage.GET("/hourly-bonus", h.Usage.GetMyHourlyTokenUsage)
			// 每日赠送金额：当天概览 + 当天由赠送金额抵扣过的请求（Usage 页「每日赠送」tab）
			usage.GET("/daily-bonus", h.Usage.GetMyDailyBonusUsage)
			// 当前用户自己的图片/视频产物 URL 列表（Usage 页「URL（12小时有效）」tab）
			usage.GET("/media-urls", h.Usage.GetMyMediaURLs)
			// 用量记录「查看」弹窗：按 request_id 取该条媒体任务的提示词 + 生成物 + 其它参数
			usage.GET("/media-task-detail", h.Usage.GetMyMediaTaskDetail)
			usage.GET("/errors/:id", h.Usage.GetErrorDetail)
			usage.GET("/:id", h.Usage.GetByID)
			usage.GET("/stats", h.Usage.Stats)
			// User dashboard endpoints
			usage.GET("/dashboard/stats", h.Usage.DashboardStats)
			usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
			usage.GET("/dashboard/models", h.Usage.DashboardModels)
			usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
			usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
		}

		// 工单系统
		tickets := authenticated.Group("/tickets")
		{
			tickets.POST("", h.Ticket.Create)
			tickets.GET("/my", h.Ticket.ListMine)
			tickets.GET("/:id", h.Ticket.GetMine)
			tickets.POST("/:id/messages", h.Ticket.AddMessageMine)
		}

		// 公告（用户可见）
		announcements := authenticated.Group("/announcements")
		{
			announcements.GET("", h.Announcement.List)
			announcements.POST("/:id/read", h.Announcement.MarkRead)
		}

		// 卡密兑换
		redeem := authenticated.Group("/redeem")
		{
			redeem.POST("", h.Redeem.Redeem)
			redeem.GET("/history", h.Redeem.GetHistory)
		}

		// 用户订阅
		subscriptions := authenticated.Group("/subscriptions")
		{
			subscriptions.GET("", h.Subscription.List)
			subscriptions.GET("/active", h.Subscription.GetActive)
			subscriptions.GET("/progress", h.Subscription.GetProgress)
			subscriptions.GET("/summary", h.Subscription.GetSummary)
		}

		// 渠道监控（用户只读）
		monitors := authenticated.Group("/channel-monitors")
		{
			monitors.GET("", h.ChannelMonitor.List)
			monitors.GET("/:id/status", h.ChannelMonitor.GetStatus)
		}

		// 团队管理
		// 团队权限中间件：修复 IDOR——此前 /teams/:id 下所有端点只校验 JWT，
		// 任意登录用户可改删他人团队、注入 owner 成员、读取消费分析数据。
		teamPerm := middleware.NewTeamPermissionMiddlewareFromRepo(teamMemberRepo)
		teamRead := teamPerm.RequireViewerOrAbove()
		teamManage := teamPerm.RequireAdminOrAbove()
		teamOwnerOnly := teamPerm.RequireOwner()
		teams := authenticated.Group("/teams")
		{
			teams.GET("", h.Team.List)
			teams.POST("", h.Team.Create)
			teams.GET("/:id", teamRead, h.Team.Get)
			teams.PUT("/:id", teamManage, h.Team.Update)
			teams.DELETE("/:id", teamOwnerOnly, h.Team.Delete)

			// 部门管理（使用 /teams/:id/departments 保持参数名一致）
			teams.GET("/:id/departments", teamRead, h.Department.List)
			teams.POST("/:id/departments", teamManage, h.Department.Create)
			teams.GET("/:id/departments/tree", teamRead, h.Department.GetTree)
			teams.GET("/:id/departments/:dept_id", teamRead, h.Department.Get)
			teams.PUT("/:id/departments/:dept_id", teamManage, h.Department.Update)
			teams.DELETE("/:id/departments/:dept_id", teamManage, h.Department.Delete)

			// 消费者管理
			teams.GET("/:id/consumers", teamRead, h.Consumer.List)
			teams.POST("/:id/consumers", teamManage, h.Consumer.Create)
			teams.GET("/:id/consumers/:consumer_id", teamRead, h.Consumer.Get)
			teams.PUT("/:id/consumers/:consumer_id", teamManage, h.Consumer.Update)
			teams.DELETE("/:id/consumers/:consumer_id", teamManage, h.Consumer.Delete)

			// 团队成员管理
			teams.GET("/:id/members", teamRead, h.Team.ListMembers)
			teams.POST("/:id/members/invite", teamManage, h.Team.InviteMember)
			teams.PUT("/:id/members/:member_id", teamManage, h.Team.UpdateMember)
			teams.DELETE("/:id/members/:member_id", teamManage, h.Team.RemoveMember)

			// 团队分析
			teams.GET("/:id/analytics/overview", teamRead, h.TeamAnalytics.Overview)
			teams.GET("/:id/analytics/departments/ranking", teamRead, h.TeamAnalytics.DepartmentRanking)
			teams.GET("/:id/analytics/consumers/ranking", teamRead, h.TeamAnalytics.ConsumerRanking)
			teams.GET("/:id/analytics/trend", teamRead, h.TeamAnalytics.DailyTrend)
			teams.GET("/:id/analytics/models/distribution", teamRead, h.TeamAnalytics.ModelDistribution)
		}

		// AI 治理与合规（用户端：GDPR 数据主体权利 + Account 级合规配置）
		governance := authenticated.Group("/governance")
		{
			governance.POST("/data-erasure/request", h.Governance.RequestDataErasure)
			governance.GET("/data-erasure/requests", h.Governance.ListDataErasureRequests)
			governance.POST("/data-export", h.Governance.ExportData)
			governance.GET("/consent", h.Governance.GetConsent)
			governance.POST("/consent", h.Governance.SetConsent)
			governance.GET("/profile", h.Governance.GetComplianceProfile)
			governance.PUT("/profile", h.Governance.UpdateComplianceProfile)
			governance.GET("/templates", h.Governance.ListComplianceTemplates)
			governance.POST("/templates/apply", h.Governance.ApplyComplianceTemplate)
			governance.GET("/moderation-rules", h.Governance.ListModerationRules)
			governance.GET("/moderation-rules/user", h.Governance.ListUserModerationRules)
			governance.POST("/moderation-rules/user", h.Governance.CreateUserModerationRule)
			governance.PUT("/moderation-rules/user/:ruleId", h.Governance.UpdateUserModerationRule)
			governance.DELETE("/moderation-rules/user/:ruleId", h.Governance.DeleteUserModerationRule)
			governance.GET("/status", h.Governance.GetComplianceStatus)
			governance.GET("/jurisdiction/mapping", h.Governance.GetJurisdictionMapping)
			governance.GET("/jurisdiction/mapping/user", h.Governance.GetUserJurisdictionMapping)
			governance.POST("/jurisdiction/mapping/save", h.Governance.SaveJurisdictionMapping)
			governance.POST("/gdpr/dpa/generate", h.Governance.GenerateDPA)
			governance.GET("/credentials", h.Governance.ListCredentials)
			governance.GET("/audit-logs", h.Governance.ListAuditLogs)
			governance.GET("/risk-tags", h.Governance.RiskTags)
			governance.GET("/eu-ai-act/assessment", h.Governance.EUAIActAssessment)
			governance.POST("/eu-ai-act/assessment", h.Governance.ExportEUAIActAssessment)
			governance.GET("/gdpr/data-processing-record", h.Governance.DataProcessingRecord)
			// V2 passive views require feature on + mode=v2.
			monitorV2 := authenticated.Group("/channel-monitor-v2")
			monitorV2.Use(panelRateLimiter.Heavy())
			monitorV2.Use(channelMonitorModeV2Guard(settingService))
			monitorV2.GET("/dimensions", h.ChannelMonitorV2.Dimensions)
			monitorV2.GET("/snapshot", h.ChannelMonitorV2.Snapshot)
			monitorV2.GET("/models", h.ChannelMonitorV2.Models)
			monitorV2.GET("/matrix", h.ChannelMonitorV2.Matrix)
			monitorV2.GET("/errors", h.ChannelMonitorV2.Errors)
			monitorV2.GET("/users", h.ChannelMonitorV2.Users)
		}
	}
}
