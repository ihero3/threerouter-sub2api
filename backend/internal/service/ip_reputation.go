package service

import (
	"context"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 垃圾 IP 库（IP reputation registry）。
//
// 目的：代理池能让每次注册换一个出口 IP，单 IP 配额失效；但被封禁/判风险的账号
// 用过的 IP 是稳定可沉淀的资产。把禁用账号的全部网络痕迹入库，后续注册命中即拒绝，
// 阻断「同一批人换邮箱换 IP 继续薅免费额度」。
//
// 数据流：
//   用户被禁用（管理员操作 / 风控处置）
//     → IngestUserNetwork 汇总该用户在 users.register_ip、usage_logs.ip_address、
//       registration_device_fingerprints.register_ip 三处的 IP
//     → 写 risk_ip_blacklist（IP 结论）与 risk_ip_user_links（IP × 用户 证据）
//   新用户注册
//     → CheckRegistrationIP 精确查一次主键索引
//     → status=active 且 evidence_users ≥ 阈值 → 403 拒绝，并累加 hit_count
//
// 边界与取舍：
//   - 只登记公网 IP。回环/内网/链路本地一律跳过，避免反向代理配置异常时把
//     127.0.0.1 这类地址写进库、把整站注册封死。
//   - 查询失败 fail-open：IP 库故障不能连带让注册不可用，只记录告警。
//   - 误伤可人工放行：把 status 改成 released，证据保留但不再拦截。
//   - NAT / 校园网共用出口确实可能被牵连，阈值做成可配置（默认 1 个禁用用户
//     即拦截），出现误伤时调高阈值即可，不需要改代码。

const (
	// SettingKeyRegistrationIPBlacklistEnabled 注册 IP 黑名单总开关（默认开启）。
	SettingKeyRegistrationIPBlacklistEnabled = "registration_ip_blacklist_enabled"
	// SettingKeyRegistrationIPBlacklistMinUsers 触发拦截所需的最少禁用用户数（默认 1）。
	SettingKeyRegistrationIPBlacklistMinUsers = "registration_ip_blacklist_min_disabled_users"

	riskIPBlacklistDefaultMinUsers = 1
	riskIPBlacklistMaxMinUsers     = 10

	// RiskIPStatusActive 命中即拒绝；RiskIPStatusReleased 保留证据但放行。
	RiskIPStatusActive   = "active"
	RiskIPStatusReleased = "released"

	// 入库原因/来源枚举。
	RiskIPReasonDisabledUser = "disabled_user"
	// RiskIPReasonRiskUser 被判风险（suspect / abnormal）但尚未禁用（或已禁用）的账号。
	RiskIPReasonRiskUser     = "risk_user"
	RiskIPReasonClusterAbuse = "cluster_abuse"
	RiskIPReasonManual       = "manual"
	RiskIPSourceAdminDisable = "admin_disable"
	RiskIPSourceAutoRisk     = "auto_risk"
	RiskIPSourceManual       = "manual"
	RiskIPSourceBackfill     = "backfill"

	// riskIPIngestTimeout 单次入库（含多表汇总）的超时上限。
	riskIPIngestTimeout = 30 * time.Second
)

// ErrRegistrationIPBlacklisted 注册 IP 命中垃圾 IP 库。
// 文案纯英文（客户端可见），不暴露「你这台机器被封过几个号」这类细节。
var ErrRegistrationIPBlacklisted = infraerrors.Forbidden(
	"REGISTRATION_IP_BLOCKED",
	"registration is not available from this network; please switch networks or contact support",
)

// RiskIPUpsert 一次批量入库的单元。
type RiskIPUpsert struct {
	IP     string
	Reason string
	Source string
}

// RiskIPBackfillTarget 回溯入库的一个目标用户，Reason 按「禁用账号 / 仅判风险账号」区分。
type RiskIPBackfillTarget struct {
	UserID int64
	Reason string
}

// RiskIPBlacklistEntry IP 库单行。
type RiskIPBlacklistEntry struct {
	IP            string
	Status        string
	Reason        string
	Source        string
	EvidenceUsers int
	HitCount      int
	// AttemptCount 该 IP 在注册路径被策略拒绝的累计次数（24h 滚动，见 IncrementRiskIPAttempt）。
	AttemptCount int
	Note         string
	CreatedAt    time.Time
	LastHitAt    *time.Time
}

// RiskIPListFilter 管理端查询条件。Page 从 1 开始。
type RiskIPListFilter struct {
	Status   string
	Query    string
	Page     int
	PageSize int
}

// IPReputationRepository IP 库的持久化能力。
// 与其它风控仓储一样采用可选接口：单测桩不实现时风控自动跳过。
type IPReputationRepository interface {
	CollectUserNetworkIPs(ctx context.Context, userID int64) ([]string, error)
	UpsertRiskIPBlacklist(ctx context.Context, entries []RiskIPUpsert) error
	AddRiskIPUserLinks(ctx context.Context, ips []string, userID int64, reason, source string) error
	RefreshRiskIPEvidenceCount(ctx context.Context, ips []string) error
	GetRiskIPBlacklist(ctx context.Context, ip string) (*RiskIPBlacklistEntry, error)
	IncrementRiskIPHit(ctx context.Context, ip string) error
	ListRiskIPBlacklist(ctx context.Context, filter RiskIPListFilter) ([]RiskIPBlacklistEntry, int, error)
	UpdateRiskIPBlacklistStatus(ctx context.Context, ip, status, note string) error
	ListRiskIPBackfillTargets(ctx context.Context, limit int) ([]RiskIPBackfillTarget, error)
}

// IPReputationService 垃圾 IP 库服务。
type IPReputationService struct {
	repo           IPReputationRepository
	settingService *SettingService
}

// NewIPReputationService 创建垃圾 IP 库服务。
func NewIPReputationService(repo IPReputationRepository, settingService *SettingService) *IPReputationService {
	return &IPReputationService{repo: repo, settingService: settingService}
}

// NormalizeRiskIP 规范化 IP 并过滤掉不该入库的地址。
// 返回 false 表示该地址不参与黑名单（非法、回环、内网、链路本地、未指定地址）。
func NormalizeRiskIP(raw string) (string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return "", false
	}
	return addr.String(), true
}

