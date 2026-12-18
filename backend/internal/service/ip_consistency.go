package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// IP 一致性风控（IP consistency guard）。
//
// 处置统一为「suspect + 扣到 floor + 邮件」（用户拍板 2026-11-21，不再自动禁用）：
// 滚动窗口内（默认 1 小时单窗口，2026-12-11 由 10min+1h 双窗口合并而来）出现
// ≥ipMarkThreshold(3) 个不同客户端 IP 时：写真实 suspect 标记（进入人工复核队列，
// 同时被待复核冻结闸门拦截网关调用与建 Key）+ 把余额降到只剩 $0.03 + 写调账备注 +
// 给用户发一封通知邮件，并中断本次请求。账号状态不再自动置为 disabled。
//
// 命中真实支付 / 人工复核放行 / IP 白名单的用户整体跳过本风控（见 CheckUser），工单不再豁免。
//
// 两个功能各有独立开关，默认都开启；存量 v1 配置在读取时一次性迁移到 v2，
// 保证升级后线上立即生效（管理员之后再进后台关闭才会写回 v2 配置）。
//
// 覆盖入口：
//   - 注册：同一邮箱在窗口内从不同 IP 反复提交注册 → 拒绝。
//   - 登录：登录成功后按用户维度校验，命中 → 打标扣费并拒绝本次登录。
//   - 控制台：JWT 鉴权后校验。
//   - 模型网关：API Key 鉴权后校验。
//
// 豁免：管理员账号、白名单用户、白名单 IP（支持精确 IP 与 CIDR）。
// 降级：Redis 不可用时放行（fail-open），风控不能反过来把整站打挂；
// 处罚依赖（余额服务/邮件服务）未注入或失败时只记日志，不影响请求。

const (
	// SettingKeyIPConsistencySettings IP 一致性风控配置键
	SettingKeyIPConsistencySettings = "ip_consistency_settings"

	// 单窗口 1 小时：2026-12-11 起由「10min 主窗口 + 1h 长窗口」合并而来。
	// 旧规则中「10min≥3 IP」必然蕴含「1h≥3 IP」，故单窗口行为等价，
	// 但每用户少一个 Redis ZSET key 的读写，省内存与往返。
	defaultIPConsistencyWindowSeconds = 3600 // 1 小时
	minIPConsistencyWindowSeconds     = 60
	maxIPConsistencyWindowSeconds     = 24 * 3600

	// ipMarkThreshold IP 一致性阈值：窗口内达到该数量的不同客户端 IP 即触发统一处置
	// （suspect 标记 + 扣减 + 邮件 + 中断请求）。最近一次调整：标记 4→3、禁用 5→4，
	// 2026-11-21 起取消独立禁用档，3 个 IP 即统一处置。
	ipMarkThreshold = 3

	// ipConsistencySettingsVersion 配置结构版本。v1 只有「标记可疑 + 禁用」且默认关闭；
	// v2 拆成两个独立功能且默认都开。存量 v1 在读取时一次性迁移，保证升级后立即生效。
	ipConsistencySettingsVersion = 2

	// DefaultIPBalancePenaltyFloor 命中 IP 异常处罚后保留的余额（美元）。
	DefaultIPBalancePenaltyFloor = 0.03

	// IPAbnormalityMessage 调账备注与通知邮件正文共用的纯英语文案。
	IPAbnormalityMessage = "The system detected an abnormality in your IP."

	// IPAbnormalityEmailSubject 通知邮件标题（纯英语）。
	IPAbnormalityEmailSubject = "Security notice: unusual IP activity on your account"

	// IPPenaltyRefundType 复核放行时返还流水的 type。刻意不用 admin_balance：
	// SumPositiveBalanceByUser 会把 admin_balance 的正数计入「累计充值」，
	// 返还是归还扣减而非充值，用独立 type 避免污染统计；余额历史按 used_by
	// 查询不过滤 type，返还流水仍然可见。
	IPPenaltyRefundType = "ip_penalty_refund"
	// IPPenaltyRefundCodePrefix 返还流水 code 前缀，拼原扣减流水 id 后天然唯一，
	// 配合唯一约束 + ON CONFLICT DO NOTHING 保证同一条扣减只返还一次。
	IPPenaltyRefundCodePrefix = "RF-"
	// IPPenaltyRefundNotePrefix 返还流水备注前缀（纯英语，管理端与客户端可见）。
	IPPenaltyRefundNotePrefix = "Risk review refund for IP penalty #"

	// ipConsistencyPenaltyCooldown 同一用户的处罚冷却期：窗口滚动或用户充值后，
	// 短时间内不重复扣减、不重复发信。DB 层的条件 UPDATE 是第二重幂等保证。
	ipConsistencyPenaltyCooldown = 24 * time.Hour

	// ipConsistencyUserKeyPrefix 用户维度 Redis key 前缀
	ipConsistencyUserKeyPrefix = "ipguard:user:"
	// ipConsistencyRegisterKeyPrefix 注册邮箱维度 Redis key 前缀
	ipConsistencyRegisterKeyPrefix = "ipguard:register:"
	// ipConsistencyPenaltyKeyPrefix 处罚幂等锁 Redis key 前缀
	ipConsistencyPenaltyKeyPrefix = "ipguard:penalty:"
	// ipClusterAbusePenaltyKeyPrefix 「IP → 多账号」团伙风险的统一扣减幂等键。
	// B4（注册 IP 关联）与 B5（共享 IP 扫描）共用此键，24h 冷却内只扣一次、只发一封邮件。
	ipClusterAbusePenaltyKeyPrefix = "ipguard:ip-cluster-penalty:"
	// ipClusterAbuseBatchSize 单批处置的用户上限：限制单条批量 SQL 与并发处罚规模，
	// 超出部分按批滚动处理，避免一次扫描把 DB / SMTP 打满。
	ipClusterAbuseBatchSize = 200
	// ipClusterAbusePenaltyConcurrency 批量处罚的并发上限（每条处罚含余额写入与 SMTP 发信）。
	ipClusterAbusePenaltyConcurrency = 8
	// ipClusterAbusePenaltyTimeout 单批处罚的整体超时；批量远大于单账号的 15s。
	ipClusterAbusePenaltyTimeout = 3 * time.Minute
	// ipClusterAbuseAsyncTimeout 异步存量回溯处置的整体超时。
	ipClusterAbuseAsyncTimeout = 5 * time.Minute
	// ipInviterFirstUseEvalGatePrefix 被邀请人首用评估的一次性门控键：每个被邀请人
	// 只评估一次邀请人（注册时不再即时评估，见 2026-11-23 拍板）。TTL 取 30 天，
	// 足够覆盖「首用」语义；评估/处罚失败不重复触发，fail-open 不阻断请求。
	ipInviterFirstUseEvalGatePrefix = "ipguard:inviter-firstuse-eval:"
	inviterFirstUseEvalGateTTL      = 30 * 24 * time.Hour
	// ipConsistencyInviterFirstUsePenaltyKeyPrefix 首用时邀请人处罚的独立扣减幂等键：
	// 与被罚邀请人的其它规则隔离，24h 冷却内只扣一次、只发一封邮件。
	ipConsistencyInviterFirstUsePenaltyKeyPrefix = "ipguard:inviter-firstuse-penalty:"
)

