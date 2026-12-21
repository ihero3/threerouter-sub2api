package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/authidentity"
	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/locallimit"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials    = infraerrors.Unauthorized("INVALID_CREDENTIALS", "invalid email or password")
	ErrUserNotActive         = infraerrors.Forbidden("USER_NOT_ACTIVE", "user is not active")
	ErrEmailExists           = infraerrors.Conflict("EMAIL_EXISTS", "email already exists")
	ErrEmailReserved         = infraerrors.BadRequest("EMAIL_RESERVED", "email is reserved")
	ErrInvalidToken          = infraerrors.Unauthorized("INVALID_TOKEN", "invalid token")
	ErrTokenExpired          = infraerrors.Unauthorized("TOKEN_EXPIRED", "token has expired")
	ErrAccessTokenExpired    = infraerrors.Unauthorized("ACCESS_TOKEN_EXPIRED", "access token has expired")
	ErrTokenTooLarge         = infraerrors.BadRequest("TOKEN_TOO_LARGE", "token too large")
	ErrTokenRevoked          = infraerrors.Unauthorized("TOKEN_REVOKED", "token has been revoked")
	ErrRefreshTokenInvalid   = infraerrors.Unauthorized("REFRESH_TOKEN_INVALID", "invalid refresh token")
	ErrRefreshTokenExpired   = infraerrors.Unauthorized("REFRESH_TOKEN_EXPIRED", "refresh token has expired")
	ErrRefreshTokenReused    = infraerrors.Unauthorized("REFRESH_TOKEN_REUSED", "refresh token has been reused")
	ErrEmailVerifyRequired   = infraerrors.BadRequest("EMAIL_VERIFY_REQUIRED", "email verification is required")
	ErrEmailSuffixNotAllowed = infraerrors.BadRequest("EMAIL_SUFFIX_NOT_ALLOWED", "email suffix is not allowed")
	// ErrEmailDomainBlacklisted 邮箱域名命中注册黑名单：直接拒绝，且不发验证码。
	ErrEmailDomainBlacklisted = infraerrors.BadRequest(
		"EMAIL_DOMAIN_BLACKLISTED",
		"该邮箱域名已被禁止注册，请更换其他邮箱",
	)
	ErrEmailDomainRegistrationLimit = infraerrors.BadRequest(
		"EMAIL_DOMAIN_REGISTRATION_LIMIT",
		"this email domain has reached its registration limit; use a mainstream email or contact support to add the enterprise domain",
	)
	ErrRegistrationIPLimit = infraerrors.BadRequest(
		"REGISTRATION_IP_LIMIT",
		"too many accounts have been registered from this IP address recently; try again later",
	)
	// ErrRegistrationIPMonthlyLimit 同一 IP 3 天滚动窗口内注册账号数超过上限。
	ErrRegistrationIPMonthlyLimit = infraerrors.BadRequest(
		"REGISTRATION_IP_MONTHLY_LIMIT",
		"too many accounts have been registered from this IP address in the last 3 days",
	)
	// ErrRegistrationIPHourlyLimit 同一 IP 1 小时内注册账号数超过上限。
	ErrRegistrationIPHourlyLimit = infraerrors.TooManyRequests(
		"REGISTRATION_IP_HOURLY_LIMIT",
		"同一 IP 注册过于频繁，请稍后再试",
	)
	// ErrRegistrationIPPrefixLimit 同一 /24 网段 24 小时注册账号数超过上限。
	ErrRegistrationIPPrefixLimit = infraerrors.BadRequest(
		"REGISTRATION_IP_PREFIX_LIMIT",
		"too many accounts have been registered from this network; contact support if this is a shared office IP",
	)
	ErrRegDisabled             = infraerrors.Forbidden("REGISTRATION_DISABLED", "registration is currently disabled")
	ErrServiceUnavailable      = infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "service temporarily unavailable")
	ErrInvitationCodeRequired  = infraerrors.BadRequest("INVITATION_CODE_REQUIRED", "invitation code is required")
	ErrInvitationCodeInvalid   = infraerrors.BadRequest("INVITATION_CODE_INVALID", "invalid or used invitation code")
	ErrOAuthInvitationRequired = infraerrors.Forbidden("OAUTH_INVITATION_REQUIRED", "invitation code required to complete oauth registration")
	ErrCaptchaProviderConflict = infraerrors.ServiceUnavailable("CAPTCHA_PROVIDER_CONFLICT", "multiple captcha providers are enabled")
)

// BuildEmailDomainRegistrationLimitError 构造带每域配额 N 与统计窗口的客户端错误。
// reason 恒为 EMAIL_DOMAIN_REGISTRATION_LIMIT，与 ErrEmailDomainRegistrationLimit 一致，
// 因此 errors.Is 判定不受影响。
// 文案必须纯英文（客户端可见），daily 窗口额外提示用户明天可再试。
func BuildEmailDomainRegistrationLimitError(limit int, window string) error {
	if limit < RegistrationEmailDomainQuotaLimitMin {
		limit = RegistrationEmailDomainQuotaLimitDefault
	}
	message := fmt.Sprintf(
		"this email domain has reached its registration limit of %d account(s); use a mainstream email or contact support to add the enterprise domain",
		limit,
	)
	if window == RegistrationEmailDomainQuotaWindowDaily {
		message = fmt.Sprintf(
			"this email domain has exceeded today's registration limit of %d account(s); try again tomorrow, or use a mainstream email, or contact support to add the enterprise domain",
			limit,
		)
	}
	return infraerrors.BadRequest("EMAIL_DOMAIN_REGISTRATION_LIMIT", message)
}

// BuildRegistrationIPLimitError 构造同一 IP 在 6 小时滚动窗口内注册数超限的客户端错误。
// reason 恒为 REGISTRATION_IP_LIMIT，与 ErrRegistrationIPLimit 一致，errors.Is 判定不受影响。
// 文案必须纯英文（客户端可见）。
func BuildRegistrationIPLimitError(limit int) error {
	if limit < RegistrationIPQuotaLimitMin {
		limit = RegistrationIPQuotaLimitDefault
	}
	return infraerrors.BadRequest(
		"REGISTRATION_IP_LIMIT",
		fmt.Sprintf("this IP address has reached its registration limit of %d account(s) recently; try again later", limit),
	)
}

// BuildRegistrationIPMonthlyLimitError 构造同一 IP 在 3 天滚动窗口内注册数超限的客户端错误。
// reason 恒为 REGISTRATION_IP_MONTHLY_LIMIT；文案必须纯英文（客户端可见）。
func BuildRegistrationIPMonthlyLimitError(limit int) error {
	if limit < RegistrationIPQuotaMonthlyLimitMin {
		limit = RegistrationIPQuotaMonthlyLimitDefault
	}
	return infraerrors.BadRequest(
		"REGISTRATION_IP_MONTHLY_LIMIT",
		fmt.Sprintf("this IP address has reached its registration limit of %d account(s) within the last 3 days", limit),
	)
}

// logRegistrationIPQuotaRejected 记录一次因注册 IP 每日配额被拒绝的尝试。
// msg 固定，便于按天统计被拒次数：journalctl -u sub2api --since today | grep -c registration.ip_quota_rejected
func logRegistrationIPQuotaRejected(registerIP string, count, limit int, stage string, since time.Time) {
	attrs := []any{
		slog.String("component", "service.auth"),
		slog.String("stage", stage),
		slog.String("register_ip", strings.TrimSpace(registerIP)),
		slog.Int("limit", limit),
		slog.String("window_start", since.Format(time.RFC3339)),
	}
	if count >= 0 {
		attrs = append(attrs, slog.Int("count", count))
	}
	slog.Warn("registration.ip_quota_rejected", attrs...)
}

// logRegistrationEmailDomainQuotaRejected 记录一次因域名配额被拒绝的注册尝试。
func logRegistrationEmailDomainQuotaRejected(domain string, count, limit int, window, stage, registerIP string, since *time.Time) {
	attrs := []any{
		slog.String("component", "service.auth"),
		slog.String("stage", stage),
		slog.String("email_domain", domain),
		slog.Int("limit", limit),
		slog.String("window", window),
	}
	if count >= 0 {
		attrs = append(attrs, slog.Int("count", count))
	}
	if since != nil {
		attrs = append(attrs, slog.String("window_start", since.Format(time.RFC3339)))
	}
	if ip := strings.TrimSpace(registerIP); ip != "" {
		attrs = append(attrs, slog.String("register_ip", ip))
	}
	slog.Warn("registration.email_domain_quota_rejected", attrs...)
}

// maxTokenLength 限制 token 大小，避免超长 header 触发解析时的异常内存分配。
const maxTokenLength = 8192

// refreshTokenPrefix is the prefix for refresh tokens to distinguish them from access tokens.
const refreshTokenPrefix = "rt_"

// JWTClaims JWT载荷数据
type JWTClaims struct {
	UserID       int64  `json:"user_id"`
	Email        string `json:"email"`
	Role         string `json:"role"`
	TokenVersion int64  `json:"token_version"` // Used to invalidate tokens on password change
	// SessionID 会话 ID（与 refresh token family 对应），用于单会话撤销与 step-up 授权绑定。
	SessionID string `json:"sid,omitempty"`
	// BindingHash 会话指纹哈希（IP+UA），会话绑定开启时校验；空值表示旧 token（平滑升级）。
	BindingHash string `json:"bnd,omitempty"`
	jwt.RegisteredClaims
}

// AuthService 认证服务
type AuthService struct {
	entClient                 *dbent.Client
	userRepo                  UserRepository
	redeemRepo                RedeemCodeRepository
	refreshTokenCache         RefreshTokenCache
	cfg                       *config.Config
	settingService            *SettingService
	emailService              *EmailService
	turnstileService          *TurnstileService
	tencentCaptchaService     *TencentCaptchaService
	aliyunCaptchaService      *AliyunCaptchaService
	emailQueueService         *EmailQueueService
	promoService              *PromoService
	affiliateService          *AffiliateService
	defaultSubAssigner        DefaultSubscriptionAssigner
	userPlatformQuotaRepo     UserPlatformQuotaRepository
	geoIPService              *GeoIPService
	mcpGrantRevoker           MCPGrantRevoker
	ipConsistency             *IPConsistencyService
	ipReputation              *IPReputationService
	registrationCaptchaProof  *RegistrationCaptchaProofService
	deviceSignalEntropy       *deviceSignalEntropyTracker
	deviceSignalEntropyOnce   sync.Once
	deviceFingerprintFallback *locallimit.Limiter
	deviceFingerprintOnce     sync.Once
	asnRisk                   *ASNRiskService // 可选：注册风险快照 ASN 维度，缺失时 fail-open 留空
}

type CaptchaProof struct {
	// TurnstileToken 承载 Cloudflare Turnstile token；阿里云验证码复用该字段承载 captchaVerifyParam
	TurnstileToken string
	TencentTicket  string
	TencentRandstr string
}

// MCPGrantRevoker revokes MCP authorizations, which outlive browser sessions.
type MCPGrantRevoker interface {
	RevokeAllGrants(ctx context.Context, userID int64) error
}

type DefaultSubscriptionAssigner interface {
	AssignOrExtendSubscription(ctx context.Context, input *AssignSubscriptionInput) (*UserSubscription, bool, error)
}

type signupGrantPlan struct {
	Balance        float64
	Concurrency    int
	Subscriptions  []DefaultSubscriptionSetting
	PlatformQuotas map[string]*DefaultPlatformQuotaSetting
}

// NewAuthService 创建认证服务实例
func NewAuthService(
	entClient *dbent.Client,
	userRepo UserRepository,
	redeemRepo RedeemCodeRepository,
	refreshTokenCache RefreshTokenCache,
	cfg *config.Config,
	settingService *SettingService,
	emailService *EmailService,
	turnstileService *TurnstileService,
	emailQueueService *EmailQueueService,
	promoService *PromoService,
	defaultSubAssigner DefaultSubscriptionAssigner,
	affiliateService *AffiliateService,
	userPlatformQuotaRepo UserPlatformQuotaRepository,
) *AuthService {
	return &AuthService{
		entClient:             entClient,
		userRepo:              userRepo,
		redeemRepo:            redeemRepo,
		refreshTokenCache:     refreshTokenCache,
		cfg:                   cfg,
		settingService:        settingService,
		emailService:          emailService,
		turnstileService:      turnstileService,
		emailQueueService:     emailQueueService,
		promoService:          promoService,
		affiliateService:      affiliateService,
		defaultSubAssigner:    defaultSubAssigner,
		userPlatformQuotaRepo: userPlatformQuotaRepo,
	}
}

func (s *AuthService) EntClient() *dbent.Client {
	if s == nil {
		return nil
	}
	return s.entClient
}

func (s *AuthService) SetTencentCaptchaService(tencentCaptchaService *TencentCaptchaService) {
	s.tencentCaptchaService = tencentCaptchaService
}

func (s *AuthService) SetAliyunCaptchaService(aliyunCaptchaService *AliyunCaptchaService) {
	s.aliyunCaptchaService = aliyunCaptchaService
}

// SetGeoIPService 注入 GeoIP 服务，用于注册时解析注册 IP 的国家 ISO 代码。
// 通过 setter 注入（而非构造器参数），保持 NewAuthService 与既有测试的兼容性。
func (s *AuthService) SetGeoIPService(geoIPService *GeoIPService) {
	s.geoIPService = geoIPService
}

// resolveRegisterCountry 解析注册 IP 的国家 ISO 代码。
// fail-open：GeoIP 未注入/未启用/解析失败时返回空串，不阻断注册。
func (s *AuthService) resolveRegisterCountry(registerIP string) string {
	registerIP = strings.TrimSpace(registerIP)
	if s == nil || s.geoIPService == nil || registerIP == "" {
		return ""
	}
	code, err := s.geoIPService.Lookup(registerIP)
	if err != nil {
		return ""
	}
	return code
}

func (s *AuthService) SetMCPGrantRevoker(revoker MCPGrantRevoker) {
	s.mcpGrantRevoker = revoker
}

// SetIPConsistencyService 注入 IP 一致性风控服务。
// 通过 setter 注入（而非构造器参数），保持 NewAuthService 与既有测试的兼容性。
func (s *AuthService) SetIPConsistencyService(ipConsistency *IPConsistencyService) {
	s.ipConsistency = ipConsistency
}

