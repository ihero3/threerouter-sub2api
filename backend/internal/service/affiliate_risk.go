package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// =========================
// 邀请注册风险标记（suspect 待复核 / abnormal 停用）
// =========================
//
// 与 enforceIPGuard 的区别：
//   - enforceIPGuard 会**拦截**注册（不绑定邀请人、不发奖励），是硬风控；
//   - 本文件的规则往 users.risk_level / risk_reasons 写标记，且标记会真正生效：
//     suspect / abnormal 拦住建 Key 与网关调用（见 User.RiskAccessBlocked）；
//     abnormal 打标时同步把 status 置 disabled（管理员账号除外，见 BumpUserRiskMarks）。
//
// abnormal 不能通过普通编辑或内容风控解封复活，唯一放行入口是管理员人工复核
// POST /api/v1/admin/users/:id/risk-review（见 AdminReviewUserRisk）。
//
// 规则清单（key 见 domain_constants.go 的 AffiliateRiskReason*）：
//  1. invite_burst_24h  邀请人 24h 内邀请数超阈值（按账号年龄分层：新号更敏感、老号放宽）
//  2. chain_depth       上溯/下溯链深超阈值
//  3. disposable_email  注册邮箱命中一次性邮箱域名
//  4. email_alias_stuffing 邮箱点号别名填充（Gmail 忽略点号，一个邮箱可派生无限地址）
//  5. chain_contagion   链路上/下 1 跳内存在已判异常的账号
//
// 另有两道独立于本引擎、在注册网关实时生效的规则（见 email_risk.go / auth_service.go）：
//   - temp_mail_mx_cluster      解析邮箱域 MX，命中已知一次性邮箱服务集群直接拒绝注册；
//   - registration_ip_correlation 同注册 IP 24h 关联账号数超阈值 → 软性存疑。
//
// 邀请风险邮件常量：当 24h 邀请爆发、邀请链深、链路传染、多维团伙等规则命中时，
// 给被打标的邀请人发一封提示邮件，默认英文在前、中文在后。
// 不绑定单一惩罚路径（扣款 / 停用），仅作提前警示，让用户知道自己为什么被标记、
// 如何解封。
const (
	// AffiliateInviteRiskEmailSubject 默认英文邮件主题（真实邀请行为命中）。
	AffiliateInviteRiskEmailSubject = "Security Notice: Suspicious Invitation Behavior"
	// AffiliateClusterRiskEmailSubject 关联团伙命中专用主题：与邀请行为区分，
	// 避免「我明明没邀请过人」的用户误以为系统乱发邮件（见 2242195115@qq.com 工单）。
	AffiliateClusterRiskEmailSubject = "Security Notice: Linked Account Cluster Detected"
)

// riskEmailTopUpWelcomeBlock 追加到风险提示邮件末尾的「欢迎 + 充值引导」双语段落。
// 风控提醒语气偏冷，用户容易一头雾水；补一段友好说明：充值可提升并发、解除用量上限，
// 有问题随时提交工单，与系统自动标注风险的原提示内容结合，降低误判带来的流失。
const riskEmailTopUpWelcomeBlock = `

-------------------------
Welcome to Threerouter! 👋
Glad you're here. If the free tier feels limiting, topping up is the easiest fix — your concurrency goes up right away and the usage caps come off, so you can use the service freely. And if anything ever comes up, just open a ticket; a real person will get back to you as soon as we see it.

BR
Threerouter

-------------------------
欢迎使用 Threerouter！👋
欢迎加入。如果免费额度让您觉得受限，充值是最简单的解决办法——充值后并发立即提升、使用额度上限解除，即可自由使用。如有任何问题，随时提交工单，我们看到后会尽快回复您。

此致
Threerouter`