// ErrIPConsistencyBlocked IP 一致性校验未通过（注册/登录返回 403）。
var ErrIPConsistencyBlocked = infraerrors.Forbidden(
	"USER_IP_MISMATCH",
	"account restricted: client IP changed within the monitoring window",
)

// IPConsistencySettings IP 一致性风控配置（v2）。
type IPConsistencySettings struct {
	// Enabled 功能A：≥ipMarkThreshold 个 IP 打真实 suspect 标记并中断请求（默认开启）。
	Enabled bool `json:"enabled"`
	// WindowSeconds 滚动窗口秒数（默认 3600，取值区间 60 ~ 86400）。
	// 2026-12-11 起为唯一窗口；旧的 long_window_seconds 已移除。
	WindowSeconds int `json:"window_seconds"`
	// WhitelistUserIDs 豁免的用户 ID 列表
	WhitelistUserIDs []int64 `json:"whitelist_user_ids"`
	// WhitelistIPs 豁免的 IP / CIDR 列表
	WhitelistIPs []string `json:"whitelist_ips"`

	// SchemaVersion 配置结构版本；<2 视为存量 v1，读取时迁移到 v2 默认值。
	SchemaVersion int `json:"schema_version"`
	// BalancePenaltyEnabled 功能B：≥ipMarkThreshold 个 IP 把余额降到 floor + 写备注 + 发通知邮件（默认开启）。
	BalancePenaltyEnabled bool `json:"balance_penalty_enabled"`
	// BalancePenaltyFloor 处罚后保留的余额（默认 0.03，只在当前余额高于它时扣减）。
	BalancePenaltyFloor float64 `json:"balance_penalty_floor"`
	// PenaltyNotifyEmail 处罚确实扣到钱时是否发通知邮件（默认开启）。
	PenaltyNotifyEmail bool `json:"penalty_notify_email"`
}

// DefaultIPConsistencySettings 返回 v2 默认配置：两个功能都开启 + 1 小时单窗口。
func DefaultIPConsistencySettings() *IPConsistencySettings {
	return &IPConsistencySettings{
		Enabled:               true,
		WindowSeconds:         defaultIPConsistencyWindowSeconds,
		SchemaVersion:         ipConsistencySettingsVersion,
		BalancePenaltyEnabled: true,
		BalancePenaltyFloor:   DefaultIPBalancePenaltyFloor,
		PenaltyNotifyEmail:    true,
	}
}

// normalizeIPConsistencySettings 修正非法取值、清理空白项，并把存量 v1 配置升级到 v2。
//
// 迁移语义：v1 的 Enabled 默认 false，很多线上库可能存过显式关闭值；用户已明确要求
// 升级后两个功能都打开且立即生效，因此读取路径直接把 v1 重置为 v2 默认值，只保留
// 窗口与白名单。写入路径（SetIPConsistencySettings）会先把 SchemaVersion 置为 2，
// 因此管理员之后保存的任何选择都不会被这里覆盖。
func normalizeIPConsistencySettings(s *IPConsistencySettings) {
	if s == nil {
		return
	}
	if s.SchemaVersion < ipConsistencySettingsVersion {
		defaults := DefaultIPConsistencySettings()
		defaults.WindowSeconds = s.WindowSeconds
		defaults.WhitelistUserIDs = s.WhitelistUserIDs
		defaults.WhitelistIPs = s.WhitelistIPs
		*s = *defaults
	}
	if s.WindowSeconds <= 0 {
		s.WindowSeconds = defaultIPConsistencyWindowSeconds
	}
	if s.WindowSeconds < minIPConsistencyWindowSeconds {
		s.WindowSeconds = minIPConsistencyWindowSeconds
	}
	if s.WindowSeconds > maxIPConsistencyWindowSeconds {
		s.WindowSeconds = maxIPConsistencyWindowSeconds
	}
	if s.BalancePenaltyFloor <= 0 || s.BalancePenaltyFloor > 100 {
		s.BalancePenaltyFloor = DefaultIPBalancePenaltyFloor
	}
	if len(s.WhitelistIPs) > 0 {
		cleaned := s.WhitelistIPs[:0]
		for _, entry := range s.WhitelistIPs {
			if v := strings.TrimSpace(entry); v != "" {
				cleaned = append(cleaned, v)
			}
		}
		s.WhitelistIPs = cleaned
	}
	s.SchemaVersion = ipConsistencySettingsVersion
}

