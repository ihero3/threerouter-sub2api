package service

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 垃圾邮箱域库（email domain reputation registry）——垃圾 IP 库的另一半。
//
// 为什么需要它（线上实证，2026-12-09）：
//
//	42 分钟内 20+ 个账号，用户名是 8 位随机字母，邮箱域每个只用 1~2 次就换掉
//	（hotmail.college / fineshyt.nl / emailqu.one / binus.study / gopayku.net …），
//	出口 IP 走代理池。既有三套防御全部失效：
//	  1) MX 聚类——这些域的 MX 全是 Cloudflare Email Routing，与正常小域名无法区分；
//	  2) 同域每日配额——每个域只注册 1~2 个，打不到配额；
//	  3) 模板化用户名正则——「纯字母 + 单个数字」不匹配既有模板。
//
// 可沉淀的结论是「这个域注册出过风险账号」。禁用（或判风险）账号的邮箱域入库后，
// 后续用同一域注册直接拒绝——攻击者要绕过就得不断买新域名，成本随库增长而上升。
//
// 与 IP 库共用一套装配：两者同属「垃圾身份库」，装配点（AuthService / UserService /
// AdminService / 管理端 handler）已经在注入 *IPReputationService，再开一个服务只会
// 多 4 条 setter + wire 连线，收益为零、出错面变大。

const (
	// SettingKeyRegistrationEmailDomainReputationEnabled 邮箱域库总开关（默认开启）。
	SettingKeyRegistrationEmailDomainReputationEnabled = "registration_email_domain_reputation_enabled"
	// SettingKeyRegistrationEmailDomainReputationMinUsers 触发拦截所需的最少风险账号数（默认 2）。
	SettingKeyRegistrationEmailDomainReputationMinUsers = "registration_email_domain_reputation_min_users"
	// SettingKeyRegistrationIPAttemptLimit 同一 IP 24h 内被拒多少次自动入库（默认 5）。
	SettingKeyRegistrationIPAttemptLimit = "registration_ip_attempt_limit"

	riskEmailDomainDefaultMinUsers   = 2
	riskEmailDomainMaxMinUsers       = 10
	riskIPAttemptDefaultLimit        = 5
	riskIPAttemptMaxLimit            = 50
	riskEmailDomainIngestTimeout     = 20 * time.Second
	riskEmailDomainHitIncrementlimit = 5 * time.Second

	// RiskEmailDomainStatusActive 命中即拒绝；Watch 只记录；Released 保留证据但放行。
	RiskEmailDomainStatusActive   = "active"
	RiskEmailDomainStatusWatch    = "watch"
	RiskEmailDomainStatusReleased = "released"

	// 入库原因/来源枚举。
	RiskEmailDomainReasonDisabledUser = "disabled_user"
	RiskEmailDomainReasonSuspectUser  = "suspect_user"
	RiskEmailDomainReasonTempMailMX   = "temp_mail_mx"
	RiskEmailDomainReasonManual       = "manual"
	RiskEmailDomainSourceAdminDisable = "admin_disable"
	RiskEmailDomainSourceAutoRisk     = "auto_risk"
	RiskEmailDomainSourceBackfill     = "backfill"
	RiskEmailDomainSourceMXCluster    = "mx_cluster"
	RiskEmailDomainSourceManual       = "manual"

	// RiskIPSourceRegistrationReject 注册失败累计达标自动入库的来源标记。
	RiskIPSourceRegistrationReject = "registration_reject"
	RiskIPReasonAttemptLimit       = "attempt_limit"
)

// ErrRegistrationEmailDomainBlocked 邮箱域命中垃圾域库。
// 文案纯英文（客户端可见），不暴露「这个域被封过几个号」这类细节。
var ErrRegistrationEmailDomainBlocked = infraerrors.Forbidden(
	"REGISTRATION_EMAIL_DOMAIN_BLOCKED",
	"registration from this email domain is not available; please use another email provider",
)

// riskEmailDomainAlwaysBlockReasons 是「无需累计证据即可拦截」的原因。
// temp_mail_mx 是确定性信号（解析到了已知一次性邮箱集群），manual 是人工判定，
// 这两类如果还要等证据阈值，等于让管理员的手工封禁失效。
var riskEmailDomainAlwaysBlockReasons = map[string]struct{}{
	RiskEmailDomainReasonTempMailMX: {},
	RiskEmailDomainReasonManual:     {},
}