// AffiliateInviteRiskEmailBody 邀请风险提示邮件正文（英中双语，英文在前）。
// 所有邀请风险规则统一复用此文案，避免各规则各写一份重复、未来改一条漏一条。
var AffiliateInviteRiskEmailBody = `Security Notice: Suspicious Invitation Behavior

We have detected that your invitation behavior on our platform has been flagged as suspicious. This may include:
- An unusually large number of invitations sent within a short period
- Your invitation chain depth exceeding normal limits
- Your account being linked to other accounts flagged for abnormal behavior
- Being part of a multi-dimensional linked cluster of newly registered accounts

If you continue this activity, your account may be reviewed and permanently disabled. If you believe this is a false positive, please contact our support team to submit a ticket for manual review. You may also complete a real payment to demonstrate legitimate usage.

-------------------------
安全提醒：检测到异常邀请行为

系统检测到您在平台上的邀请行为存在异常，可能包括以下情况：
- 在短时间内发送了异常大量的邀请
- 您的邀请链深度超出正常范围
- 您的账号与其他已标记异常的账号存在关联
- 属于多维关联团伙（新注册账号通过 IP 互相串联）

如果继续此类行为，您的账号可能会被复核并永久禁用。如您认为这是误判，请联系我们提交工单进行人工复核。同时建议完成真实充值以证明您的正常使用意图。` + riskEmailTopUpWelcomeBlock

// AffiliateClusterRiskEmailBody 关联团伙提示邮件（英中双语，英文在前）。
// 与邀请行为文案分开：团伙命中只说明「账号被关联到同一网络/IP 的多账号集群」，
// 用户可能从未邀请过任何人（如共用代理/VPN 出口），必须点明这一点并给出可操作解释，
// 否则标题写「邀请行为异常」会让用户完全对不上号、只能提工单。
var AffiliateClusterRiskEmailBody = `Security Notice: Linked Account Cluster Detected

Our security system detected that your account is connected to a cluster of accounts created from the same network or IP address. This is an automated association check — it does NOT mean you sent any invitations or referral links.

Common causes include:
- Sharing a proxy, VPN, or corporate/public network exit IP with other users
- Several accounts being registered from the same device or network
- Another account in the same cluster being flagged for abnormal activity

As a precaution we temporarily limited this account and notified you. If this was a shared or public IP, you can request a manual review by submitting a support ticket, or complete a real payment to demonstrate legitimate usage. We will restore access promptly once reviewed.

-------------------------
安全提醒：检测到关联账号集群

我们的安全系统检测到您的账号与同一网络或 IP 地址下注册的多个账号存在关联。这是自动化的关联检测，**并不表示您发送过任何邀请或推广链接**。

常见原因包括：
- 与其他用户共用代理、VPN 或公司/公共网络出口 IP
- 多个账号在同一设备或网络下注册
- 同一关联集群中的其他账号被标记为异常

出于安全考虑，我们临时限制了该账号并通知您。如果确实是因为共用 IP 等正常场景，您可以提交工单申请人工复核，或完成真实充值以证明正常使用意图。复核通过后我们会尽快恢复您的访问权限。` + riskEmailTopUpWelcomeBlock

// 设计约束：
//   - 标记只升不降：扫描不会把已标记的用户改回正常，避免证据被后续扫描抹掉。
//   - 所有规则共享同一份「原始信号 + 判定函数」，实时路径与存量扫描走完全相同的代码，
//     不存在两套判定逻辑。
//   - 全量扫描跳过已人工复核放行的账号（user_risk_review_exemptions，见迁移 253）
//     与已付费用户（payment_orders 真实支付成功，见 ListUserIDsForRiskScan），
//     避免管理员的复核结论被同一批静态证据反复推翻；
//     实时邀请绑定不受此豁免影响，新证据仍会重新打标。

// AffiliateRiskSignal 单个用户的邀请注册风险原始信号，由仓储层一次 SQL 聚合得到。
type AffiliateRiskSignal struct {
	UserID       int64
	Email        string
	PasswordHash string // 保留字段：shared_password 规则下线后已不参与判定，仅仓储层顺带回传。
	// AncestorDepth 上溯深度：该用户上面有几级邀请人（1 = 直接邀请人）。
	AncestorDepth int
	// DescendantDepth 下溯深度：该用户下面有几级被邀请人（1 = 直接下级）。
	DescendantDepth int
	// ChainContagion 上下各 AffiliateRiskContagionRadius 跳内是否存在已判 abnormal 的账号。
	ChainContagion bool
	// InvitesIn24h 该用户作为邀请人，近 24 小时内的邀请数量。
	InvitesIn24h int
	// AccountAgeDays 账号年龄（天），用于邀请爆发分层的"新号/老号"判定。
	AccountAgeDays int
}