// validateIPConsistencyWhitelist 校验白名单条目必须是合法 IP 或 CIDR。
func validateIPConsistencyWhitelist(entries []string) error {
	for _, entry := range entries {
		v := strings.TrimSpace(entry)
		if v == "" {
			continue
		}
		if _, err := netip.ParseAddr(v); err == nil {
			continue
		}
		if _, err := netip.ParsePrefix(v); err == nil {
			continue
		}
		return fmt.Errorf("invalid whitelist entry %q: must be an IP address or CIDR", entry)
	}
	return nil
}

// GetIPConsistencySettings 直读 DB（管理端读写路径使用）。
func (s *SettingService) GetIPConsistencySettings(ctx context.Context) (*IPConsistencySettings, error) {
	value, err := s.settingRepo.GetValue(ctx, SettingKeyIPConsistencySettings)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return DefaultIPConsistencySettings(), nil
		}
		return nil, fmt.Errorf("get ip consistency settings: %w", err)
	}
	if strings.TrimSpace(value) == "" {
		return DefaultIPConsistencySettings(), nil
	}

	settings := &IPConsistencySettings{}
	if err := json.Unmarshal([]byte(value), settings); err != nil {
		slog.Warn("failed to unmarshal ip consistency settings, falling back to defaults",
			"error", err, "key", SettingKeyIPConsistencySettings)
		return DefaultIPConsistencySettings(), nil
	}
	normalizeIPConsistencySettings(settings)
	return settings, nil
}

// SetIPConsistencySettings 保存配置并让进程内缓存立即失效。
func (s *SettingService) SetIPConsistencySettings(ctx context.Context, settings *IPConsistencySettings) error {
	if settings == nil {
		return fmt.Errorf("settings cannot be nil")
	}
	if err := validateIPConsistencyWhitelist(settings.WhitelistIPs); err != nil {
		return err
	}
	// 写入路径按 v2 处理：不能让 v1→v2 的强制迁移覆盖管理员本次的显式选择
	// （尤其是主动关闭某个功能）。读取路径才负责把存量 v1 升级成默认全开。
	settings.SchemaVersion = ipConsistencySettingsVersion
	normalizeIPConsistencySettings(settings)

	data, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("marshal ip consistency settings: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyIPConsistencySettings, string(data)); err != nil {
		return err
	}
	s.invalidateCachedSettingValues(SettingKeyIPConsistencySettings)
	return nil
}

// GetIPConsistencySettingsCached 读取配置（进程内缓存，热路径安全）。
// DB 不可用时返回 v2 默认值（两个功能都开启）——与线上默认口径保持一致；
// 真正的 fail-open 由 Redis 窗口读取失败时的降级分支保证。
func (s *SettingService) GetIPConsistencySettingsCached(ctx context.Context) IPConsistencySettings {
	value, found := s.getCachedSettingValue(ctx, SettingKeyIPConsistencySettings)
	if !found || strings.TrimSpace(value) == "" {
		return *DefaultIPConsistencySettings()
	}
	var settings IPConsistencySettings
	if err := json.Unmarshal([]byte(value), &settings); err != nil {
		return *DefaultIPConsistencySettings()
	}
	normalizeIPConsistencySettings(&settings)
	return settings
}

// IPConsistencySettingsProvider 提供 IP 一致性配置（*SettingService 实现）。
type IPConsistencySettingsProvider interface {
	GetIPConsistencySettingsCached(ctx context.Context) IPConsistencySettings
}

// IPConsistencyCache IP 一致性窗口存储（Redis ZSET 实现，见 repository 层）。
type IPConsistencyCache interface {
	// RecordAndListIPs 记录本次 IP 访问并返回窗口内出现过的去重 IP 列表。
	RecordAndListIPs(ctx context.Context, key, clientIP string, now time.Time, window time.Duration) ([]string, error)
	// Clear 清除某个 key 的窗口记录。
	Clear(ctx context.Context, key string) error
}

// RiskExemptionCheck 全局豁免判断能力（由 *RiskExemptionChecker 实现）。
// 独立成窄接口便于测试桩，且同样是可选依赖：未注入时豁免不生效，处罚照常。
type RiskExemptionCheck interface {
	IsExempt(ctx context.Context, userID int64) bool
	Invalidate(userID int64)
}

// NewUserRiskMarker 写入「真实 suspect」标记的能力（由 *AffiliateService 实现）。
// suspect 会触发 RiskAccessBlocked，并在管理端复核队列中可见；与旧 ip_suspect
// 轻标记完全不同的处置档位。独立成窄接口便于测试与可选注入。
type NewUserRiskMarker interface {
	// MarkUserRisk 返回 true 表示本次确实新增了风险证据（等级提升或原因新增），
	// false 表示已是同档且原因已存在（只升不降的重复命中）。调用方据此决定是否记
	// WARN 日志，避免同一账号在同一窗口内每次请求都刷一条「marked suspect」。
	MarkUserRisk(ctx context.Context, userID int64, level string, reasons []string) bool
}