// riskEmailDomainBuiltinProtected 是无论如何都不自动入库/拦截的公共邮箱域主体。
//
// 哪怕白名单设置被清空，也绝不能让 gmail.com 这类域名进库——
// 一次误判就是全站大部分人无法注册。这条是硬编码的兜底，不依赖任何配置。
var riskEmailDomainBuiltinProtected = map[string]struct{}{
	"gmail": {}, "googlemail": {}, "outlook": {}, "hotmail": {}, "live": {}, "msn": {},
	"yahoo": {}, "ymail": {}, "rocketmail": {}, "icloud": {}, "me": {}, "mac": {},
	"aol": {}, "protonmail": {}, "proton": {}, "pm": {}, "zoho": {}, "zohomail": {},
	"gmx": {}, "web": {}, "mail": {}, "yandex": {}, "ya": {}, "qq": {}, "foxmail": {},
	"163": {}, "126": {}, "yeah": {}, "sina": {}, "sohu": {}, "tutanota": {}, "tuta": {},
	"fastmail": {}, "hey": {}, "hushmail": {}, "mailfence": {}, "mailbox": {}, "posteo": {},
}

// EmailDomainReputationRepository 是域库的持久化能力。
//
// 刻意做成独立可选接口，而不是塞进 IPReputationRepository：
// 单测里的 IP 库桩不需要为了域库再实现 9 个方法，仓储没实现时域库自动降级为关闭
// （与其它风控仓储「可选接口」的既有做法一致）。
type EmailDomainReputationRepository interface {
	GetRiskEmailDomain(ctx context.Context, domain string) (*RiskEmailDomainEntry, error)
	UpsertRiskEmailDomains(ctx context.Context, entries []RiskEmailDomainUpsert) error
	AddRiskEmailDomainUserLinks(ctx context.Context, domains []string, userID int64, reason, source string) error
	RefreshRiskEmailDomainEvidence(ctx context.Context, domains []string) error
	IncrementRiskEmailDomainHit(ctx context.Context, domain string) error
	ListRiskEmailDomains(ctx context.Context, filter RiskEmailDomainFilter) ([]RiskEmailDomainEntry, int, error)
	UpdateRiskEmailDomainStatus(ctx context.Context, domain, status, note string) error
	GetUserEmail(ctx context.Context, userID int64) (string, error)
	ListRiskEmailDomainBackfillUserIDs(ctx context.Context, limit int) ([]int64, error)
	// IncrementRiskIPAttempt 累计注册失败次数并返回累计值（24h 滚动）。
	IncrementRiskIPAttempt(ctx context.Context, ip, reason string) (int, error)
}

// domainRepo 取域库仓储；未实现时返回 nil，调用方按「域库关闭」处理。
func (s *IPReputationService) domainRepo() EmailDomainReputationRepository {
	if s == nil || s.repo == nil {
		return nil
	}
	repo, _ := s.repo.(EmailDomainReputationRepository)
	return repo
}

// RiskEmailDomainUpsert 一次批量入库的单元。
type RiskEmailDomainUpsert struct {
	Domain string
	Reason string
	Source string
}

// RiskEmailDomainEntry 域库单行。
type RiskEmailDomainEntry struct {
	Domain        string
	Status        string
	Reason        string
	Source        string
	EvidenceUsers int
	HitCount      int
	Note          string
	CreatedAt     time.Time
	LastHitAt     *time.Time
}

// RiskEmailDomainFilter 管理端查询条件。Page 从 1 开始。
type RiskEmailDomainFilter struct {
	Status   string
	Query    string
	Page     int
	PageSize int
}

// NormalizeRiskEmailDomain 从邮箱地址里取出规范化域名。
// 返回 false 表示不是可用域名（格式非法/只有主机名无 TLD），调用方跳过。
func NormalizeRiskEmailDomain(email string) (string, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(trimmed, "@")
	if at < 0 || at == len(trimmed)-1 {
		return "", false
	}
	domain := strings.TrimSpace(trimmed[at+1:])
	if domain == "" || strings.ContainsAny(domain, " \t\r\n/@") {
		return "", false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", false
	}
	for _, label := range labels {
		if label == "" {
			return "", false
		}
	}
	return domain, true
}