// CheckRegistrationIPConsistency 供 OAuth 等非邮箱码注册路径复用注册 IP 一致性预检。
func (s *AuthService) CheckRegistrationIPConsistency(ctx context.Context, email, clientIP string) error {
	if s == nil || s.ipConsistency == nil {
		return nil
	}
	return s.ipConsistency.CheckRegistration(ctx, email, clientIP)
}

// SetIPReputationService 注入垃圾 IP 库服务。
// 用 setter 注入而非构造参数，保持 NewAuthService 与既有测试桩兼容。
func (s *AuthService) SetIPReputationService(ipReputation *IPReputationService) {
	s.ipReputation = ipReputation
}

// SetRegistrationCaptchaProofService 注入发码阶段人机验证凭据服务。
func (s *AuthService) SetRegistrationCaptchaProofService(proof *RegistrationCaptchaProofService) {
	s.registrationCaptchaProof = proof
}

// SetASNRiskService 注入注册风险快照的 ASN 查询能力（可选，fail-open）。
func (s *AuthService) SetASNRiskService(asnRisk *ASNRiskService) {
	if s != nil {
		s.asnRisk = asnRisk
	}
}

// Register 用户注册，返回token和用户
func (s *AuthService) Register(ctx context.Context, email, password, registerIP string) (string, *User, error) {
	return s.RegisterWithVerification(ctx, email, password, "", "", "", "", registerIP)
}

// RegisterWithVerification 用户注册（支持邮件验证、优惠码、邀请码和邀请返利码），返回token和用户。
// registerIP 为注册请求的客户端 IP（可空），仅在非空时与 GeoIP 国家代码一并落库。
func (s *AuthService) RegisterWithVerification(ctx context.Context, email, password, verifyCode, promoCode, invitationCode, affiliateCode, registerIP string) (string, *User, error) {
	// 检查是否开放注册（默认关闭：settingService 未配置时不允许注册）
	if s.settingService == nil || !s.settingService.IsRegistrationEnabled(ctx) {
		return "", nil, ErrRegDisabled
	}

	// IP 一致性风控：同一邮箱在滚动窗口内从不同 IP 反复注册 → 拒绝。
	if s.ipConsistency != nil {
		clientIP := strings.TrimSpace(registerIP)
		if clientIP == "" {
			clientIP = clientIPFromContext(ctx)
		}
		if err := s.ipConsistency.CheckRegistration(ctx, email, clientIP); err != nil {
			return "", nil, err
		}
	}

	// 防止用户注册 LinuxDo OAuth 合成邮箱，避免第三方登录与本地账号发生碰撞。
	if isReservedEmail(email) {
		return "", nil, ErrEmailReserved
	}
	// 检查是否需要邀请码
	var invitationRedeemCode *RedeemCode
	if s.settingService != nil && s.settingService.IsInvitationCodeEnabled(ctx) {
		if invitationCode == "" {
			return "", nil, ErrInvitationCodeRequired
		}
		// 验证邀请码
		redeemCode, err := s.redeemRepo.GetByCode(ctx, invitationCode)
		if err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Invalid invitation code: %s, error: %v", invitationCode, err)
			return "", nil, ErrInvitationCodeInvalid
		}
		// 检查类型和状态
		if redeemCode.Type != RedeemTypeInvitation || !redeemCode.CanUse() {
			logger.LegacyPrintf("service.auth", "[Auth] Invitation code invalid: type=%s, status=%s", redeemCode.Type, redeemCode.Status)
			return "", nil, ErrInvitationCodeInvalid
		}
		invitationRedeemCode = redeemCode
	}

	// 检查是否需要邮件验证
	if s.settingService != nil && s.settingService.IsEmailVerifyEnabled(ctx) {
		// 如果邮件验证已开启但邮件服务未配置，拒绝注册
		// 这是一个配置错误，不应该允许绕过验证
		if s.emailService == nil {
			logger.LegacyPrintf("service.auth", "%s", "[Auth] Email verification enabled but email service not configured, rejecting registration")
			return "", nil, ErrServiceUnavailable
		}
		if verifyCode == "" {
			return "", nil, ErrEmailVerifyRequired
		}
		// 验证邮箱验证码（ErrInvalidVerifyCode 等 sentinel 已是 *ApplicationError，直接返回避免 fmt.Errorf 包装干扰 errors.As 识别）
		if err := s.emailService.VerifyCode(ctx, email, verifyCode); err != nil {
			return "", nil, err
		}
	}

	// 检查邮箱是否已存在（含 +别名 / Gmail 点号变体归一化，防止单个收件箱批量派生注册）
	existsEmail, err := s.existsByEmailOrAlias(ctx, email)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Database error checking email exists: %v", err)
		return "", nil, ErrServiceUnavailable
	}
	if existsEmail {
		return "", nil, ErrEmailExists
	}
	// 邮箱风险校验：命中高危规则直接拒绝注册（不发验证码、不入库）。
	if err := ValidateRegistrationEmailRisk(email); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected high-risk registration email: %s", email)
		return "", nil, s.noteRegistrationReject(ctx, registerIP, "email_risk", err)
	}
	// 一次性邮箱 MX 集群拦截：命中已知 temp-mail 服务集群直接拒绝注册（不入库），
	// 同时把这个域写进邮箱域库——MX 是确定性信号，下次同域直接命中，不必再解析 DNS。
	if hit, dnsErr := lookupTempMailMXCluster(ctx, email); dnsErr == nil && hit {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected temp-mail MX cluster registration email: %s", email)
		if s.ipReputation != nil {
			s.ipReputation.RecordTempMailDomain(ctx, email)
		}
		return "", nil, s.noteRegistrationReject(ctx, registerIP, "temp_mail", ErrTempMailMXRejected)
	}
	// 域名黑名单：命中直接拒绝，不发验证码。
	if err := s.validateRegistrationEmailBlacklist(ctx, email); err != nil {
		return "", nil, s.noteRegistrationReject(ctx, registerIP, "email_domain_blacklist", err)
	}
	// 垃圾邮箱域库：禁用/判风险账号用过的域直接拒绝。
	// 与 IP 库互补——代理池换得掉 IP，但换域名要真金白银买新域。
	if s.ipReputation != nil {
		if err := s.ipReputation.CheckRegistrationEmailDomain(ctx, email); err != nil {
			return "", nil, s.noteRegistrationReject(ctx, registerIP, "email_domain_blocked", err)
		}
	}
	if err := s.validateRegistrationEmailQuota(ctx, email, registerIP); err != nil {
		return "", nil, s.noteRegistrationReject(ctx, registerIP, "email_domain_quota", err)
	}
	if err := s.validateRegistrationIPQuota(ctx, registerIP); err != nil {
		return "", nil, s.noteRegistrationReject(ctx, registerIP, "ip_quota", err)
	}
	if err := s.enforceRegistrationIPPrefix24(ctx, registerIP); err != nil {
		return "", nil, s.noteRegistrationReject(ctx, registerIP, "ip_prefix24_quota", err)
	}
	// 垃圾 IP 库：禁用/判风险账号用过的 IP 直接拒绝注册。
	// 放在配额校验之后：配额是「这个网络注册太多」的限流，黑名单是「这个网络属于垃圾用户」
	// 的定性判定，两者都拒绝但语义不同；先做便宜的计数，再做一次主键精确查。
	if s.ipReputation != nil {
		if err := s.ipReputation.CheckRegistrationIP(ctx, registerIP); err != nil {
			return "", nil, s.noteRegistrationReject(ctx, registerIP, "ip_blocked", err)
		}
	}

	// 密码哈希
	hashedPassword, err := s.HashPassword(password)
	if err != nil {
		return "", nil, fmt.Errorf("hash password: %w", err)
	}

	grantPlan := s.resolveSignupGrantPlan(ctx, "email")

	// 新用户默认 RPM（0 = 不限制）。注册时写入，后续作为用户级兜底。
	var defaultRPMLimit int
	if s.settingService != nil {
		defaultRPMLimit = s.settingService.GetDefaultUserRPMLimit(ctx)
	}

	// 创建用户
	user := &User{
		Email:           email,
		PasswordHash:    hashedPassword,
		Role:            RoleUser,
		Balance:         grantPlan.Balance,
		Concurrency:     grantPlan.Concurrency,
		RPMLimit:        defaultRPMLimit,
		Status:          StatusActive,
		RegisterIP:      strings.TrimSpace(registerIP),
		RegisterCountry: s.resolveRegisterCountry(registerIP),
	}

	if err := s.createUserAndClaimInvitation(ctx, user, invitationRedeemCode); err != nil {
		// 优先检查邮箱冲突错误（竞态条件下可能发生）
		switch {
		case errors.Is(err, ErrEmailExists):
			return "", nil, ErrEmailExists
		case errors.Is(err, ErrEmailDomainRegistrationLimit):
			return "", nil, err
		case errors.Is(err, ErrRegistrationIPLimit):
			return "", nil, err
		case errors.Is(err, ErrInvitationCodeInvalid):
			return "", nil, ErrInvitationCodeInvalid
		default:
			logger.LegacyPrintf("service.auth", "[Auth] Database error creating user: %v", err)
			return "", nil, ErrServiceUnavailable
		}
	}
	// 记录设备指纹流水：只在建号成功后写入，供后续注册按同设备 24 小时窗口计数。
	// 指纹由 handler 注入 ctx，不改变本函数签名及其调用点。
	s.RecordRegistrationDeviceFingerprint(ctx, user.ID, registerIP)
	// 注册风险快照：固化 IP 段 / ASN / 设备摘要 / 验证码引用，供首用强校验与团伙扫描复用。
	s.recordRegistrationRiskSnapshot(ctx, user.ID, email, registerIP)
	// /24 命中上限时把窗口内账号一并处置，避免代理池换 IP 后逃过单 IP 回溯。
	s.markRegistrationPrefix24Cluster(ctx, user.ID, registerIP)
	// 同注册 IP 24h 关联账号数超阈值 → 统一内核处置（suspect + 扣费 + 邮件）。
	// 回溯补打标（用户拍板 2026-11-21）：阈值命中时把窗口内同注册 IP 的全部账号一并处理。
	// 2026-12-04 起处置收敛到 IPConsistencyService.MarkIPClusterAbuse（B4/B5 统一内核），
	// 与周期扫描共用同一幂等键，消除重复扣费。
	// 2026-12-14 起分批：新号必须同步处置（窗口期内不能被「还没轮到」绕过冻结闸门），
	// 存量账号的回溯补打标全部转后台，不再拖慢本次注册请求。
	if s.ipConsistency != nil && registerIP != "" {
		if ipRepo, ok := s.userRepo.(RegistrationIPQuotaRepository); ok {
			if cnt, ipErr := ipRepo.CountUsersByRegisterIP(ctx, registerIP, time.Now().Add(-24*time.Hour)); ipErr == nil && cnt >= AffiliateRiskRegistrationIPCorrelationThreshold {
				var ids []int64
				if lister, ok := s.userRepo.(RegistrationIPLister); ok {
					var listErr error
					ids, listErr = lister.ListUserIDsByRegisterIP(ctx, registerIP, time.Now().Add(-24*time.Hour))
					if listErr != nil {
						logger.LegacyPrintf("service.auth", "[Auth] Failed to list users by register IP %s: %v", registerIP, listErr)
					}
				}
				s.ipConsistency.MarkIPClusterAbuse(ctx, []int64{user.ID}, AffiliateRiskReasonRegistrationIPCorrelation)
				others := make([]int64, 0, len(ids))
				for _, id := range ids {
					if id != user.ID {
						others = append(others, id)
					}
				}
				if len(others) > 0 {
					s.ipConsistency.MarkIPClusterAbuseAsync(ctx, others, AffiliateRiskReasonRegistrationIPCorrelation)
				}
			}
		}
	}
	// IP 一致性风控：把注册 IP 作为账号的首个已知 IP 写入窗口，
	// 后续登录 / 控制台 / API 调用从其它 IP 发起时会触发禁用。
	if s.ipConsistency != nil {
		clientIP := strings.TrimSpace(registerIP)
		if clientIP == "" {
			clientIP = clientIPFromContext(ctx)
		}
		s.ipConsistency.RecordUserIP(ctx, user.ID, clientIP)
	}
	s.postAuthUserBootstrap(ctx, user, "email", true)
	s.assignSubscriptions(ctx, user.ID, grantPlan.Subscriptions, "auto assigned by signup defaults")
	// snapshot user × platform quota（fail-open）
	_ = s.snapshotPlatformQuotaDefaults(ctx, user.ID, &grantPlan)
	if s.affiliateService != nil {
		if _, err := s.affiliateService.EnsureUserAffiliate(ctx, user.ID); err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to initialize affiliate profile for user %d: %v", user.ID, err)
		}
		if code := strings.TrimSpace(affiliateCode); code != "" {
			if err := s.affiliateService.BindInviterByCode(ctx, user.ID, code, registerIP); err != nil {
				// 邀请返利码绑定失败不影响注册，只记录日志
				logger.LegacyPrintf("service.auth", "[Auth] Failed to bind affiliate inviter for user %d: %v", user.ID, err)
			}
		}
	}

	// 邀请码占用已由 createUserAndClaimInvitation 在“用户创建 + 邀请码占用”的
	// 同一个数据库事务内原子完成（一次性约束，见函数注释），此处不再单独标记。
	// 应用优惠码（如果提供且功能已启用）
	if promoCode != "" && s.promoService != nil && s.settingService != nil && s.settingService.IsPromoCodeEnabled(ctx) {
		if err := s.promoService.ApplyPromoCode(ctx, user.ID, promoCode); err != nil {
			// 优惠码应用失败不影响注册，只记录日志
			logger.LegacyPrintf("service.auth", "[Auth] Failed to apply promo code for user %d: %v", user.ID, err)
		} else {
			// 重新获取用户信息以获取更新后的余额
			if updatedUser, err := s.userRepo.GetByID(ctx, user.ID); err == nil {
				user = updatedUser
			}
		}
	}

	// 生成token
	token, err := s.GenerateToken(ctx, user)
	if err != nil {
		return "", nil, fmt.Errorf("generate token: %w", err)
	}

	return token, user, nil
}

// SendVerifyCodeResult 发送验证码返回结果
type SendVerifyCodeResult struct {
	Countdown  int    `json:"countdown"`                     // 倒计时秒数
	ProofToken string `json:"captcha_proof_token,omitempty"` // 发码阶段人机验证成功后签发的一次性凭据
}