// logRiskMarkEvent 按「是否新增证据」选择日志级别：
//   - 新增 → WARN + audit=true，进运维审计流；
//   - 重复命中 → DEBUG，默认不输出，按需排查时仍可见。
//
// suspect 只升不降，同一账号在窗口内反复命中时重复 WARN 没有信息增量且会刷屏
// （线上 7118/7120 曾在 7 分钟内刷出多条）。
func logRiskMarkEvent(ctx context.Context, newEvidence bool, msg string, args ...any) {
	level := slog.LevelDebug
	if newEvidence {
		level = slog.LevelWarn
	}
	logArgs := make([]any, 0, len(args)+4)
	logArgs = append(logArgs, "audit", newEvidence, "new_evidence", newEvidence)
	logArgs = append(logArgs, args...)
	slog.Log(ctx, level, msg, logArgs...)
}

// IPConsistencyPenaltyLocker 处罚幂等锁（由 repository 的 IP 窗口缓存实现）。
// 独立成可选接口，避免逼所有 IPConsistencyCache 测试桩实现新方法。
type IPConsistencyPenaltyLocker interface {
	TryClaimPenalty(ctx context.Context, key string, ttl time.Duration) (bool, error)
	ReleasePenalty(ctx context.Context, key string) error
}

// InviterFirstUseEvaluator 首用时对邀请人做风险评估的能力（由 *AffiliateService 实现）。
// 返回待罚的邀请人 ID 与命中原因；(0, nil) 表示无邀请人 / 豁免 / 未命中。
type InviterFirstUseEvaluator interface {
	EvaluateInviterFirstUseRisk(ctx context.Context, inviteeID int64) (int64, []string)
}

// IPConsistencyPenalty 处罚执行器（余额 + 调账流水 + 通知邮件）。
type IPConsistencyPenalty interface {
	// ApplyIPBalancePenalty 把余额原子降到 floor、按 notes 写调账流水；
	// notify=true 且确实发生扣减时给用户发通知邮件。未发生扣减则不发信。
	ApplyIPBalancePenalty(ctx context.Context, userID int64, floor float64, notes string, notify bool) error
}

// ipInconsistencyReason 可疑标记写入 risk_reasons 的原因码（逗号追加、幂等）。
const ipInconsistencyReason = "ip_inconsistent"

// IPConsistencyViolationReason 区分网关拒绝原因，保证客户端文案与命中事实一致。
const (
	IPConsistencyViolationReasonIPMismatch       = "ip_mismatch"
	IPConsistencyViolationReasonRegistrationRisk = "registration_risk_first_use"
)

// IPConsistencyViolation 一次风控命中的结果。
type IPConsistencyViolation struct {
	UserID    int64
	CurrentIP string
	KnownIPs  []string
	Reason    string
}

// RegistrationRiskFirstUseGuard 在已认证用户首调时校验注册风险快照。
// 由 *AuthService 实现；未注入时首用强校验静默跳过。
type RegistrationRiskFirstUseGuard interface {
	CheckRegistrationRiskFirstUse(ctx context.Context, userID int64, clientIP, userAgent string) bool
}

// IPConsistencyService IP 一致性风控服务。
type IPConsistencyService struct {
	cache                 IPConsistencyCache
	settingsProvider      IPConsistencySettingsProvider
	penalty               IPConsistencyPenalty
	penaltyLocker         IPConsistencyPenaltyLocker
	exemptionChecker      RiskExemptionCheck
	newUserRiskMarker     NewUserRiskMarker
	inviterRiskEvaluator  InviterFirstUseEvaluator
	registrationRiskGuard RegistrationRiskFirstUseGuard
}

// NewIPConsistencyService 创建 IP 一致性风控服务。
func NewIPConsistencyService(
	cache IPConsistencyCache,
	settingsProvider IPConsistencySettingsProvider,
) *IPConsistencyService {
	return &IPConsistencyService{
		cache:            cache,
		settingsProvider: settingsProvider,
	}
}

// SetPenaltyService 注入减额度处罚执行器与幂等锁（可选依赖）。
// 未注入时功能B 静默跳过、只记录告警，功能A（标记/禁用）照常工作，绝不阻断鉴权。
func (s *IPConsistencyService) SetPenaltyService(penalty IPConsistencyPenalty, locker IPConsistencyPenaltyLocker) {
	if s == nil {
		return
	}
	s.penalty = penalty
	s.penaltyLocker = locker
}

// SetRiskExemptionChecker 注入全局豁免检查器（可选依赖）。
// 未注入时豁免不生效、处罚照常，与注入失败时的行为一致。
func (s *IPConsistencyService) SetRiskExemptionChecker(checker RiskExemptionCheck) {
	if s == nil {
		return
	}
	s.exemptionChecker = checker
}

// SetNewUserRiskMarker 注入真实 suspect 打标器（可选依赖）。
// 未注入时仍会禁用与扣钱，只是复核队列里看不到标记，绝不阻断鉴权。
func (s *IPConsistencyService) SetNewUserRiskMarker(marker NewUserRiskMarker) {
	if s == nil {
		return
	}
	s.newUserRiskMarker = marker
}

// SetInviterRiskEvaluator 注入首用时邀请人风险评估器（可选依赖，由 *AffiliateService 实现）。
// 未注入时首用评估静默跳过，绝不阻断鉴权。
func (s *IPConsistencyService) SetInviterRiskEvaluator(evaluator InviterFirstUseEvaluator) {
	if s == nil {
		return
	}
	s.inviterRiskEvaluator = evaluator
}