// protectedEmailDomain 判断域名是否属于「永不入库」的公共邮箱域。
// 除内置表外，同时尊重管理端配置的后缀白名单：管理员放行的域一律不自动拦截。
func (s *IPReputationService) protectedEmailDomain(ctx context.Context, domain string) bool {
	labels := strings.Split(domain, ".")
	root := labels[len(labels)-2]
	if _, ok := riskEmailDomainBuiltinProtected[root]; ok {
		return true
	}
	if s == nil || s.settingService == nil {
		return false
	}
	for _, suffix := range s.settingService.GetRegistrationEmailSuffixWhitelist(ctx) {
		suffix = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(suffix), "@")))
		if suffix == "" {
			continue
		}
		if domain == suffix || strings.HasSuffix(domain, "."+suffix) {
			return true
		}
	}
	return false
}

// EmailDomainReputationEnabled 邮箱域库是否开启（默认开启）。
func (s *SettingService) EmailDomainReputationEnabled(ctx context.Context) bool {
	if s == nil {
		return true
	}
	raw, found := s.getCachedSettingValue(ctx, SettingKeyRegistrationEmailDomainReputationEnabled)
	if !found || strings.TrimSpace(raw) == "" {
		return true
	}
	enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	return enabled
}

// EmailDomainReputationMinUsers 触发拦截所需的最少风险账号数，收敛到 [1, 10]。
func (s *SettingService) EmailDomainReputationMinUsers(ctx context.Context) int {
	if s == nil {
		return riskEmailDomainDefaultMinUsers
	}
	raw, found := s.getCachedSettingValue(ctx, SettingKeyRegistrationEmailDomainReputationMinUsers)
	if !found {
		return riskEmailDomainDefaultMinUsers
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return riskEmailDomainDefaultMinUsers
	}
	if value < 1 {
		return 1
	}
	if value > riskEmailDomainMaxMinUsers {
		return riskEmailDomainMaxMinUsers
	}
	return value
}

// RegistrationIPAttemptLimit 同一 IP 24h 内被拒多少次自动入库，收敛到 [1, 50]。
func (s *SettingService) RegistrationIPAttemptLimit(ctx context.Context) int {
	if s == nil {
		return riskIPAttemptDefaultLimit
	}
	raw, found := s.getCachedSettingValue(ctx, SettingKeyRegistrationIPAttemptLimit)
	if !found {
		return riskIPAttemptDefaultLimit
	}
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return riskIPAttemptDefaultLimit
	}
	if value < 1 {
		return 1
	}
	if value > riskIPAttemptMaxLimit {
		return riskIPAttemptMaxLimit
	}
	return value
}

func (s *IPReputationService) emailDomainEnabled(ctx context.Context) bool {
	if s == nil || s.repo == nil {
		return false
	}
	if s.settingService == nil {
		return true
	}
	return s.settingService.EmailDomainReputationEnabled(ctx)
}

func (s *IPReputationService) emailDomainMinUsers(ctx context.Context) int {
	if s == nil || s.settingService == nil {
		return riskEmailDomainDefaultMinUsers
	}
	return s.settingService.EmailDomainReputationMinUsers(ctx)
}

// CheckRegistrationEmailDomain 注册/发码前的域库校验。
// 命中 active 且（确定性原因 或 证据数达阈值）→ 返回 ErrRegistrationEmailDomainBlocked。
// 存储异常 fail-open（记录告警），不因为域库故障让全站无法注册。
func (s *IPReputationService) CheckRegistrationEmailDomain(ctx context.Context, email string) error {
	repo := s.domainRepo()
	if repo == nil || !s.emailDomainEnabled(ctx) {
		return nil
	}
	domain, ok := NormalizeRiskEmailDomain(email)
	if !ok {
		return nil
	}
	// 公共邮箱域直接放行：它们永远不该出现在域库里，这里再挡一次是双保险。
	if s.protectedEmailDomain(ctx, domain) {
		return nil
	}
	entry, err := repo.GetRiskEmailDomain(ctx, domain)
	if err != nil {
		slog.Warn("risk_email_domain.lookup_failed", "component", "service.ip_reputation", "domain", domain, "error", err)
		return nil
	}
	if entry == nil || entry.Status != RiskEmailDomainStatusActive {
		return nil
	}
	_, alwaysBlock := riskEmailDomainAlwaysBlockReasons[entry.Reason]
	if !alwaysBlock && entry.EvidenceUsers < s.emailDomainMinUsers(ctx) {
		return nil
	}

	slog.Warn("registration.email_domain_blocked",
		"component", "service.ip_reputation",
		"domain", domain,
		"reason", entry.Reason,
		"evidence_users", entry.EvidenceUsers,
		"hit_count", entry.HitCount,
	)
	go func() {
		hitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), riskEmailDomainHitIncrementlimit)
		defer cancel()
		if err := repo.IncrementRiskEmailDomainHit(hitCtx, domain); err != nil {
			slog.Warn("risk_email_domain.hit_increment_failed", "component", "service.ip_reputation", "domain", domain, "error", err)
		}
	}()
	return ErrRegistrationEmailDomainBlocked
}