// SendVerifyCode 发送邮箱验证码（同步方式）
func (s *AuthService) SendVerifyCode(ctx context.Context, email string, locale ...string) error {
	// 检查是否开放注册（默认关闭）
	if s.settingService == nil || !s.settingService.IsRegistrationEnabled(ctx) {
		return ErrRegDisabled
	}

	if isReservedEmail(email) {
		return ErrEmailReserved
	}
	// 检查邮箱是否已存在（含 +别名 / Gmail 点号变体归一化，防止单个收件箱批量派生注册）
	existsEmail, err := s.existsByEmailOrAlias(ctx, email)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Database error checking email exists: %v", err)
		return ErrServiceUnavailable
	}
	if existsEmail {
		// 与忘记密码一致：已注册邮箱不回显差异，避免接口被用来枚举平台用户。
		// 不发信，直接返回与正常路径相同的响应形态。
		logger.LegacyPrintf("service.auth", "[Auth] Email already registered, skip sending verify code: %s", email)
		return nil
	}
	// 邮箱风险校验：必须在发信前完成，命中高危规则直接拒绝且不下发验证码。
	if err := ValidateRegistrationEmailRisk(email); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected high-risk registration email: %s", email)
		return err
	}
	// 一次性邮箱 MX 集群拦截：命中已知 temp-mail 服务集群直接拒绝且不下发验证码。
	// 与注册网关同源，发码阶段就拦掉，避免消耗发信配额。
	if hit, dnsErr := lookupTempMailMXCluster(ctx, email); dnsErr == nil && hit {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected temp-mail MX cluster email (send code): %s", email)
		return ErrTempMailMXRejected
	}
	// 域名黑名单：命中直接拒绝，不发验证码。
	if err := s.validateRegistrationEmailBlacklist(ctx, email); err != nil {
		return s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "email_domain_blacklist", err)
	}
	// 垃圾邮箱域库：发码阶段就拦掉，避免把 SMTP 配额花在已知垃圾域上。
	if s.ipReputation != nil {
		if err := s.ipReputation.CheckRegistrationEmailDomain(ctx, email); err != nil {
			return s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "email_domain_blocked", err)
		}
	}
	if err := s.validateRegistrationEmailQuota(ctx, email, ""); err != nil {
		return s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "email_domain_quota", err)
	}

	// 发送验证码
	if s.emailService == nil {
		return errors.New("email service not configured")
	}

	// 获取网站名称
	siteName := "Sub2API"
	if s.settingService != nil {
		siteName = s.settingService.GetSiteName(ctx)
	}

	return s.emailService.SendVerifyCode(ctx, email, siteName, firstEmailLocale(locale))
}

// SendVerifyCodeAsync 异步发送邮箱验证码并返回倒计时
func (s *AuthService) SendVerifyCodeAsync(ctx context.Context, email string, locale ...string) (*SendVerifyCodeResult, error) {
	logger.LegacyPrintf("service.auth", "[Auth] SendVerifyCodeAsync called for email: %s", email)

	// 检查是否开放注册（默认关闭）
	if s.settingService == nil || !s.settingService.IsRegistrationEnabled(ctx) {
		logger.LegacyPrintf("service.auth", "%s", "[Auth] Registration is disabled")
		return nil, ErrRegDisabled
	}

	if isReservedEmail(email) {
		return nil, ErrEmailReserved
	}
	// 检查邮箱是否已存在（含 +别名 / Gmail 点号变体归一化；在发信前拦截，避免批量脚本消耗发信配额）
	existsEmail, err := s.existsByEmailOrAlias(ctx, email)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Database error checking email exists: %v", err)
		return nil, ErrServiceUnavailable
	}
	if existsEmail {
		// 与忘记密码一致：已注册邮箱不回显差异，避免接口被用来枚举平台用户。
		// 不发信，直接返回与正常路径相同的倒计时，攻击者无法从响应区分。
		logger.LegacyPrintf("service.auth", "[Auth] Email already registered, skip sending verify code: %s", email)
		return &SendVerifyCodeResult{
			Countdown: 60,
		}, nil
	}
	// 邮箱风险校验：必须在发信前完成，命中高危规则直接拒绝且不入队发信。
	if err := ValidateRegistrationEmailRisk(email); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected high-risk registration email: %s", email)
		return nil, err
	}
	// 一次性邮箱 MX 集群拦截：命中已知 temp-mail 服务集群直接拒绝且不入队发信。
	if hit, dnsErr := lookupTempMailMXCluster(ctx, email); dnsErr == nil && hit {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected temp-mail MX cluster email (send code async): %s", email)
		return nil, ErrTempMailMXRejected
	}
	// 域名黑名单：必须在入队发信之前拦截。
	if err := s.validateRegistrationEmailBlacklist(ctx, email); err != nil {
		return nil, s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "email_domain_blacklist", err)
	}
	// 垃圾邮箱域库：入队发信之前拦掉，避免 SMTP 配额被已知垃圾域吃掉。
	if s.ipReputation != nil {
		if err := s.ipReputation.CheckRegistrationEmailDomain(ctx, email); err != nil {
			return nil, s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "email_domain_blocked", err)
		}
	}
	if err := s.validateRegistrationEmailQuota(ctx, email, ""); err != nil {
		return nil, s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "email_domain_quota", err)
	}

	// 垃圾 IP 库：命中黑名单的网络不给它发信，避免继续消耗 SMTP 配额。
	// 客户端 IP 由 SessionBindingContext 中间件注入请求上下文。
	if s.ipReputation != nil {
		if err := s.ipReputation.CheckRegistrationIP(ctx, clientIPFromContext(ctx)); err != nil {
			return nil, s.noteRegistrationReject(ctx, clientIPFromContext(ctx), "ip_blocked", err)
		}
	}

	// 检查邮件队列服务是否配置
	if s.emailQueueService == nil {
		logger.LegacyPrintf("service.auth", "%s", "[Auth] Email queue service not configured")
		return nil, errors.New("email queue service not configured")
	}

	// 邮件后端必须真的可用：此前只在异步 worker 里失败，接口照样返回 200，
	// 用户收不到验证码却看不到任何错误（2026-12-14 线上 47 次 EMAIL_NOT_CONFIGURED
	// 全部静默失败）。这里在入队前探测一次，未配置直接回 503，让前端能明确提示。
	if err := s.emailService.IsConfigured(ctx); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Email backend not configured, rejecting send verify code: %v", err)
		return nil, err
	}

	// 获取网站名称
	siteName := "Sub2API"
	if s.settingService != nil {
		siteName = s.settingService.GetSiteName(ctx)
	}

	// 异步发送
	logger.LegacyPrintf("service.auth", "[Auth] Enqueueing verify code for: %s", email)
	if err := s.emailQueueService.EnqueueVerifyCode(email, siteName, firstEmailLocale(locale)); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to enqueue: %v", err)
		return nil, fmt.Errorf("enqueue verify code: %w", err)
	}

	logger.LegacyPrintf("service.auth", "[Auth] Verify code enqueued successfully for: %s", email)
	return &SendVerifyCodeResult{
		Countdown: 60, // 60秒倒计时
	}, nil
}

// VerifyCaptchaForRegister 注册阶段校验发码时签发的一次性 proof token。
// 不再根据客户端提交的 verify_code 是否为空跳过校验：邮箱验证开启时，注册必须
// 携带发码接口返回的 proof token，且邮箱/可信 IP/UA/设备指纹哈希全部匹配。
func (s *AuthService) VerifyCaptchaForRegister(ctx context.Context, proofToken, email, remoteIP, userAgent, deviceFingerprint string) error {
	if s == nil || s.settingService == nil || !s.IsEmailVerifyEnabled(ctx) {
		return nil
	}
	if s.registrationCaptchaProof == nil {
		return ErrRegistrationCaptchaProofUnavailable
	}
	_, err := s.registrationCaptchaProof.Validate(ctx, proofToken, email, remoteIP, userAgent, deviceFingerprint)
	return err
}

func (s *AuthService) VerifyCaptcha(ctx context.Context, proof CaptchaProof, remoteIP string) error {
	required := s.cfg != nil && s.cfg.Server.Mode == "release" && s.cfg.Turnstile.Required
	if s.settingService == nil {
		if required {
			return ErrTurnstileNotConfigured
		}
		return nil
	}

	providerConfig, err := s.settingService.GetCaptchaProviderConfig(ctx)
	if err != nil {
		logger.LegacyPrintf("service.auth", "%s", "[Auth] Failed to read captcha provider settings")
		return ErrServiceUnavailable
	}
	turnstileEnabled := providerConfig.TurnstileEnabled
	tencentEnabled := providerConfig.Tencent.Enabled
	aliyunEnabled := providerConfig.Aliyun.Enabled
	if captchaProvidersConflict(turnstileEnabled, tencentEnabled, aliyunEnabled) {
		return ErrCaptchaProviderConflict
	}
	if tencentEnabled {
		if s.tencentCaptchaService == nil {
			return ErrTencentCaptchaNotConfigured
		}
		return s.tencentCaptchaService.VerifyTicketWithConfig(ctx, providerConfig.Tencent, proof.TencentTicket, proof.TencentRandstr, remoteIP)
	}
	if aliyunEnabled {
		if s.aliyunCaptchaService == nil {
			return ErrAliyunCaptchaNotConfigured
		}
		return s.aliyunCaptchaService.VerifyParamWithConfig(ctx, providerConfig.Aliyun, proof.TurnstileToken)
	}
	if turnstileEnabled {
		if s.turnstileService == nil || strings.TrimSpace(providerConfig.TurnstileSecretKey) == "" {
			return ErrTurnstileNotConfigured
		}
		return s.turnstileService.VerifyTokenWithSecret(ctx, providerConfig.TurnstileSecretKey, proof.TurnstileToken, remoteIP)
	}
	if required {
		return ErrTurnstileNotConfigured
	}
	return nil
}

// captchaProvidersConflict 同一时间仅允许启用一家人机验证服务商
func captchaProvidersConflict(enabled ...bool) bool {
	count := 0
	for _, e := range enabled {
		if e {
			count++
		}
	}
	return count > 1
}

// VerifyActionCaptchaIfEnabled 仅保护动作触发的扩展入口（OAuth 登录启动、passkey 登录），
// 腾讯天御与阿里云验证码启用时拦截；不扩大 Cloudflare Turnstile 的既有覆盖范围。
func (s *AuthService) VerifyActionCaptchaIfEnabled(ctx context.Context, proof CaptchaProof, remoteIP string) error {
	if s == nil || s.settingService == nil {
		return ErrServiceUnavailable
	}

	providerConfig, err := s.settingService.GetCaptchaProviderConfig(ctx)
	if err != nil {
		logger.LegacyPrintf("service.auth", "%s", "[Auth] Failed to read captcha provider settings")
		return ErrServiceUnavailable
	}
	tencentEnabled := providerConfig.Tencent.Enabled
	aliyunEnabled := providerConfig.Aliyun.Enabled
	if !tencentEnabled && !aliyunEnabled {
		return nil
	}
	if captchaProvidersConflict(providerConfig.TurnstileEnabled, tencentEnabled, aliyunEnabled) {
		return ErrCaptchaProviderConflict
	}
	if aliyunEnabled {
		if s.aliyunCaptchaService == nil {
			return ErrAliyunCaptchaNotConfigured
		}
		return s.aliyunCaptchaService.VerifyParamWithConfig(ctx, providerConfig.Aliyun, proof.TurnstileToken)
	}
	if s.tencentCaptchaService == nil {
		return ErrTencentCaptchaNotConfigured
	}
	return s.tencentCaptchaService.VerifyTicketWithConfig(
		ctx,
		providerConfig.Tencent,
		proof.TencentTicket,
		proof.TencentRandstr,
		remoteIP,
	)
}

// VerifyTurnstileForRegister 保留旧内部接口，生产 handler 使用 VerifyCaptchaForRegister。
// 旧接口没有服务端 proof token 可校验，因此直接走第三方票据校验，不再根据
// verify_code 是否为空跳过。
func (s *AuthService) VerifyTurnstileForRegister(ctx context.Context, token, remoteIP, _ string) error {
	return s.VerifyCaptcha(ctx, CaptchaProof{TurnstileToken: token}, remoteIP)
}

// VerifyTurnstile 保留旧内部接口，生产 handler 使用 VerifyCaptcha。
func (s *AuthService) VerifyTurnstile(ctx context.Context, token string, remoteIP string) error {
	return s.VerifyCaptcha(ctx, CaptchaProof{TurnstileToken: token}, remoteIP)
}

// IsTurnstileEnabled 检查是否启用Turnstile验证
func (s *AuthService) IsTurnstileEnabled(ctx context.Context) bool {
	if s.turnstileService == nil {
		return false
	}
	return s.turnstileService.IsEnabled(ctx)
}

// IsRegistrationEnabled 检查是否开放注册
func (s *AuthService) IsRegistrationEnabled(ctx context.Context) bool {
	if s.settingService == nil {
		return false // 安全默认：settingService 未配置时关闭注册
	}
	return s.settingService.IsRegistrationEnabled(ctx)
}

// IsEmailVerifyEnabled 检查是否开启邮件验证
func (s *AuthService) IsEmailVerifyEnabled(ctx context.Context) bool {
	if s.settingService == nil {
		return false
	}
	return s.settingService.IsEmailVerifyEnabled(ctx)
}

// Login 用户登录，返回JWT token
func (s *AuthService) Login(ctx context.Context, email, password string) (string, *User, error) {
	// 查找用户
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return "", nil, ErrInvalidCredentials
		}
		// 记录数据库错误但不暴露给用户
		logger.LegacyPrintf("service.auth", "[Auth] Database error during login: %v", err)
		return "", nil, ErrServiceUnavailable
	}

	// 验证密码
	if !s.CheckPassword(password, user.PasswordHash) {
		return "", nil, ErrInvalidCredentials
	}

	// 禁用账号仍允许登录：登录后只能查看控制台、提交工单与充值，
	// 模型 API 调用由 API Key 鉴权链路统一拦截（见 api_key_auth）。
	// 仅正常账号参与 IP 一致性风控，避免禁用用户登录时被再次拦截。
	if s.ipConsistency != nil && user.IsActive() {
		if violation := s.ipConsistency.CheckUser(ctx, user.ID, user.Role, clientIPFromContext(ctx)); violation != nil {
			return "", nil, ErrIPConsistencyBlocked
		}
	}

	// 生成JWT token
	token, err := s.GenerateToken(ctx, user)
	if err != nil {
		return "", nil, fmt.Errorf("generate token: %w", err)
	}

	return token, user, nil
}