// SetRegistrationRiskGuard 注入注册风险快照首用校验（可选依赖）。
func (s *IPConsistencyService) SetRegistrationRiskGuard(guard RegistrationRiskFirstUseGuard) {
	if s == nil {
		return
	}
	s.registrationRiskGuard = guard
}

// CheckUser 记录并校验已认证用户的客户端 IP 一致性（单窗口，默认 1 小时）。
// 返回 nil 表示放行；返回非 nil 表示窗口内命中 ≥ipMarkThreshold 个不同 IP，
// 已写真实 suspect 标记、触发扣减并中断本次请求。
func (s *IPConsistencyService) CheckUser(ctx context.Context, userID int64, role, clientIP string) *IPConsistencyViolation {
	if s == nil || s.cache == nil || s.settingsProvider == nil || userID <= 0 {
		return nil
	}
	settings := s.settingsProvider.GetIPConsistencySettingsCached(ctx)
	// 两个功能都关时完全跳过，连 Redis 往返都省掉。
	if !settings.Enabled && !settings.BalancePenaltyEnabled {
		return nil
	}
	// 管理员账号豁免，避免把管理员自己锁在后台之外。
	if role == RoleAdmin {
		return nil
	}
	if containsInt64(settings.WhitelistUserIDs, userID) {
		return nil
	}

	clientIP = normalizeClientIP(clientIP)
	if clientIP == "" || ipWhitelisted(clientIP, settings.WhitelistIPs) {
		return nil
	}
	// 全局豁免：真实支付 / 人工复核放行 / IP 白名单命中者，跳过一切自动处罚
	// （suspect 标记 + 扣减）。白名单已在上面判断；这里查付费与复核豁免，工单不再豁免。
	if s.exemptionChecker != nil && s.exemptionChecker.IsExempt(ctx, userID) {
		return nil
	}

	// 注册风险快照首用强校验：只有注册时命中高风险集群的账号才比对 IP 段 / UA。
	// 普通用户与 VPN 注册后换网络使用不因 IP 不一致被单独阻断，避免误伤。
	if s.registrationRiskGuard != nil {
		userAgent := ""
		if binding := SessionBindingFromContext(ctx); binding != nil {
			userAgent = binding.UserAgent
		}
		if s.registrationRiskGuard.CheckRegistrationRiskFirstUse(ctx, userID, clientIP, userAgent) {
			s.markClusterSuspects(ctx, []int64{userID}, RegistrationRiskFirstUseReason)
			return &IPConsistencyViolation{
				UserID:    userID,
				CurrentIP: clientIP,
				Reason:    IPConsistencyViolationReasonRegistrationRisk,
			}
		}
	}

	// 单窗口（默认 1 小时）计数：2026-12-11 起合并旧的 10min + 1h 双窗口。
	// 处罚幂等键（24h 冷却）保证同一次滥用只扣一次钱、只发一封邮件。
	mainKey := ipConsistencyUserKeyPrefix + fmt.Sprintf("%d", userID)
	ips, err := s.cache.RecordAndListIPs(ctx, mainKey, clientIP, time.Now(), time.Duration(settings.WindowSeconds)*time.Second)
	if err != nil {
		// 降级放行：Redis 故障不应导致整站 403。
		slog.Warn("ip consistency check skipped: cache unavailable", "user_id", userID, "error", err)
		return nil
	}

	if len(ips) < ipMarkThreshold {
		return nil
	}
	hitIPs := ips
	hitWindow := settings.WindowSeconds

	// 功能B：扣到 floor + 通知邮件。幂等锁保证一个冷却期内只扣一次、只发一封信。
	if settings.BalancePenaltyEnabled {
		s.scheduleBalancePenalty(ctx, userID, settings)
	}

	// 功能A：写真实 suspect 标记（进人工复核队列，并由待复核冻结闸门拦截后续调用），
	// 中断本次请求。不再自动禁用账号（用户拍板 2026-11-21）。
	if settings.Enabled {
		newEvidence := s.newUserRiskMarker == nil
		if s.newUserRiskMarker != nil {
			newEvidence = s.newUserRiskMarker.MarkUserRisk(ctx, userID, AffiliateRiskLevelSuspect, []string{ipInconsistencyReason})
		}
		// 同一账号在 1h 窗口内每次请求都会命中这条规则，但 suspect 只升不降，
		// 重复 WARN 既无信息增量又刷屏。只在状态跃迁时记审计级 WARN，重复命中降级 DEBUG。
		logRiskMarkEvent(ctx, newEvidence, "user marked suspect: threshold client ips within monitoring window",
			"user_id", userID,
			"current_ip", clientIP,
			"known_ips", hitIPs,
			"window_seconds", hitWindow,
		)
		return &IPConsistencyViolation{
			UserID:    userID,
			CurrentIP: clientIP,
			KnownIPs:  hitIPs,
			Reason:    IPConsistencyViolationReasonIPMismatch,
		}
	}
	return nil
}

// scheduleBalancePenalty 抢到幂等锁后异步执行处罚。
// CheckUser 位于登录 / JWT / API Key 鉴权热路径，DB 写入与 SMTP 绝不能同步执行。
func (s *IPConsistencyService) scheduleBalancePenalty(ctx context.Context, userID int64, settings IPConsistencySettings) {
	s.scheduleBalancePenaltyWithKey(ctx, userID, settings.BalancePenaltyFloor, settings.PenaltyNotifyEmail,
		ipConsistencyPenaltyKeyPrefix+fmt.Sprintf("%d", userID))
}