// UserRiskMark 待写入 users 表的一条风险标记。
type UserRiskMark struct {
	UserID  int64
	Level   string
	Reasons []string
}

// AffiliateRiskScanResult 存量扫描结果，仅用于回显给管理员。
type AffiliateRiskScanResult struct {
	Scanned  int `json:"scanned"`
	Suspect  int `json:"suspect"`
	Abnormal int `json:"abnormal"`
	Marked   int `json:"marked"`
}

// riskRank 把等级映射为可比较的序号，用于「只升不降」判断。
func riskRank(level string) int {
	switch level {
	case AffiliateRiskLevelAbnormal:
		return 2
	case AffiliateRiskLevelSuspect:
		return 1
	default:
		return 0
	}
}

// evaluateAffiliateRisk 根据原始信号算出风险等级与命中原因。
// 返回的 Level 为 AffiliateRiskLevelNone 时表示无风险，调用方不应写标记。
func evaluateAffiliateRisk(sig AffiliateRiskSignal) (string, []string) {
	level := AffiliateRiskLevelNone
	reasons := make([]string, 0, 6)
	raise := func(l string) {
		if riskRank(l) > riskRank(level) {
			level = l
		}
	}

	// 规则 3：一次性邮箱域名 —— 强特征，直接判异常。
	if isDisposableEmail(sig.Email) {
		reasons = append(reasons, AffiliateRiskReasonDisposableEmail)
		raise(AffiliateRiskLevelAbnormal)
	}

	// 规则 4（原 random_local_part）已下线：对 AI 脚本生成的邮箱无效，且会误伤拼音邮箱。

	// 规则 5：点号别名填充 —— Gmail 忽略点号，同一邮箱可派生无限地址，只判存疑。
	if isStuffedEmailAlias(sig.Email) {
		reasons = append(reasons, AffiliateRiskReasonEmailAliasStuffing)
		raise(AffiliateRiskLevelSuspect)
	}

	// 规则 2：邀请链深度。上溯、下溯任一方向超标即命中。
	maxDepth := sig.AncestorDepth
	if sig.DescendantDepth > maxDepth {
		maxDepth = sig.DescendantDepth
	}
	if maxDepth >= AffiliateRiskChainDepthAbnormal {
		reasons = append(reasons, AffiliateRiskReasonChainDepth)
		raise(AffiliateRiskLevelAbnormal)
	} else if maxDepth >= AffiliateRiskChainDepthSuspect {
		reasons = append(reasons, AffiliateRiskReasonChainDepth)
		raise(AffiliateRiskLevelSuspect)
	}

	// 规则 1：24h 邀请爆发，按账号年龄分层（新号更敏感，老号放宽）。
	// 阈值语义是「超过 N 个」，故用严格大于。
	if sig.AccountAgeDays <= AffiliateRiskNewAccountDays {
		if sig.InvitesIn24h > AffiliateRiskInviteBurstNewAbnormal {
			reasons = append(reasons, AffiliateRiskReasonInviteBurst24h)
			raise(AffiliateRiskLevelAbnormal)
		} else if sig.InvitesIn24h > AffiliateRiskInviteBurstNewSuspect {
			reasons = append(reasons, AffiliateRiskReasonInviteBurst24h)
			raise(AffiliateRiskLevelSuspect)
		}
	} else {
		if sig.InvitesIn24h > AffiliateRiskInviteBurstOldAbnormal {
			reasons = append(reasons, AffiliateRiskReasonInviteBurst24h)
			raise(AffiliateRiskLevelAbnormal)
		} else if sig.InvitesIn24h > AffiliateRiskInviteBurstOldSuspect {
			reasons = append(reasons, AffiliateRiskReasonInviteBurst24h)
			raise(AffiliateRiskLevelSuspect)
		}
	}

	// 规则 10：链路传染 —— 上下 1 跳内已有异常账号，本账号至少存疑。
	if sig.ChainContagion {
		reasons = append(reasons, AffiliateRiskReasonChainContagion)
		raise(AffiliateRiskLevelSuspect)
	}

	return level, reasons
}