// canBypassRegistrationDisabledForOAuth 在钉钉企业模式（internal_only）且
// dingtalk_connect_bypass_registration=true 时，允许跳过全局 registration_enabled 检查。
func (s *AuthService) canBypassRegistrationDisabledForOAuth(ctx context.Context, signupSource string) bool {
	if signupSource != "dingtalk" {
		return false
	}
	cfg, err := s.settingService.GetDingTalkConnectOAuthConfig(ctx)
	if err != nil || !cfg.Enabled || !cfg.BypassRegistration {
		return false
	}
	return cfg.CorpRestrictionPolicy == "internal_only"
}

// LoginOrRegisterOAuthWithTokenPair 用于第三方 OAuth/SSO 登录，返回完整的 TokenPair。
// invitationCode 仅在邀请码注册模式下新用户注册时使用；已有账号登录时忽略。
// affiliateCode 用于邀请返利绑定，仅在新用户注册时使用。
// signupSource 标识来源渠道（"dingtalk"/"linuxdo"/"wechat"/"oidc" 等），仅用于豁免检查。
func (s *AuthService) LoginOrRegisterOAuthWithTokenPair(ctx context.Context, email, username, invitationCode, affiliateCode, signupSource string) (*TokenPair, *User, error) {
	return s.loginOrRegisterOAuthWithTokenPair(ctx, email, username, invitationCode, affiliateCode, "", signupSource)
}

// LoginOrRegisterOAuthWithTokenPairAndPromoCode behaves like
// LoginOrRegisterOAuthWithTokenPair and applies promoCode only when a new user
// is created.
func (s *AuthService) LoginOrRegisterOAuthWithTokenPairAndPromoCode(ctx context.Context, email, username, invitationCode, affiliateCode, promoCode, signupSource string) (*TokenPair, *User, error) {
	return s.loginOrRegisterOAuthWithTokenPair(ctx, email, username, invitationCode, affiliateCode, promoCode, signupSource)
}

func (s *AuthService) loginOrRegisterOAuthWithTokenPair(ctx context.Context, email, username, invitationCode, affiliateCode, promoCode, signupSource string) (*TokenPair, *User, error) {
	// 检查 refreshTokenCache 是否可用
	if s.refreshTokenCache == nil {
		return nil, nil, errors.New("refresh token cache not configured")
	}

	email = strings.TrimSpace(email)
	if email == "" || len(email) > 255 {
		return nil, nil, infraerrors.BadRequest("INVALID_EMAIL", "invalid email")
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return nil, nil, infraerrors.BadRequest("INVALID_EMAIL", "invalid email")
	}

	username = strings.TrimSpace(username)
	if len([]rune(username)) > 100 {
		username = string([]rune(username)[:100])
	}

	user, err := s.userRepo.GetByEmail(ctx, email)
	created := false
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			// OAuth 首次登录视为注册
			if s.settingService == nil || (!s.settingService.IsRegistrationEnabled(ctx) && !s.canBypassRegistrationDisabledForOAuth(ctx, signupSource)) {
				return nil, nil, ErrRegDisabled
			}

			// 检查是否需要邀请码
			var invitationRedeemCode *RedeemCode
			if s.settingService != nil && s.settingService.IsInvitationCodeEnabled(ctx) {
				if invitationCode == "" {
					return nil, nil, ErrOAuthInvitationRequired
				}
				redeemCode, err := s.redeemRepo.GetByCode(ctx, invitationCode)
				if err != nil {
					return nil, nil, ErrInvitationCodeInvalid
				}
				if redeemCode.Type != RedeemTypeInvitation || !redeemCode.CanUse() {
					return nil, nil, ErrInvitationCodeInvalid
				}
				invitationRedeemCode = redeemCode
			}

			randomPassword, err := randomHexString(32)
			if err != nil {
				logger.LegacyPrintf("service.auth", "[Auth] Failed to generate random password for oauth signup: %v", err)
				return nil, nil, ErrServiceUnavailable
			}
			hashedPassword, err := s.HashPassword(randomPassword)
			if err != nil {
				return nil, nil, fmt.Errorf("hash password: %w", err)
			}

			// 优先用 caller 显式传入的 signupSource（如 "dingtalk" / "linuxdo" / "oidc" / "wechat"），
			// 否则才按邮箱后缀推断——避免有真实邮箱的 OAuth 用户被推断为 "email" 渠道，导致渠道授权错读。
			if strings.TrimSpace(signupSource) == "" {
				signupSource = inferLegacySignupSource(email)
			}
			grantPlan := s.resolveSignupGrantPlan(ctx, signupSource)
			var defaultRPMLimit int
			if s.settingService != nil {
				defaultRPMLimit = s.settingService.GetDefaultUserRPMLimit(ctx)
			}

			// 注册 IP 取会话绑定上下文中的安全客户端 IP（与审计日志、会话绑定同源），
			// 确保与使用记录/审计链路一致；缺失时回退为空，不参与 IP 限额统计。
			registerIP := registerIPFromContext(ctx)

			if err := s.validateRegistrationEmailQuota(ctx, email, registerIP); err != nil {
				return nil, nil, err
			}
			if err := s.validateRegistrationIPQuota(ctx, registerIP); err != nil {
				return nil, nil, err
			}

			newUser := &User{
				Email:           email,
				Username:        username,
				PasswordHash:    hashedPassword,
				Role:            RoleUser,
				Balance:         grantPlan.Balance,
				Concurrency:     grantPlan.Concurrency,
				RPMLimit:        defaultRPMLimit,
				Status:          StatusActive,
				SignupSource:    signupSource,
				RegisterIP:      strings.TrimSpace(registerIP),
				RegisterCountry: s.resolveRegisterCountry(registerIP),
			}

			if err := s.createUserAndClaimInvitation(ctx, newUser, invitationRedeemCode); err != nil {
				if errors.Is(err, ErrEmailExists) {
					user, err = s.userRepo.GetByEmail(ctx, email)
					if err != nil {
						logger.LegacyPrintf("service.auth", "[Auth] Database error getting user after conflict: %v", err)
						return nil, nil, ErrServiceUnavailable
					}
				} else if errors.Is(err, ErrRegistrationIPLimit) || errors.Is(err, ErrEmailDomainRegistrationLimit) {
					return nil, nil, err
				} else {
					logger.LegacyPrintf("service.auth", "[Auth] Database error creating oauth user: %v", err)
					return nil, nil, ErrServiceUnavailable
				}
			} else {
				user = newUser
				created = true
				s.postAuthUserBootstrap(ctx, user, signupSource, false)
				s.assignSubscriptions(ctx, user.ID, grantPlan.Subscriptions, "auto assigned by signup defaults")
				// snapshot user × platform quota（fail-open）
				_ = s.snapshotPlatformQuotaDefaults(ctx, user.ID, &grantPlan)
				s.bindOAuthAffiliate(ctx, user.ID, affiliateCode, registerIP)
			}
		} else {
			logger.LegacyPrintf("service.auth", "[Auth] Database error during oauth login: %v", err)
			return nil, nil, ErrServiceUnavailable
		}
	}

	// 禁用账号仍允许通过第三方登录进入控制台；模型 API 调用由 API Key 鉴权拦截。

	if user.Username == "" && username != "" {
		user.Username = username
		if err := s.userRepo.Update(ctx, user, UserUpdateFields{Username: true}); err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to update username after oauth login: %v", err)
		}
	}
	if created {
		user = s.applyOAuthSignupPromoCode(ctx, user, promoCode)
	}
	tokenPair, err := s.GenerateTokenPair(ctx, user, "")
	if err != nil {
		return nil, nil, fmt.Errorf("generate token pair: %w", err)
	}
	return tokenPair, user, nil
}

func (s *AuthService) ApplyOAuthSignupPromoCode(ctx context.Context, userID int64, promoCode string) {
	if userID <= 0 {
		return
	}
	s.applyOAuthSignupPromoCode(ctx, &User{ID: userID}, promoCode)
}

func (s *AuthService) applyOAuthSignupPromoCode(ctx context.Context, user *User, promoCode string) *User {
	promoCode = strings.TrimSpace(promoCode)
	if user == nil || user.ID <= 0 || promoCode == "" || s.promoService == nil || s.settingService == nil || !s.settingService.IsPromoCodeEnabled(ctx) {
		return user
	}
	if err := s.promoService.ApplyPromoCode(ctx, user.ID, promoCode); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to apply promo code for oauth user %d: %v", user.ID, err)
		return user
	}
	if updatedUser, err := s.userRepo.GetByID(ctx, user.ID); err == nil {
		return updatedUser
	}
	return user
}

func (s *AuthService) assignSubscriptions(ctx context.Context, userID int64, items []DefaultSubscriptionSetting, notes string) {
	if s.settingService == nil || s.defaultSubAssigner == nil || userID <= 0 {
		return
	}
	for _, item := range items {
		if _, _, err := s.defaultSubAssigner.AssignOrExtendSubscription(ctx, &AssignSubscriptionInput{
			UserID:       userID,
			GroupID:      item.GroupID,
			ValidityDays: item.ValidityDays,
			Notes:        notes,
		}); err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to assign default subscription: user_id=%d group_id=%d err=%v", userID, item.GroupID, err)
		}
	}
}

func (s *AuthService) resolveSignupGrantPlan(ctx context.Context, signupSource string) signupGrantPlan {
	plan := signupGrantPlan{}
	if s != nil && s.cfg != nil {
		plan.Balance = s.cfg.Default.UserBalance
		plan.Concurrency = s.cfg.Default.UserConcurrency
	}
	if s == nil || s.settingService == nil {
		return plan
	}

	plan.Balance = s.settingService.GetDefaultBalance(ctx)
	plan.Concurrency = s.settingService.GetDefaultConcurrency(ctx)
	plan.Subscriptions = s.settingService.GetDefaultSubscriptions(ctx)

	// ============ 全局 quota 装载（必须在 ResolveAuthSourceGrantSettings 之前） ============
	// 无论 auth source 是否 enabled，全局层都要先装载，确保 !enabled 早退路径也携带全局 quota。
	if quotas, err := s.settingService.GetDefaultPlatformQuotas(ctx); err == nil {
		plan.PlatformQuotas = quotas
	} else {
		logger.LegacyPrintf("service.auth", "[Auth] Warning: load default platform quotas failed: %v (fail-open)", err)
	}
	// ============================================================================================

	resolved, enabled, err := s.settingService.ResolveAuthSourceGrantSettings(ctx, signupSource, false)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to load auth source signup defaults for %s: %v", signupSource, err)
		return plan
	}
	if !enabled {
		return plan // plan.PlatformQuotas 已含全局层
	}

	plan.Balance = resolved.Balance
	plan.Concurrency = resolved.Concurrency
	plan.Subscriptions = resolved.Subscriptions

	// ============ auth source quota merge（仅在 enabled 分支内） ============
	asQuotas := s.settingService.GetAuthSourcePlatformQuotas(ctx, signupSource)
	if plan.PlatformQuotas != nil {
		for platform, patch := range asQuotas {
			if dst := plan.PlatformQuotas[platform]; dst != nil {
				mergePlatformQuotaDefaults(dst, patch)
			}
		}
	}
	// ==============================================================================

	return plan
}

func authSourceSignupSettings(defaults *AuthSourceDefaultSettings, signupSource string) (ProviderDefaultGrantSettings, bool) {
	if defaults == nil {
		return ProviderDefaultGrantSettings{}, false
	}

	switch strings.ToLower(strings.TrimSpace(signupSource)) {
	case "email":
		return defaults.Email, true
	case "linuxdo":
		return defaults.LinuxDo, true
	case "oidc":
		return defaults.OIDC, true
	case "wechat":
		return defaults.WeChat, true
	case "github":
		return defaults.GitHub, true
	case "google":
		return defaults.Google, true
	case "dingtalk":
		return defaults.DingTalk, true
	default:
		return ProviderDefaultGrantSettings{}, false
	}
}

// bindOAuthAffiliate initializes the affiliate profile and binds the inviter
// for an OAuth-registered user. Failures are logged but never block registration.
// registerIP must be the real client IP from the session-binding context:
// BindInviterByCode now fail-closes when the IP guard is enabled and no IP is
// available, so an empty value prevents the invite binding (and its reward)
// instead of silently bypassing the anti-abuse checks.
func (s *AuthService) bindOAuthAffiliate(ctx context.Context, userID int64, affiliateCode, registerIP string) {
	if s.affiliateService == nil || userID <= 0 {
		return
	}
	if _, err := s.affiliateService.EnsureUserAffiliate(ctx, userID); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to initialize affiliate profile for user %d: %v", userID, err)
	}
	if code := strings.TrimSpace(affiliateCode); code != "" {
		if err := s.affiliateService.BindInviterByCode(ctx, userID, code, registerIP); err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to bind affiliate inviter for user %d: %v", userID, err)
		}
	}
}

func (s *AuthService) postAuthUserBootstrap(ctx context.Context, user *User, signupSource string, touchLogin bool) {
	if user == nil || user.ID <= 0 {
		return
	}

	if strings.TrimSpace(signupSource) == "" {
		signupSource = "email"
	}
	s.updateUserSignupSource(ctx, user.ID, signupSource)

	if touchLogin {
		s.touchUserLogin(ctx, user.ID)
	}

	s.initDefaultConsents(ctx, user.ID)
}

var defaultConsentTypes = []string{"terms_of_service", "gdpr_data_processing", "detailed_logging", "cross_border_transfer", "marketing", "model_training"}

func (s *AuthService) initDefaultConsents(ctx context.Context, userID int64) {
	if s == nil || s.entClient == nil || userID <= 0 {
		return
	}
	now := time.Now()
	for _, consentType := range defaultConsentTypes {
		_, err := s.entClient.ExecContext(ctx, `
INSERT INTO user_consents (user_id, consent_type, granted, granted_at, source, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id, consent_type) DO NOTHING`,
			userID, consentType, true, now, "signup_default", now, now)
		if err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to init default consent %s for user %d: %v", consentType, userID, err)
		}
	}
}