// IPClusterAbuseMarker 「IP → 多账号」团伙风险的统一处置入口。
// B4（注册 IP 关联）与 B5（共享 IP 扫描）共用此接口，保证处置路径完全一致。
type IPClusterAbuseMarker interface {
	MarkIPClusterAbuse(ctx context.Context, userIDs []int64, reason string)
}

// NewUserRiskBatchMarker 批量写同一等级风险标记的能力（由 *AffiliateService 实现）。
// 未实现时回退逐用户 MarkUserRisk，保证旧测试桩与旧装配仍可用。
type NewUserRiskBatchMarker interface {
	MarkUserRiskBatch(ctx context.Context, userIDs []int64, level string, reasons []string)
}

// RiskExemptionBatchCheck 批量豁免判断能力（由 *RiskExemptionChecker 实现）。
// 未实现时回退逐用户 IsExempt，语义保持一致。
type RiskExemptionBatchCheck interface {
	// ExcludeExempt 返回 userIDs 中未被豁免（仍需处置）的子集。
	ExcludeExempt(ctx context.Context, userIDs []int64) []int64
}

// MarkIPClusterAbuse 是「IP → 多账号」团伙风险的统一处置内核（B4/B5 合并）。
//
// 批量语义（避免逐用户往返）：
//  1. 去重后按 ipClusterAbuseBatchSize 分批，单批上限避免超大 SQL 与并发爆发；
//  2. 每批一次性排除豁免用户（进程内缓存 + 单条批量 SQL）；
//  3. 每批一次批量写入 suspect（只升不降）；
//  4. 每批只起一个后台 goroutine，内部按 ipClusterAbusePenaltyConcurrency 并发扣费 + 邮件，
//     统一幂等键 ipguard:ip-cluster-penalty:<userID> 保证 24h 冷却内只扣一次。
//
// 同步执行，供需要立即生效的调用方（注册新号）使用。
func (s *IPConsistencyService) MarkIPClusterAbuse(ctx context.Context, userIDs []int64, reason string) {
	if s == nil {
		return
	}
	s.applyIPClusterAbuse(ctx, userIDs, reason)
}

// MarkIPClusterAbuseAsync 异步处置（存量账号回溯补打标），不阻塞注册 / 扫描主循环。
// 客户端断连不影响处置完成（context.WithoutCancel）。
func (s *IPConsistencyService) MarkIPClusterAbuseAsync(ctx context.Context, userIDs []int64, reason string) {
	if s == nil {
		return
	}
	ids := normalizeIPClusterAbuseUserIDs(userIDs)
	if len(ids) == 0 {
		return
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ipClusterAbuseAsyncTimeout)
		defer cancel()
		s.applyIPClusterAbuse(bgCtx, ids, reason)
	}()
}

func (s *IPConsistencyService) applyIPClusterAbuse(ctx context.Context, userIDs []int64, reason string) {
	ids := normalizeIPClusterAbuseUserIDs(userIDs)
	if len(ids) == 0 {
		return
	}
	settings := *DefaultIPConsistencySettings()
	if s.settingsProvider != nil {
		settings = s.settingsProvider.GetIPConsistencySettingsCached(ctx)
	}
	for start := 0; start < len(ids); start += ipClusterAbuseBatchSize {
		end := start + ipClusterAbuseBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		batch := s.excludeExempt(ctx, ids[start:end])
		if len(batch) == 0 {
			continue
		}
		s.markClusterSuspects(ctx, batch, reason)
		s.scheduleClusterAbusePenalties(ctx, batch, settings.BalancePenaltyFloor, settings.PenaltyNotifyEmail)
	}
}

// normalizeIPClusterAbuseUserIDs 去重并过滤非法 ID，保持首次出现顺序。
func normalizeIPClusterAbuseUserIDs(userIDs []int64) []int64 {
	if len(userIDs) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(userIDs))
	out := make([]int64, 0, len(userIDs))
	for _, id := range userIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// excludeExempt 批量排除豁免用户；优先走批量接口，未实现时回退逐用户判断。