// isDisposableEmail 判断邮箱是否属于已知一次性/临时邮箱域名（含子域名）。
func isDisposableEmail(email string) bool {
	domain := emailDomain(email)
	if domain == "" {
		return false
	}
	for _, d := range AffiliateRiskDisposableEmailDomains {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}

// isRandomLocalPart 规则已于风控优化中下线：对 AI 脚本生成的邮箱无效（AI 可生成带元音、
// 看似正常的本地部分），且会误伤拼音邮箱，故不再作为判定信号。
// 保留本注释以便追溯，函数实现已删除。

// isStuffedEmailAlias 判断邮箱是否为点号别名填充。
//
// Gmail / Googlemail 会丢弃本地部分的点号，因此
// "a.b.c.d@gmail.com" 与 "abcd@gmail.com" 是同一个邮箱，
// 一个邮箱可派生无限个"新"地址，是小号刷邀请的典型手法。
//
// 判定口径（四项同时满足，尽量压低误报）：
//   - 域名属于忽略点号的服务商（AffiliateRiskDotAliasingDomains）；
//   - 本地部分的点号数 >= AffiliateRiskAliasStuffingMinDots；
//   - 存在一个点号分隔段长度为 1（如 ".i."、".e." 这类单字符填充）；
//   - 本地部分总长 >= AffiliateRiskAliasStuffingMinLength。
//
// 这样 firstname.lastname（1 个点）与 john.q.public（总长 13）这类真实姓名不受影响。
func isStuffedEmailAlias(email string) bool {
	domain := emailDomain(email)
	if domain == "" {
		return false
	}
	matched := false
	for _, d := range AffiliateRiskDotAliasingDomains {
		if domain == d {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}

	local := strings.ToLower(strings.TrimSpace(email[:strings.IndexByte(email, '@')]))
	if len(local) < AffiliateRiskAliasStuffingMinLength {
		return false
	}
	segments := strings.Split(local, ".")
	if len(segments)-1 < AffiliateRiskAliasStuffingMinDots {
		return false
	}
	for _, seg := range segments {
		if len(seg) == 1 {
			return true
		}
	}
	return false
}

// emailDomain 提取小写域名；无 @ 或 @ 在末尾时返回空串。
func emailDomain(email string) string {
	email = strings.TrimSpace(email)
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return ""
	}
	return strings.ToLower(email[at+1:])
}

// emailLocalPart 提取邮箱本地部分（@ 前，不改写大小写）；无 @ 或 @ 在首位时返回空串。
func emailLocalPart(email string) string {
	email = strings.TrimSpace(email)
	at := strings.LastIndexByte(email, '@')
	if at <= 0 {
		return ""
	}
	return email[:at]
}

// evaluateInviterFirstUseRisk 首用时「邀请人」风险判定（用户拍板 2026-11-23）。
//
// 与 evaluateAffiliateRisk 的区别：
//   - 评估对象是邀请人（拉新方），不是被邀请人；被邀请人可能是正常用户，绝不连带处罚；
//   - 新增两条规则：累计邀请数 >10（AffCount，与 24h 窗口无关）与邮箱本地部分 >25；
//   - 命中一律 suspect 档（进复核队列 + 异步扣减 + 邮件），不判 abnormal、不自动停用。
//
// 规则（OR，任一命中即返回）：
//  1. 24h 邀请数 >5 或 累计邀请数 >10
//  2. 上溯/下溯链深 ≥4
//  3. 邮箱本地部分长度 >25
//  4. 保留的旧规则：一次性邮箱 / 别名填充 / 链路传染
func evaluateInviterFirstUseRisk(sig AffiliateRiskSignal, totalInvites int) []string {
	reasons := make([]string, 0, 6)
	if sig.InvitesIn24h > AffiliateRiskInviteBurstNewSuspect || totalInvites > AffiliateRiskInviterTotalInvitesSuspect {
		reasons = append(reasons, AffiliateRiskReasonInviteBurst24h)
	}
	maxDepth := sig.AncestorDepth
	if sig.DescendantDepth > maxDepth {
		maxDepth = sig.DescendantDepth
	}
	if maxDepth >= AffiliateRiskInviterFirstUseChainDepth {
		reasons = append(reasons, AffiliateRiskReasonChainDepth)
	}
	if len(emailLocalPart(sig.Email)) > AffiliateRiskInviterEmailLocalPartMax {
		reasons = append(reasons, AffiliateRiskReasonEmailLocalPartLong)
	}
	if isDisposableEmail(sig.Email) {
		reasons = append(reasons, AffiliateRiskReasonDisposableEmail)
	}
	if isStuffedEmailAlias(sig.Email) {
		reasons = append(reasons, AffiliateRiskReasonEmailAliasStuffing)
	}
	if sig.ChainContagion {
		reasons = append(reasons, AffiliateRiskReasonChainContagion)
	}
	return reasons
}

// EvaluateInviterFirstUseRisk 被邀请人首用时评估其邀请人的风险。
// 返回 (inviterID, reasons)：无邀请人 / 充值豁免 / 未命中 / 采集失败时返回 (0, nil)。
// 全程 fail-open：本函数是鉴权热路径上的旁路评估，任何失败都不影响被邀请人的请求。
func (s *AffiliateService) EvaluateInviterFirstUseRisk(ctx context.Context, inviteeID int64) (int64, []string) {
	if s == nil || s.repo == nil || inviteeID <= 0 {
		return 0, nil
	}
	self, err := s.repo.EnsureUserAffiliate(ctx, inviteeID)
	if err != nil || self == nil || self.InviterID == nil || *self.InviterID <= 0 {
		return 0, nil
	}
	inviterID := *self.InviterID

	// 充值豁免：邀请人有任一成功充值订单即不处罚（用户拍板 2026-11-23）。
	// 查询失败按「不豁免」继续（与 RiskExemptionChecker 同向的 fail-open）。
	if total, err := s.repo.GetCompletedRechargeTotal(ctx, inviterID); err == nil && total > 0 {
		return 0, nil
	}

	signals, err := s.repo.CollectAffiliateRiskSignals(ctx, []int64{inviterID})
	if err != nil || len(signals) == 0 {
		return 0, nil
	}
	inviter, err := s.repo.EnsureUserAffiliate(ctx, inviterID)
	if err != nil || inviter == nil {
		return 0, nil
	}
	reasons := evaluateInviterFirstUseRisk(signals[0], inviter.AffCount)
	if len(reasons) == 0 {
		return 0, nil
	}
	// 首用原因统一加 first_use: 前缀：这部分证据在邀请人身上长期存在（链深、累计
	// 邀请数、邮箱特征），每 30 天门控过期都会重新命中；加前缀后不会与「邀请爆发」
	// 等新证据混淆，邮件去重逻辑据此判断是否值得再提醒一次。
	prefixed := make([]string, 0, len(reasons))
	for _, r := range reasons {
		prefixed = append(prefixed, AffiliateRiskReasonFirstUsePrefix+r)
	}
	return inviterID, prefixed
}

// bumpRiskMarks 写入标记，返回本次实际落库的标记；
// 仓储实现不支持「区分新证据」时退化为原语义（全部视为落库）。
func (s *AffiliateService) bumpRiskMarks(ctx context.Context, marks []UserRiskMark) ([]UserRiskMark, map[int64]struct{}) {
	if classifier, ok := s.repo.(AffiliateRiskMarkBumpClassifier); ok {
		applied, skipping, err := classifier.BumpUserRiskMarksNew(ctx, marks)
		if err != nil {
			logger.LegacyPrintf("service.affiliate", "[Affiliate] Bump risk marks failed: %v", err)
			return nil, nil
		}
		return applied, skipping
	}
	if _, err := s.repo.BumpUserRiskMarks(ctx, marks); err != nil {
		logger.LegacyPrintf("service.affiliate", "[Affiliate] Bump risk marks failed: %v", err)
		return nil, nil
	}
	return marks, nil
}

// buildRiskMarks 把原始信号转成待写入的标记列表（过滤掉无风险的用户）。
func buildRiskMarks(signals []AffiliateRiskSignal) []UserRiskMark {
	marks := make([]UserRiskMark, 0, len(signals))
	for _, sig := range signals {
		level, reasons := evaluateAffiliateRisk(sig)
		if level == AffiliateRiskLevelNone || len(reasons) == 0 {
			continue
		}
		marks = append(marks, UserRiskMark{
			UserID:  sig.UserID,
			Level:   level,
			Reasons: reasons,
		})
	}
	return marks
}

// AdminScanAffiliateRisk 全量扫描存量用户并回填风险标记。
//
// 分批按 ID 游标推进，每批一次聚合查询 + 一次批量写入，避免单个超大事务。
// 只升不降：不会清除任何已有标记。
// 已人工复核放行 / 已付费的账号在取 ID 阶段就被排除（迁移 253 + payment_orders），
// 不会被标回待复核；实时邀请绑定仍会独立评估这些账号，属于新增证据的兜底。
func (s *AffiliateService) AdminScanAffiliateRisk(ctx context.Context) (*AffiliateRiskScanResult, error) {
	if s == nil || s.repo == nil {
		return nil, ErrAffiliateProfileNotFound
	}
	result := &AffiliateRiskScanResult{}
	lastID := int64(0)
	for {
		ids, err := s.repo.ListUserIDsForRiskScan(ctx, lastID, AffiliateRiskScanBatchSize)
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return result, nil
		}
		lastID = ids[len(ids)-1]
		result.Scanned += len(ids)

		signals, err := s.repo.CollectAffiliateRiskSignals(ctx, ids)
		if err != nil {
			return nil, err
		}
		marks := buildRiskMarks(signals)
		if len(marks) == 0 {
			continue
		}
		// 计数口径改成「本次实际落库」：旧实现按评估结果累加，会把已标记、
		// 被豁免或等级未提升的用户重复算进 suspect/abnormal，管理员看到的
		// 数字远大于真实新增量。
		applied, skipping := s.bumpRiskMarks(ctx, marks)
		if len(applied) == 0 {
			continue
		}
		for _, m := range applied {
			switch m.Level {
			case AffiliateRiskLevelAbnormal:
				result.Abnormal++
			case AffiliateRiskLevelSuspect:
				result.Suspect++
			}
		}
		result.Marked += len(applied)
		// 只处理本批 marks（每批各自失效一次），不在分批循环里对历史批次重复失效，
		// 避免全量扫描退化成 O(N²) 的缓存 DB 工作。
		s.invalidateRiskMarkedCaches(ctx, applied)
		// 同时给本批命中邀请风险规则的账号发送提示邮件（每批各自异步发，避免一次堆积过多）。
		s.sendInviteRiskEmailsForMarks(ctx, applied, signals, skipping)
	}
}