// RegistrationIPBlacklistEnabled 注册 IP 黑名单是否开启（默认开启）。
func (s *SettingService) RegistrationIPBlacklistEnabled(ctx context.Context) bool {
	if s == nil {
		return true
	}
	raw, found := s.getCachedSettingValue(ctx, SettingKeyRegistrationIPBlacklistEnabled)
	if !found || strings.TrimSpace(raw) == "" {
		return true
	}
	enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	return enabled
}

// RegistrationIPBlacklistMinUsers 触发拦截所需的最少禁用用户数。
// 缺失/非法时回退默认值 1；超出 [1, 10] 时收敛到区间边界。
func (s *SettingService) RegistrationIPBlacklistMinUsers(ctx context.Context) int {
	if s == nil {
		return riskIPBlacklistDefaultMinUsers
	}
	raw, found := s.getCachedSettingValue(ctx, SettingKeyRegistrationIPBlacklistMinUsers)
	if !found {
		return riskIPBlacklistDefaultMinUsers
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return riskIPBlacklistDefaultMinUsers
	}
	if value < 1 {
		return 1
	}
	if value > riskIPBlacklistMaxMinUsers {
		return riskIPBlacklistMaxMinUsers
	}
	return value
}

func (s *IPReputationService) minEvidenceUsers(ctx context.Context) int {
	if s == nil || s.settingService == nil {
		return riskIPBlacklistDefaultMinUsers
	}
	return s.settingService.RegistrationIPBlacklistMinUsers(ctx)
}

func (s *IPReputationService) enabled(ctx context.Context) bool {
	if s == nil || s.repo == nil {
		return false
	}
	if s.settingService == nil {
		return true
	}
	return s.settingService.RegistrationIPBlacklistEnabled(ctx)
}