func (s *IPConsistencyService) excludeExempt(ctx context.Context, userIDs []int64) []int64 {
	if s.exemptionChecker == nil {
		return userIDs
	}
	if batch, ok := s.exemptionChecker.(RiskExemptionBatchCheck); ok {
		return batch.ExcludeExempt(ctx, userIDs)
	}
	out := make([]int64, 0, len(userIDs))
	for _, id := range userIDs {
		if s.exemptionChecker.IsExempt(ctx, id) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// markClusterSuspects 批量写入 suspect；未实现批量接口时回退逐用户写入。
func (s *IPConsistencyService) markClusterSuspects(ctx context.Context, userIDs []int64, reason string) {
	if s.newUserRiskMarker == nil || len(userIDs) == 0 {
		return
	}
	if batch, ok := s.newUserRiskMarker.(NewUserRiskBatchMarker); ok {
		batch.MarkUserRiskBatch(ctx, userIDs, AffiliateRiskLevelSuspect, []string{reason})
		logRiskMarkEvent(ctx, true, "users marked suspect: ip cluster abuse",
			"users", len(userIDs), "reason", reason)
		return
	}
	for _, userID := range userIDs {
		s.newUserRiskMarker.MarkUserRisk(ctx, userID, AffiliateRiskLevelSuspect, []string{reason})
	}
}

// scheduleClusterAbusePenalties 为一个批次统一调度扣费：只起一个后台 goroutine，
// 内部按并发上限执行，避免「候选人数 = goroutine 数」的瞬时爆发。
func (s *IPConsistencyService) scheduleClusterAbusePenalties(ctx context.Context, userIDs []int64, floor float64, notify bool) {
	if len(userIDs) == 0 {
		return
	}
	if s.penalty == nil || s.penaltyLocker == nil {
		slog.Warn("ip cluster penalty skipped: penalty dependencies not wired",
			"audit", true, "users", len(userIDs))
		return
	}
	penalty := s.penalty
	locker := s.penaltyLocker
	go func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ipClusterAbusePenaltyTimeout)
		defer cancel()
		sem := make(chan struct{}, ipClusterAbusePenaltyConcurrency)
		var wg sync.WaitGroup
		for _, userID := range userIDs {
			key := ipClusterAbusePenaltyKeyPrefix + fmt.Sprintf("%d", userID)
			claimed, err := locker.TryClaimPenalty(bgCtx, key, ipConsistencyPenaltyCooldown)
			if err != nil {
				// 锁不可用时不处罚（fail-open），下次扫描仍有机会重试。
				slog.Warn("ip cluster penalty claim failed", "user_id", userID, "error", err)
				continue
			}
			if !claimed {
				continue // 冷却期内已处罚过
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(userID int64, key string) {
				defer wg.Done()
				defer func() { <-sem }()
				if err := penalty.ApplyIPBalancePenalty(bgCtx, userID, floor, IPAbnormalityMessage, notify); err != nil {
					slog.Error("ip cluster penalty failed",
						"audit", true, "user_id", userID, "error", err)
					// 与单用户调度一致：余额/流水失败释放锁以便重试；释放用独立 context，
					// bgCtx 可能刚好因整体超时被取消。
					releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer releaseCancel()
					if releaseErr := locker.ReleasePenalty(releaseCtx, key); releaseErr != nil {
						slog.Warn("ip cluster penalty lock release failed",
							"user_id", userID, "error", releaseErr)
					}
				}
			}(userID, key)
		}
		wg.Wait()
	}()
}

// EvaluateInviterRiskOnFirstUse 被邀请人首次调用 API 时的邀请人风险评估（用户拍板 2026-11-23）。
//
// 与注册阶段的即时评估不同：注册时不再打标/扣款/邮件，等到被邀请人真正使用服务时
// 才评估其邀请人，且只罚邀请人——被邀请人很可能是正常用户，绝不因邀请关系受罚。
//
// 执行顺序：
//  1. 一次性门控：每个被邀请人只评估一次（Redis SETNX + 30 天 TTL），避免递归 CTE
//     查询落在每次 API 调用的热路径上；
//  2. 邀请人风险判定（委托 AffiliateService：24h>5 / 累计>10 / 链深≥4 / 邮箱>25 / 旧规则）；
//  3. 全局豁免（真实支付 / 人工复核放行，工单不豁免）与充值豁免（评估器内）；
//  4. 命中则给邀请人打 suspect + 走独立幂等键异步扣到 floor + 邮件。
//
// 全程非阻断、fail-open：任何依赖缺失或失败都只影响处罚本身，不影响被邀请人的请求。
func (s *IPConsistencyService) EvaluateInviterRiskOnFirstUse(ctx context.Context, inviteeID int64) {
	if s == nil || s.inviterRiskEvaluator == nil || s.penaltyLocker == nil || inviteeID <= 0 {
		return
	}
	gateKey := ipInviterFirstUseEvalGatePrefix + fmt.Sprintf("%d", inviteeID)
	claimed, err := s.penaltyLocker.TryClaimPenalty(ctx, gateKey, inviterFirstUseEvalGateTTL)
	if err != nil {
		slog.Warn("inviter first-use eval gate unavailable", "user_id", inviteeID, "error", err)
		return
	}
	if !claimed {
		return // 已评估过（或 30 天内评估过），不重复查库
	}

	// 评估含递归 CTE + 多次查库，与扣款一样异步执行，绝不拖慢鉴权热路径；
	// 客户端断连不影响评估完成（context.WithoutCancel）。
	go func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		inviterID, reasons := s.inviterRiskEvaluator.EvaluateInviterFirstUseRisk(bgCtx, inviteeID)
		if inviterID <= 0 || len(reasons) == 0 {
			return
		}
		// 付费 / 复核豁免针对「被处罚的邀请人」；与评估器内的充值豁免互补。
		if s.exemptionChecker != nil && s.exemptionChecker.IsExempt(bgCtx, inviterID) {
			return
		}
		if s.newUserRiskMarker != nil {
			s.newUserRiskMarker.MarkUserRisk(bgCtx, inviterID, AffiliateRiskLevelSuspect, reasons)
		}
		floor := DefaultIPBalancePenaltyFloor
		if s.settingsProvider != nil {
			floor = s.settingsProvider.GetIPConsistencySettingsCached(bgCtx).BalancePenaltyFloor
		}
		// 邀请人处罚属于邀请行为风控：处罚服务自带的邮件是笼统的「IP 异常」文案，
		// 用户要求改成具体的邀请风险提醒，因此这里关掉它，改发邀请风险双语邮件。
		// dedupe=true：同一邀请人 24h 内最多一封（Redis SETNX 去重）。
		if sender, ok := s.newUserRiskMarker.(AffiliateRiskEmailSender); ok {
			sender.SendInviteRiskEmails(bgCtx, true, inviterID)
		}
		s.scheduleBalancePenaltyWithKey(bgCtx, inviterID, floor, false,
			ipConsistencyInviterFirstUsePenaltyKeyPrefix+fmt.Sprintf("%d", inviterID))
	}()
}