// invalidateRiskMarkedCaches 对一次批量打标涉及的用户失效认证缓存与余额缓存。
//
// 复用 AffiliateService.invalidateAffiliateCaches（同包同 struct，无需额外注入）。
// 风险标记是旁路能力：缓存失效失败只记日志、不返回错误，绝不中断打标/扫描主流程。
// 按 UserID 去重，避免全量扫描分批时同一用户被重复失效。
func (s *AffiliateService) invalidateRiskMarkedCaches(ctx context.Context, marks []UserRiskMark) {
	if s == nil {
		return
	}
	seen := make(map[int64]struct{}, len(marks))
	for _, m := range marks {
		if m.UserID <= 0 {
			continue
		}
		if _, ok := seen[m.UserID]; ok {
			continue
		}
		seen[m.UserID] = struct{}{}
		s.invalidateAffiliateCaches(ctx, m.UserID)
	}
}

// inviteRiskEmailReasons 是需要发送邀请风险提示邮件的规则 key 集合。
// 不在此集合中的规则（如 disposable_email / email_alias_stuffing）按用户要求暂不发邮件。
var inviteRiskEmailReasons = map[string]struct{}{
	AffiliateRiskReasonInviteBurst24h: {},
	AffiliateRiskReasonChainDepth:     {},
	AffiliateRiskReasonChainContagion: {},
}