// CheckRegistrationIP 注册/发码前的 IP 库校验。
// 命中 active 且证据数达阈值的 IP → 返回 ErrRegistrationIPBlacklisted。
// 存储异常时 fail-open（记录告警），不因为 IP 库故障让全站无法注册。
func (s *IPReputationService) CheckRegistrationIP(ctx context.Context, rawIP string) error {
	if !s.enabled(ctx) {
		return nil
	}
	ip, ok := NormalizeRiskIP(rawIP)
	if !ok {
		return nil
	}
	entry, err := s.repo.GetRiskIPBlacklist(ctx, ip)
	if err != nil {
		slog.Warn("risk_ip.lookup_failed", "component", "service.ip_reputation", "ip", ip, "error", err)
		return nil
	}
	if entry == nil || entry.Status != RiskIPStatusActive {
		return nil
	}
	// 两条独立的入库口径，任一达标即拦截：
	//   1) 有证据：这个 IP 被 N 个禁用/风险账号用过（assets 型，长期有效）；
	//   2) 有累计：这个 IP 在注册路径被拒过 N 次（对抗型，24h 滚动）。
	// 只有 1) 会漏掉「每次都换域名、从没被真正禁用过」的代理池，
	// 只有 2) 会误伤偶发手滑的用户——所以两条并存，各自用各自的阈值。
	evidenceHit := entry.EvidenceUsers >= s.minEvidenceUsers(ctx)
	attemptLimit := riskIPAttemptDefaultLimit
	if s.settingService != nil {
		attemptLimit = s.settingService.RegistrationIPAttemptLimit(ctx)
	}
	attemptHit := attemptLimit > 0 && entry.AttemptCount >= attemptLimit
	if !evidenceHit && !attemptHit {
		return nil
	}

	slog.Warn("registration.ip_blacklisted",
		"component", "service.ip_reputation",
		"ip", ip,
		"reason", entry.Reason,
		"evidence_users", entry.EvidenceUsers,
		"attempt_count", entry.AttemptCount,
		"hit_count", entry.HitCount,
	)
	// 命中计数用于识别持续对抗的 IP；写失败不影响本次拦截。
	go func() {
		hitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.repo.IncrementRiskIPHit(hitCtx, ip); err != nil {
			slog.Warn("risk_ip.hit_increment_failed", "component", "service.ip_reputation", "ip", ip, "error", err)
		}
	}()
	return ErrRegistrationIPBlacklisted
}

// IngestUserNetwork 把一个用户的全部网络痕迹写入 IP 库。
// 幂等：重复调用只会刷新 last_seen_at，证据数由 risk_ip_user_links 精确反算。
func (s *IPReputationService) IngestUserNetwork(ctx context.Context, userID int64, reason, source string) error {
	if s == nil || s.repo == nil || userID <= 0 {
		return nil
	}
	ingestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), riskIPIngestTimeout)
	defer cancel()

	rawIPs, err := s.repo.CollectUserNetworkIPs(ingestCtx, userID)
	if err != nil {
		return err
	}
	ips := make([]string, 0, len(rawIPs))
	seen := make(map[string]struct{}, len(rawIPs))
	for _, raw := range rawIPs {
		ip, ok := NormalizeRiskIP(raw)
		if !ok {
			continue
		}
		if _, dup := seen[ip]; dup {
			continue
		}
		seen[ip] = struct{}{}
		ips = append(ips, ip)
	}
	if len(ips) == 0 {
		return nil
	}

	entries := make([]RiskIPUpsert, len(ips))
	for i, ip := range ips {
		entries[i] = RiskIPUpsert{IP: ip, Reason: reason, Source: source}
	}
	if err := s.repo.UpsertRiskIPBlacklist(ingestCtx, entries); err != nil {
		return err
	}
	if err := s.repo.AddRiskIPUserLinks(ingestCtx, ips, userID, reason, source); err != nil {
		return err
	}
	if err := s.repo.RefreshRiskIPEvidenceCount(ingestCtx, ips); err != nil {
		return err
	}
	slog.Info("risk_ip.ingested",
		"component", "service.ip_reputation",
		"user_id", userID, "ips", len(ips), "reason", reason, "source", source)
	return nil
}