func (s *AuthService) updateUserSignupSource(ctx context.Context, userID int64, signupSource string) {
	if s == nil || s.entClient == nil || userID <= 0 {
		return
	}
	if strings.TrimSpace(signupSource) == "" {
		return
	}
	if err := s.entClient.User.UpdateOneID(userID).
		SetSignupSource(signupSource).
		Exec(ctx); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to update signup source: user_id=%d source=%s err=%v", userID, signupSource, err)
	}
}

func (s *AuthService) touchUserLogin(ctx context.Context, userID int64) {
	if s == nil || s.entClient == nil || userID <= 0 {
		return
	}
	now := time.Now().UTC()
	if err := s.entClient.User.UpdateOneID(userID).
		SetLastLoginAt(now).
		SetLastActiveAt(now).
		Exec(ctx); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to touch login timestamps: user_id=%d err=%v", userID, err)
	}
}

func (s *AuthService) backfillEmailIdentityOnSuccessfulLogin(ctx context.Context, user *User) {
	if s == nil || user == nil || user.ID <= 0 {
		return
	}
	identity, created := s.ensureEmailAuthIdentity(ctx, user, "auth_service_login_backfill")
	if s.shouldApplyEmailFirstBindDefaults(ctx, user.ID, identity, created) {
		if err := s.ApplyProviderDefaultSettingsOnFirstBind(ctx, user.ID, "email"); err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to apply email first bind defaults: user_id=%d err=%v", user.ID, err)
		}
	}
}

func (s *AuthService) shouldApplyEmailFirstBindDefaults(
	ctx context.Context,
	userID int64,
	identity *dbent.AuthIdentity,
	created bool,
) bool {
	source := emailAuthIdentitySource(identity.Metadata)
	if source == "auth_service_login_backfill" {
		return false
	}
	if created {
		return true
	}
	if s == nil || s.entClient == nil || userID <= 0 || identity == nil || identity.UserID != userID {
		return false
	}
	if source != "auth_service_dual_write" {
		return false
	}

	hasGrant, err := s.hasProviderGrantRecord(ctx, userID, "email", "first_bind")
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to inspect email first bind grant state: user_id=%d err=%v", userID, err)
		return false
	}
	return !hasGrant
}

func emailAuthIdentitySource(metadata map[string]any) string {
	if len(metadata) == 0 {
		return ""
	}
	raw, ok := metadata["source"]
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func (s *AuthService) hasProviderGrantRecord(
	ctx context.Context,
	userID int64,
	providerType string,
	grantReason string,
) (bool, error) {
	if s == nil || s.entClient == nil || userID <= 0 {
		return false, nil
	}

	rows, err := s.entClient.QueryContext(
		ctx,
		`SELECT 1 FROM user_provider_default_grants WHERE user_id = $1 AND provider_type = $2 AND grant_reason = $3 LIMIT 1`,
		userID,
		strings.TrimSpace(providerType),
		strings.TrimSpace(grantReason),
	)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	return rows.Next(), rows.Err()
}

func (s *AuthService) ensureEmailAuthIdentity(ctx context.Context, user *User, source string) (*dbent.AuthIdentity, bool) {
	if s == nil || s.entClient == nil || user == nil || user.ID <= 0 {
		return nil, false
	}

	email := strings.ToLower(strings.TrimSpace(user.Email))
	if email == "" || isReservedEmail(email) {
		return nil, false
	}
	if strings.TrimSpace(source) == "" {
		source = "auth_service_dual_write"
	}

	client := s.entClient
	if tx := dbent.TxFromContext(ctx); tx != nil {
		client = tx.Client()
	}

	buildQuery := func() *dbent.AuthIdentityQuery {
		return client.AuthIdentity.Query().Where(
			authidentity.ProviderTypeEQ("email"),
			authidentity.ProviderKeyEQ("email"),
			authidentity.ProviderSubjectEQ(email),
		)
	}

	existed, err := buildQuery().Exist(ctx)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to inspect email auth identity: user_id=%d email=%s err=%v", user.ID, email, err)
		return nil, false
	}

	if !existed {
		if err = client.AuthIdentity.Create().
			SetUserID(user.ID).
			SetProviderType("email").
			SetProviderKey("email").
			SetProviderSubject(email).
			SetVerifiedAt(time.Now().UTC()).
			SetMetadata(map[string]any{
				"source": strings.TrimSpace(source),
			}).
			OnConflictColumns(
				authidentity.FieldProviderType,
				authidentity.FieldProviderKey,
				authidentity.FieldProviderSubject,
			).
			DoNothing().
			Exec(ctx); err != nil {
			if isSQLNoRowsError(err) {
				return nil, false
			}
		}
		if err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to ensure email auth identity: user_id=%d email=%s err=%v", user.ID, email, err)
			return nil, false
		}
	}

	identity, err := buildQuery().Only(ctx)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to reload email auth identity: user_id=%d email=%s err=%v", user.ID, email, err)
		return nil, false
	}
	if identity.UserID != user.ID {
		logger.LegacyPrintf("service.auth", "[Auth] Email auth identity ownership mismatch: user_id=%d email=%s owner_id=%d", user.ID, email, identity.UserID)
		return nil, false
	}

	return identity, !existed
}

func inferLegacySignupSource(email string) string {
	normalized := strings.ToLower(strings.TrimSpace(email))
	switch {
	case strings.HasSuffix(normalized, DingTalkConnectSyntheticEmailDomain):
		return "dingtalk"
	case strings.HasSuffix(normalized, LinuxDoConnectSyntheticEmailDomain):
		return "linuxdo"
	case strings.HasSuffix(normalized, OIDCConnectSyntheticEmailDomain):
		return "oidc"
	case strings.HasSuffix(normalized, WeChatConnectSyntheticEmailDomain):
		return "wechat"
	default:
		return "email"
	}
}

// validateRegistrationEmailPolicy 校验邮箱能否用于新建账号或绑定为账号邮箱：精确黑名单与域名白名单。
func (s *AuthService) validateRegistrationEmailPolicy(ctx context.Context, email string) error {
	if err := s.validateRegistrationEmailBlacklist(ctx, email); err != nil {
		return err
	}
	if s.settingService == nil {
		return nil
	}
	if s.settingService.IsRegistrationEmailBlacklisted(ctx, email) {
		return ErrEmailBlocked
	}
	return s.validateRegistrationEmailSuffixPolicy(ctx, email)
}

// validateRegistrationEmailSuffixPolicy 只校验域名白名单。
func (s *AuthService) validateRegistrationEmailSuffixPolicy(ctx context.Context, email string) error {
	if s.settingService == nil {
		return nil
	}
	whitelist := s.settingService.GetRegistrationEmailSuffixWhitelist(ctx)
	if !IsRegistrationEmailSuffixAllowed(email, whitelist) {
		return buildEmailSuffixNotAllowedError(whitelist)
	}
	return nil
}

// validateRegistrationEmailBlacklist 校验邮箱域名黑名单；命中直接拒绝，
// 必须在发送验证码之前调用，避免浪费 SMTP 发信额度。
func (s *AuthService) validateRegistrationEmailBlacklist(ctx context.Context, email string) error {
	if s == nil || s.settingService == nil {
		return nil
	}
	blacklist := s.settingService.GetRegistrationEmailSuffixBlacklist(ctx)
	if IsRegistrationEmailDomainBlacklisted(email, blacklist) {
		logger.LegacyPrintf("service.auth", "[Auth] Rejected blacklisted registration email domain: %s", email)
		return ErrEmailDomainBlacklisted
	}
	return nil
}

// ValidateRegistrationEmailForSignup 注册邮箱预检：格式风险 + 域名黑名单 + 重复注册拦截。
// 供前端“继续”按钮提前提示，不发送验证码。
//
// 为什么把查重前移到预检：/auth/register 对已注册邮箱本来就会返回 409 EMAIL_EXISTS，
// 而发送验证码接口对已注册邮箱静默不发信（防枚举）。若不提前拦截，已注册用户会一路
// 走到邮箱验证页却永远收不到验证码，既完不成注册也拿不到「去登录」的提示。
// 邮箱存在性在这条链路上并非秘密，前移拦截不引入新的枚举面；本接口另挂有
// fail-close 限流（auth-registration-email-check，见 routes/auth.go）。
func (s *AuthService) ValidateRegistrationEmailForSignup(ctx context.Context, email string) error {
	if s == nil || s.userRepo == nil {
		return ErrServiceUnavailable
	}
	if err := ValidateRegistrationEmailRisk(email); err != nil {
		return err
	}
	if err := s.validateRegistrationEmailBlacklist(ctx, email); err != nil {
		return err
	}
	// 零成本规则校验先行，明显非法的邮箱不必查库。
	// 与主注册链路同口径：精确邮箱 + 别名变体（+tag / Gmail 点号）都算重复。
	exists, err := s.existsByEmailOrAlias(ctx, email)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Database error checking registration email: %v", err)
		return ErrServiceUnavailable // fail-closed：查重失败时不放行注册
	}
	if exists {
		return ErrEmailExists
	}
	return nil
}

// registrationEmailDomainQuotaWindowAndSince 返回域名配额的统计窗口及其起始时间。
// daily 窗口返回服务器时区当天 0 点（次日自动前移，等效于每天重置）；
// total 窗口返回 nil，表示不限时间、按域名累计。
func (s *AuthService) registrationEmailDomainQuotaWindowAndSince(ctx context.Context) (string, *time.Time) {
	if s.settingService == nil {
		return RegistrationEmailDomainQuotaWindowDefault, nil
	}
	window := s.settingService.GetRegistrationEmailDomainQuotaWindow(ctx)
	if window != RegistrationEmailDomainQuotaWindowDaily {
		return window, nil
	}
	dayStart := timezone.Today()
	return window, &dayStart
}

// validateRegistrationEmailQuota 精确黑名单命中直接拒绝；保留白名单为空时的全放行行为；
// 配置白名单后，非白名单域名默认直接拒绝（严格白名单模式）；仅当域名限量注册开关开启时，
// 非白名单域名每个最多允许 limit 个账户（累计窗口）或每天 limit 个账户（每日窗口）。
// registerIP 仅用于审计日志，可为空。
func (s *AuthService) validateRegistrationEmailQuota(ctx context.Context, email string, registerIP string) error {
	if s.settingService == nil {
		return nil
	}
	if s.settingService.IsRegistrationEmailBlacklisted(ctx, email) {
		return ErrEmailBlocked
	}
	whitelist := s.settingService.GetRegistrationEmailSuffixWhitelist(ctx)
	allowed := IsRegistrationEmailSuffixAllowed(email, whitelist)
	quotaEnabled := s.settingService.IsRegistrationEmailDomainQuotaEnabled(ctx)
	if !quotaEnabled {
		// 白名单外域名只有在限量注册开关打开时才放行；白名单内域名保持旧行为直接通过。
		if !allowed {
			return buildEmailSuffixNotAllowedError(whitelist)
		}
		return nil
	}
	if !IsRegistrationEmailSuffixLimited(email, whitelist) {
		return nil
	}

	domain := RegistrationEmailDomain(email)
	if domain == "" {
		return buildEmailSuffixNotAllowedError(whitelist)
	}
	limit := s.settingService.GetRegistrationEmailDomainQuotaLimit(ctx)
	window, since := s.registrationEmailDomainQuotaWindowAndSince(ctx)
	quotaRepo, ok := s.userRepo.(RegistrationEmailDomainRepository)
	if !ok {
		// 生产装配必须提供原子仓储能力；没有数据库的 unit 测试桩保留旧路径，
		// 避免无关测试被注册专用依赖干扰。
		if s.entClient != nil {
			return ErrServiceUnavailable
		}
		return nil
	}
	count, err := quotaRepo.CountUsersByEmailDomain(ctx, domain, since)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to count registration email domain %s: %v", domain, err)
		return ErrServiceUnavailable
	}
	if count >= limit {
		logRegistrationEmailDomainQuotaRejected(domain, count, limit, window, "precheck", registerIP, since)
		return BuildEmailDomainRegistrationLimitError(limit, window)
	}
	return nil
}

// registerIPFromContext 从会话绑定上下文中提取安全客户端 IP。
// 该 IP 由 SessionBindingContext 中间件在请求入口统一解析，与审计日志、
// 会话绑定、使用记录同源，避免不同入口各自解析导致取值不一致。
// 上下文缺失（如单元测试直接调用 service）时返回空串。
func registerIPFromContext(ctx context.Context) string {
	if binding := SessionBindingFromContext(ctx); binding != nil {
		return strings.TrimSpace(binding.IP)
	}
	return ""
}

// noteRegistrationReject 登记一次注册策略拒绝（IP 失败累计），并原样返回错误。
//
// 为什么在拒绝点登记而不是在入口统一登记：注册失败的原因只有各校验点自己知道，
// 而「同一个 IP 被拒 N 次」正是代理池绕不过去的口径——它可以每次换 IP、换域名，
// 但只要持续尝试，累计次数就会把它自己写进垃圾 IP 库。只登记策略类拒绝
// （邮箱风险/域名库/IP 库/配额），不登记「邮箱已存在」这类正常用户会遇到的错误。
func (s *AuthService) noteRegistrationReject(ctx context.Context, ip, reason string, err error) error {
	if err == nil || s.ipReputation == nil {
		return err
	}
	s.ipReputation.RecordRegistrationReject(ctx, ip, reason)
	return err
}

// registrationIPQuota 返回当前生效的「同一 IP 6 小时滚动窗口注册数」配额。
// limit <= 0 表示未启用；统计窗口为 RegistrationIPQuotaWindow（6 小时滚动）。
func (s *AuthService) registrationIPQuota(ctx context.Context, registerIP string) (int, time.Time) {
	if s == nil || s.settingService == nil || strings.TrimSpace(registerIP) == "" {
		return 0, time.Time{}
	}
	if !s.settingService.IsRegistrationIPQuotaEnabled(ctx) {
		return 0, time.Time{}
	}
	return s.settingService.GetRegistrationIPQuotaLimit(ctx), time.Now().Add(-RegistrationIPQuotaWindow)
}