// scheduleBalancePenaltyWithKey 是处罚调度的唯一实现；不同规则通过不同 key 隔离幂等。
func (s *IPConsistencyService) scheduleBalancePenaltyWithKey(ctx context.Context, userID int64, floor float64, notify bool, key string) {
	if s.penalty == nil || s.penaltyLocker == nil {
		slog.Warn("ip balance penalty skipped: penalty dependencies not wired",
			"audit", true, "user_id", userID)
		return
	}
	claimed, err := s.penaltyLocker.TryClaimPenalty(ctx, key, ipConsistencyPenaltyCooldown)
	if err != nil {
		// 锁不可用时不处罚，也不阻断请求（fail-open）；下次请求仍有机会重试。
		slog.Warn("ip balance penalty skipped: lock unavailable",
			"user_id", userID, "error", err)
		return
	}
	if !claimed {
		return // 冷却期内已处罚过
	}
	// 邮件失败不算失败（见处罚服务），不释放锁。
	penalty := s.penalty
	locker := s.penaltyLocker
	go func() {
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if err := penalty.ApplyIPBalancePenalty(bgCtx, userID, floor, IPAbnormalityMessage, notify); err != nil {
			slog.Error("ip balance penalty failed",
				"audit", true, "user_id", userID, "error", err)
			// 余额/流水失败时释放锁，让后续请求可以重试；邮件失败不算失败（见处罚服务）。
			// 释放用独立 context：bgCtx 可能刚好因 15s 超时被取消，导致锁白留 24 小时。
			releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer releaseCancel()
			if releaseErr := locker.ReleasePenalty(releaseCtx, key); releaseErr != nil {
				slog.Warn("ip balance penalty lock release failed",
					"user_id", userID, "error", releaseErr)
			}
		}
	}()
}

// CheckRegistration 校验同一注册邮箱在窗口内的 IP 一致性。
// 返回 nil 放行；返回 ErrIPConsistencyBlocked 表示拒绝注册。
func (s *IPConsistencyService) CheckRegistration(ctx context.Context, email, clientIP string) error {
	if s == nil || s.cache == nil || s.settingsProvider == nil {
		return nil
	}
	settings := s.settingsProvider.GetIPConsistencySettingsCached(ctx)
	if !settings.Enabled {
		return nil
	}
	clientIP = normalizeClientIP(clientIP)
	if clientIP == "" || ipWhitelisted(clientIP, settings.WhitelistIPs) {
		return nil
	}

	key := ipConsistencyRegisterKey(email)
	ips, err := s.cache.RecordAndListIPs(ctx, key, clientIP, time.Now(), time.Duration(settings.WindowSeconds)*time.Second)
	if err != nil {
		slog.Warn("registration ip consistency check skipped: cache unavailable", "error", err)
		return nil
	}
	if len(ips) <= 1 {
		return nil
	}
	slog.Warn("registration rejected: client ip changed within monitoring window",
		"audit", true,
		"current_ip", clientIP,
		"known_ips", ips,
		"window_seconds", settings.WindowSeconds,
	)
	return ErrIPConsistencyBlocked
}

// RecordUserIP 把账号的首次 IP（如注册 IP）写入用户维度窗口，
// 让后续登录/控制台/API 访问能与之比对。
func (s *IPConsistencyService) RecordUserIP(ctx context.Context, userID int64, clientIP string) {
	if s == nil || s.cache == nil || s.settingsProvider == nil || userID <= 0 {
		return
	}
	settings := s.settingsProvider.GetIPConsistencySettingsCached(ctx)
	// 两个功能任一开启都要记录首次 IP，否则功能B 单独开启时窗口会少算一个 IP。
	if !settings.Enabled && !settings.BalancePenaltyEnabled {
		return
	}
	clientIP = normalizeClientIP(clientIP)
	if clientIP == "" {
		return
	}
	key := ipConsistencyUserKeyPrefix + fmt.Sprintf("%d", userID)
	if _, err := s.cache.RecordAndListIPs(ctx, key, clientIP, time.Now(), time.Duration(settings.WindowSeconds)*time.Second); err != nil {
		slog.Warn("failed to record registration ip", "user_id", userID, "error", err)
	}
}

// ipConsistencyRegisterKey 生成注册邮箱维度 key（对邮箱做哈希，避免明文落 Redis）。
func ipConsistencyRegisterKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return ipConsistencyRegisterKeyPrefix + hex.EncodeToString(sum[:16])
}

// clientIPFromContext 读取 SessionBindingContext 注入的客户端 IP。
func clientIPFromContext(ctx context.Context) string {
	if binding := SessionBindingFromContext(ctx); binding != nil {
		return binding.IP
	}
	return ""
}

// normalizeClientIP 规范化客户端 IP：去空白、IPv4-mapped IPv6 还原为 IPv4。
func normalizeClientIP(clientIP string) string {
	v := strings.TrimSpace(clientIP)
	if v == "" {
		return ""
	}
	if addr, err := netip.ParseAddr(v); err == nil {
		return addr.Unmap().String()
	}
	return v
}

// ipWhitelisted 判断客户端 IP 是否命中白名单（精确 IP 或 CIDR）。
func ipWhitelisted(clientIP string, whitelist []string) bool {
	if len(whitelist) == 0 {
		return false
	}
	addr, err := netip.ParseAddr(clientIP)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, entry := range whitelist {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			if prefix.Contains(addr) {
				return true
			}
			continue
		}
		if allowed, err := netip.ParseAddr(entry); err == nil && allowed.Unmap() == addr {
			return true
		}
	}
	return false
}