// isNewInviteRiskHit 判断 reason 是否为「本次新出现的邀请风险命中」。
// 带 first_use: 前缀的原因是邀请人首用评估写入的长期特征（如下划线链接格式），
// 每次门控过期都会重复命中，不构成新证据，不发邮件。
func isNewInviteRiskHit(reason string) bool {
	if strings.HasPrefix(reason, AffiliateRiskReasonFirstUsePrefix) {
		return false
	}
	_, ok := inviteRiskEmailReasons[reason]
	return ok
}

// inviteRiskEmailEntry 一位收件人（userID + 邮箱）。
type inviteRiskEmailEntry struct {
	userID int64
	email  string
}

// inviteRiskEmailDedupeKeyPrefix 邀请风险邮件的跨扫描去重键前缀（TTL = 24h）。
const inviteRiskEmailDedupeKeyPrefix = "affiliate:risk-email:"

// dedupeInviteRiskEmailRecipients 保证「同一账号 24h 内最多收到一封邀请风险邮件」。
//
// 必须用 Redis SETNX 而不是 users.risk_updated_at：打标与发信在同一批流程里先后发生，
// risk_updated_at 刚被刷新成当前时间，基于「最近 24h 已提示」的 DB 过滤会把本轮新标记
// 的账号全部排除，导致首次命中永远收不到邮件（链接团伙扫描曾因此完全不发信）。
// 锁未注入时不做去重：调用方已按「本次新证据 / 处罚冷却」收窄了收件人，
// 宁可多发的场景只出现在单测或未装配环境，绝不能再回落到会反向过滤的旧逻辑。
func (s *AffiliateService) dedupeInviteRiskEmailRecipients(ctx context.Context, entries []inviteRiskEmailEntry) []inviteRiskEmailEntry {
	if len(entries) == 0 || s.riskEmailLocker == nil {
		return entries
	}
	out := make([]inviteRiskEmailEntry, 0, len(entries))
	for _, e := range entries {
		key := inviteRiskEmailDedupeKeyPrefix + strconv.FormatInt(e.userID, 10)
		claimed, err := s.riskEmailLocker.TryClaimPenalty(ctx, key, AffiliateRiskEmailNotifyIntervalHours*time.Hour)
		if err != nil {
			// Redis 不可用时宁可少发一封，也不重复轰炸。
			logger.LegacyPrintf("service.affiliate", "[Affiliate] invite risk email dedupe unavailable: %v", err)
			continue
		}
		if claimed {
			out = append(out, e)
		}
	}
	return out
}