// enforceRegistrationIPPrefix24 限制同一 /24 网段 24 小时内的注册账号数。
// 单 IP 配额防不住住宅代理池轮换出口；/24 是第一个不会因为换 IP 而清零的硬边界。
// IPv6 与非公网地址跳过，避免把公司内网 NAT 或回环误判成攻击段。
func (s *AuthService) enforceRegistrationIPPrefix24(ctx context.Context, registerIP string) error {
	if s == nil || s.userRepo == nil {
		return nil
	}
	prefix := RegistrationIPPrefix(registerIP, 24)
	if prefix == "" {
		return nil
	}
	repo, ok := s.userRepo.(RegistrationIPPrefixRepository)
	if !ok {
		return nil
	}
	count, err := repo.CountUsersByRegisterIPPrefix(ctx, prefix, time.Now().Add(-RegistrationIPPrefix24Window))
	if err != nil {
		slog.Warn("registration.prefix24_count_failed", "prefix", prefix, "error", err)
		return ErrServiceUnavailable
	}
	if count >= RegistrationIPPrefix24LimitDefault {
		return ErrRegistrationIPPrefixLimit
	}
	return nil
}

// recordRegistrationRiskSnapshot 建号成功后固化注册风险证据。
// 只记日志不回滚注册：快照写失败只让本次首用强校验缺失，不影响正常建号。
func (s *AuthService) recordRegistrationRiskSnapshot(ctx context.Context, userID int64, email, registerIP string) {
	if s == nil || s.userRepo == nil {
		return
	}
	repo, ok := s.userRepo.(RegistrationRiskSnapshotRepository)
	if !ok {
		return
	}
	values := RegistrationRiskRequestValuesFromContext(ctx)
	prefix24 := RegistrationIPPrefix(registerIP, 24)
	prefix16 := RegistrationIPPrefix(registerIP, 16)
	asn := ""
	if s.asnRisk != nil {
		if record, found := s.asnRisk.Lookup(registerIP); found {
			if record.AutonomousSystemNumber > 0 {
				asn = strconv.FormatUint(uint64(record.AutonomousSystemNumber), 10)
			} else {
				asn = strings.TrimSpace(record.AutonomousSystemOrganization)
			}
		}
	}
	riskScore := 0
	if prefix16 != "" {
		if prefixRepo, ok := s.userRepo.(RegistrationIPPrefixRepository); ok {
			if count, err := prefixRepo.CountUsersByRegisterIPPrefix(ctx, prefix16, time.Now().Add(-RegistrationIPPrefix16Window)); err == nil &&
				count >= RegistrationIPPrefix16RiskThreshold {
				riskScore = 1
			}
		}
	}
	snapshot := &RegistrationRiskSnapshot{
		UserID:           userID,
		EmailDomain:      RegistrationEmailDomain(email),
		RegisterIP:       strings.TrimSpace(registerIP),
		Prefix24:         prefix24,
		Prefix16:         prefix16,
		ASN:              asn,
		UserAgentHash:    values.UserAgentHash,
		DeviceSignalHash: values.DeviceSignalHash,
		CaptchaRef:       values.CaptchaRef,
		RiskScore:        riskScore,
	}
	if err := repo.CreateRegistrationRiskSnapshot(ctx, snapshot); err != nil {
		slog.Warn("registration.risk_snapshot_record_failed", "user_id", userID, "error", err)
	}
}

// markRegistrationPrefix24Cluster 在 /24 命中上限时回溯补打标，统一走 IP 团伙处置内核。
func (s *AuthService) markRegistrationPrefix24Cluster(ctx context.Context, userID int64, registerIP string) {
	if s == nil || s.ipConsistency == nil || s.userRepo == nil {
		return
	}
	prefix := RegistrationIPPrefix(registerIP, 24)
	if prefix == "" {
		return
	}
	repo, ok := s.userRepo.(RegistrationIPPrefixRepository)
	if !ok {
		return
	}
	since := time.Now().Add(-RegistrationIPPrefix24Window)
	count, err := repo.CountUsersByRegisterIPPrefix(ctx, prefix, since)
	if err != nil || count < RegistrationIPPrefix24LimitDefault {
		return
	}
	s.ipConsistency.MarkIPClusterAbuse(ctx, []int64{userID}, AffiliateRiskReasonRegistrationPrefix24Correlation)
	ids, listErr := repo.ListUserIDsByRegisterIPPrefix(ctx, prefix, since)
	if listErr != nil {
		slog.Warn("registration.prefix24_list_failed", "prefix", prefix, "error", listErr)
		return
	}
	others := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != userID {
			others = append(others, id)
		}
	}
	if len(others) > 0 {
		s.ipConsistency.MarkIPClusterAbuseAsync(ctx, others, AffiliateRiskReasonRegistrationPrefix24Correlation)
	}
}

// CheckRegistrationRiskFirstUse 供首用强校验调用：只有高风险快照才比对 IP 段与 UA。
func (s *AuthService) CheckRegistrationRiskFirstUse(ctx context.Context, userID int64, clientIP, userAgent string) bool {
	if s == nil || s.userRepo == nil || userID <= 0 {
		return false
	}
	repo, ok := s.userRepo.(RegistrationRiskSnapshotRepository)
	if !ok {
		return false
	}
	snapshot, err := repo.GetRegistrationRiskSnapshot(ctx, userID)
	if err != nil || snapshot == nil {
		return false
	}
	return ShouldBlockRegistrationRiskFirstUse(
		snapshot,
		RegistrationIPPrefix(clientIP, 24),
		RegistrationIPPrefix(clientIP, 16),
		HashDeviceFingerprintSignal(userAgent),
	)
}

// registrationIPMonthlyQuota 返回当前生效的「同一 IP 3 天滚动窗口注册数」配额。
// 与 6 小时档共用同一开关；limit <= 0 表示未启用。
//
// 2026-12-18 恢复：公司出口 IP 多员工的边界由后台 IP 白名单 / 人工复核处理，
// 默认 3 天最多 2 个账号，第 3 个起提示提工单，堵住长期轮换注册绕过短窗口。
func (s *AuthService) registrationIPMonthlyQuota(ctx context.Context, registerIP string) (int, time.Time) {
	if s == nil || s.settingService == nil || strings.TrimSpace(registerIP) == "" {
		return 0, time.Time{}
	}
	if !s.settingService.IsRegistrationIPQuotaEnabled(ctx) {
		return 0, time.Time{}
	}
	return s.settingService.GetRegistrationIPQuotaMonthlyLimit(ctx), time.Now().Add(-RegistrationIPQuotaMonthlyWindow)
}

// GetRegistrationIPHourlyLimit 返回同一 IP 每小时允许注册的账号数上限。
// 超过后直接拦截后续注册请求（辅助风控规则，始终生效）。
// 取值来自管理后台设置，缺失或非法时回退 RegistrationIPHourlyLimitDefault。
func (s *AuthService) GetRegistrationIPHourlyLimit(ctx context.Context) int {
	if s == nil || s.settingService == nil {
		return RegistrationIPHourlyLimitDefault
	}
	return s.settingService.GetRegistrationIPHourlyLimit(ctx)
}

// RegistrationIPCounts 同一注册 IP 在小时窗口与 6 小时配额窗口内的注册数。
type RegistrationIPCounts struct {
	Hourly int
	Quota  int
}

// registrationIPCountsContextKey 把「小时 + 配额」双窗口计数挂在请求上下文上，
// 让同一次请求里的小时限流与配额预检共用一次查询。
type registrationIPCountsContextKey struct{}

type registrationIPCountsCache struct {
	registerIP string
	counts     RegistrationIPCounts
}

// WithRegistrationIPCounts 把一次合并查询的结果写入请求上下文。
// registerIP 会做 TrimSpace 归一化，保证与配额校验的取值一致。
func WithRegistrationIPCounts(ctx context.Context, registerIP string, counts RegistrationIPCounts) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, registrationIPCountsContextKey{}, registrationIPCountsCache{
		registerIP: strings.TrimSpace(registerIP),
		counts:     counts,
	})
}

// registrationIPCountsFromContext 取出同请求内已算好的双窗口计数；IP 不一致视为未命中。
func registrationIPCountsFromContext(ctx context.Context, registerIP string) (RegistrationIPCounts, bool) {
	if ctx == nil {
		return RegistrationIPCounts{}, false
	}
	cached, ok := ctx.Value(registrationIPCountsContextKey{}).(registrationIPCountsCache)
	if !ok || cached.registerIP == "" || cached.registerIP != strings.TrimSpace(registerIP) {
		return RegistrationIPCounts{}, false
	}
	return cached.counts, true
}

// CountRegistrationIPWindows 一次查询返回该 IP 在「1 小时」与「6 小时配额」两个窗口内的注册数。
// 仓储支持合并查询时走单条条件聚合 SQL；否则回退为两个单窗口查询（测试桩兼容）。
func (s *AuthService) CountRegistrationIPWindows(ctx context.Context, registerIP string) (RegistrationIPCounts, error) {
	if s == nil || s.userRepo == nil {
		return RegistrationIPCounts{}, nil
	}
	registerIP = strings.TrimSpace(registerIP)
	if registerIP == "" {
		return RegistrationIPCounts{}, nil
	}
	now := time.Now()
	hourlySince := now.Add(-time.Hour)
	quotaSince := now.Add(-RegistrationIPQuotaWindow)
	if counter, ok := s.userRepo.(RegistrationIPWindowCounter); ok {
		hourly, quota, err := counter.CountUsersByRegisterIPWindows(ctx, registerIP, hourlySince, quotaSince)
		if err != nil {
			return RegistrationIPCounts{}, err
		}
		return RegistrationIPCounts{Hourly: hourly, Quota: quota}, nil
	}
	repo, ok := s.userRepo.(RegistrationIPQuotaRepository)
	if !ok {
		return RegistrationIPCounts{}, nil
	}
	quota, err := repo.CountUsersByRegisterIP(ctx, registerIP, quotaSince)
	if err != nil {
		return RegistrationIPCounts{}, err
	}
	hourly, err := repo.CountUsersByRegisterIP(ctx, registerIP, hourlySince)
	if err != nil {
		return RegistrationIPCounts{}, err
	}
	return RegistrationIPCounts{Hourly: hourly, Quota: quota}, nil
}

// validateRegistrationIPQuota 在注册预检阶段拦截同一 IP 在 6 小时与 3 天滚动窗口内超额的注册请求。
// 真正的并发兜底由创建用户事务内的复查完成（见 createUserWithRegistrationEmailGuard）。
func (s *AuthService) validateRegistrationIPQuota(ctx context.Context, registerIP string) error {
	limit, since := s.registrationIPQuota(ctx, registerIP)
	monthlyLimit, monthlySince := s.registrationIPMonthlyQuota(ctx, registerIP)
	if limit <= 0 && monthlyLimit <= 0 {
		return nil
	}
	repo, ok := s.userRepo.(RegistrationIPQuotaRepository)
	if !ok {
		// 生产装配必须提供仓储能力；没有数据库的 unit 测试桩保留旧路径。
		if s.entClient != nil {
			return ErrServiceUnavailable
		}
		return nil
	}
	registerIP = strings.TrimSpace(registerIP)
	if limit > 0 {
		count, err := s.registrationIPQuotaCount(ctx, registerIP)
		if err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to count registrations by IP %s: %v", registerIP, err)
			return ErrServiceUnavailable
		}
		if count >= limit {
			logRegistrationIPQuotaRejected(registerIP, count, limit, "precheck", since)
			return BuildRegistrationIPLimitError(limit)
		}
	}
	if monthlyLimit > 0 {
		count, err := repo.CountUsersByRegisterIP(ctx, registerIP, monthlySince)
		if err != nil {
			logger.LegacyPrintf("service.auth", "[Auth] Failed to count monthly registrations by IP %s: %v", registerIP, err)
			return ErrServiceUnavailable
		}
		if count >= monthlyLimit {
			logRegistrationIPQuotaRejected(registerIP, count, monthlyLimit, "precheck-monthly", monthlySince)
			return BuildRegistrationIPMonthlyLimitError(monthlyLimit)
		}
	}
	return nil
}

// registrationIPQuotaCount 优先复用请求上下文里 handler 已算好的双窗口计数（小时限流 + 配额一次 SQL），
// 上下文没有时才单独查一次库。
func (s *AuthService) registrationIPQuotaCount(ctx context.Context, registerIP string) (int, error) {
	if cached, ok := registrationIPCountsFromContext(ctx, registerIP); ok {
		return cached.Quota, nil
	}
	counts, err := s.CountRegistrationIPWindows(ctx, registerIP)
	if err != nil {
		return 0, err
	}
	return counts.Quota, nil
}

func (s *AuthService) createUserWithRegistrationEmailGuard(ctx context.Context, user *User) error {
	if s == nil || s.userRepo == nil {
		return ErrServiceUnavailable
	}
	guard := RegistrationCreateGuard{}
	if ipLimit, ipSince := s.registrationIPQuota(ctx, user.RegisterIP); ipLimit > 0 {
		guard.RegisterIP = strings.TrimSpace(user.RegisterIP)
		guard.RegisterIPLimit = ipLimit
		guard.RegisterIPSince = ipSince
	}
	if monthlyLimit, monthlySince := s.registrationIPMonthlyQuota(ctx, user.RegisterIP); monthlyLimit > 0 {
		guard.RegisterIP = strings.TrimSpace(user.RegisterIP)
		guard.RegisterIPMonthlyLimit = monthlyLimit
		guard.RegisterIPMonthlySince = monthlySince
	}
	whitelist := []string{}
	if s.settingService != nil {
		whitelist = s.settingService.GetRegistrationEmailSuffixWhitelist(ctx)
	}
	domain := RegistrationEmailDomain(user.Email)
	domainWindow := RegistrationEmailDomainQuotaWindowDefault
	if IsRegistrationEmailSuffixLimited(user.Email, whitelist) {
		// 白名单域名豁免配额（2026-12-21 恢复原行为），只有白名单外域名才进入同一事务复查。
		if s.settingService == nil || !s.settingService.IsRegistrationEmailDomainQuotaEnabled(ctx) {
			// 开关关闭时非白名单域名在校验阶段已被拒绝；此处兜底防御设置竞态变更。
			if !IsRegistrationEmailSuffixAllowed(user.Email, whitelist) {
				return buildEmailSuffixNotAllowedError(whitelist)
			}
		} else {
			if domain == "" {
				return buildEmailSuffixNotAllowedError(whitelist)
			}
			guard.EmailDomain = domain
			guard.EmailDomainLimit = s.settingService.GetRegistrationEmailDomainQuotaLimit(ctx)
			var since *time.Time
			domainWindow, since = s.registrationEmailDomainQuotaWindowAndSince(ctx)
			guard.EmailDomainSince = since
		}
	}

	if guard.RegisterIPLimit > 0 || guard.RegisterIPMonthlyLimit > 0 {
		// IP 配额（6 小时档 + 3 天档）必须与建号在同一事务内复查：并发注册可能同时通过预检。
		if quotaRepo, ok := s.userRepo.(RegistrationIPQuotaRepository); ok {
			err := quotaRepo.CreateWithRegistrationGuards(ctx, user, guard)
			if errors.Is(err, ErrRegistrationIPLimit) {
				logRegistrationIPQuotaRejected(guard.RegisterIP, -1, guard.RegisterIPLimit, "create", guard.RegisterIPSince)
			}
			if errors.Is(err, ErrRegistrationIPMonthlyLimit) {
				logRegistrationIPQuotaRejected(guard.RegisterIP, -1, guard.RegisterIPMonthlyLimit, "create-monthly", guard.RegisterIPMonthlySince)
			}
			if errors.Is(err, ErrEmailDomainRegistrationLimit) {
				logRegistrationEmailDomainQuotaRejected(guard.EmailDomain, -1, guard.EmailDomainLimit, domainWindow, "create", "", guard.EmailDomainSince)
			}
			return err
		}
		if s.entClient != nil {
			return ErrServiceUnavailable
		}
		// 无数据库的测试桩：退化为旧路径，预检仍然生效。
	}
	if guard.EmailDomain == "" {
		return s.userRepo.CreateWithEmailAliasGuard(ctx, user)
	}
	quotaRepo, ok := s.userRepo.(RegistrationEmailDomainRepository)
	if !ok {
		if s.entClient != nil {
			return ErrServiceUnavailable
		}
		return s.userRepo.CreateWithEmailAliasGuard(ctx, user)
	}
	err := quotaRepo.CreateWithEmailAliasGuardAndDomainLimit(ctx, user, guard.EmailDomain, guard.EmailDomainLimit, guard.EmailDomainSince)
	if err != nil {
		// 预检通过后仍可能在同一事务内被并发注册挤掉配额，此处补记一次拒绝。
		if errors.Is(err, ErrEmailDomainRegistrationLimit) {
			logRegistrationEmailDomainQuotaRejected(guard.EmailDomain, -1, guard.EmailDomainLimit, domainWindow, "create", "", guard.EmailDomainSince)
		}
		return err
	}
	return nil
}

