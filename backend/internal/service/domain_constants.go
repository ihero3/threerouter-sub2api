package service

import (
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// Status constants
const (
	StatusActive   = domain.StatusActive
	StatusDisabled = domain.StatusDisabled
	StatusError    = domain.StatusError
	StatusUnused   = domain.StatusUnused
	StatusUsed     = domain.StatusUsed
	StatusExpired  = domain.StatusExpired
)

// Role constants
const (
	RoleAdmin = domain.RoleAdmin
	RoleUser  = domain.RoleUser
)

// Affiliate rebate settings
const (
	AffiliateRebateRateDefault          = 10.0
	AffiliateRebateRateMin              = 0.0
	AffiliateRebateRateMax              = 100.0
	AffiliateEnabledDefault             = false // 邀请返利总开关默认关闭
	AffiliateRebateFreezeHoursDefault   = 0     // 0 = 不冻结（向后兼容）
	AffiliateRebateFreezeHoursMax       = 720   // 最大 30 天
	AffiliateRebateDurationDaysDefault  = 0     // 0 = 永久有效
	AffiliateRebateDurationDaysMax      = 3650  // ~10 年
	AffiliateRebatePerInviteeCapDefault = 0.0   // 0 = 无上限
	AdminRechargeRebateEnabledDefault   = false // 管理员充值默认不产生返利
	// 邀请人必须自己充过值才产生返利（默认关闭，保持历史行为）。
	AffiliateRequireInviterRechargedDefault = false
	// 返利总额不超过邀请人自己累计实充金额（默认关闭，保持历史行为）。
	AffiliateRebateCapByInviterRechargeDefault = false
)

// 邀请返利：邀请人自身充值门槛设置项。
const (
	// 邀请人自己必须充过值，被邀请人的充值才产生返利（双方都充值才返）。
	SettingKeyAffiliateRequireInviterRecharged = "affiliate_require_inviter_recharged"
	// 邀请人累计拿到的充值返利不超过其本人累计实充金额。
	SettingKeyAffiliateRebateCapByInviterRecharge = "affiliate_rebate_cap_by_inviter_recharge"
)

// 订阅余额回退（subscription fallback）设置项。
const (
	// 订阅分组任一档（日/周/月）额度用完时，自动切换余额按 token 计费（订阅优先，
	// 耗尽回退，窗口滚动后自动切回订阅）。默认关闭 = 保持历史行为（直接拒绝）。
	SettingKeySubscriptionBalanceFallbackEnabled = "subscription_balance_fallback_enabled"
	SubscriptionBalanceFallbackEnabledDefault    = false
)

// 注册邮箱域名配额设置
const (
	// RegistrationEmailDomainQuotaLimitDefault 是白名单外域名每域可注册账户数的默认值。
	// 1 = 与历史行为一致（每域仅 1 个账户）。
	RegistrationEmailDomainQuotaLimitDefault = 1
	RegistrationEmailDomainQuotaLimitMin     = 1
	RegistrationEmailDomainQuotaLimitMax     = 100
)

// 注册邮箱域名配额的统计窗口。
const (
	// RegistrationEmailDomainQuotaWindowTotal 按域名累计账户数统计（永不重置）。
	RegistrationEmailDomainQuotaWindowTotal = "total"
	// RegistrationEmailDomainQuotaWindowDaily 只统计当天（服务器时区 0 点起）注册的账户数，次日自动清零。
	RegistrationEmailDomainQuotaWindowDaily = "daily"
	// RegistrationEmailDomainQuotaWindowDefault 默认窗口：保持历史行为（累计）。
	RegistrationEmailDomainQuotaWindowDefault = RegistrationEmailDomainQuotaWindowTotal
)

// 注册 IP 注册数配额设置（两档均为滚动窗口，共用同一开关）。
// 设置项 key 沿用历史命名（quota / monthly），仅语义与默认值调整，避免 DB 迁移。
const (
	// RegistrationIPQuotaLimitDefault 是同一 IP 在 RegistrationIPQuotaWindow 内可注册账户数的默认值。
	RegistrationIPQuotaLimitDefault = 2
	RegistrationIPQuotaLimitMin     = 1
	RegistrationIPQuotaLimitMax     = 1000
	// RegistrationIPQuotaWindow 是中档（quota）的滚动统计窗口：6 小时。
	RegistrationIPQuotaWindow = 6 * time.Hour
	// RegistrationIPQuotaMonthlyLimitDefault 是同一 IP 在 RegistrationIPQuotaMonthlyWindow 内可注册账户数的默认值。
	// 抓「短期不超中档配额、但长期缓慢批量建号」的慢速团伙。
	RegistrationIPQuotaMonthlyLimitDefault = 2
	RegistrationIPQuotaMonthlyLimitMin     = 1
	RegistrationIPQuotaMonthlyLimitMax     = 1000
	// RegistrationIPQuotaMonthlyWindow 是长档（monthly）的滚动统计窗口：3 天。
	RegistrationIPQuotaMonthlyWindow = 3 * 24 * time.Hour
)

// 注册 IP 每小时注册数限流设置（固定 1 小时滚动窗口）。
// 与中档配额互补：中档防批量养号，小时限流防短时间内集中注册。
const (
	// RegistrationIPHourlyLimitDefault 是同一 IP 每小时可注册账户数的默认值。
	// 2026-12-18 回退为 2：共用公网出口走后台 IP 白名单 / 人工复核，不靠放高注册上限。
	RegistrationIPHourlyLimitDefault = 2
	RegistrationIPHourlyLimitMin     = 1
	RegistrationIPHourlyLimitMax     = 100
)

// Platform constants
const (
	PlatformAnthropic   = domain.PlatformAnthropic
	PlatformOpenAI      = domain.PlatformOpenAI
	PlatformGemini      = domain.PlatformGemini
	PlatformAntigravity = domain.PlatformAntigravity
	PlatformGrok        = domain.PlatformGrok
	// 国产 OpenAI 兼容供应商（与 grok 一样经 OpenAI 网关转发）。
	PlatformKimi        = domain.PlatformKimi
	PlatformZhipu       = domain.PlatformZhipu
	PlatformDeepseek    = domain.PlatformDeepseek
	PlatformMiniMax     = domain.PlatformMiniMax
	PlatformOpenCodeGo  = domain.PlatformOpenCodeGo
	PlatformTypeSafe    = domain.PlatformTypeSafe
	PlatformCommandCode = domain.PlatformCommandCode
	PlatformCline       = domain.PlatformCline
	PlatformComposite   = domain.PlatformComposite
	// PlatformKiro is retained for unsupported-platform threshold tests and legacy
	// account rows. Scheduling-threshold evaluation never pauses kiro accounts.
	PlatformKiro = "kiro"
)

// 账号接入模式（国产供应商）：按量付费 vs Coding Plan。
const (
	AccountModePayG   = domain.AccountModePayG
	AccountModeCoding = domain.AccountModeCoding
	AccountModeZen    = domain.AccountModeZen
	AccountModeGo     = domain.AccountModeGo
)

// 上游 API 协议（国产供应商）：决定转发端点与格式，与接入模式正交。
const (
	APIProtocolChatCompletions = domain.APIProtocolChatCompletions
	APIProtocolAnthropic       = domain.APIProtocolAnthropic
	APIProtocolResponses       = domain.APIProtocolResponses
	APIProtocolAdaptive        = domain.APIProtocolAdaptive
)

// 国产 OpenAI 兼容供应商各模式的默认 base_url。
// 与前端 credentialsBuilder.ts 中的预设保持一致。
const (
	DefaultKimiPayGBaseURL    = "https://api.moonshot.cn/v1"
	DefaultKimiCodingBaseURL  = "https://api.kimi.com/coding/v1"
	DefaultZhipuPayGBaseURL   = "https://open.bigmodel.cn/api/paas/v4"
	DefaultZhipuCodingBaseURL = "https://open.bigmodel.cn/api/coding/paas/v4"
	DefaultDeepseekBaseURL    = "https://api.deepseek.com"
	// MiniMax 按量付费与 Coding/Token Plan 共用推理域名，靠 API Key 区分套餐。
	DefaultMiniMaxBaseURL = "https://api.minimaxi.com/v1"
	// OpenCode Go：Chat Completions / Responses / models 共用 /v1 基址。
	DefaultOpenCodeGoBaseURL = "https://opencode.ai/zen/go/v1"
	// OpenCode Zen：按量付费网关，模型列表为 /zen/v1/models。
	DefaultOpenCodeZenBaseURL = "https://opencode.ai/zen/v1"
	// Command Code Provider API：Chat Completions / Responses / models 共用 /provider/v1 基址。
	DefaultCommandCodeBaseURL = "https://api.commandcode.ai/provider/v1"
	// Cline API：只提供 Chat Completions（{base}/chat/completions）与模型列表。
	DefaultClineBaseURL = "https://api.cline.bot/api/v1"
)

// 国产供应商 Anthropic 协议端点的默认 base_url（上游路径为 {base}/v1/messages）。
// 与前端 credentialsBuilder.ts 中的预设保持一致。
const (
	DefaultKimiPayGAnthropicBaseURL   = "https://api.moonshot.cn/anthropic"
	DefaultKimiCodingAnthropicBaseURL = "https://api.kimi.com/coding"
	DefaultZhipuAnthropicBaseURL      = "https://open.bigmodel.cn/api/anthropic"
	DefaultDeepseekAnthropicBaseURL   = "https://api.deepseek.com/anthropic"
	DefaultMiniMaxAnthropicBaseURL    = "https://api.minimaxi.com/anthropic"
	// OpenCode Go Anthropic 基址不含 /v1：nativeAnthropicTargetURL 会再拼 /v1/messages。
	DefaultOpenCodeGoAnthropicBaseURL  = "https://opencode.ai/zen/go"
	DefaultOpenCodeZenAnthropicBaseURL = "https://opencode.ai/zen"
	// Command Code 的 Anthropic 端点为 /provider/v1/messages（Claude 系模型只在此端点提供）。
	DefaultCommandCodeAnthropicBaseURL = "https://api.commandcode.ai/provider"
)

// IsCNProvider 报告 platform 是否为国产 OpenAI 兼容供应商（kimi/zhipu/deepseek/minimax），
// 以平台清单（domain/platforms.go）为准。
func IsCNProvider(platform string) bool {
	return domain.IsCNProviderPlatform(platform)
}

// IsOpenCodeGo 报告 platform 是否为 OpenCode Go 订阅网关。
func IsOpenCodeGo(platform string) bool {
	return platform == PlatformOpenCodeGo
}

// IsMultiProtocolAPIKeyProvider 报告 platform 是否为多协议 API Key 网关
// （国产供应商 + OpenCode）：走 OpenAI 网关、支持 adaptive 协议分流。
// 归属以 provider profile 登记为准（见 provider_profile.go）。
func IsMultiProtocolAPIKeyProvider(platform string) bool {
	return LookupProviderProfile(platform) != nil
}

// AllowedQuotaPlatforms 是允许设置 user × platform quota 的平台列表：全部已登记的
// 具体平台（domain/platforms.go），ent/schema/user_platform_quota.go 的校验同源。
var AllowedQuotaPlatforms = domain.ConcretePlatformIDs()

// AllowedSchedulingThresholdPlatforms 是允许设置账号自动停调阈值的平台列表。
// openai/anthropic/grok 有原生用量窗口；kimi/zhipu/minimax 的 Coding Plan 同样暴露
// 5h/weekly 滚动窗口，纳入阈值评估。deepseek 为余额型，走余额检测而非阈值。
// OpenCode Go 与 Command Code 的订阅套餐另有月度窗口。
var AllowedSchedulingThresholdPlatforms = []string{
	PlatformOpenAI,
	PlatformAnthropic,
	PlatformGrok,
	PlatformKimi,
	PlatformZhipu,
	PlatformMiniMax,
	PlatformOpenCodeGo,
	PlatformCommandCode,
}

// IsAllowedQuotaPlatform 报告 s 是否为合法的 quota platform 标识。
func IsAllowedQuotaPlatform(s string) bool {
	for _, p := range AllowedQuotaPlatforms {
		if p == s {
			return true
		}
	}
	return false
}

// Account type constants
const (
	AccountTypeOAuth          = domain.AccountTypeOAuth          // OAuth类型账号（full scope: profile + inference）
	AccountTypeSetupToken     = domain.AccountTypeSetupToken     // Setup Token类型账号（inference only scope）
	AccountTypeAPIKey         = domain.AccountTypeAPIKey         // API Key类型账号
	AccountTypeUpstream       = domain.AccountTypeUpstream       // 上游透传类型账号（通过 Base URL + API Key 连接上游）
	AccountTypeBedrock        = domain.AccountTypeBedrock        // AWS Bedrock 类型账号（通过 SigV4 签名或 API Key 连接 Bedrock，由 credentials.auth_mode 区分）
	AccountTypeServiceAccount = domain.AccountTypeServiceAccount // Google Service Account 类型账号（用于 Vertex AI）
)

// Redeem type constants
const (
	RedeemTypeBalance          = domain.RedeemTypeBalance
	RedeemTypeConcurrency      = domain.RedeemTypeConcurrency
	RedeemTypeSubscription     = domain.RedeemTypeSubscription
	RedeemTypeInvitation       = domain.RedeemTypeInvitation
	RedeemTypeAffiliateBalance = "affiliate_balance"
)

// PromoCode status constants
const (
	PromoCodeStatusActive   = domain.PromoCodeStatusActive
	PromoCodeStatusDisabled = domain.PromoCodeStatusDisabled
)

// Admin adjustment type constants
const (
	AdjustmentTypeAdminBalance     = domain.AdjustmentTypeAdminBalance     // 管理员调整余额
	AdjustmentTypeAdminConcurrency = domain.AdjustmentTypeAdminConcurrency // 管理员调整并发数
)

// Group subscription type constants
const (
	SubscriptionTypeStandard     = domain.SubscriptionTypeStandard     // 标准计费模式（按余额扣费）
	SubscriptionTypeSubscription = domain.SubscriptionTypeSubscription // 订阅模式（按限额控制）
)

// Subscription status constants
const (
	SubscriptionStatusActive    = domain.SubscriptionStatusActive
	SubscriptionStatusExpired   = domain.SubscriptionStatusExpired
	SubscriptionStatusSuspended = domain.SubscriptionStatusSuspended
	// SubscriptionStatusRevoked 是 soft-deleted 订阅的 API 展示态，不写入 status 字段。
	SubscriptionStatusRevoked = "revoked"
)

// LinuxDoConnectSyntheticEmailDomain 是 LinuxDo Connect 用户的合成邮箱后缀（RFC 保留域名）。
const LinuxDoConnectSyntheticEmailDomain = "@linuxdo-connect.invalid"

// OIDCConnectSyntheticEmailDomain 是 OIDC 用户的合成邮箱后缀（RFC 保留域名）。
const OIDCConnectSyntheticEmailDomain = "@oidc-connect.invalid"

// WeChatConnectSyntheticEmailDomain 是 WeChat Connect 用户的合成邮箱后缀（RFC 保留域名）。
const WeChatConnectSyntheticEmailDomain = "@wechat-connect.invalid"

// DingTalkConnectSyntheticEmailDomain 是 DingTalk Connect 用户的合成邮箱后缀（RFC 保留域名）。
const DingTalkConnectSyntheticEmailDomain = "@dingtalk-connect.invalid"

// Setting keys
const (
	// 注册设置
	SettingKeyRegistrationEnabled              = "registration_enabled"                // 是否开放注册
	SettingKeyEmailVerifyEnabled               = "email_verify_enabled"                // 是否开启邮件验证
	SettingKeyRegistrationEmailSuffixWhitelist = "registration_email_suffix_whitelist" // 注册邮箱后缀白名单（JSON 数组）
	// 注册邮箱域名黑名单（JSON 数组）：命中后直接拒绝注册且不下发验证码。
	// 匹配规则为「域名及其子域名」，例如 my.id 会同时拦截 abc.my.id。
	SettingKeyRegistrationEmailSuffixBlacklist = "registration_email_suffix_blacklist"
	// 注册蜜罐字段名：贴近 SaaS/注册场景的常规字段，肉眼不可见，
	// 被自动填充即视为机器人脚本，后端静默返回假成功（不发邮件、不建号）。
	// 字段名故意避开 honeypot/bot/token 等关键词降低被脚本探测的概率。
	RegistrationHoneypotField = "company_website"
	// 白名单非空时，是否放行非白名单域名按主域名限量注册。
	// 默认 false：非白名单域名直接拒绝（白名单严格模式）。
	SettingKeyRegistrationEmailDomainQuotaEnabled = "registration_email_domain_quota_enabled"
	// 非白名单域名每个可注册主域名允许的账户数（仅在上面的开关开启时生效）。
	SettingKeyRegistrationEmailDomainQuotaLimit = "registration_email_domain_quota_limit"
	// 上面配额的统计窗口：total（累计，默认）| daily（每天 0 点重置）。
	SettingKeyRegistrationEmailDomainQuotaWindow = "registration_email_domain_quota_window"
	// 同一注册 IP 注册数限制开关（默认开启；同时控制 6 小时档与 3 天档）。
	SettingKeyRegistrationIPQuotaEnabled = "registration_ip_quota_enabled"
	// 同一注册 IP 在 6 小时滚动窗口内可注册的账户数（仅在上面的开关开启时生效）。
	SettingKeyRegistrationIPQuotaLimit = "registration_ip_quota_limit"
	// 同一注册 IP 在 3 天滚动窗口内可注册的账户数（与 6 小时档共用开关）。
	SettingKeyRegistrationIPQuotaMonthlyLimit = "registration_ip_quota_monthly_limit"
	// 同一注册 IP 每小时可注册账户数（固定 1 小时滚动窗口，始终生效）。
	SettingKeyRegistrationIPHourlyLimit = "registration_ip_hourly_limit"
	// 注册邮箱精确黑名单（JSON 数组，按收件箱身份匹配；不进 SystemSettings，由专用接口读写）。
	SettingKeyRegistrationEmailBlacklist = "registration_email_blacklist"
	SettingKeyPromoCodeEnabled           = "promo_code_enabled"      // 是否启用优惠码功能
	SettingKeyPasswordResetEnabled       = "password_reset_enabled"  // 是否启用忘记密码功能（需要先开启邮件验证）
	SettingKeyFrontendURL                = "frontend_url"            // 前端基础URL，用于生成邮件中的重置密码链接
	SettingKeyInvitationCodeEnabled      = "invitation_code_enabled" // 是否启用邀请码注册
	SettingKeyAffiliateEnabled           = "affiliate_enabled"       // 邀请返利功能总开关
	// 注册前自建顺序点击验证码。仅在邮箱验证开启时强制生效，默认关闭（向后兼容）。
	SettingKeyRegistrationClickCaptchaEnabled = "registration_click_captcha_enabled"
	// 自建验证码模式：random（三种随机出现）| image_click（图片点选）| slider（拼图滑块）| rotation（图片旋转）
	SettingKeyRegistrationCaptchaMode = "registration_captcha_mode"
	// 自建验证码难度：low | medium | high
	SettingKeyRegistrationCaptchaDifficulty = "registration_captcha_difficulty"
	// 机房 / 云厂商 ASN 或组织名清单（逗号分隔）。命中时把注册点击验证码难度升级为 high。
	// 这是「提高对抗成本的弱信号」，不是强判定：不拦截注册、不自动标记 suspect/abnormal。
	// 前端设置页契约：设置 key 固定为 registration_datacenter_asns，值为逗号分隔字符串。
	SettingKeyRegistrationDatacenterASNs    = "registration_datacenter_asns"
	SettingKeyAffiliateRebateRate           = "affiliate_rebate_rate"            // 邀请返利比例（百分比，0-100）
	SettingKeyAffiliateRebateFreezeHours    = "affiliate_rebate_freeze_hours"    // 返利冻结期（小时，0=不冻结）
	SettingKeyAffiliateRebateDurationDays   = "affiliate_rebate_duration_days"   // 返利有效期（天，0=永久）
	SettingKeyAffiliateRebatePerInviteeCap  = "affiliate_rebate_per_invitee_cap" // 单人返利上限（0=无上限）
	SettingKeyAffiliateAdminRechargeEnabled = "affiliate_admin_recharge_enabled" // 管理员充值是否产生返利
	SettingKeyRiskControlEnabled            = "risk_control_enabled"             // 是否启用风控中心入口与审计链路
	// SettingKeyUsageRequestPreviewEnabled 独立控制 usage_logs.request_preview 的采集。
	// 与风控中心解耦：默认关闭，保持 ZDR（不落地提示词内容）；仅在管理员显式开启后
	// 才写入用户输入前 200 字符的脱敏预览。
	SettingKeyUsageRequestPreviewEnabled  = "usage_request_preview_enabled"
	SettingKeyContentModerationConfig     = "content_moderation_config"       // 内容审计配置（JSON）
	SettingKeyCyberSessionBlockEnabled    = "cyber_session_block_enabled"     // cyber 命中后会话级自动屏蔽总开关(默认关)
	SettingKeyCyberPolicyUserAllowlist    = "cyber_policy_user_allowlist"     // Platform user IDs with log-only cyber handling
	SettingKeyCyberSessionBlockTTLSeconds = "cyber_session_block_ttl_seconds" // 会话屏蔽 TTL 秒数(默认 3600)
	SettingKeyLoginAgreementEnabled       = "login_agreement_enabled"         // 登录前是否要求同意条款
	SettingKeyLoginAgreementMode          = "login_agreement_mode"            // 条款确认展示模式：modal / checkbox
	SettingKeyLoginAgreementUpdatedAt     = "login_agreement_updated_at"      // 条款更新日期（展示用）
	SettingKeyLoginAgreementDocuments     = "login_agreement_documents"       // 条款文档列表（JSON，Markdown 内容）

	// 邮件服务设置
	SettingKeySMTPHost     = "smtp_host"      // SMTP服务器地址
	SettingKeySMTPPort     = "smtp_port"      // SMTP端口
	SettingKeySMTPUsername = "smtp_username"  // SMTP用户名
	SettingKeySMTPPassword = "smtp_password"  // SMTP密码（加密存储）
	SettingKeySMTPFrom     = "smtp_from"      // 发件人地址
	SettingKeySMTPFromName = "smtp_from_name" // 发件人名称
	SettingKeySMTPUseTLS   = "smtp_use_tls"   // 是否使用TLS
	// 多账号轮换配置（JSON 数组）。配置后优先使用该列表轮换发信；
	// 为空时回落到上面的单账号 smtp_host 配置。
	SettingKeySMTPAccounts = "smtp_accounts"
	// 上方单账号 SMTP 是否参与发信轮换。缺省 "true"（保持旧行为）；
	// "false" 时该单账号不进入轮换池，也不作为多账号列表为空时的回落发信账号。
	SettingKeySMTPSingleInRotation = "smtp_single_in_rotation"

	// Cloudflare Turnstile 设置
	SettingKeyTurnstileEnabled   = "turnstile_enabled"    // 是否启用 Turnstile 验证
	SettingKeyTurnstileSiteKey   = "turnstile_site_key"   // Turnstile Site Key
	SettingKeyTurnstileSecretKey = "turnstile_secret_key" // Turnstile Secret Key

	// 腾讯天御验证码设置
	SettingKeyTencentCaptchaEnabled        = "tencent_captcha_enabled"
	SettingKeyTencentCaptchaAppID          = "tencent_captcha_app_id"
	SettingKeyTencentCaptchaAppSecretKey   = "tencent_captcha_app_secret_key"
	SettingKeyTencentCaptchaCloudSecretID  = "tencent_captcha_cloud_secret_id"
	SettingKeyTencentCaptchaCloudSecretKey = "tencent_captcha_cloud_secret_key"
	SettingKeyTencentCaptchaRegion         = "tencent_captcha_region" // 站点："cn"|"intl"，决定前端 SDK 脚本与服务端接入点

	// 阿里云验证码 2.0 设置（与 Turnstile、腾讯天御互斥，同一时间仅可启用一家）
	SettingKeyAliyunCaptchaEnabled         = "aliyun_captcha_enabled"           // 是否启用阿里云验证码
	SettingKeyAliyunCaptchaAccessKeyID     = "aliyun_captcha_access_key_id"     // 阿里云 AccessKey ID
	SettingKeyAliyunCaptchaAccessKeySecret = "aliyun_captcha_access_key_secret" // 阿里云 AccessKey Secret
	SettingKeyAliyunCaptchaSceneID         = "aliyun_captcha_scene_id"          // 验证场景 ID（所有认证流程共用）
	SettingKeyAliyunCaptchaPrefix          = "aliyun_captcha_prefix"            // 身份标，前端 SDK 初始化用
	SettingKeyAliyunCaptchaRegion          = "aliyun_captcha_region"            // 地域："cn"|"sgp"，决定前端脚本区域与服务端接入点

	// API Key IP 访问控制设置
	SettingKeyAPIKeyACLTrustForwardedIP = "api_key_acl_trust_forwarded_ip" // API Key IP 白/黑名单是否信任转发 IP
	SettingKeyForwardedClientIPHeaders  = "forwarded_client_ip_headers"    // 自定义 CDN 客户端 IP 请求头（JSON 数组）
	settingKeyForwardedClientIPModeV2   = "forwarded_client_ip_mode_v2_migrated"

	// TOTP 双因素认证设置
	SettingKeyTotpEnabled    = "totp_enabled"    // 是否启用 TOTP 2FA 功能
	SettingKeyPasskeyEnabled = "passkey_enabled" // 是否启用 Passkey 登录（仍要求有效的 WebAuthn 部署配置）

	// 会话安全设置
	SettingKeySessionBindingEnabled = "session_binding_enabled" // 会话 IP/UA 绑定（变更即失效），默认关闭

	// 敏感操作 step-up 2FA 设置
	SettingKeyStepUpEnabled = "step_up_enabled" // 敏感操作（导出/备份/S3配置/提升管理员等）要求 step-up 2FA，默认关闭

	// 面板 API 限流设置（JSON：PanelRateLimitSettings）
	SettingKeyPanelRateLimitSettings = "panel_rate_limit_settings"

	// 网关 API 按客户端 IP 限流设置（JSON：GatewayIPRateLimitSettings）
	SettingKeyGatewayIPRateLimitSettings = "gateway_ip_rate_limit_settings"

	// 每小时 token 流量控制设置（JSON：HourlyTokenLimitSettings）
	// 未充值用户每小时 token 上限 + 已充值用户每小时赠送 token 额度，两个开关独立。
	SettingKeyHourlyTokenLimitSettings = "hourly_token_limit_settings"

	// 运营推广每日赠送金额设置（JSON：PromotionDailyCreditSettings）。
	// 默认关闭；用户每日手动领取，运营日按配置时区计算，未用完当日作废。
	SettingKeyPromotionDailyCreditSettings = "promotion_daily_credit_settings"

	// 运营推广免限时段设置（JSON：PromotionFreeAccessWindowSettings）。
	// 时段内跳过未充值 token 小时限额、用户级 RPM 与用户级并发；仍正常计费与记账。
	SettingKeyPromotionFreeAccessWindow = "promotion_free_access_window_settings"

	// 每日美西 16:00 未充值用户充值引导邮件开关（"true"/"false"，默认关闭）。
	// 收件人 = 当天用过 API 且从未真实付费的用户，每用户每运营日最多一封。
	SettingKeyTopupReminderEmail = "promotion_topup_reminder_email"

	// 全站 IP 黑名单设置（JSON：SecurityIPBlacklistSettings）。
	// 对注册/登录面板与模型网关统一生效，命中即 403；
	// 管理端 API 与支付 webhook 回调豁免（防止管理员自锁、支付回调被误杀）。
	SettingKeySecurityIPBlacklist = "security_ip_blacklist"

	// 全站国家/地区封禁设置（JSON：SecurityCountryBlocklistSettings）。
	// 依赖 compliance.geoip GeoLite2-Country 数据库；默认关闭、空名单，
	// GeoIP 不可用时一律 fail-open 放行。豁免口径与全站 IP 黑名单一致。
	SettingKeySecurityCountryBlocklist = "security_country_blocklist"

	// 操作审计日志设置
	SettingKeyAuditLogRetentionDays = "audit_log_retention_days" // 审计日志保留天数（<=0 永久保留），默认 180

	// LinuxDo Connect OAuth 登录设置
	SettingKeyLinuxDoConnectEnabled      = "linuxdo_connect_enabled"
	SettingKeyLinuxDoConnectClientID     = "linuxdo_connect_client_id"
	SettingKeyLinuxDoConnectClientSecret = "linuxdo_connect_client_secret"
	SettingKeyLinuxDoConnectRedirectURL  = "linuxdo_connect_redirect_url"

	// DingTalk Connect OAuth 登录设置
	SettingKeyDingTalkConnectEnabled                 = "dingtalk_connect_enabled"
	SettingKeyDingTalkConnectClientID                = "dingtalk_connect_client_id"
	SettingKeyDingTalkConnectClientSecret            = "dingtalk_connect_client_secret"
	SettingKeyDingTalkConnectRedirectURL             = "dingtalk_connect_redirect_url"
	SettingKeyDingTalkConnectCorpRestrictionPolicy   = "dingtalk_connect_corp_restriction_policy"
	SettingKeyDingTalkConnectInternalCorpID          = "dingtalk_connect_internal_corp_id"
	SettingKeyDingTalkConnectBypassRegistration      = "dingtalk_connect_bypass_registration"
	SettingKeyDingTalkConnectSyncCorpEmail           = "dingtalk_connect_sync_corp_email"
	SettingKeyDingTalkConnectSyncDisplayName         = "dingtalk_connect_sync_display_name"
	SettingKeyDingTalkConnectSyncDept                = "dingtalk_connect_sync_dept"
	SettingKeyDingTalkConnectSyncCorpEmailAttrKey    = "dingtalk_connect_sync_corp_email_attr_key"
	SettingKeyDingTalkConnectSyncDisplayNameAttrKey  = "dingtalk_connect_sync_display_name_attr_key"
	SettingKeyDingTalkConnectSyncDeptAttrKey         = "dingtalk_connect_sync_dept_attr_key"
	SettingKeyDingTalkConnectSyncCorpEmailAttrName   = "dingtalk_connect_sync_corp_email_attr_name"
	SettingKeyDingTalkConnectSyncDisplayNameAttrName = "dingtalk_connect_sync_display_name_attr_name"
	SettingKeyDingTalkConnectSyncDeptAttrName        = "dingtalk_connect_sync_dept_attr_name"

	// WeChat Connect OAuth 登录设置
	SettingKeyWeChatConnectEnabled             = "wechat_connect_enabled"
	SettingKeyWeChatConnectAppID               = "wechat_connect_app_id"
	SettingKeyWeChatConnectAppSecret           = "wechat_connect_app_secret"
	SettingKeyWeChatConnectOpenAppID           = "wechat_connect_open_app_id"
	SettingKeyWeChatConnectOpenAppSecret       = "wechat_connect_open_app_secret"
	SettingKeyWeChatConnectMPAppID             = "wechat_connect_mp_app_id"
	SettingKeyWeChatConnectMPAppSecret         = "wechat_connect_mp_app_secret"
	SettingKeyWeChatConnectMobileAppID         = "wechat_connect_mobile_app_id"
	SettingKeyWeChatConnectMobileAppSecret     = "wechat_connect_mobile_app_secret"
	SettingKeyWeChatConnectOpenEnabled         = "wechat_connect_open_enabled"
	SettingKeyWeChatConnectMPEnabled           = "wechat_connect_mp_enabled"
	SettingKeyWeChatConnectMobileEnabled       = "wechat_connect_mobile_enabled"
	SettingKeyWeChatConnectMode                = "wechat_connect_mode"
	SettingKeyWeChatConnectScopes              = "wechat_connect_scopes"
	SettingKeyWeChatConnectRedirectURL         = "wechat_connect_redirect_url"
	SettingKeyWeChatConnectFrontendRedirectURL = "wechat_connect_frontend_redirect_url"

	// Generic OIDC OAuth 登录设置
	SettingKeyOIDCConnectEnabled              = "oidc_connect_enabled"
	SettingKeyOIDCConnectProviderName         = "oidc_connect_provider_name"
	SettingKeyOIDCConnectClientID             = "oidc_connect_client_id"
	SettingKeyOIDCConnectClientSecret         = "oidc_connect_client_secret"
	SettingKeyOIDCConnectIssuerURL            = "oidc_connect_issuer_url"
	SettingKeyOIDCConnectDiscoveryURL         = "oidc_connect_discovery_url"
	SettingKeyOIDCConnectAuthorizeURL         = "oidc_connect_authorize_url"
	SettingKeyOIDCConnectTokenURL             = "oidc_connect_token_url"
	SettingKeyOIDCConnectUserInfoURL          = "oidc_connect_userinfo_url"
	SettingKeyOIDCConnectJWKSURL              = "oidc_connect_jwks_url"
	SettingKeyOIDCConnectScopes               = "oidc_connect_scopes"
	SettingKeyOIDCConnectRedirectURL          = "oidc_connect_redirect_url"
	SettingKeyOIDCConnectFrontendRedirectURL  = "oidc_connect_frontend_redirect_url"
	SettingKeyOIDCConnectTokenAuthMethod      = "oidc_connect_token_auth_method"
	SettingKeyOIDCConnectUsePKCE              = "oidc_connect_use_pkce"
	SettingKeyOIDCConnectValidateIDToken      = "oidc_connect_validate_id_token"
	SettingKeyOIDCConnectAllowedSigningAlgs   = "oidc_connect_allowed_signing_algs"
	SettingKeyOIDCConnectClockSkewSeconds     = "oidc_connect_clock_skew_seconds"
	SettingKeyOIDCConnectRequireEmailVerified = "oidc_connect_require_email_verified"
	SettingKeyOIDCConnectUserInfoEmailPath    = "oidc_connect_userinfo_email_path"
	SettingKeyOIDCConnectUserInfoIDPath       = "oidc_connect_userinfo_id_path"
	SettingKeyOIDCConnectUserInfoUsernamePath = "oidc_connect_userinfo_username_path"

	// GitHub / Google 邮箱快捷登录设置
	SettingKeyGitHubOAuthEnabled             = "github_oauth_enabled"
	SettingKeyGitHubOAuthClientID            = "github_oauth_client_id"
	SettingKeyGitHubOAuthClientSecret        = "github_oauth_client_secret"
	SettingKeyGitHubOAuthRedirectURL         = "github_oauth_redirect_url"
	SettingKeyGitHubOAuthFrontendRedirectURL = "github_oauth_frontend_redirect_url"
	SettingKeyGoogleOAuthEnabled             = "google_oauth_enabled"
	SettingKeyGoogleOAuthClientID            = "google_oauth_client_id"
	SettingKeyGoogleOAuthClientSecret        = "google_oauth_client_secret"
	SettingKeyGoogleOAuthRedirectURL         = "google_oauth_redirect_url"
	SettingKeyGoogleOAuthFrontendRedirectURL = "google_oauth_frontend_redirect_url"

	// OEM设置
	SettingKeySiteName                    = "site_name"                     // 网站名称
	SettingKeySiteLogo                    = "site_logo"                     // 网站Logo (base64)
	SettingKeySiteSubtitle                = "site_subtitle"                 // 网站副标题
	SettingKeyAPIBaseURL                  = "api_base_url"                  // API端点地址（用于客户端配置和导入）
	SettingKeyContactInfo                 = "contact_info"                  // 客服联系方式
	SettingKeyDocURL                      = "doc_url"                       // 文档链接
	SettingKeyHomeContent                 = "home_content"                  // 首页内容（支持 Markdown/HTML，或 URL 作为 iframe src）
	SettingKeyCompactHomeEnabled          = "compact_home_enabled"          // 是否启用内置简洁首页
	SettingKeyActiveSite                  = "active_site"                   // 当前激活的前台站点标识（site_a / site_b）
	SettingKeySiteProfiles                = "site_profiles"                 // 双前台站点的品牌内容配置（JSON，site_a / site_b 各一套）
	SettingKeyHideCcsImportButton         = "hide_ccs_import_button"        // 是否隐藏 API Keys 页面的导入 CCS 按钮
	SettingKeyPurchaseSubscriptionEnabled = "purchase_subscription_enabled" // 是否展示"购买订阅"页面入口
	SettingKeyPurchaseSubscriptionURL     = "purchase_subscription_url"     // "购买订阅"页面 URL（作为 iframe src）
	SettingKeyTableDefaultPageSize        = "table_default_page_size"       // 表格默认每页条数
	SettingKeyTablePageSizeOptions        = "table_page_size_options"       // 表格可选每页条数（JSON 数组）
	SettingKeyCustomMenuItems             = "custom_menu_items"             // 自定义菜单项（JSON 数组）
	SettingKeyCustomEndpoints             = "custom_endpoints"              // 自定义端点列表（JSON 数组）

	// 默认配置
	SettingKeyDefaultConcurrency   = "default_concurrency"    // 新用户默认并发量
	SettingKeyDefaultBalance       = "default_balance"        // 新用户默认余额
	SettingKeyDefaultSubscriptions = "default_subscriptions"  // 新用户默认订阅列表（JSON）
	SettingKeyDefaultUserRPMLimit  = "default_user_rpm_limit" // 新用户默认 RPM 限制（0 = 不限制）

	// 第三方认证来源默认授予配置
	SettingKeyAuthSourceDefaultEmailBalance             = "auth_source_default_email_balance"
	SettingKeyAuthSourceDefaultEmailConcurrency         = "auth_source_default_email_concurrency"
	SettingKeyAuthSourceDefaultEmailSubscriptions       = "auth_source_default_email_subscriptions"
	SettingKeyAuthSourceDefaultEmailGrantOnSignup       = "auth_source_default_email_grant_on_signup"
	SettingKeyAuthSourceDefaultEmailGrantOnFirstBind    = "auth_source_default_email_grant_on_first_bind"
	SettingKeyAuthSourceDefaultLinuxDoBalance           = "auth_source_default_linuxdo_balance"
	SettingKeyAuthSourceDefaultLinuxDoConcurrency       = "auth_source_default_linuxdo_concurrency"
	SettingKeyAuthSourceDefaultLinuxDoSubscriptions     = "auth_source_default_linuxdo_subscriptions"
	SettingKeyAuthSourceDefaultLinuxDoGrantOnSignup     = "auth_source_default_linuxdo_grant_on_signup"
	SettingKeyAuthSourceDefaultLinuxDoGrantOnFirstBind  = "auth_source_default_linuxdo_grant_on_first_bind"
	SettingKeyAuthSourceDefaultOIDCBalance              = "auth_source_default_oidc_balance"
	SettingKeyAuthSourceDefaultOIDCConcurrency          = "auth_source_default_oidc_concurrency"
	SettingKeyAuthSourceDefaultOIDCSubscriptions        = "auth_source_default_oidc_subscriptions"
	SettingKeyAuthSourceDefaultOIDCGrantOnSignup        = "auth_source_default_oidc_grant_on_signup"
	SettingKeyAuthSourceDefaultOIDCGrantOnFirstBind     = "auth_source_default_oidc_grant_on_first_bind"
	SettingKeyAuthSourceDefaultWeChatBalance            = "auth_source_default_wechat_balance"
	SettingKeyAuthSourceDefaultWeChatConcurrency        = "auth_source_default_wechat_concurrency"
	SettingKeyAuthSourceDefaultWeChatSubscriptions      = "auth_source_default_wechat_subscriptions"
	SettingKeyAuthSourceDefaultWeChatGrantOnSignup      = "auth_source_default_wechat_grant_on_signup"
	SettingKeyAuthSourceDefaultWeChatGrantOnFirstBind   = "auth_source_default_wechat_grant_on_first_bind"
	SettingKeyAuthSourceDefaultGitHubBalance            = "auth_source_default_github_balance"
	SettingKeyAuthSourceDefaultGitHubConcurrency        = "auth_source_default_github_concurrency"
	SettingKeyAuthSourceDefaultGitHubSubscriptions      = "auth_source_default_github_subscriptions"
	SettingKeyAuthSourceDefaultGitHubGrantOnSignup      = "auth_source_default_github_grant_on_signup"
	SettingKeyAuthSourceDefaultGitHubGrantOnFirstBind   = "auth_source_default_github_grant_on_first_bind"
	SettingKeyAuthSourceDefaultGoogleBalance            = "auth_source_default_google_balance"
	SettingKeyAuthSourceDefaultGoogleConcurrency        = "auth_source_default_google_concurrency"
	SettingKeyAuthSourceDefaultGoogleSubscriptions      = "auth_source_default_google_subscriptions"
	SettingKeyAuthSourceDefaultGoogleGrantOnSignup      = "auth_source_default_google_grant_on_signup"
	SettingKeyAuthSourceDefaultGoogleGrantOnFirstBind   = "auth_source_default_google_grant_on_first_bind"
	SettingKeyAuthSourceDefaultDingTalkBalance          = "auth_source_default_dingtalk_balance"
	SettingKeyAuthSourceDefaultDingTalkConcurrency      = "auth_source_default_dingtalk_concurrency"
	SettingKeyAuthSourceDefaultDingTalkSubscriptions    = "auth_source_default_dingtalk_subscriptions"
	SettingKeyAuthSourceDefaultDingTalkGrantOnSignup    = "auth_source_default_dingtalk_grant_on_signup"
	SettingKeyAuthSourceDefaultDingTalkGrantOnFirstBind = "auth_source_default_dingtalk_grant_on_first_bind"
	SettingKeyForceEmailOnThirdPartySignup              = "force_email_on_third_party_signup"

	// 管理员 API Key
	SettingKeyAdminAPIKey = "admin_api_key" // 全局管理员 API Key（用于外部系统集成）

	// Gemini 配额策略（JSON）
	SettingKeyGeminiQuotaPolicy = "gemini_quota_policy"

	// Model fallback settings
	SettingKeyEnableModelFallback      = "enable_model_fallback"
	SettingKeyFallbackModelAnthropic   = "fallback_model_anthropic"
	SettingKeyFallbackModelOpenAI      = "fallback_model_openai"
	SettingKeyFallbackModelGemini      = "fallback_model_gemini"
	SettingKeyFallbackModelAntigravity = "fallback_model_antigravity"

	// Request identity patch (Claude -> Gemini systemInstruction injection)
	SettingKeyEnableIdentityPatch = "enable_identity_patch"
	SettingKeyIdentityPatchPrompt = "identity_patch_prompt"

	// =========================
	// Ops Monitoring (vNext)
	// =========================

	// SettingKeyOpsMonitoringEnabled is a DB-backed soft switch to enable/disable ops module at runtime.
	SettingKeyOpsMonitoringEnabled = "ops_monitoring_enabled"

	// SettingKeyOpsRealtimeMonitoringEnabled controls realtime features (e.g. WS/QPS push).
	SettingKeyOpsRealtimeMonitoringEnabled = "ops_realtime_monitoring_enabled"

	// SettingKeyOpsQueryModeDefault controls the default query mode for ops dashboard (auto/raw/preagg).
	SettingKeyOpsQueryModeDefault = "ops_query_mode_default"

	// SettingKeyOpsEmailNotificationConfig stores JSON config for ops email notifications.
	SettingKeyOpsEmailNotificationConfig = "ops_email_notification_config"

	// SettingKeyOpsAlertRuntimeSettings stores JSON config for ops alert evaluator runtime settings.
	SettingKeyOpsAlertRuntimeSettings = "ops_alert_runtime_settings"

	// SettingKeyOpsMetricsIntervalSeconds controls the ops metrics collector interval (>=60).
	SettingKeyOpsMetricsIntervalSeconds = "ops_metrics_interval_seconds"

	// SettingKeyOpsAdvancedSettings stores JSON config for ops advanced settings (data retention, aggregation).
	SettingKeyOpsAdvancedSettings = "ops_advanced_settings"

	// SettingKeyOpsRuntimeLogConfig stores JSON config for runtime log settings.
	SettingKeyOpsRuntimeLogConfig = "ops_runtime_log_config"

	// =========================
	// Channel Monitor (渠道监控)
	// =========================

	// SettingKeyChannelMonitorEnabled is a DB-backed soft switch for the channel monitor feature.
	// When false: runner skips scheduling and user-facing endpoints return an empty list.
	SettingKeyChannelMonitorEnabled = "channel_monitor_enabled"

	// SettingKeyChannelMonitorMode selects exclusive implementation:
	// "v1" active probes, "v2" passive aggregation. Default "v1" (opt-in to v2).
	SettingKeyChannelMonitorMode = "channel_monitor_mode"

	// ChannelMonitorModeV1/V2 are the only accepted mode values.
	ChannelMonitorModeV1 = "v1"
	ChannelMonitorModeV2 = "v2"

	// SettingKeyChannelMonitorDefaultIntervalSeconds controls the default interval (seconds)
	// pre-filled when creating a new channel monitor from the admin UI. Range: [15, 3600].
	SettingKeyChannelMonitorDefaultIntervalSeconds = "channel_monitor_default_interval_seconds"

	// SettingKeyChannelMonitorHideThroughput hides RPM/TPM (and similar absolute
	// throughput rates) from non-admin user-facing monitor APIs and UI, so users
	// cannot reverse-estimate fleet volume from rates × window length.
	// Default false (show rates). Admin endpoints always keep full metrics.
	SettingKeyChannelMonitorHideThroughput = "channel_monitor_hide_throughput"

	// SettingKeyChannelMonitorShowQuota controls whether quota/balance snapshots
	// attached to channel monitors (check_mode=quota/quota_probe) are exposed on
	// the user-facing monitor APIs and UI. Default false (hidden); parsed
	// fail-closed (only the literal "true" enables it). Admin endpoints always
	// keep the full snapshots regardless of this flag.
	SettingKeyChannelMonitorShowQuota = "channel_monitor_show_quota"
	// SettingKeyChannelMonitorHideUserRanking hides the user ranking tab and
	// /users payload from non-admin channel-monitor v2 viewers.
	// Default false (keep the current ranking tab). Admin endpoints always keep it.
	SettingKeyChannelMonitorHideUserRanking = "channel_monitor_hide_user_ranking"

	// SettingKeyGrokDefaultTextModel is the fallback Grok text model for empty
	// request models and built-in Grok aliases (e.g. "grok" → this id). Default grok-4.5.
	SettingKeyGrokDefaultTextModel = "grok_default_text_model"

	// SettingKeyGrokCrossClientModelMapEnabled, when true, includes gpt-*/codex-*/o*/claude-*
	// wildcards in the default Grok account model_mapping so foreign client model names
	// can reach Grok groups. Default false (no silent cross-vendor rewrite).
	SettingKeyGrokCrossClientModelMapEnabled = "grok_cross_client_model_map_enabled"

	// SettingKeyGrokDefaultBaseURLMode controls the default text upstream for
	// Grok accounts without an explicit credentials.base_url.
	SettingKeyGrokDefaultBaseURLMode = "grok_default_base_url_mode"

	// SettingKeyAvailableChannelsEnabled is a DB-backed soft switch for the "Available Channels"
	// user-facing aggregate view. When false: user endpoint returns an empty list and the
	// sidebar entry is hidden. Defaults to false (opt-in feature).
	SettingKeyAvailableChannelsEnabled = "available_channels_enabled"

	// SettingKeySubscriptionEnabled is a DB-backed soft switch for the user-facing
	// subscription surface: sidebar entries, purchase-page subscription tab, header
	// progress badge, usage billing-type filter and the /subscriptions route. When
	// false users can no longer buy or browse subscriptions from the UI; the
	// subscriptions API, existing subscription billing and admin subscription
	// management are unaffected. Together with BALANCE_PAYMENT_DISABLED it forms the
	// admin "site billing mode" selector. Defaults to true (opt-out feature).
	SettingKeySubscriptionEnabled = "subscription_enabled"

	// SettingKeyModelPlazaEnabled is a DB-backed soft switch for the Model Plaza page
	// (public group/model pricing showcase). When false: the plaza endpoint returns 404
	// and the header entry is hidden. Defaults to false (opt-in feature).
	SettingKeyModelPlazaEnabled = "model_plaza_enabled"

	// SettingKeyMediaPaidOnlyEnabled gates the rule that image/video/audio generation
	// models require a completed payment and can only spend real paid recharge credit
	// (daily/promotional bonus credit stays text-only). Defaults to false (opt-in).
	SettingKeyMediaPaidOnlyEnabled = "media_paid_only_enabled"

	// SettingKeyMediaPaidQuotaMultiplier 是媒体实付额度的倍数系数（整数 1~10，默认 1）。
	// 媒体可用额度 = (计入的累计实付 × 倍数) − 生效后媒体消费。
	SettingKeyMediaPaidQuotaMultiplier = "media_paid_quota_multiplier"
	MediaPaidQuotaMultiplierDefault    = 1
	MediaPaidQuotaMultiplierMin        = 1
	MediaPaidQuotaMultiplierMax        = 10
	SettingKeyMediaPaidOnlyEffectiveAt = "media_paid_only_effective_at"
	MediaPaidOnlyEffectiveAtLayout     = time.RFC3339

	// SettingKeyModelPlazaRequireAuth controls whether the Model Plaza page requires a
	// logged-in user. When false the page is public and anonymous visitors see only
	// non-exclusive groups.
	SettingKeyModelPlazaRequireAuth = "model_plaza_require_auth"

	// SettingKeyModelPlazaDescription stores the Markdown blurb rendered at the top of
	// the Model Plaza page (global pricing notes, exchange rate, promotions, ...).
	SettingKeyModelPlazaDescription = "model_plaza_description"

	// SettingKeyPluginManagementEnabled controls sidebar visibility only; it does
	// not stop or otherwise change already loaded plugin runtimes.
	SettingKeyPluginManagementEnabled = "plugin_management_enabled"

	// SettingKeyUpstreamBillingProbeSettings stores the global enable switch and interval
	// for probing remote Sub2API API-key billing metadata.
	SettingKeyUpstreamBillingProbeSettings = "upstream_billing_probe_settings"

	// SettingKeyOllamaCloudUsageSettings stores the opt-in global runner switch and interval.
	SettingKeyOllamaCloudUsageSettings = "ollama_cloud_usage_settings"

	// SettingKeyOpenCodeGoUsageSettings stores the opt-in global runner switch and interval.
	SettingKeyOpenCodeGoUsageSettings = "opencode_go_usage_settings"

	// =========================
	// Overload Cooldown (529)
	// =========================

	// SettingKeyOverloadCooldownSettings stores JSON config for 529 overload cooldown handling.
	SettingKeyOverloadCooldownSettings = "overload_cooldown_settings"

	// SettingKeyRateLimit429CooldownSettings stores JSON config for 429 fallback cooldown handling.
	SettingKeyRateLimit429CooldownSettings = "rate_limit_429_cooldown_settings"
	// SettingKeyOpenAIImagesOAuthUnavailableCooldownSettings stores the cooldown applied when the OAuth image tool is unavailable.
	SettingKeyOpenAIImagesOAuthUnavailableCooldownSettings = "openai_images_oauth_unavailable_cooldown_settings"
	// SettingKeyOpenAIAPIKeyHealthBreakerSettings stores the opt-in OpenAI pool API-key breaker config.
	SettingKeyOpenAIAPIKeyHealthBreakerSettings = "openai_apikey_health_breaker_settings"

	// =========================
	// Stream Timeout Handling
	// =========================

	// SettingKeyStreamTimeoutSettings stores JSON config for stream timeout handling.
	SettingKeyStreamTimeoutSettings = "stream_timeout_settings"

	// =========================
	// Request Rectifier (请求整流器)
	// =========================

	// SettingKeyRectifierSettings stores JSON config for rectifier settings (thinking signature + budget).
	SettingKeyRectifierSettings = "rectifier_settings"

	// =========================
	// Beta Policy Settings
	// =========================

	// SettingKeyBetaPolicySettings stores JSON config for beta policy rules.
	SettingKeyBetaPolicySettings = "beta_policy_settings"

	// SettingKeyOpenAIFastPolicySettings stores JSON config for OpenAI
	// service_tier (fast/flex) policy rules. Mirrors BetaPolicySettings but
	// targets OpenAI's body-level service_tier field instead of Claude's
	// anthropic-beta header.
	SettingKeyOpenAIFastPolicySettings = "openai_fast_policy_settings"

	// =========================
	// Claude Code Version Check
	// =========================

	// SettingKeyMinClaudeCodeVersion 最低 Claude Code 版本号要求 (semver, 如 "2.1.0"，空值=不检查)
	SettingKeyMinClaudeCodeVersion = "min_claude_code_version"
	// SettingKeyMinCodexVersion 最低 Codex 引擎版本要求 (semver, 如 "0.141.0"，空值=不检查)
	SettingKeyMinCodexVersion = "min_codex_version"
	// SettingKeyMaxCodexVersion 最高 Codex 引擎版本限制 (semver, 如 "0.200.0"，空值=不检查)
	SettingKeyMaxCodexVersion = "max_codex_version"
	// SettingKeyCodexCLIOnlyBlacklist codex_cli_only 全局黑名单（[]AllowedClientEntry JSON，OR deny）。
	SettingKeyCodexCLIOnlyBlacklist = "codex_cli_only_blacklist"
	// SettingKeyCodexCLIOnlyWhitelist codex_cli_only 全局白名单（[]AllowedClientEntry JSON，双因子 AND allow）。
	SettingKeyCodexCLIOnlyWhitelist = "codex_cli_only_whitelist"
	// SettingKeyCodexCLIOnlyAllowAppServerClients App Server 开关：对未列名客户端开闸（默认 false；仅显式 "true" 开）。
	SettingKeyCodexCLIOnlyAllowAppServerClients = "codex_cli_only_allow_app_server_clients"
	// SettingKeyCodexCLIOnlyAllowBodyEngineFingerprint 引擎门 body 通道开关：接受 client_metadata 引擎指纹（默认 false；仅显式 "true" 开）。(已废弃，迁移并入信号列表)
	SettingKeyCodexCLIOnlyAllowBodyEngineFingerprint = "codex_cli_only_allow_body_engine_fingerprint"
	// SettingKeyCodexCLIOnlyEngineFingerprintSignals codex_cli_only 引擎指纹门信号列表（[]EngineFingerprintSignal JSON）。
	// 勾选(required)信号之间 AND;每条 match 变体行内 OR;缺失/空/非法 → 默认种子(只勾 x-codex-)。
	SettingKeyCodexCLIOnlyEngineFingerprintSignals = "codex_cli_only_engine_fingerprint_signals"

	// SettingKeyMaxClaudeCodeVersion 最高 Claude Code 版本号限制 (semver, 如 "3.0.0"，空值=不检查)
	SettingKeyMaxClaudeCodeVersion = "max_claude_code_version"

	// SettingKeyAllowUngroupedKeyScheduling 允许未分组 API Key 调度（默认 false：未分组 Key 返回 403）
	SettingKeyAllowUngroupedKeyScheduling = "allow_ungrouped_key_scheduling"
	// SettingKeyOpenAILowUpstreamRatePriorityEnabled 旧调度是否按上游 token 倍率优先。
	SettingKeyOpenAILowUpstreamRatePriorityEnabled = "openai_low_upstream_rate_priority_enabled"
	// SettingKeyOpenAIOAuthSchedulingRateMultiplier OAuth 账号参与成本调度时使用的参考倍率。
	SettingKeyOpenAIOAuthSchedulingRateMultiplier = "openai_oauth_scheduling_rate_multiplier"
	// SettingKeyOpenAIAdvancedSchedulerStickyWeightedEnabled OpenAI 高级调度下是否启用粘性加权。
	SettingKeyOpenAIAdvancedSchedulerStickyWeightedEnabled = "openai_advanced_scheduler_sticky_weighted_enabled"
	// SettingKeyOpenAIAdvancedSchedulerSubscriptionPriorityEnabled OpenAI 高级调度下是否优先使用订阅账号池。
	SettingKeyOpenAIAdvancedSchedulerSubscriptionPriorityEnabled = "openai_advanced_scheduler_subscription_priority_enabled"
	SettingKeyOpenAIAdvancedSchedulerLBTopK                      = "openai_advanced_scheduler_lb_top_k"
	SettingKeyOpenAIAdvancedSchedulerWeightPriority              = "openai_advanced_scheduler_weight_priority"
	SettingKeyOpenAIAdvancedSchedulerWeightLoad                  = "openai_advanced_scheduler_weight_load"
	SettingKeyOpenAIAdvancedSchedulerWeightQueue                 = "openai_advanced_scheduler_weight_queue"
	SettingKeyOpenAIAdvancedSchedulerWeightErrorRate             = "openai_advanced_scheduler_weight_error_rate"
	SettingKeyOpenAIAdvancedSchedulerWeightTTFT                  = "openai_advanced_scheduler_weight_ttft"
	SettingKeyOpenAIAdvancedSchedulerWeightReset                 = "openai_advanced_scheduler_weight_reset"
	SettingKeyOpenAIAdvancedSchedulerWeightQuotaHeadroom         = "openai_advanced_scheduler_weight_quota_headroom"
	SettingKeyOpenAIAdvancedSchedulerWeightUpstreamCost          = "openai_advanced_scheduler_weight_upstream_cost"
	SettingKeyOpenAIAdvancedSchedulerWeightPreviousResponse      = "openai_advanced_scheduler_weight_previous_response"
	SettingKeyOpenAIAdvancedSchedulerWeightSessionSticky         = "openai_advanced_scheduler_weight_session_sticky"

	// SettingKeyBackendModeEnabled Backend 模式：禁用用户注册和自助服务，仅管理员可登录
	SettingKeyBackendModeEnabled = "backend_mode_enabled"

	// Gateway Forwarding Behavior
	// SettingKeyOpenAITTFTMode 控制 first_token_ms 的统计口径。
	SettingKeyOpenAITTFTMode = "openai_ttft_mode"
	OpenAITTFTModeSemantic   = "semantic"
	OpenAITTFTModeVisible    = "visible"
	// SettingKeyEnableFingerprintUnification 是否统一 OAuth 账号的 X-Stainless-* 指纹头（默认 true）
	SettingKeyEnableFingerprintUnification = "enable_fingerprint_unification"
	// SettingKeyEnableMetadataPassthrough 是否透传客户端原始 metadata.user_id（默认 false）
	SettingKeyEnableMetadataPassthrough = "enable_metadata_passthrough"
	// SettingKeyEnableCCHSigning 已废弃（no-op）：新版 Claude Code CLI 已取消 cch 签名字段，
	// 网关随之不再注入/签名 cch（见 buildBillingAttributionText）。保留该 key 仅为向后兼容，
	// 开关不再产生任何效果。
	SettingKeyEnableCCHSigning = "enable_cch_signing"
	// SettingKeyEnableClaudeOAuthSystemPromptInjection 是否对 Claude OAuth mimic 路径注入 Claude Code system blocks（默认 true）
	SettingKeyEnableClaudeOAuthSystemPromptInjection = "enable_claude_oauth_system_prompt_injection"
	// SettingKeyClaudeOAuthSystemPrompt Claude OAuth mimic 路径注入的通用扩展 system prompt（空值使用内置默认）
	SettingKeyClaudeOAuthSystemPrompt = "claude_oauth_system_prompt"
	// SettingKeyClaudeOAuthSystemPromptBlocks Claude OAuth mimic 路径注入的 system blocks JSON 配置（空值使用内置默认）
	SettingKeyClaudeOAuthSystemPromptBlocks = "claude_oauth_system_prompt_blocks"
	// SettingKeyEnableAnthropicCacheTTL1hInjection 是否对 Anthropic OAuth/SetupToken 请求体注入 1h cache_control ttl（默认 false）
	SettingKeyEnableAnthropicCacheTTL1hInjection = "enable_anthropic_cache_ttl_1h_injection"
	// SettingKeyEnableClientDatelineNormalization 是否对 Anthropic OAuth/SetupToken 账号
	// 的 /v1/messages 请求体做客户端 dateline 归一化（默认 true）。
	// 归一化把 system prompt / <system-reminder> 块中 "Today's date is …" 语句里的
	// 非 ASCII 撇号与 "/" 日期分隔符还原为 ASCII 撇号 + "-" 分隔符，抹除某些客户端
	// 在检测到非官方 base URL 时注入的 3 bit 隐写指纹。仅适用于 Anthropic OAuth/SetupToken
	// 账号；API Key 账号不受影响。
	SettingKeyEnableClientDatelineNormalization = "enable_client_dateline_normalization"
	// SettingKeyRewriteMessageCacheControl 是否改写 messages[*].content[*].cache_control（默认 false）
	SettingKeyRewriteMessageCacheControl = "rewrite_message_cache_control"
	// SettingKeyDisableSameAccountRetry 出错后是否禁止同账号重试（默认 false = 保留原有重试逻辑）。
	// 置 true 后，上游返回可重试的错误时不再在同一账号上退避重试，而是直接进行 failover 切换。
	SettingKeyDisableSameAccountRetry = "disable_same_account_retry"
	// SettingKeyAntigravityUserAgentVersion Antigravity 上游 User-Agent 版本号（空值使用环境变量/默认值）
	SettingKeyAntigravityUserAgentVersion = "antigravity_user_agent_version"
	// SettingKeyOpenAICodexUserAgent OpenAI Codex 完整 User-Agent（空值使用内置默认）
	// 当客户端 UA 被识别为浏览器（Chrome/Firefox/Safari/Edge 等）时，转发给 OpenAI 上游前会替换为此值，
	// 用于避免 Cloudflare 对浏览器型 UA 的质询拦截。
	SettingKeyOpenAICodexUserAgent = "openai_codex_user_agent"
	// SettingKeyOpenAICodexClientVersion 网关对 ChatGPT 上游声明的 Codex 客户端版本号（管理员覆写）。
	// 空值表示跟随自动同步值；自动同步也没有结果时回退到内置常量。
	// 上游在容量紧张时按客户端身份分优先级降载，陈旧版本会被优先丢弃，故该值需保持跟随官方发布。
	SettingKeyOpenAICodexClientVersion = "openai_codex_client_version"
	// SettingKeyOpenAICodexClientVersionSynced 自动同步任务写入的官方 Codex 最新稳定版版本号。
	// 由 OpenAICodexVersionSyncService 独占写入，面板只读展示；管理员覆写请用
	// SettingKeyOpenAICodexClientVersion。
	SettingKeyOpenAICodexClientVersionSynced = "openai_codex_client_version_synced"
	// SettingKeyOpenAICodexVersionAutoSyncEnabled 是否启用 Codex 客户端版本号自动同步（默认 true）。
	SettingKeyOpenAICodexVersionAutoSyncEnabled = "openai_codex_version_auto_sync_enabled"
	// SettingKeyClaudeCodeClientVersion 网关对 Anthropic 上游声明的 Claude Code CLI 客户端版本号（管理员覆写）。
	// 空值表示跟随自动同步值；自动同步也没有结果时回退到 claude.CLIVersion()（环境变量覆盖 + 内置基线）。
	// 版本太旧会被 Anthropic 拒绝（claude_code_version_too_old），故该值需保持跟随官方发布。
	SettingKeyClaudeCodeClientVersion = "claude_code_client_version"
	// SettingKeyClaudeCodeClientVersionSynced 自动同步任务写入的官方 Claude Code CLI 最新版本号。
	// 由同步任务独占写入，面板只读展示；管理员覆写请用 SettingKeyClaudeCodeClientVersion。
	SettingKeyClaudeCodeClientVersionSynced = "claude_code_client_version_synced"
	// SettingKeyClaudeCodeVersionAutoSyncEnabled 是否启用 Claude Code 客户端版本号自动同步（默认 true）。
	SettingKeyClaudeCodeVersionAutoSyncEnabled = "claude_code_version_auto_sync_enabled"
	// SettingKeyOpenAIAllowClaudeCodeCodexPlugin 已废弃：历史全局开关只作为升级迁移输入读取。
	// 迁移后等价规则写入 SettingKeyCodexCLIOnlyWhitelist，不再参与运行时判定。
	SettingKeyOpenAIAllowClaudeCodeCodexPlugin = "openai_allow_claude_code_codex_plugin"

	// 余额不足提醒
	SettingKeyBalanceLowNotifyEnabled     = "balance_low_notify_enabled"      // 全局开关
	SettingKeyBalanceLowNotifyThreshold   = "balance_low_notify_threshold"    // 默认阈值（USD）
	SettingKeyBalanceLowNotifyRechargeURL = "balance_low_notify_recharge_url" // 充值页面 URL

	// 订阅到期提醒
	SettingKeySubscriptionExpiryNotifyEnabled = "subscription_expiry_notify_enabled" // 订阅到期提醒全局开关，默认开启

	// 账号限额通知
	SettingKeyAccountQuotaNotifyEnabled = "account_quota_notify_enabled" // 全局开关
	SettingKeyAccountQuotaNotifyEmails  = "account_quota_notify_emails"  // 管理员通知邮箱列表（JSON 数组）

	// 上游账号状态变更通知
	SettingKeyAccountStatusNotifyEnabled = "account_status_notify_enabled" // 全局开关
	SettingKeyAccountStatusNotifyEmails  = "account_status_notify_emails"  // 管理员通知邮箱列表（JSON 数组）

	// Web Search Emulation
	SettingKeyWebSearchEmulationConfig = "web_search_emulation_config" // JSON 配置
)

// SettingKeyDefaultPlatformQuotas —— 系统全局：每用户 × 平台日/周/月 USD 上限（JSON）。
// 值为 map[platform]{daily,weekly,monthly}，null/缺省 = 不限制；0 = 禁用；>0 = USD 上限。
const SettingKeyDefaultPlatformQuotas = "default_platform_quotas"

// SettingKeyAccountSchedulingThresholds —— 系统全局：按平台自动停调阈值（JSON map）。
// 值为 map[platform]percent，1..100；100 = 禁用该平台自动停调。
const SettingKeyAccountSchedulingThresholds = "account_scheduling_thresholds"

// SettingKeyAuthSourcePlatformQuotas 返回某 auth source 的 platform quota JSON key。
// 形如 auth_source_default_{source}_platform_quotas
func SettingKeyAuthSourcePlatformQuotas(source string) string {
	return fmt.Sprintf("auth_source_default_%s_platform_quotas", source)
}

// QuotaDimension constants for spark shadow accounts.
const (
	QuotaDimensionGlobal = "global"
	QuotaDimensionSpark  = "spark"
)

// AdminAPIKeyPrefix is the prefix for admin API keys (distinct from user "sk-" keys).
const AdminAPIKeyPrefix = "admin-"

// SettingKeyAllowUserViewErrorRequests controls whether end users can view
// their own failed requests on the usage page. Default false (opt-in).
const SettingKeyAllowUserViewErrorRequests = "allow_user_view_error_requests"

// 邀请注册奖励（美元）。默认 1.0，最大 100.0。
const (
	SettingKeyAffiliateRegisterReward = "affiliate_register_reward"
	AffiliateRegisterRewardDefault    = 1.0
	AffiliateRegisterRewardMax        = 100.0
)

// 邀请注册 IP 关联风控：防止同一 IP 下多账号共用一个邀请人刷注册奖励。
//   - off    : 关闭校验
//   - block  : 命中即拦截（不绑定邀请人、不发注册奖励）
//   - review : 命中即拦截并记录一条待人工审核事件，管理员可批准补发或拒绝
const (
	SettingKeyAffiliateIPGuardMode        = "affiliate_ip_guard_mode"
	SettingKeyAffiliateIPGuardMaxAccounts = "affiliate_ip_guard_max_accounts"

	AffiliateIPGuardModeOff    = "off"
	AffiliateIPGuardModeBlock  = "block"
	AffiliateIPGuardModeReview = "review"

	AffiliateIPGuardModeDefault        = AffiliateIPGuardModeBlock
	AffiliateIPGuardMaxAccountsDefault = 2   // 同一 IP 允许 2 个账号绑定到同一邀请人，第 3 个起触发风控
	AffiliateIPGuardMaxAccountsMax     = 100 // 上限，避免误设为极大值而失效

	// AffiliateGuardReasonIPShare 关联校验命中的原因（同 IP 多账号共用一个邀请人）。
	AffiliateGuardReasonIPShare = "ip_share"

	// 审核事件状态
	AffiliateGuardEventStatusPending  = "pending"
	AffiliateGuardEventStatusApproved = "approved"
	AffiliateGuardEventStatusRejected = "rejected"
)

// 邀请注册风险标记（users.risk_level / risk_reasons）。
//
// 与上面的 IP 关联风控不同：这里按「人工复核」口径处理，
//   - suspect  : 禁建 Key + 网关调用被拦，等管理员复核放行；
//   - abnormal : 打标时同步 status=disabled，且禁止直接改回 active。
//
// 具体判定见 user_risk_access.go 的 RiskAccessBlocked；放行走 AdminReviewUserRisk。
//   - 空串      : 无风险
//   - suspect   : 存疑（命中弱特征，可能是真实推广者）
//   - abnormal  : 异常（命中强特征，几乎确定是批量注册/链条农场）
//
// 标记只升不降：扫描不会清除历史标记，避免证据被后续扫描抹掉。
const (
	AffiliateRiskLevelNone     = ""
	AffiliateRiskLevelSuspect  = "suspect"
	AffiliateRiskLevelAbnormal = "abnormal"

	// AffiliateRiskLevelIPSuspect IP 一致性风控的「IP 可疑」轻标记。
	// 与 suspect 的区别：suspect 是邀请注册风险待复核，会禁建 Key + 网关 403；
	// ip_suspect 只在管理端用户列表展示，不参与 RiskAccessBlocked()，账号照常可用。
	// 处罚由「余额降到 floor + 调账备注 + 通知邮件」承担，避免误伤真实用户。
	AffiliateRiskLevelIPSuspect = "ip_suspect"

	// 规则 1：邀请爆发——邀请人 24h 内邀请数量超阈值。
	AffiliateRiskReasonInviteBurst24h = "invite_burst_24h"
	// 规则 2：邀请链深度——上溯（我上面有几级）或下溯（我下面有几级）超阈值。
	AffiliateRiskReasonChainDepth = "chain_depth"
	// 规则 3：一次性邮箱域名——注册邮箱命中已知临时/一次性邮箱服务。
	AffiliateRiskReasonDisposableEmail = "disposable_email"
	// 规则 5：邮箱点号别名填充——Gmail 忽略点号，一个邮箱可派生无限地址。
	AffiliateRiskReasonEmailAliasStuffing = "email_alias_stuffing"
	// 规则 10：链路传染——链上（向上或向下 1 跳内）存在已判异常的账号。
	AffiliateRiskReasonChainContagion = "chain_contagion"
	// 注册网关闭：邮箱域 MX 指向已知一次性邮箱服务集群（守株待兔，针对 temp-mail 类服务商）。
	AffiliateRiskReasonTempMailMXCluster = "temp_mail_mx_cluster"
	// 注册关联：同一注册 IP 在 24 小时内关联账号数超阈值（软性存疑，冻结建 Key/网关）。
	AffiliateRiskReasonRegistrationIPCorrelation       = "registration_ip_correlation"
	AffiliateRiskReasonRegistrationPrefix24Correlation = "registration_prefix24_correlation"
	RegistrationRiskFirstUseReason                     = "registration_risk_first_use"

	// AffiliateRiskReasonFirstUsePrefix 首用时邀请人风险原因前缀。
	//
	// 首用时命中的原因（invite_burst_24h / chain_depth / ...）与「被邀请人风险扫描」
	// 的原因码同名，但评估对象是邀请人、语义上不属于邀请注册风险扫描。为区分二者，
	// 邀请人首用打标一律加该前缀（如 first_use:chain_depth）：
	//   - 邀请人后续被邀请爆发等规则重新命中 => 无前缀原因，判定为新证据并发邮件；
	//   - 只有首用证据时（下划线链接格式等长期特征每次都命中）=> 不上色不发信，
	//     避免「每 30 天首用门控过后又发一封同样的邮件」变成骚扰。
	AffiliateRiskReasonFirstUsePrefix = "first_use:"

	// 规则阈值。
	// 规则 1：24h 邀请数分层（按账号年龄）。新号与老号同尺度。
	AffiliateRiskNewAccountDays         = 7 // 账号年龄 ≤ 该天数视为新号。
	AffiliateRiskInviteBurstNewSuspect  = 5 // 新号：24h 邀请数 > 该值 → 存疑。
	AffiliateRiskInviteBurstNewAbnormal = 6 // 新号：24h 邀请数 > 该值 → 异常。
	AffiliateRiskInviteBurstOldSuspect  = 5 // 老号：24h 邀请数 > 该值 → 存疑。
	AffiliateRiskInviteBurstOldAbnormal = 6 // 老号：24h 邀请数 > 该值 → 异常。
	// 规则 2：链深阈值（1 = 直接邀请人/直接下级）。按全链路深度判定，不带时间窗。
	// 2026-11-22 收紧：≥3 suspect / ≥4 abnormal；2026-11-26 用户拍板放宽为
	// 「链深大于 3 才打标」：depth=3 不再命中，≥4 suspect / ≥5 abnormal。
	AffiliateRiskChainDepthSuspect  = 4
	AffiliateRiskChainDepthAbnormal = 5
	// 规则 2 的递归上限，防止异常数据（环）导致查询失控。
	AffiliateRiskChainDepthMaxScan = 20
	// 规则 10：链路传染的扫描半径（向上/向下各几跳）——收窄到 1 跳。
	AffiliateRiskContagionRadius = 1
	// 规则 5：点号别名填充阈值——分隔段数、含 1 字符短段、本地部分最小总长。
	AffiliateRiskAliasStuffingMinDots   = 3
	AffiliateRiskAliasStuffingMinLength = 16

	// 首用时邀请人风险规则（用户拍板 2026-11-23）：
	// 被邀请人注册时不再即时评估，改为首次调用 API 时评估「邀请人」；命中处置统一为
	// suspect + 异步扣到 floor + 邮件（不自动停用），且不牵连被邀请人。
	AffiliateRiskReasonInviterTotalInvites = "inviter_total_invites"
	AffiliateRiskReasonEmailLocalPartLong  = "email_local_part_long"
	// 邀请人累计邀请数 > 该值即命中（与时间窗无关，取 user_affiliates.aff_count）。
	AffiliateRiskInviterTotalInvitesSuspect = 10
	// 邀请人上溯/下溯链深 ≥ 该值即命中。
	AffiliateRiskInviterFirstUseChainDepth = 4
	// 邀请人邮箱本地部分（@ 前）长度 > 该值即命中。
	AffiliateRiskInviterEmailLocalPartMax = 25
	// 同注册 IP 24 小时关联账号数达到该值 → suspect 打标 + 自动扣费 + 邮件。
	// 演化：3→4→2→3；2026-11-20 处置从「仅打标」升级为「打标+扣费+邮件」（用户拍板）。
	AffiliateRiskRegistrationIPCorrelationThreshold = 3

	// 规则 11：多维关联团伙——共享注册 IP / 共享最后使用 IP 建图，连通分量达阈值即重罚。
	// 用于抓「单维度都不够阈值、但组合明显是同一伙」的新号团伙（见功能台账 §7）。
	AffiliateRiskReasonLinkedClusterAbuse = "linked_cluster_abuse"
	// 团伙最小连通分量：≥3 个新号互相连通即判团伙（用户拍板取严格档）。
	AffiliateRiskLinkedClusterMinSize = 3
	// 建图时间窗：只看该窗口内注册的新号，避免跨月老关联被串成一伙。
	AffiliateRiskLinkedClusterWindow = 24 * time.Hour
	// 团伙成员年龄上限：注册超过该天数的账号不参与建图。复用新号定义 7 天。
	AffiliateRiskLinkedClusterMaxAccountDays = 7

	// 存量扫描每批处理的用户数，避免一次性写满事务。
	AffiliateRiskScanBatchSize = 500

	// AffiliateRiskEmailNotifyIntervalHours 邀请风险提示邮件的去重窗口（小时）。
	// 周期扫描（团伙 / 共享 IP）在窗口内对同一账号只发一封，避免多路扫描叠加轰炸。
	AffiliateRiskEmailNotifyIntervalHours = 24

	// AffiliateRiskEmailTimeout 单批邀请风险提示邮件的整体发送超时。
	// 异步任务脱离请求 ctx，必须有兜底超时，否则 SMTP 卡死会永久泄漏 goroutine。
	AffiliateRiskEmailTimeout = 2 * time.Minute
)

// 已知一次性/临时邮箱域名（点号分隔的后缀匹配，可继续追加）。
// 命中即判 abnormal：正常用户不会用阅后即焚邮箱长期使用本服务。
var AffiliateRiskDisposableEmailDomains = []string{
	"mailto.plus",
	"fexbox.org",
	"fextemp.com",
	"rover.info",
	"any.pink",
	"merepost.com",
	"fexpost.com",
	"high.edu.pl",
	"mailinator.com",
	"guerrillamail.com",
	"10minutemail.com",
	"temp-mail.org",
	"yopmail.com",
	"trashmail.com",
	"sharklasers.com",
	"getnada.com",
	"dropmail.me",
}

// 忽略点号的邮箱服务商：本地部分的 "." 会被服务端丢弃，
// 同一邮箱可通过插入点号派生出无数个"不同"地址（小号刷邀请的典型手法）。
var AffiliateRiskDotAliasingDomains = []string{
	"gmail.com",
	"googlemail.com",
}

// AffiliateRiskTempMailMXClusters 是已知一次性邮箱服务的 MX 集群后缀列表（可继续扩充）。
// 注册时解析邮箱域的 MX 记录，只要任一 MX 主机域（或其父域）以本列表中的后缀结尾，
// 即判定为一次性邮箱集群并拒绝注册。相较于域名黑名单，MX 集群命中可"守株待兔"地
// 覆盖某服务商名下所有域名，对其是降维打击。
var AffiliateRiskTempMailMXClusters = []string{
	"temp-mail-pro.com",
	"erinn.biz",
}

// SettingKeyDisableFailedAccountOnFailover 出错后是否在 failover 时禁用失败账号（默认 false）。
// 置 true 后，账号触发可重试错误时会在 failover 阶段被自动禁用，避免反复失败。
const SettingKeyDisableFailedAccountOnFailover = "disable_failed_account_on_failover"