// IngestUserNetworkAsync 异步入库，供禁用用户等不该被风控 IO 拖慢的路径使用。
func (s *IPReputationService) IngestUserNetworkAsync(ctx context.Context, userID int64, reason, source string) {
	if s == nil || s.repo == nil || userID <= 0 {
		return
	}
	// 脱离请求上下文：管理员请求返回后仍要完成入库。
	asyncCtx := context.WithoutCancel(ctx)
	go func() {
		if err := s.IngestUserNetwork(asyncCtx, userID, reason, source); err != nil {
			slog.Warn("risk_ip.ingest_failed",
				"component", "service.ip_reputation", "user_id", userID, "error", err)
		}
	}()
}

// BackfillRiskUsers 把历史禁用与判风险账号的网络痕迹回溯入库，返回本次处理的用户数。
// 范围包含 status=disabled 以及 risk_level ∈ {suspect, abnormal} 的账号——
// suspect 账号在人工复核前仍是 active，但「它用过的 IP」已经是可用的注册拦截信号，
// 不能等到禁用才入库（线上 1571 个 suspect+active 在本次回溯前一个 IP 都没入库）。
// 只处理还没有任何 IP 证据的用户，可重复调用。
func (s *IPReputationService) BackfillRiskUsers(ctx context.Context, limit int) (int, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	targets, err := s.repo.ListRiskIPBackfillTargets(ctx, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, target := range targets {
		reason := target.Reason
		if reason == "" {
			reason = RiskIPReasonDisabledUser
		}
		if err := s.IngestUserNetwork(ctx, target.UserID, reason, RiskIPSourceBackfill); err != nil {
			slog.Warn("risk_ip.backfill_failed",
				"component", "service.ip_reputation", "user_id", target.UserID, "error", err)
			continue
		}
		processed++
	}
	return processed, nil
}

// ListRiskIPBlacklist 管理端查询。
func (s *IPReputationService) ListRiskIPBlacklist(ctx context.Context, filter RiskIPListFilter) ([]RiskIPBlacklistEntry, int, error) {
	if s == nil || s.repo == nil {
		return nil, 0, nil
	}
	if filter.Status != RiskIPStatusActive && filter.Status != RiskIPStatusReleased {
		filter.Status = ""
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 200 {
		filter.PageSize = 50
	}
	return s.repo.ListRiskIPBlacklist(ctx, filter)
}

// SetRiskIPStatus 人工封禁 / 放行。
// 放行只改 status/note，保留证据与 hit_count：历史命中次数是排查持续对抗的依据，
// 管理员需要时仍可据此重新封禁，不应被人工放行悄悄抹掉。
func (s *IPReputationService) SetRiskIPStatus(ctx context.Context, rawIP, status, note string) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("IP_BLACKLIST_UNAVAILABLE", "ip blacklist is not available")
	}
	if status != RiskIPStatusActive && status != RiskIPStatusReleased {
		return infraerrors.BadRequest("INVALID_IP_BLACKLIST_STATUS", "status must be active or released")
	}
	ip, ok := NormalizeRiskIP(rawIP)
	if !ok {
		return infraerrors.BadRequest("INVALID_IP_ADDRESS", "invalid IP address")
	}
	if status == RiskIPStatusActive {
		// 手工封禁的 IP 至少要有 1 条证据，否则用 released 语义不清。
		if err := s.repo.UpsertRiskIPBlacklist(ctx, []RiskIPUpsert{{
			IP: ip, Reason: RiskIPReasonManual, Source: RiskIPSourceManual,
		}}); err != nil {
			return err
		}
	}
	return s.repo.UpdateRiskIPBlacklistStatus(ctx, ip, status, strings.TrimSpace(note))
}