// RecordTempMailDomain 把解析到一次性邮箱集群的域直接入库（确定性信号，立即拦截）。
// 只是"多存一条"，写失败不影响本次已经发生的拒绝。
func (s *IPReputationService) RecordTempMailDomain(ctx context.Context, email string) {
	repo := s.domainRepo()
	if repo == nil || !s.emailDomainEnabled(ctx) {
		return
	}
	domain, ok := NormalizeRiskEmailDomain(email)
	if !ok || s.protectedEmailDomain(ctx, domain) {
		return
	}
	entry := RiskEmailDomainUpsert{
		Domain: domain,
		Reason: RiskEmailDomainReasonTempMailMX,
		Source: RiskEmailDomainSourceMXCluster,
	}
	if err := repo.UpsertRiskEmailDomains(ctx, []RiskEmailDomainUpsert{entry}); err != nil {
		slog.Warn("risk_email_domain.mx_ingest_failed", "component", "service.ip_reputation", "domain", domain, "error", err)
	}
}

// IngestUserEmailDomain 把一个用户的邮箱域写入域库。
// 幂等：重复调用只刷新 last_seen_at，证据数由 risk_email_domain_user_links 精确反算。
func (s *IPReputationService) IngestUserEmailDomain(ctx context.Context, userID int64, reason, source string) error {
	repo := s.domainRepo()
	if repo == nil || userID <= 0 {
		return nil
	}
	ingestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), riskEmailDomainIngestTimeout)
	defer cancel()

	email, err := repo.GetUserEmail(ingestCtx, userID)
	if err != nil {
		return err
	}
	domain, ok := NormalizeRiskEmailDomain(email)
	if !ok || s.protectedEmailDomain(ingestCtx, domain) {
		return nil
	}

	entries := []RiskEmailDomainUpsert{{Domain: domain, Reason: reason, Source: source}}
	if err := repo.UpsertRiskEmailDomains(ingestCtx, entries); err != nil {
		return err
	}
	if err := repo.AddRiskEmailDomainUserLinks(ingestCtx, []string{domain}, userID, reason, source); err != nil {
		return err
	}
	if err := repo.RefreshRiskEmailDomainEvidence(ingestCtx, []string{domain}); err != nil {
		return err
	}
	slog.Info("risk_email_domain.ingested",
		"component", "service.ip_reputation",
		"user_id", userID, "domain", domain, "reason", reason, "source", source)
	return nil
}

// IngestUserEmailDomainAsync 异步入库，供禁用用户等不该被风控 IO 拖慢的路径使用。
func (s *IPReputationService) IngestUserEmailDomainAsync(ctx context.Context, userID int64, reason, source string) {
	if s.domainRepo() == nil || userID <= 0 {
		return
	}
	asyncCtx := context.WithoutCancel(ctx)
	go func() {
		if err := s.IngestUserEmailDomain(asyncCtx, userID, reason, source); err != nil {
			slog.Warn("risk_email_domain.ingest_failed",
				"component", "service.ip_reputation", "user_id", userID, "error", err)
		}
	}()
}