// createUserAndClaimInvitation 原子化完成“用户创建 + 邀请码占用”。
//
// 背景：邀请码属于一次性凭证，必须保证“一个邀请码最多注册一个账号”。旧实现先检查
// CanUse()、再创建用户、最后才 redeemRepo.Use()（且失败仅记日志），检查与消耗分离且
// 不在同一事务，并发注册可在同一邀请码上同时通过检查并各自创建账号（TOCTOU 竞态）。
//
// 本实现把两者放入同一个数据库事务：
//   - 占用走 redeemRepo.Use 的条件更新（WHERE status='unused'，乐观锁）；
//   - 并发下只有一个事务能占用成功，其余事务回滚——既不产生多余账号，也不让码被烧掉；
//   - 事务回滚同时撤销用户创建，避免“账号已建、码被占用”的中间态。
//
// 无邀请码时保持原单次创建路径（不开事务）；entClient 缺失的异常配置下退化为顺序执行，
// 并发正确性仍由 Use 的条件更新兜底（可能产生孤儿用户，但不会放行第二个注册）。
func (s *AuthService) createUserAndClaimInvitation(ctx context.Context, user *User, invitation *RedeemCode) error {
	commitUser := func(execCtx context.Context) error {
		if err := s.createUserWithRegistrationEmailGuard(execCtx, user); err != nil {
			return err
		}
		if invitation == nil {
			return nil
		}
		// createUserWithRegistrationEmailGuard 会回填 user.ID（applyUserEntityToService），
		// 直接以其原子占用邀请码；占用失败即整体回滚（含用户创建，见 user_repo.create
		// 对外部事务的复用）。
		if err := s.redeemRepo.Use(execCtx, invitation.ID, user.ID); err != nil {
			// 并发下唯一的合法失败路径：另一个注册已占用该码
			logger.LegacyPrintf("service.auth",
				"[Auth] Rejected registration: invitation code %s already claimed (user_id=%d err=%v)",
				invitation.Code, user.ID, err)
			return ErrInvitationCodeInvalid
		}
		return nil
	}

	if invitation == nil {
		return commitUser(ctx)
	}
	if s.entClient == nil {
		return commitUser(ctx)
	}

	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to start registration transaction: %v", err)
		return ErrServiceUnavailable
	}
	defer func() { _ = tx.Rollback() }()
	execCtx := dbent.NewTxContext(ctx, tx)
	if err := commitUser(execCtx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to commit registration transaction: %v", err)
		return ErrServiceUnavailable
	}
	return nil
}

func buildEmailSuffixNotAllowedError(whitelist []string) error {
	if len(whitelist) == 0 {
		return ErrEmailSuffixNotAllowed
	}

	allowed := strings.Join(whitelist, ", ")
	return infraerrors.BadRequest(
		"EMAIL_SUFFIX_NOT_ALLOWED",
		fmt.Sprintf("email suffix is not allowed, allowed suffixes: %s", allowed),
	).WithMetadata(map[string]string{
		"allowed_suffixes":     strings.Join(whitelist, ","),
		"allowed_suffix_count": strconv.Itoa(len(whitelist)),
	})
}

// ValidateToken 验证JWT token并返回用户声明
func (s *AuthService) ValidateToken(tokenString string) (*JWTClaims, error) {
	// 先做长度校验，尽早拒绝异常超长 token，降低 DoS 风险。
	if len(tokenString) > maxTokenLength {
		return nil, ErrTokenTooLarge
	}

	// 使用解析器并限制可接受的签名算法，防止算法混淆。
	parser := jwt.NewParser(jwt.WithValidMethods([]string{
		jwt.SigningMethodHS256.Name,
		jwt.SigningMethodHS384.Name,
		jwt.SigningMethodHS512.Name,
	}))

	// 保留默认 claims 校验（exp/nbf），避免放行过期或未生效的 token。
	token, err := parser.ParseWithClaims(tokenString, &JWTClaims{}, func(token *jwt.Token) (any, error) {
		// 验证签名方法
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(s.cfg.JWT.Secret), nil
	})

	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			// token 过期但仍返回 claims（用于 RefreshToken 等场景）
			// jwt-go 在解析时即使遇到过期错误，token.Claims 仍会被填充
			if claims, ok := token.Claims.(*JWTClaims); ok {
				return claims, ErrTokenExpired
			}
			return nil, ErrTokenExpired
		}
		return nil, ErrInvalidToken
	}

	if claims, ok := token.Claims.(*JWTClaims); ok && token.Valid {
		return claims, nil
	}

	return nil, ErrInvalidToken
}

func randomHexString(byteLength int) (string, error) {
	if byteLength <= 0 {
		byteLength = 16
	}
	buf := make([]byte, byteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func isReservedEmail(email string) bool {
	normalized := strings.ToLower(strings.TrimSpace(email))
	return strings.HasSuffix(normalized, LinuxDoConnectSyntheticEmailDomain) ||
		strings.HasSuffix(normalized, OIDCConnectSyntheticEmailDomain) ||
		strings.HasSuffix(normalized, WeChatConnectSyntheticEmailDomain) ||
		strings.HasSuffix(normalized, DingTalkConnectSyntheticEmailDomain)
}

// GenerateToken 生成JWT access token
// 使用新的access_token_expire_minutes配置项（如果配置了），否则回退到expire_hour。
// 会话指纹（IP/UA）从 ctx 中提取（由 HTTP 入口中间件注入），缺失时生成不带绑定的 token。
func (s *AuthService) GenerateToken(ctx context.Context, user *User) (string, error) {
	sessionID, err := randomHexString(8)
	if err != nil {
		return "", fmt.Errorf("generate session id: %w", err)
	}
	return s.generateAccessToken(user, sessionID, sessionBindingHashFromContext(ctx))
}

// generateAccessToken 生成带会话 ID 与绑定指纹的 access token。
func (s *AuthService) generateAccessToken(user *User, sessionID, bindingHash string) (string, error) {
	now := time.Now()
	var expiresAt time.Time
	if s.cfg.JWT.AccessTokenExpireMinutes > 0 {
		expiresAt = now.Add(time.Duration(s.cfg.JWT.AccessTokenExpireMinutes) * time.Minute)
	} else {
		// 向后兼容：使用旧的expire_hour配置
		expiresAt = now.Add(time.Duration(s.cfg.JWT.ExpireHour) * time.Hour)
	}

	claims := &JWTClaims{
		UserID:       user.ID,
		Email:        user.Email,
		Role:         user.Role,
		TokenVersion: resolvedTokenVersion(user),
		SessionID:    sessionID,
		BindingHash:  bindingHash,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(s.cfg.JWT.Secret))
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}

	return tokenString, nil
}

// GetAccessTokenExpiresIn 返回Access Token的有效期（秒）
// 用于前端设置刷新定时器
func (s *AuthService) GetAccessTokenExpiresIn() int {
	if s.cfg.JWT.AccessTokenExpireMinutes > 0 {
		return s.cfg.JWT.AccessTokenExpireMinutes * 60
	}
	return s.cfg.JWT.ExpireHour * 3600
}

// HashPassword 使用bcrypt加密密码
func (s *AuthService) HashPassword(password string) (string, error) {
	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashedBytes), nil
}

// CheckPassword 验证密码是否匹配
func (s *AuthService) CheckPassword(password, hashedPassword string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password))
	return err == nil
}

// RefreshToken 刷新token
func (s *AuthService) RefreshToken(ctx context.Context, oldTokenString string) (string, error) {
	// 验证旧token（即使过期也允许，用于刷新）
	claims, err := s.ValidateToken(oldTokenString)
	if err != nil && !errors.Is(err, ErrTokenExpired) {
		return "", err
	}

	// 获取最新的用户信息
	user, err := s.userRepo.GetByID(ctx, claims.UserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return "", ErrInvalidToken
		}
		logger.LegacyPrintf("service.auth", "[Auth] Database error refreshing token: %v", err)
		return "", ErrServiceUnavailable
	}

	// 禁用账号允许刷新令牌，否则登录后 60 秒刷新就会把用户踢出控制台。

	// Security: Check TokenVersion to prevent refreshing revoked tokens
	// This ensures tokens issued before a password change cannot be refreshed
	if claims.TokenVersion != resolvedTokenVersion(user) {
		return "", ErrTokenRevoked
	}

	// 会话绑定检查：指纹变化的旧 token 不允许换发新 token。
	if s.settingService != nil && s.settingService.IsSessionBindingEnabled(ctx) && claims.BindingHash != "" {
		if current := sessionBindingHashFromContext(ctx); current != "" && current != claims.BindingHash {
			_ = s.RevokeSessionFamily(ctx, claims.SessionID)
			return "", ErrSessionBindingMismatch
		}
	}

	// 生成新token
	return s.GenerateToken(ctx, user)
}

// IsPasswordResetEnabled 检查是否启用密码重置功能
// 要求：必须同时开启邮件验证且 SMTP 配置正确
func (s *AuthService) IsPasswordResetEnabled(ctx context.Context) bool {
	if s.settingService == nil {
		return false
	}
	// Must have email verification enabled and SMTP configured
	if !s.settingService.IsEmailVerifyEnabled(ctx) {
		return false
	}
	return s.settingService.IsPasswordResetEnabled(ctx)
}

// preparePasswordReset validates the password reset request and returns necessary data
// Returns (siteName, resetURL, shouldProceed)
// shouldProceed is false when we should silently return success (to prevent enumeration)
func (s *AuthService) preparePasswordReset(ctx context.Context, email, frontendBaseURL string) (string, string, bool) {
	// Check if user exists (but don't reveal this to the caller)
	if _, err := s.userRepo.GetByEmail(ctx, email); err != nil {
		if errors.Is(err, ErrUserNotFound) {
			// Security: Log but don't reveal that user doesn't exist
			logger.LegacyPrintf("service.auth", "[Auth] Password reset requested for non-existent email: %s", email)
			return "", "", false
		}
		logger.LegacyPrintf("service.auth", "[Auth] Database error checking email for password reset: %v", err)
		return "", "", false
	}

	// 禁用账号也允许重置密码：用户可以登录控制台但不能调用模型 API，忘记密码时仍需自助恢复。

	// Get site name
	siteName := "Sub2API"
	if s.settingService != nil {
		siteName = s.settingService.GetSiteName(ctx)
	}

	// Build reset URL base
	resetURL := fmt.Sprintf("%s/reset-password", strings.TrimSuffix(frontendBaseURL, "/"))

	return siteName, resetURL, true
}

// RequestPasswordReset 请求密码重置（同步发送）
// Security: Returns the same response regardless of whether the email exists (prevent user enumeration)
func (s *AuthService) RequestPasswordReset(ctx context.Context, email, frontendBaseURL string, locale ...string) error {
	if !s.IsPasswordResetEnabled(ctx) {
		return infraerrors.Forbidden("PASSWORD_RESET_DISABLED", "password reset is not enabled")
	}
	if s.emailService == nil {
		return ErrServiceUnavailable
	}

	siteName, resetURL, shouldProceed := s.preparePasswordReset(ctx, email, frontendBaseURL)
	if !shouldProceed {
		return nil // Silent success to prevent enumeration
	}

	if err := s.emailService.SendPasswordResetEmail(ctx, email, siteName, resetURL, firstEmailLocale(locale)); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to send password reset email to %s: %v", email, err)
		return nil // Silent success to prevent enumeration
	}

	logger.LegacyPrintf("service.auth", "[Auth] Password reset email sent to: %s", email)
	return nil
}

// RequestPasswordResetAsync 异步请求密码重置（队列发送）
// Security: Returns the same response regardless of whether the email exists (prevent user enumeration)
func (s *AuthService) RequestPasswordResetAsync(ctx context.Context, email, frontendBaseURL string, locale ...string) error {
	if !s.IsPasswordResetEnabled(ctx) {
		return infraerrors.Forbidden("PASSWORD_RESET_DISABLED", "password reset is not enabled")
	}
	if s.emailQueueService == nil {
		return ErrServiceUnavailable
	}

	siteName, resetURL, shouldProceed := s.preparePasswordReset(ctx, email, frontendBaseURL)
	if !shouldProceed {
		return nil // Silent success to prevent enumeration
	}

	if err := s.emailQueueService.EnqueuePasswordReset(email, siteName, resetURL, firstEmailLocale(locale)); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to enqueue password reset email for %s: %v", email, err)
		return nil // Silent success to prevent enumeration
	}

	logger.LegacyPrintf("service.auth", "[Auth] Password reset email enqueued for: %s", email)
	return nil
}