// sendInviteRiskEmailsForMarks 给本批次 marks 中命中邀请风险规则的账号发送提示邮件。
//
// 只对「本次写入的标记」调用，且 skipping 中已存在该用户（说明其标记被豁免 /
// 等级未提升，实际未落库）时跳过，保证同一个账号在证据没有升级时不会反复收到邮件。
//
// signals 提供各 UserID 对应的邮箱；异步发送、fail-open：emailService 为 nil 或
// 邮箱为空时静默跳过，发信失败只记日志、不返回错误。
func (s *AffiliateService) sendInviteRiskEmailsForMarks(ctx context.Context, marks []UserRiskMark, signals []AffiliateRiskSignal, skipping map[int64]struct{}) {
	if s == nil || s.emailService == nil || len(marks) == 0 {
		return
	}
	// 先筛出需要发邮件的用户（邮箱 + 是否命中邀请规则）。
	var toSend []inviteRiskEmailEntry
	sigByID := make(map[int64]string, len(signals))
	for _, sig := range signals {
		if sig.UserID > 0 && sig.Email != "" {
			sigByID[sig.UserID] = sig.Email
		}
	}
	for _, m := range marks {
		if m.UserID <= 0 {
			continue
		}
		if _, cloaked := skipping[m.UserID]; cloaked {
			continue // 标记实际未落库（豁免 / 等级未提升），不发信
		}
		hit := false
		for _, r := range m.Reasons {
			if isNewInviteRiskHit(r) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		email, ok := sigByID[m.UserID]
		if !ok || email == "" {
			continue
		}
		toSend = append(toSend, inviteRiskEmailEntry{userID: m.UserID, email: email})
	}
	// 跨扫描去重：邀请绑定 / 全量扫描 / 团伙扫描可能在几分钟内针对同一账号各发一封，
	// 这里统一收敛为「同一账号 24h 最多一封」。
	toSend = s.dedupeInviteRiskEmailRecipients(ctx, toSend)
	if len(toSend) == 0 {
		return
	}
	// 异步发信：已在旁路流程上，再套一层 goroutine 彻底不阻塞。
	// 必须脱离请求取消信号（context.WithoutCancel）：调用方多为请求级 ctx，
	// 请求结束会立刻 cancel，若直接复用会导致邮件全部发不出去；另加超时兜底防泄漏。
	mailCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), AffiliateRiskEmailTimeout)
	go func() {
		defer cancel()
		for _, e := range toSend {
			if err := s.emailService.SendEmail(mailCtx, e.email, AffiliateInviteRiskEmailSubject, AffiliateInviteRiskEmailBody); err != nil {
				logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to send invite risk email to user %d (%s): %v", e.userID, e.email, err)
			} else {
				logger.LegacyPrintf("service.affiliate", "[Affiliate] Sent invite risk email to user %d (%s)", e.userID, e.email)
			}
		}
	}()
}