// BackfillRiskEmailDomains 把历史禁用/判风险用户回溯入库，返回本次处理的用户数。
// 只处理还没有任何域证据的用户，可重复调用。
func (s *IPReputationService) BackfillRiskEmailDomains(ctx context.Context, limit int) (int, error) {
	repo := s.domainRepo()
	if repo == nil {
		return 0, nil
	}
	ids, err := repo.ListRiskEmailDomainBackfillUserIDs(ctx, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, id := range ids {
		if err := s.IngestUserEmailDomain(ctx, id, RiskEmailDomainReasonDisabledUser, RiskEmailDomainSourceBackfill); err != nil {
			slog.Warn("risk_email_domain.backfill_failed",
				"component", "service.ip_reputation", "user_id", id, "error", err)
			continue
		}
		processed++
	}
	return processed, nil
}

// ListRiskEmailDomains 管理端查询。
func (s *IPReputationService) ListRiskEmailDomains(ctx context.Context, filter RiskEmailDomainFilter) ([]RiskEmailDomainEntry, int, error) {
	repo := s.domainRepo()
	if repo == nil {
		return nil, 0, nil
	}
	switch filter.Status {
	case RiskEmailDomainStatusActive, RiskEmailDomainStatusWatch, RiskEmailDomainStatusReleased:
	default:
		filter.Status = ""
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 200 {
		filter.PageSize = 50
	}
	return repo.ListRiskEmailDomains(ctx, filter)
}

// SetRiskEmailDomainStatus 人工封禁 / 放行。
// 放行只改 status/note，保留证据与 hit_count——历史命中次数是排查持续对抗的依据。
func (s *IPReputationService) SetRiskEmailDomainStatus(ctx context.Context, rawDomain, status, note string) error {
	repo := s.domainRepo()
	if repo == nil {
		return infraerrors.ServiceUnavailable("EMAIL_DOMAIN_BLACKLIST_UNAVAILABLE", "email domain blacklist is not available")
	}
	switch status {
	case RiskEmailDomainStatusActive, RiskEmailDomainStatusWatch, RiskEmailDomainStatusReleased:
	default:
		return infraerrors.BadRequest("INVALID_EMAIL_DOMAIN_STATUS", "status must be active, watch or released")
	}
	domain, ok := NormalizeRiskEmailDomain("x@" + strings.TrimPrefix(strings.TrimSpace(rawDomain), "@"))
	if !ok {
		return infraerrors.BadRequest("INVALID_EMAIL_DOMAIN", "invalid email domain")
	}
	if status == RiskEmailDomainStatusActive {
		// 手工封禁的域至少要先落一行，否则 UPDATE 打不到任何记录。
		if err := repo.UpsertRiskEmailDomains(ctx, []RiskEmailDomainUpsert{{
			Domain: domain, Reason: RiskEmailDomainReasonManual, Source: RiskEmailDomainSourceManual,
		}}); err != nil {
			return err
		}
	}
	return repo.UpdateRiskEmailDomainStatus(ctx, domain, status, strings.TrimSpace(note))
}

// RecordRegistrationReject 累计一次注册策略拒绝，用于识别「换域名换 IP 继续试」的对抗。
//
// 代理池能让每次注册换一个出口 IP，但换不掉「这个 IP 已经被拒过 N 次」。
// 累计达到阈值后，注册路径下一次就会被 CheckRegistrationIP 拦下——
// 即使这个 IP 名下从来没有过一个被禁用的账号。
//
// 同步执行但 fail-open：拒绝路径本来就已经在返回错误，多一次写库不改变用户体验；
// 写失败只记日志，绝不影响原本的拒绝结果。
func (s *IPReputationService) RecordRegistrationReject(ctx context.Context, rawIP, reason string) {
	repo := s.domainRepo()
	if repo == nil {
		return
	}
	ip, ok := NormalizeRiskIP(rawIP)
	if !ok {
		return
	}
	limit := riskIPAttemptDefaultLimit
	if s.settingService != nil {
		limit = s.settingService.RegistrationIPAttemptLimit(ctx)
	}
	attemptCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	count, err := repo.IncrementRiskIPAttempt(attemptCtx, ip, reason)
	if err != nil {
		slog.Warn("risk_ip.attempt_increment_failed", "component", "service.ip_reputation", "ip", ip, "error", err)
		return
	}
	if count == limit {
		// 只在刚跨过阈值时打一条，避免持续对抗的 IP 把日志刷满。
		slog.Warn("risk_ip.attempt_limit_reached",
			"component", "service.ip_reputation", "ip", ip, "attempts", count, "reason", reason)
	}
}