// ResetPassword 重置密码
// Security: Increments TokenVersion to invalidate all existing JWT tokens
func (s *AuthService) ResetPassword(ctx context.Context, email, token, newPassword string) error {
	// Check if password reset is enabled
	if !s.IsPasswordResetEnabled(ctx) {
		return infraerrors.Forbidden("PASSWORD_RESET_DISABLED", "password reset is not enabled")
	}

	if s.emailService == nil {
		return ErrServiceUnavailable
	}

	// 先用非破坏性的 Verify 校验 token，并把所有确定性失败分支（查用户、账号状态、
	// 密码哈希）放在消费之前。旧实现先原子 DEL 再校验，DB 抖动或账号停用都会白耗
	// 用户唯一的重置链接，重发还受 30s 冷却与每日发信额度限制。
	if err := s.emailService.VerifyPasswordResetToken(ctx, email, token); err != nil {
		return err
	}

	// Get user
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return ErrInvalidResetToken // Token was valid but user was deleted
		}
		logger.LegacyPrintf("service.auth", "[Auth] Database error getting user for password reset: %v", err)
		return ErrServiceUnavailable
	}

	// 禁用账号也允许完成密码重置（仅限制模型 API 调用，不影响控制台登录）。

	// Hash new password
	hashedPassword, err := s.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	// 一次性 token 仍必须在改密前原子消费（Lua GET+DEL）防并发重放，
	// 紧贴 Update 以把「消费成功但改密失败」的窗口缩到最小。
	if err := s.emailService.ConsumePasswordResetToken(ctx, email, token); err != nil {
		return err
	}

	// Update password and increment TokenVersion
	user.PasswordHash = hashedPassword
	user.TokenVersion++ // Invalidate all existing tokens

	// TokenVersion 无对应数据库列（见 resolvedTokenVersion：由 email+password_hash 指纹推导），
	// 写回 password_hash 本身即可让旧 token 失效。
	if err := s.userRepo.Update(ctx, user, UserUpdateFields{PasswordHash: true}); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Database error updating password for user %d: %v", user.ID, err)
		return ErrServiceUnavailable
	}

	// Also revoke all refresh tokens for this user
	if err := s.RevokeAllUserSessions(ctx, user.ID); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to revoke refresh tokens for user %d: %v", user.ID, err)
		// Don't return error - password was already changed successfully
	}

	logger.LegacyPrintf("service.auth", "[Auth] Password reset successful for user: %s", email)
	return nil
}

// ==================== Refresh Token Methods ====================

// TokenPair 包含Access Token和Refresh Token
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"` // Access Token有效期（秒）
}

// TokenPairWithUser extends TokenPair with user role for backend mode checks
type TokenPairWithUser struct {
	TokenPair
	UserRole string
}

// GenerateTokenPair 生成Access Token和Refresh Token对
// familyID: 可选的Token家族ID，用于Token轮转时保持家族关系
func (s *AuthService) GenerateTokenPair(ctx context.Context, user *User, familyID string) (*TokenPair, error) {
	// 检查 refreshTokenCache 是否可用
	if s.refreshTokenCache == nil {
		return nil, errors.New("refresh token cache not configured")
	}

	// 提前确定家族ID：作为 access token 的会话ID（sid），保证同一会话的
	// access/refresh token 可以互相关联（单会话撤销、step-up 授权绑定）。
	if familyID == "" {
		familyBytes := make([]byte, 16)
		if _, err := rand.Read(familyBytes); err != nil {
			return nil, fmt.Errorf("generate family id: %w", err)
		}
		familyID = hex.EncodeToString(familyBytes)
	}

	// 生成Access Token（携带会话ID与绑定指纹）
	accessToken, err := s.generateAccessToken(user, familyID, sessionBindingHashFromContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	// 生成Refresh Token
	refreshToken, err := s.generateRefreshToken(ctx, user, familyID)
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}

	return &TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    s.GetAccessTokenExpiresIn(),
	}, nil
}

// generateRefreshToken 生成并存储Refresh Token
func (s *AuthService) generateRefreshToken(ctx context.Context, user *User, familyID string) (string, error) {
	// 生成随机Token
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", fmt.Errorf("generate random bytes: %w", err)
	}
	rawToken := refreshTokenPrefix + hex.EncodeToString(tokenBytes)

	// 计算Token哈希（存储哈希而非原始Token）
	tokenHash := hashToken(rawToken)

	// 如果没有提供familyID，生成新的
	if familyID == "" {
		familyBytes := make([]byte, 16)
		if _, err := rand.Read(familyBytes); err != nil {
			return "", fmt.Errorf("generate family id: %w", err)
		}
		familyID = hex.EncodeToString(familyBytes)
	}

	now := time.Now()
	ttl := time.Duration(s.cfg.JWT.RefreshTokenExpireDays) * 24 * time.Hour

	data := &RefreshTokenData{
		UserID:       user.ID,
		TokenVersion: resolvedTokenVersion(user),
		FamilyID:     familyID,
		BindingHash:  sessionBindingHashFromContext(ctx),
		CreatedAt:    now,
		ExpiresAt:    now.Add(ttl),
	}

	// 存储Token数据
	if err := s.refreshTokenCache.StoreRefreshToken(ctx, tokenHash, data, ttl); err != nil {
		return "", fmt.Errorf("store refresh token: %w", err)
	}

	// 添加到用户Token集合
	if err := s.refreshTokenCache.AddToUserTokenSet(ctx, user.ID, tokenHash, ttl); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to add token to user set: %v", err)
		// 不影响主流程
	}

	// 添加到家族Token集合
	if err := s.refreshTokenCache.AddToFamilyTokenSet(ctx, familyID, tokenHash, ttl); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to add token to family set: %v", err)
		// 不影响主流程
	}

	return rawToken, nil
}

// RefreshTokenPair 使用Refresh Token刷新Token对
// 实现Token轮转：每次刷新都会生成新的Refresh Token，旧Token立即失效
func (s *AuthService) RefreshTokenPair(ctx context.Context, refreshToken string) (*TokenPairWithUser, error) {
	// 检查 refreshTokenCache 是否可用
	if s.refreshTokenCache == nil {
		return nil, ErrRefreshTokenInvalid
	}

	// 验证Token格式
	if !strings.HasPrefix(refreshToken, refreshTokenPrefix) {
		return nil, ErrRefreshTokenInvalid
	}

	tokenHash := hashToken(refreshToken)

	// 获取Token数据
	data, err := s.refreshTokenCache.GetRefreshToken(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			// Token不存在，可能是已被使用（Token轮转）或已过期
			logger.LegacyPrintf("service.auth", "[Auth] Refresh token not found, possible reuse attack")
			return nil, ErrRefreshTokenInvalid
		}
		logger.LegacyPrintf("service.auth", "[Auth] Error getting refresh token: %v", err)
		return nil, ErrServiceUnavailable
	}

	// 检查Token是否过期
	if time.Now().After(data.ExpiresAt) {
		// 删除过期Token
		_ = s.refreshTokenCache.DeleteRefreshToken(ctx, tokenHash)
		return nil, ErrRefreshTokenExpired
	}

	// 获取用户信息
	user, err := s.userRepo.GetByID(ctx, data.UserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			// 用户已删除，撤销整个Token家族
			_ = s.refreshTokenCache.DeleteTokenFamily(ctx, data.FamilyID)
			return nil, ErrRefreshTokenInvalid
		}
		logger.LegacyPrintf("service.auth", "[Auth] Database error getting user for token refresh: %v", err)
		return nil, ErrServiceUnavailable
	}

	// 禁用账号不再撤销会话：用户仍可登录控制台查看页面、提工单与充值，
	// 模型 API 调用由 API Key 鉴权链路拦截。

	// 检查TokenVersion（密码更改后所有Token失效）
	if data.TokenVersion != resolvedTokenVersion(user) {
		// TokenVersion不匹配，撤销整个Token家族
		_ = s.refreshTokenCache.DeleteTokenFamily(ctx, data.FamilyID)
		return nil, ErrTokenRevoked
	}

	// 会话绑定检查：IP/UA 任一变化即撤销整个会话家族。
	// data.BindingHash 为空表示功能开启前签发的旧会话，放行并在轮转时补齐绑定。
	if s.settingService != nil && s.settingService.IsSessionBindingEnabled(ctx) && data.BindingHash != "" {
		if current := sessionBindingHashFromContext(ctx); current != "" && current != data.BindingHash {
			_ = s.refreshTokenCache.DeleteTokenFamily(ctx, data.FamilyID)
			logger.LegacyPrintf("service.auth", "[Auth] Session binding mismatch on refresh for user %d, family revoked", data.UserID)
			return nil, ErrSessionBindingMismatch
		}
	}

	// Token轮转：立即使旧Token失效
	if err := s.refreshTokenCache.DeleteRefreshToken(ctx, tokenHash); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to delete old refresh token: %v", err)
		// 继续处理，不影响主流程
	}

	// 生成新的Token对，保持同一个家族ID
	pair, err := s.GenerateTokenPair(ctx, user, data.FamilyID)
	if err != nil {
		return nil, err
	}
	return &TokenPairWithUser{
		TokenPair: *pair,
		UserRole:  user.Role,
	}, nil
}

// RevokeRefreshToken 撤销单个Refresh Token
func (s *AuthService) RevokeRefreshToken(ctx context.Context, refreshToken string) error {
	if s.refreshTokenCache == nil {
		return nil // No-op if cache not configured
	}
	if !strings.HasPrefix(refreshToken, refreshTokenPrefix) {
		return ErrRefreshTokenInvalid
	}

	tokenHash := hashToken(refreshToken)
	return s.refreshTokenCache.DeleteRefreshToken(ctx, tokenHash)
}

// RevokeSessionFamily 撤销单个会话家族（该会话的所有 refresh token）。
// 用于会话绑定失效等单会话级撤销场景，不影响用户的其他设备会话。
func (s *AuthService) RevokeSessionFamily(ctx context.Context, familyID string) error {
	if s.refreshTokenCache == nil || familyID == "" {
		return nil
	}
	return s.refreshTokenCache.DeleteTokenFamily(ctx, familyID)
}

// RevokeAllUserSessions 撤销用户的所有会话（所有Refresh Token）
// 用于密码更改或用户主动登出所有设备
func (s *AuthService) RevokeAllUserSessions(ctx context.Context, userID int64) error {
	if s.refreshTokenCache == nil {
		return nil // No-op if cache not configured
	}
	return s.refreshTokenCache.DeleteUserRefreshTokens(ctx, userID)
}

// RevokeAllUserTokens invalidates both stateless access tokens and refresh sessions.
//
// 注意：users 表没有 token_version 列（resolvedTokenVersion 由 email+password_hash
// 指纹推导），因此对 user.TokenVersion 自增只影响内存副本。之前紧跟其后的整行
// Update 不写任何有效数据，却会用旧快照覆盖并发写入的列，故已移除。
// 会话撤销由下面的 refresh session 清理承担；改密路径通过 password_hash 变化
// 改变指纹，从而使旧 token 失效。
func (s *AuthService) RevokeAllUserTokens(ctx context.Context, userID int64) error {
	if _, err := s.userRepo.GetByID(ctx, userID); err != nil {
		return fmt.Errorf("get user: %w", err)
	}

	if err := s.RevokeAllUserSessions(ctx, userID); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Failed to revoke refresh sessions after token invalidation for user %d: %v", userID, err)
	}
	// A browser JWT can mint a long-lived MCP grant, so revoking every session
	// must also revoke those grants. Fail loudly: the caller can retry.
	if s.mcpGrantRevoker != nil {
		if err := s.mcpGrantRevoker.RevokeAllGrants(ctx, userID); err != nil {
			return fmt.Errorf("revoke MCP grants: %w", err)
		}
	}
	return nil
}

// hashToken 计算Token的SHA256哈希
func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func resolvedTokenVersion(user *User) int64 {
	if user == nil {
		return 0
	}
	if user.TokenVersionResolved {
		return user.TokenVersion
	}

	material := strings.ToLower(strings.TrimSpace(user.Email)) + "\n" + user.PasswordHash
	sum := sha256.Sum256([]byte(material))
	fingerprint := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	return user.TokenVersion ^ fingerprint
}

// snapshotPlatformQuotaDefaults 把 plan.PlatformQuotas 中至少配置了一档限额的平台以
// BulkInsertInitial 形式写入 user_platform_quotas 表。失败 fail-open（仅 warn log）。
func (s *AuthService) snapshotPlatformQuotaDefaults(ctx context.Context, userID int64, plan *signupGrantPlan) error {
	if s.userPlatformQuotaRepo == nil || plan == nil || len(plan.PlatformQuotas) == 0 {
		return nil
	}
	// 平台配额快照是 best-effort（fail-open）：必须脱离调用方事务执行。
	// 否则写入时的任何数据库错误（历史上是新平台尚未加入 user_platform_quotas 的
	// CHECK 约束）都会让整个调用方事务被 Postgres 标记 aborted，把"无关紧要的默认
	// 配额快照"放大成"整笔注册失败"（OAuth pending 路径曾因此 500 → 清 cookie → 404）。
	ctx = dbent.WithoutTx(ctx)
	// 仅为至少配置了一档限额的平台建行：user_platform_quotas 中不存在的行等价于不限额，
	// 三档全空的记录不携带任何可执行的限额。
	records := make([]UserPlatformQuotaRecord, 0, len(plan.PlatformQuotas))
	for platform, q := range plan.PlatformQuotas {
		if !q.HasAnyLimit() {
			continue
		}
		records = append(records, UserPlatformQuotaRecord{
			UserID:          userID,
			Platform:        platform,
			DailyLimitUSD:   q.DailyLimitUSD,
			WeeklyLimitUSD:  q.WeeklyLimitUSD,
			MonthlyLimitUSD: q.MonthlyLimitUSD,
		})
	}
	if len(records) == 0 {
		return nil
	}
	if err := s.userPlatformQuotaRepo.BulkInsertInitial(ctx, records); err != nil {
		logger.LegacyPrintf("service.auth", "[Auth] Warning: snapshot platform quota failed user=%d: %v (fail-open)", userID, err)
		return nil // fail-open：返回 nil，让调用方继续
	}
	return nil
}