// sendRiskEmailByUserIDs 是「按 userID 集合发风险邮件」的共用内核：收集邮箱 →
// 可选 24h 去重 → 脱离 ctx 异步发送。subject/body 由调用方按命中场景给出，
// 保证邀请行为与关联团伙两种场景文案互不串味。
// fail-open：任一环节失败只记日志，绝不返回错误。
func (s *AffiliateService) sendRiskEmailByUserIDs(ctx context.Context, dedupeInDB bool, subject, body, label string, userIDs ...int64) {
	if s == nil || s.repo == nil || s.emailService == nil || len(userIDs) == 0 {
		return
	}
	signals, err := s.repo.CollectAffiliateRiskSignals(ctx, userIDs)
	if err != nil {
		logger.LegacyPrintf("service.affiliate", "[Affiliate] %s: collect signals failed: %v", label, err)
		return
	}
	var toSend []inviteRiskEmailEntry
	for _, sig := range signals {
		if sig.UserID > 0 && sig.Email != "" {
			toSend = append(toSend, inviteRiskEmailEntry{userID: sig.UserID, email: sig.Email})
		}
	}
	if len(toSend) == 0 {
		return
	}
	// 批量去重：避免同一天内多个扫描（团伙 / 共享 IP / 定期回填）各发一封造成轰炸。
	if dedupeInDB {
		toSend = s.dedupeInviteRiskEmailRecipients(ctx, toSend)
		if len(toSend) == 0 {
			return
		}
	}
	// 脱离请求/扫描 ctx 并加超时：linked_cluster 的 ctx 来自定时任务，
	// 任务结束后 cancel 会让邮件发不出去。
	mailCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), AffiliateRiskEmailTimeout)
	go func() {
		defer cancel()
		for _, e := range toSend {
			if err := s.emailService.SendEmail(mailCtx, e.email, subject, body); err != nil {
				logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to send %s email to user %d (%s): %v", label, e.userID, e.email, err)
			} else {
				logger.LegacyPrintf("service.affiliate", "[Affiliate] Sent %s email to user %d (%s)", label, e.userID, e.email)
			}
		}
	}()
}

// SendInviteRiskEmails 给指定 userID 集合发送「邀请行为异常」提示邮件。
// 供邀请人首用评估等真实邀请行为命中场景使用。
// dedupeInDB=true 时按「同一账号 24h 内最多一封」去重（Redis SETNX 实现）。
func (s *AffiliateService) SendInviteRiskEmails(ctx context.Context, dedupeInDB bool, userIDs ...int64) {
	s.sendRiskEmailByUserIDs(ctx, dedupeInDB,
		AffiliateInviteRiskEmailSubject, AffiliateInviteRiskEmailBody, "invite risk", userIDs...)
}

// SendClusterRiskEmails 给指定 userID 集合发送「关联账号集群」提示邮件。
// 供团伙扫描（linked_cluster）使用：这些账号可能从未邀请过任何人，只是共用
// 代理/VPN 出口 IP 而被关联，必须使用与邀请行为不同的文案，避免用户误解。
func (s *AffiliateService) SendClusterRiskEmails(ctx context.Context, dedupeInDB bool, userIDs ...int64) {
	s.sendRiskEmailByUserIDs(ctx, dedupeInDB,
		AffiliateClusterRiskEmailSubject, AffiliateClusterRiskEmailBody, "cluster risk", userIDs...)
}
