package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

var (
	ErrAffiliateProfileNotFound = infraerrors.NotFound("AFFILIATE_PROFILE_NOT_FOUND", "affiliate profile not found")
	ErrAffiliateCodeInvalid     = infraerrors.BadRequest("AFFILIATE_CODE_INVALID", "invalid affiliate code")
	ErrAffiliateCodeTaken       = infraerrors.Conflict("AFFILIATE_CODE_TAKEN", "affiliate code already in use")
	ErrAffiliateAlreadyBound    = infraerrors.Conflict("AFFILIATE_ALREADY_BOUND", "affiliate inviter already bound")
	ErrAffiliateQuotaEmpty      = infraerrors.BadRequest("AFFILIATE_QUOTA_EMPTY", "no affiliate quota available to transfer")
	// ErrAffiliateIPGuardBlocked 注册 IP 关联风控（block 模式）命中：不绑定邀请人、不发注册奖励。
	ErrAffiliateIPGuardBlocked = infraerrors.Forbidden("AFFILIATE_IP_GUARD_BLOCKED", "registration blocked by affiliate ip guard")
	// ErrAffiliateIPGuardReview 注册 IP 关联风控（review 模式）命中：已记录待人工审核事件。
	ErrAffiliateIPGuardReview = infraerrors.Forbidden("AFFILIATE_IP_GUARD_REVIEW", "registration flagged by affiliate ip guard for review")
	// ErrAffiliateIPGuardMissingIP 注册 IP 缺失，无法执行 IP 关联风控（fail-close）：
	// 不绑定邀请人、不发放注册奖励，避免 OAuth 等链路以空 IP 绕过风控套取返利。
	ErrAffiliateIPGuardMissingIP = infraerrors.Forbidden("AFFILIATE_IP_GUARD_MISSING_IP", "registration ip unavailable for affiliate ip guard")

	ErrAffiliateQuotaInsufficient     = infraerrors.BadRequest("AFFILIATE_QUOTA_INSUFFICIENT", "insufficient available affiliate quota")
	ErrAffiliateWithdrawAmountInvalid = infraerrors.BadRequest("AFFILIATE_WITHDRAW_AMOUNT_INVALID", "invalid offline withdrawal amount")
)

const (
	// AffiliateInviteeRecordLimit 用户端「已邀请用户」列表的**行数**上限。
	// 注意粒度是「每笔返利一行」而不是「每人一行」：同一个被邀请人的注册奖励与
	// 每次充值返利各占一行，所以这个数字不等于能看到的被邀请人数量。
	// 导出给 repository 复用，避免两处各写一个 200 后悄悄漂移。
	AffiliateInviteeRecordLimit = 200
	// AffiliateCodeMinLength / AffiliateCodeMaxLength bound both system-generated
	// 12-char codes and admin-customized codes (e.g. "VIP2026").
	AffiliateCodeMinLength = 4
	AffiliateCodeMaxLength = 32
)

// affiliateCodeValidChar accepts uppercase letters, digits, underscore and dash.
// All input passes through strings.ToUpper before validation, so lowercase from
// users is normalized — admins may supply mixed case in their UI.
var affiliateCodeValidChar = func() [256]bool {
	var tbl [256]bool
	for c := byte('A'); c <= 'Z'; c++ {
		tbl[c] = true
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = true
	}
	tbl['_'] = true
	tbl['-'] = true
	return tbl
}()

// isValidAffiliateCodeFormat validates code format for both binding (user input)
// and admin updates. Caller is expected to upper-case the input first.
func isValidAffiliateCodeFormat(code string) bool {
	if len(code) < AffiliateCodeMinLength || len(code) > AffiliateCodeMaxLength {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !affiliateCodeValidChar[code[i]] {
			return false
		}
	}
	return true
}

type AffiliateSummary struct {
	UserID               int64     `json:"user_id"`
	AffCode              string    `json:"aff_code"`
	AffCodeCustom        bool      `json:"aff_code_custom"`
	AffRebateRatePercent *float64  `json:"aff_rebate_rate_percent,omitempty"`
	InviterID            *int64    `json:"inviter_id,omitempty"`
	AffCount             int       `json:"aff_count"`
	AffQuota             float64   `json:"aff_quota"`
	AffFrozenQuota       float64   `json:"aff_frozen_quota"`
	AffHistoryQuota      float64   `json:"aff_history_quota"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

const (
	// AffiliateLedgerActionAccrue 充值/兑换返利（按返利比例计提）。
	AffiliateLedgerActionAccrue = "accrue"
	// AffiliateLedgerActionRegisterReward 邀请注册奖励（固定金额，与被邀请人是否充值无关）。
	AffiliateLedgerActionRegisterReward = "register_reward"
	// AffiliateLedgerActionTransfer 返利额度转出到余额。**不是返利**，不进入返利明细。
	AffiliateLedgerActionTransfer = "transfer"
	// AffiliateLedgerActionClawback 退款/冲正时按比例扣回的充值返利。**不是返利**，不进入返利明细。
	// amount 记为正数（扣回额），方向由 action 表达，与 accrue/transfer 的口径一致。
	AffiliateLedgerActionClawback = "clawback"

	// AffiliateRebateTypeInvite 邀请返利：被邀请人注册成功即发放（账本 action=AffiliateLedgerActionRegisterReward）。
	AffiliateRebateTypeInvite = "invite"
	// AffiliateRebateTypeRecharge 充值返利：被邀请人充值/兑换后按比例计提（账本 action=AffiliateLedgerActionAccrue）。
	AffiliateRebateTypeRecharge = "recharge"
)

// affiliateLedgerActionRebateTypes 定义账本 action 到「返利类型」的映射。
// 只有产生收益的两种 action 参与映射；'transfer'（提现到余额）不是返利，不计入明细。
var affiliateLedgerActionRebateTypes = map[string]string{
	AffiliateLedgerActionRegisterReward: AffiliateRebateTypeInvite,
	AffiliateLedgerActionAccrue:         AffiliateRebateTypeRecharge,
}

// AffiliateLedgerRebateType maps a user_affiliate_ledger action to the rebate
// type surfaced to clients. Non-rebate actions (e.g. "transfer") return "" so
// callers can decide to skip them.
func AffiliateLedgerRebateType(action string) string {
	return affiliateLedgerActionRebateTypes[action]
}

// AffiliateRebateLedgerActions 所有计入返利明细的账本 action，SQL 查询用。
// 顺序与 affiliateLedgerActionRebateTypes 保持一致，便于对照。
var AffiliateRebateLedgerActions = []string{"accrue", "register_reward"}

// AffiliateInvitee 表示一条「某个被邀请人产生的返利记录」。
// 粒度是**每笔返利一行**而不是每人一行：同一个被邀请人注册时有邀请返利、
// 之后每次充值各产生一条充值返利，因此在列表里可能出现多行。
// 未产生任何返利的被邀请人不会出现在这个列表里（由查询 inner join 保证）。
type AffiliateInvitee struct {
	UserID     int64     `json:"user_id"`
	Email      string    `json:"email"`
	Username   string    `json:"username"`
	LedgerID   int64     `json:"ledger_id"`
	RebateType string    `json:"rebate_type"` // invite | recharge
	Amount     float64   `json:"amount"`
	CreatedAt  time.Time `json:"created_at"` // 返利产生时间
	JoinedAt   time.Time `json:"joined_at"`  // 被邀请人注册时间
}

type AffiliateDetail struct {
	UserID          int64   `json:"user_id"`
	AffCode         string  `json:"aff_code"`
	InviterID       *int64  `json:"inviter_id,omitempty"`
	AffCount        int     `json:"aff_count"`
	AffQuota        float64 `json:"aff_quota"`
	AffFrozenQuota  float64 `json:"aff_frozen_quota"`
	AffHistoryQuota float64 `json:"aff_history_quota"`
	// EffectiveRebateRatePercent 是当前用户作为邀请人时实际生效的返利比例：
	// 优先用户自己的专属比例（aff_rebate_rate_percent），否则回退到全局比例。
	// 用于在用户的 /affiliate 页面直观展示「分享后能拿到多少」。
	EffectiveRebateRatePercent float64 `json:"effective_rebate_rate_percent"`
	// RequireInviterRecharged / RebateCapByInviterRecharge 是面向邀请人展示的
	// 全局规则开关：前端据此在邀请页提示「双方都充值才返」「返利不超过邀请人
	// 自己累计实充」，让规则透明。关闭时前端不显示对应条目。
	RequireInviterRecharged    bool `json:"require_inviter_recharged"`
	RebateCapByInviterRecharge bool `json:"rebate_cap_by_inviter_recharge"`
	// RegisterReward 是当前生效的邀请注册奖励金额（美元），与后台
	// affiliate_register_reward 设置同源，供邀请页文案展示；0 表示不发放。
	RegisterReward float64            `json:"register_reward"`
	Invitees       []AffiliateInvitee `json:"invitees"`
}

type AffiliateRepository interface {
	EnsureUserAffiliate(ctx context.Context, userID int64) (*AffiliateSummary, error)
	GetAffiliateByCode(ctx context.Context, code string) (*AffiliateSummary, error)
	BindInviter(ctx context.Context, userID, inviterID int64) (bool, error)
	AccrueQuota(ctx context.Context, inviterID, inviteeUserID int64, amount float64, freezeHours int, sourceOrderID *int64) (bool, error)
	// ClawbackQuotaByOrder 按订单扣回已计提的充值返利：找到 source_order_id 对应的 accrue 账本，
	// 按比例扣回邀请人额度（先扣可用、再扣冻结），写一条 clawback 账本。返回实际扣回金额。
	ClawbackQuotaByOrder(ctx context.Context, orderID int64, ratio float64) (float64, error)
	// AccrueRegistrationReward 发放邀请注册奖励：被邀请人注册即计入邀请人可用配额（冻结 0 小时）。
	AccrueRegistrationReward(ctx context.Context, inviterID, inviteeUserID int64, amount float64) (bool, error)
	GetAccruedRebateFromInvitee(ctx context.Context, inviterID, inviteeUserID int64) (float64, error)
	// GetCompletedRechargeTotal 返回用户已完成订单（COMPLETED）的实充合计：
	// 余额单剔除赠送额度、订阅单计入，与单笔返利基数同口径。
	GetCompletedRechargeTotal(ctx context.Context, userID int64) (float64, error)
	// GetAccruedRebateTotal 返回邀请人累计已计提的充值返利（账本 action=accrue）。
	GetAccruedRebateTotal(ctx context.Context, inviterID int64) (float64, error)
	ThawFrozenQuota(ctx context.Context, userID int64) (float64, error)
	TransferQuotaToBalance(ctx context.Context, userID int64) (float64, float64, error)
	WithdrawQuota(ctx context.Context, userID int64, amount float64, operationID string) (*AffiliateWithdrawResult, error)
	ListInvitees(ctx context.Context, inviterID int64, limit int) ([]AffiliateInvitee, error)

	// 管理端：用户级专属配置
	UpdateUserAffCode(ctx context.Context, userID int64, newCode string) error
	ResetUserAffCode(ctx context.Context, userID int64) (string, error)
	SetUserRebateRate(ctx context.Context, userID int64, ratePercent *float64) error
	BatchSetUserRebateRate(ctx context.Context, userIDs []int64, ratePercent *float64) error
	ListUsersWithCustomSettings(ctx context.Context, filter AffiliateAdminFilter) ([]AffiliateAdminEntry, int64, error)
	ListAffiliateInviteRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateInviteRecord, int64, error)
	ListAffiliateRebateRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateRebateRecord, int64, error)
	ListAffiliateTransferRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateTransferRecord, int64, error)
	GetAffiliateUserOverview(ctx context.Context, userID int64) (*AffiliateUserOverview, error)

	// 管理端：邀请关系追溯（谁邀请谁 / 来路不明）
	GetInviteRelations(ctx context.Context, userID int64, maxDepth int) (*AffiliateInviteRelation, error)
	ListUnsourcedUsers(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateUnsourcedUser, int64, error)

	// 管理端：邀请注册 IP 关联风控
	// CountInviteesByInviterAndIP 统计某邀请人名下注册 IP 落在 registerIP 上的被邀请人数量（含已绑定）。
	CountInviteesByInviterAndIP(ctx context.Context, inviterID int64, registerIP string) (int, error)
	// CreateAffiliateGuardEvent 记录一条待审核风控事件；invitee_id 已存在时返回 false（幂等）。
	CreateAffiliateGuardEvent(ctx context.Context, inviteeID, inviterID int64, registerIP, reason string) (bool, error)
	ListAffiliateGuardEvents(ctx context.Context, filter AffiliateGuardEventFilter) ([]AffiliateGuardEvent, int64, error)
	GetAffiliateGuardEvent(ctx context.Context, id int64) (*AffiliateGuardEvent, error)
	// MarkAffiliateGuardEventReviewed 将 pending 事件置为 status；仅当仍为 pending 时生效，返回是否更新。
	MarkAffiliateGuardEventReviewed(ctx context.Context, id int64, status string, reviewedBy int64, rewardAmount float64) (bool, error)

	// 管理端：邀请注册风险标记（打标后会拦截建 Key 与网关调用，见 User.RiskAccessBlocked）
	// CollectAffiliateRiskSignals 批量聚合指定用户的邀请风险信号（上溯/下溯深度、24h 邀请数、密码复用等）。
	CollectAffiliateRiskSignals(ctx context.Context, userIDs []int64) ([]AffiliateRiskSignal, error)
	// BumpUserRiskMarks 写入风险标记，语义为「只升不降」：新等级不低于当前等级时才更新。
	BumpUserRiskMarks(ctx context.Context, marks []UserRiskMark) (int, error)
	// ListUserIDsForRiskScan 按 ID 游标分页列出待扫描用户，用于存量回填。
	ListUserIDsForRiskScan(ctx context.Context, afterID int64, limit int) ([]int64, error)
}

// AffiliateRiskMarkBumpClassifier 可选扩展：写入风险标记并区分「本次真正落库」的标记。
//
// 为什么需要区分：非洲一些长期特征（如邀请人首用评估里的下划线链接用户名）每次扫描
// 都会命中，若按「命中即发邮件」处理，同一账号会被反复骚扰。由仓储层在一条 SQL 里
// 判断「等级是否提升 / 原因集合是否变化」，只有真正写入新证据的账号才发信。
//
// 用类型断言做成可选接口而不是往 AffiliateRepository 加方法，避免所有测试桩被迫实现。
type AffiliateRiskMarkBumpClassifier interface {
	// BumpUserRiskMarksNew 写入标记，返回本次实际写入的子集；
	// skipping 为被排除（豁免 / 等级未提升且原因未变化）的 userID。
	BumpUserRiskMarksNew(ctx context.Context, marks []UserRiskMark) (applied []UserRiskMark, skipping map[int64]struct{}, err error)
}

// AffiliateAdminFilter 列表筛选条件
type AffiliateAdminFilter struct {
	Search   string
	Page     int
	PageSize int
}

// AffiliateAdminEntry 专属用户列表条目
type AffiliateAdminEntry struct {
	UserID               int64    `json:"user_id"`
	Email                string   `json:"email"`
	Username             string   `json:"username"`
	AffCode              string   `json:"aff_code"`
	AffCodeCustom        bool     `json:"aff_code_custom"`
	AffRebateRatePercent *float64 `json:"aff_rebate_rate_percent,omitempty"`
	AffCount             int      `json:"aff_count"`
}

type AffiliateRecordFilter struct {
	Search   string
	Page     int
	PageSize int
	StartAt  *time.Time
	EndAt    *time.Time
	SortBy   string
	SortDesc bool
}

type AffiliateInviteRecord struct {
	InviterID       int64  `json:"inviter_id"`
	InviterEmail    string `json:"inviter_email"`
	InviterUsername string `json:"inviter_username"`
	InviteeID       int64  `json:"invitee_id"`
	InviteeEmail    string `json:"invitee_email"`
	InviteeUsername string `json:"invitee_username"`
	AffCode         string `json:"aff_code"`
	// InviteRebate 邀请返利：注册奖励合计（action='register_reward'）。
	InviteRebate float64 `json:"invite_rebate"`
	// RechargeRebate 充值返利：充值/兑换返利合计（action='accrue'）。
	RechargeRebate float64 `json:"recharge_rebate"`
	// TotalRebate 累计返利 = InviteRebate + RechargeRebate，两条来源口径与管理端概览保持一致。
	TotalRebate float64   `json:"total_rebate"`
	CreatedAt   time.Time `json:"created_at"`
}

// AffiliateRebateRecord 返利记录。订单相关的字段对邀请返利（注册奖励）为 nil/空串，
// 因为注册奖励不关联任何 payment_order；前端需按 RebateType 展示占位符。
type AffiliateRebateRecord struct {
	// OrderID 为 nil 表示这条返利不是由充值订单产生的（邀请注册奖励）。
	OrderID *int64 `json:"order_id,omitempty"`
	// OutTradeNo 空串表示无关联订单。
	OutTradeNo      string `json:"out_trade_no"`
	InviterID       int64  `json:"inviter_id"`
	InviterEmail    string `json:"inviter_email"`
	InviterUsername string `json:"inviter_username"`
	InviteeID       *int64 `json:"invitee_id"`
	InviteeEmail    string `json:"invitee_email"`
	InviteeUsername string `json:"invitee_username"`
	// RebateType 区分 invite（邀请返利/注册奖励）与 recharge（充值返利）。
	RebateType   string    `json:"rebate_type"`
	OrderAmount  *float64  `json:"order_amount,omitempty"`
	PayAmount    *float64  `json:"pay_amount,omitempty"`
	RebateAmount float64   `json:"rebate_amount"`
	PaymentType  string    `json:"payment_type"`
	OrderStatus  string    `json:"order_status"`
	CreatedAt    time.Time `json:"created_at"`
}

// AffiliateTransferRecord 是一笔返利额度流出：Action 为 transfer（用户转入余额）
// 或 withdraw（管理员登记的线下提现）。
type AffiliateTransferRecord struct {
	LedgerID            int64     `json:"ledger_id"`
	Action              string    `json:"action"`
	UserID              int64     `json:"user_id"`
	UserEmail           string    `json:"user_email"`
	Username            string    `json:"username"`
	Amount              float64   `json:"amount"`
	BalanceAfter        *float64  `json:"balance_after,omitempty"`
	AvailableQuotaAfter *float64  `json:"available_quota_after,omitempty"`
	FrozenQuotaAfter    *float64  `json:"frozen_quota_after,omitempty"`
	HistoryQuotaAfter   *float64  `json:"history_quota_after,omitempty"`
	SnapshotAvailable   bool      `json:"snapshot_available"`
	CurrentBalance      float64   `json:"-"`
	RemainingQuota      float64   `json:"-"`
	FrozenQuota         float64   `json:"-"`
	HistoryQuota        float64   `json:"-"`
	CreatedAt           time.Time `json:"created_at"`
}

// =========================
// Admin: 邀请关系追溯
// =========================

// AffiliateRelationUser 关系图上的一个用户（不含层级信息）。
type AffiliateRelationUser struct {
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
	// LastUsedAt 用户最后调用时间（usage_logs.created_at 最大值），与用户管理列表口径一致。
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	// DeletedAt 非空表示该账号已被软删除。
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	// LookedCount 管理员人工跟进标记（见迁移 246）。
	LookedCount int `json:"looked_count"`
	// TotalRecharged 累计充值金额；> 0 表示充过钱（付费用户）。
	TotalRecharged float64 `json:"total_recharged"`
	// Recharged 派生标记：充过值（含历史充值记录，口径同 users.total_recharged + redeem_codes）。
	Recharged bool `json:"recharged"`
}

// AffiliateRelationNode 关系图上的一个节点。
type AffiliateRelationNode struct {
	UserID    int64     `json:"user_id"`
	Email     string    `json:"email"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
	// LastUsedAt 用户最后调用时间（usage_logs.created_at 最大值），与用户管理列表口径一致。
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	// DeletedAt 非空表示该账号已被软删除。
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	// Depth 距查询用户的层数：上游 1 = 直接邀请人，下游 1 = 直接邀请的人。
	Depth int `json:"depth"`
	// RebateAmount 该用户为其**直接邀请人**贡献的返利合计（邀请返利 + 充值返利）。
	// 注意返利只向上走一级：二级及更深的后代产生的返利归各自的直接上级，
	// 不会进查询用户的口袋；所以只有 Depth=1 的金额才真正属于查询用户。
	RebateAmount float64 `json:"rebate_amount"`
	// LookedCount 管理员人工跟进标记（见迁移 246），仅下游后代查询返回。
	LookedCount int `json:"looked_count"`
	// Recharged 派生标记：充过值（含历史充值记录），便于前端直接展示。
	Recharged bool `json:"recharged"`
}

// AffiliateInviteRelation 一个用户的完整邀请关系（上游链路 + 下游树）。
type AffiliateInviteRelation struct {
	User AffiliateRelationUser `json:"user"`
	// Inviter 直接邀请人；nil 表示来路不明（无邀请来源）。
	Inviter *AffiliateRelationUser `json:"inviter,omitempty"`
	// Ancestors 从链路顶端一路到直接邀请人（不含查询用户本身）。
	// 空切片 + Inviter 为 nil = 该用户自己就是链路顶端。
	Ancestors []AffiliateRelationNode `json:"ancestors"`
	// Descendants 下游后代，按 Depth 升序、注册时间降序。深度超出上限的部分会被截断。
	Descendants     []AffiliateRelationNode `json:"descendants"`
	DescendantCount int                     `json:"descendant_count"`
	// ChainTruncated 为 true 表示上溯或下溯达到了深度上限（或行数上限），结果不完整。
	ChainTruncated bool `json:"chain_truncated"`
	// BoundAt 该用户邀请关系建立时间（user_affiliates.created_at）。
	// 注意档案是懒创建的，功能上线前注册的老账号可能为 nil 或偏晚。
	BoundAt *time.Time `json:"bound_at,omitempty"`
}

// AffiliateUnsourcedUser 没有邀请来源的账号（来路不明）。
type AffiliateUnsourcedUser struct {
	UserID         int64     `json:"user_id"`
	Email          string    `json:"email"`
	Username       string    `json:"username"`
	CreatedAt      time.Time `json:"created_at"`
	Balance        float64   `json:"balance"`
	TotalRecharged float64   `json:"total_recharged"`
	// HasAffiliateProfile 为 false 表示连邀请档案都没有（多为邀请功能上线前注册的老账号）。
	// 为 true 但 inviter_id 为空 = 有档案、建档案时没带 aff 参数。
	HasAffiliateProfile bool `json:"has_affiliate_profile"`
}

// AffiliateInviteRelationMaxDepth 上溯/下溯的最大层数，防止脏数据成环时递归打满。
const AffiliateInviteRelationMaxDepth = 10

// =========================
// Admin: 邀请注册 IP 关联风控
// =========================

// AffiliateGuardEvent 一条「同 IP 多账号共用一个邀请人」的风控事件。
// review 模式下命中即在注册时落一条 pending 事件，管理员可批准补发注册奖励或拒绝。
type AffiliateGuardEvent struct {
	ID              int64      `json:"id"`
	InviterID       int64      `json:"inviter_id"`
	InviterEmail    string     `json:"inviter_email"`
	InviterUsername string     `json:"inviter_username"`
	InviteeID       int64      `json:"invitee_id"`
	InviteeEmail    string     `json:"invitee_email"`
	InviteeUsername string     `json:"invitee_username"`
	RegisterIP      string     `json:"register_ip"`
	Reason          string     `json:"reason"`
	Status          string     `json:"status"`
	RewardAmount    float64    `json:"reward_amount"`
	ReviewedBy      *int64     `json:"reviewed_by,omitempty"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// AffiliateGuardEventFilter 风控事件列表筛选条件。
type AffiliateGuardEventFilter struct {
	// Status 为空表示不限；否则按 pending/approved/rejected 精确过滤。
	Status   string
	Search   string
	Page     int
	PageSize int
}

func normalizeAffiliateGuardEventFilter(filter AffiliateGuardEventFilter) AffiliateGuardEventFilter {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 100 {
		filter.PageSize = 100
	}
	filter.Search = strings.TrimSpace(filter.Search)
	filter.Status = strings.ToLower(strings.TrimSpace(filter.Status))
	switch filter.Status {
	case AffiliateGuardEventStatusPending, AffiliateGuardEventStatusApproved, AffiliateGuardEventStatusRejected:
		// 合法
	default:
		filter.Status = ""
	}
	return filter
}

// AdminListGuardEvents 列出邀请注册 IP 关联风控事件。
func (s *AffiliateService) AdminListGuardEvents(ctx context.Context, filter AffiliateGuardEventFilter) ([]AffiliateGuardEvent, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateGuardEvents(ctx, normalizeAffiliateGuardEventFilter(filter))
}

// AdminApproveGuardEvent 批准一条风控事件：绑定邀请人并补发注册奖励（幂等）。
func (s *AffiliateService) AdminApproveGuardEvent(ctx context.Context, eventID, reviewerID int64) (*AffiliateGuardEvent, error) {
	if eventID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_EVENT", "invalid guard event")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	event, err := s.repo.GetAffiliateGuardEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if event == nil {
		return nil, infraerrors.NotFound("GUARD_EVENT_NOT_FOUND", "guard event not found")
	}
	if event.Status != AffiliateGuardEventStatusPending {
		return nil, infraerrors.Conflict("GUARD_EVENT_ALREADY_REVIEWED", "guard event already reviewed")
	}

	var rewardAmount float64
	// 绑定邀请人（未绑定时才生效，避免管理员重复点击导致重复计数）。
	bound, err := s.repo.BindInviter(ctx, event.InviteeID, event.InviterID)
	if err != nil {
		return nil, err
	}
	if bound {
		if s.settingService != nil {
			if reward := s.settingService.GetAffiliateRegisterReward(ctx); reward > 0 {
				if _, accrueErr := s.repo.AccrueRegistrationReward(ctx, event.InviterID, event.InviteeID, reward); accrueErr != nil {
					logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to accrue approved guard reward for inviter %d (invitee %d): %v", event.InviterID, event.InviteeID, accrueErr)
				} else {
					rewardAmount = reward
				}
			}
		}
	}

	updated, err := s.repo.MarkAffiliateGuardEventReviewed(ctx, eventID, AffiliateGuardEventStatusApproved, reviewerID, rewardAmount)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, infraerrors.Conflict("GUARD_EVENT_ALREADY_REVIEWED", "guard event already reviewed")
	}
	return s.repo.GetAffiliateGuardEvent(ctx, eventID)
}

// AdminRejectGuardEvent 拒绝一条风控事件：仅标记为已拒绝，不绑定邀请人、不发放奖励。
func (s *AffiliateService) AdminRejectGuardEvent(ctx context.Context, eventID, reviewerID int64) (*AffiliateGuardEvent, error) {
	if eventID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_EVENT", "invalid guard event")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	updated, err := s.repo.MarkAffiliateGuardEventReviewed(ctx, eventID, AffiliateGuardEventStatusRejected, reviewerID, 0)
	if err != nil {
		return nil, err
	}
	if !updated {
		return nil, infraerrors.Conflict("GUARD_EVENT_ALREADY_REVIEWED", "guard event already reviewed")
	}
	return s.repo.GetAffiliateGuardEvent(ctx, eventID)
}

// AdminGetInviteRelations 返回某个用户的完整邀请关系（上游链路 + 下游后代）。
func (s *AffiliateService) AdminGetInviteRelations(ctx context.Context, userID int64) (*AffiliateInviteRelation, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	relation, err := s.repo.GetInviteRelations(ctx, userID, AffiliateInviteRelationMaxDepth)
	if err != nil {
		return nil, err
	}
	// nil 切片会被序列化成 null，前端对 ancestors/descendants 直接取 .length 会抛异常白屏，
	// 这里统一归一化成空数组，把「无上级/无下级」表达成 []。
	if relation != nil {
		if relation.Ancestors == nil {
			relation.Ancestors = []AffiliateRelationNode{}
		}
		if relation.Descendants == nil {
			relation.Descendants = []AffiliateRelationNode{}
		}
	}
	return relation, nil
}

// AdminListUnsourcedUsers 列出没有邀请来源的账号，用于排查来路不明的注册。
func (s *AffiliateService) AdminListUnsourcedUsers(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateUnsourcedUser, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListUnsourcedUsers(ctx, normalizeAffiliateRecordFilter(filter))
}

// AffiliateWithdrawResult 是线下提现登记完成后的流水 ID 与额度快照。
// Replayed 表示本次请求命中了同一幂等标识的已有登记，返回的是首次登记的结果。
type AffiliateWithdrawResult struct {
	LedgerID            int64   `json:"ledger_id"`
	UserID              int64   `json:"user_id"`
	Amount              float64 `json:"amount"`
	AvailableQuotaAfter float64 `json:"available_quota_after"`
	FrozenQuotaAfter    float64 `json:"frozen_quota_after"`
	HistoryQuotaAfter   float64 `json:"history_quota_after"`
	Replayed            bool    `json:"-"`
}

type AffiliateUserOverview struct {
	UserID              int64   `json:"user_id"`
	Email               string  `json:"email"`
	Username            string  `json:"username"`
	AffCode             string  `json:"aff_code"`
	RebateRatePercent   float64 `json:"rebate_rate_percent"`
	RebateRateCustom    bool    `json:"-"`
	InvitedCount        int     `json:"invited_count"`
	RebatedInviteeCount int     `json:"rebated_invitee_count"`
	AvailableQuota      float64 `json:"available_quota"`
	HistoryQuota        float64 `json:"history_quota"`
}

type AffiliateService struct {
	repo                 AffiliateRepository
	settingService       *SettingService
	authCacheInvalidator APIKeyAuthCacheInvalidator
	billingCacheService  *BillingCacheService
	// emailService 用于给邀请风险规则命中的邀请人发送提示邮件。
	// 为 nil 时静默跳过（fail-open），绝不因邮件不可用阻断任何主流程。
	emailService *EmailService
	// riskEmailLocker 邀请风险邮件的跨扫描去重锁（Redis SETNX，24h）。
	// 为 nil 时回落到仓储基于 risk_updated_at 的近似去重（仅单测/未装配场景）。
	riskEmailLocker IPConsistencyPenaltyLocker
}

// SetInviteRiskEmailLocker 注入邀请风险邮件的去重锁（可选依赖）。
//
// 为什么不能只用仓储的 risk_updated_at：打标与发信在同一批流程里先后发生，
// risk_updated_at 刚被刷新成当前时间，基于「最近 24h 已提示」的 DB 过滤会把本轮
// 新标记的账号全部排除，导致首次命中永远收不到邮件（链接团伙扫描曾因此完全不发信）。
// 用「同一账号 SETNX 成功才发」的 Redis 键来表达「最近一次发信时间」，语义才正确。
func (s *AffiliateService) SetInviteRiskEmailLocker(locker IPConsistencyPenaltyLocker) {
	if s == nil {
		return
	}
	s.riskEmailLocker = locker
}

func NewAffiliateService(repo AffiliateRepository, settingService *SettingService, authCacheInvalidator APIKeyAuthCacheInvalidator, billingCacheService *BillingCacheService, emailService *EmailService) *AffiliateService {
	return &AffiliateService{
		repo:                 repo,
		settingService:       settingService,
		authCacheInvalidator: authCacheInvalidator,
		billingCacheService:  billingCacheService,
		emailService:         emailService,
	}
}

// MarkUserRisk 写入单条风险标记（只升不降的旁路能力），失败仅记日志、不影响主流程。
// 用于注册网关的实时软性标记（如同 IP 关联账号数超阈值），区别于批量扫描与邀请绑定评估。
// 返回值表示本次是否真的新增了证据：供热路径调用方只在状态跃迁时记 WARN，避免刷屏。
func (s *AffiliateService) MarkUserRisk(ctx context.Context, userID int64, level string, reasons []string) bool {
	if s == nil || s.repo == nil || userID <= 0 || level == "" {
		return false
	}
	marks := []UserRiskMark{{UserID: userID, Level: level, Reasons: reasons}}
	applied, _ := s.bumpRiskMarks(ctx, marks)
	if len(applied) == 0 {
		return false
	}
	s.invalidateRiskMarkedCaches(ctx, applied)
	return true
}

// BumpUserRiskMarksBatch 批量写入风险标记（只升不降），供共享 IP 等周期性风控扫描调用。
// 与 MarkUserRisk 同款语义：失败只记日志、不影响扫描主循环；成功后失效认证/余额缓存。
func (s *AffiliateService) BumpUserRiskMarksBatch(ctx context.Context, marks []UserRiskMark) {
	if s == nil || s.repo == nil || len(marks) == 0 {
		return
	}
	applied, _ := s.bumpRiskMarks(ctx, marks)
	if len(applied) == 0 {
		return
	}
	s.invalidateRiskMarkedCaches(ctx, applied)
}

// MarkUserRiskBatch 批量写入同一等级的风险标记（一次 SQL），供团伙风控批量处置使用。
// 语义与 MarkUserRisk 一致：只升不降、失败只记日志，调用方逐用户的返回值语义不适用。
func (s *AffiliateService) MarkUserRiskBatch(ctx context.Context, userIDs []int64, level string, reasons []string) {
	if s == nil || s.repo == nil || level == "" || len(userIDs) == 0 {
		return
	}
	marks := make([]UserRiskMark, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID <= 0 {
			continue
		}
		marks = append(marks, UserRiskMark{UserID: userID, Level: level, Reasons: reasons})
	}
	s.BumpUserRiskMarksBatch(ctx, marks)
}

// IsEnabled reports whether the affiliate (邀请返利) feature is turned on.
func (s *AffiliateService) IsEnabled(ctx context.Context) bool {
	if s == nil || s.settingService == nil {
		return AffiliateEnabledDefault
	}
	return s.settingService.IsAffiliateEnabled(ctx)
}

func (s *AffiliateService) EnsureUserAffiliate(ctx context.Context, userID int64) (*AffiliateSummary, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.EnsureUserAffiliate(ctx, userID)
}

func (s *AffiliateService) GetAffiliateDetail(ctx context.Context, userID int64) (*AffiliateDetail, error) {
	// Lazy thaw: move any matured frozen quota to available before reading.
	if s != nil && s.repo != nil {
		// best-effort: thaw failure is non-fatal
		_, _ = s.repo.ThawFrozenQuota(ctx, userID)
	}

	summary, err := s.EnsureUserAffiliate(ctx, userID)
	if err != nil {
		return nil, err
	}
	invitees, err := s.listInvitees(ctx, userID)
	if err != nil {
		return nil, err
	}
	// 面向邀请人的规则开关展示值；settingService 缺失时按关闭处理。
	var requireInviterRecharged, rebateCapByInviterRecharge bool
	// 注册奖励金额同样取自后台设置，避免邀请页文案与实际发放金额不一致。
	var registerReward float64
	if s.settingService != nil {
		requireInviterRecharged = s.settingService.IsAffiliateRequireInviterRecharged(ctx)
		rebateCapByInviterRecharge = s.settingService.IsAffiliateRebateCapByInviterRecharge(ctx)
		registerReward = s.settingService.GetAffiliateRegisterReward(ctx)
	}
	return &AffiliateDetail{
		UserID:                     summary.UserID,
		AffCode:                    summary.AffCode,
		InviterID:                  summary.InviterID,
		AffCount:                   summary.AffCount,
		AffQuota:                   summary.AffQuota,
		AffFrozenQuota:             summary.AffFrozenQuota,
		AffHistoryQuota:            summary.AffHistoryQuota,
		EffectiveRebateRatePercent: s.resolveRebateRatePercent(ctx, summary),
		RequireInviterRecharged:    requireInviterRecharged,
		RebateCapByInviterRecharge: rebateCapByInviterRecharge,
		RegisterReward:             registerReward,
		Invitees:                   invitees,
	}, nil
}

// BindInviterByCode 将注册用户绑定到邀请码对应的邀请人。
//
// registerIP 为被邀请人注册时的客户端 IP，用于「同 IP 多账号共用一个邀请人」风控：
//   - 风控模式 off 时跳过校验；
//   - registerIP 为空且风控开启时 fail-close，返回 ErrAffiliateIPGuardMissingIP，
//     不绑定邀请人、不发放注册奖励（各注册渠道必须透传真实客户端 IP）；
//   - 命中同 IP 阈值时：block 模式直接返回 ErrAffiliateIPGuardBlocked；review 模式记录
//     一条待审核事件后返回 ErrAffiliateIPGuardReview。两种情况都**不**绑定邀请人、
//     不发放注册奖励，避免通过批量注册套取奖励。
func (s *AffiliateService) BindInviterByCode(ctx context.Context, userID int64, rawCode string, registerIP string) error {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return nil
	}
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	// 总开关关闭时，注册阶段静默忽略 aff 参数（不报错，避免阻断注册流程）
	if !s.IsEnabled(ctx) {
		return nil
	}
	if !isValidAffiliateCodeFormat(code) {
		return ErrAffiliateCodeInvalid
	}

	selfSummary, err := s.repo.EnsureUserAffiliate(ctx, userID)
	if err != nil {
		return err
	}
	if selfSummary.InviterID != nil {
		return nil
	}

	inviterSummary, err := s.repo.GetAffiliateByCode(ctx, code)
	if err != nil {
		if errors.Is(err, ErrAffiliateProfileNotFound) {
			return ErrAffiliateCodeInvalid
		}
		return err
	}
	if inviterSummary == nil || inviterSummary.UserID <= 0 || inviterSummary.UserID == userID {
		return ErrAffiliateCodeInvalid
	}

	if err := s.enforceIPGuard(ctx, userID, inviterSummary.UserID, registerIP); err != nil {
		return err
	}

	bound, err := s.repo.BindInviter(ctx, userID, inviterSummary.UserID)
	if err != nil {
		return err
	}
	if !bound {
		return ErrAffiliateAlreadyBound
	}

	// 邀请注册奖励：被邀请人注册成功后，按系统配置金额立即发放给邀请人。
	// 计入邀请人可用 affiliate 配额（冻结 0 小时，可由邀请人在后台转入余额）。
	// 失败不影响注册主流程，仅记录日志。
	if reward := s.settingService.GetAffiliateRegisterReward(ctx); reward > 0 {
		if _, err := s.repo.AccrueRegistrationReward(ctx, inviterSummary.UserID, userID, reward); err != nil {
			logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to accrue registration reward for inviter %d (invitee %d): %v", inviterSummary.UserID, userID, err)
		} else {
			logger.LegacyPrintf("service.affiliate", "[Affiliate] Registration reward %.2f credited to inviter %d (invitee %d)", reward, inviterSummary.UserID, userID)
		}
	}

	// 邀请注册风险评估已延后到「被邀请人首次调用 API」时执行（用户拍板 2026-11-23）：
	// 注册阶段不再即时打标/扣款/发邮件——被邀请人很可能是正常用户，邀请关系成立本身
	// 不构成处罚依据。首用时由 ipConsistency 钩子调用 EvaluateInviterFirstUseRisk，
	// 只评估邀请人、不牵连被邀请人（见 middleware/ip_consistency.go）。
	return nil
}

// enforceIPGuard 执行「注册 IP 与邀请人关联」风控校验。
//
// 返回 nil 表示放行；否则返回 ErrAffiliateIPGuardBlocked / ErrAffiliateIPGuardReview /
// ErrAffiliateIPGuardMissingIP。风控关闭或依赖缺失时放行，查询失败仍 fail-open 保可用性。
// 但风控开启且 registerIP 为空时 fail-close：无法验证 IP 就不建立邀请关系、不发奖励，
// 否则任何能构造空 IP 上下文的注册渠道都能无限刷邀请返利。
func (s *AffiliateService) enforceIPGuard(ctx context.Context, inviteeID, inviterID int64, registerIP string) error {
	registerIP = strings.TrimSpace(registerIP)
	if s == nil || s.settingService == nil || s.repo == nil {
		return nil
	}
	mode := s.settingService.GetAffiliateIPGuardMode(ctx)
	if mode == AffiliateIPGuardModeOff {
		return nil
	}
	if registerIP == "" {
		logger.LegacyPrintf("service.affiliate", "[Affiliate] IP guard fail-close: missing registration ip for inviter %d (invitee %d)", inviterID, inviteeID)
		return ErrAffiliateIPGuardMissingIP
	}
	maxAccounts := s.settingService.GetAffiliateIPGuardMaxAccounts(ctx)
	if maxAccounts < 1 {
		maxAccounts = AffiliateIPGuardMaxAccountsDefault
	}

	count, err := s.repo.CountInviteesByInviterAndIP(ctx, inviterID, registerIP)
	if err != nil {
		// 查询失败不阻断注册，仅记录日志。
		logger.LegacyPrintf("service.affiliate", "[Affiliate] IP guard count failed for inviter %d ip %s: %v", inviterID, registerIP, err)
		return nil
	}
	if count < maxAccounts {
		return nil
	}

	logger.LegacyPrintf("service.affiliate", "[Affiliate] IP guard hit: inviter %d already has %d invitee(s) from ip %s (max %d), mode=%s", inviterID, count, registerIP, maxAccounts, mode)
	if mode == AffiliateIPGuardModeReview {
		if _, evErr := s.repo.CreateAffiliateGuardEvent(ctx, inviteeID, inviterID, registerIP, AffiliateGuardReasonIPShare); evErr != nil {
			logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to record guard event for invitee %d inviter %d: %v", inviteeID, inviterID, evErr)
		}
		return ErrAffiliateIPGuardReview
	}
	return ErrAffiliateIPGuardBlocked
}

func (s *AffiliateService) AccrueInviteRebate(ctx context.Context, inviteeUserID int64, baseRechargeAmount float64) (float64, error) {
	return s.AccrueInviteRebateForOrder(ctx, inviteeUserID, baseRechargeAmount, nil)
}

func (s *AffiliateService) AccrueInviteRebateForOrder(ctx context.Context, inviteeUserID int64, baseRechargeAmount float64, sourceOrderID *int64) (float64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	if inviteeUserID <= 0 || baseRechargeAmount <= 0 || math.IsNaN(baseRechargeAmount) || math.IsInf(baseRechargeAmount, 0) {
		return 0, nil
	}
	// 总开关关闭时，新充值不再产生返利
	if !s.IsEnabled(ctx) {
		return 0, nil
	}

	inviteeSummary, err := s.repo.EnsureUserAffiliate(ctx, inviteeUserID)
	if err != nil {
		return 0, err
	}
	if inviteeSummary.InviterID == nil || *inviteeSummary.InviterID <= 0 {
		return 0, nil
	}

	// 加载邀请人 profile，优先使用专属比例（覆盖全局）
	inviterSummary, err := s.repo.EnsureUserAffiliate(ctx, *inviteeSummary.InviterID)
	if err != nil {
		return 0, err
	}
	// 有效期检查：超过返利有效期后不再产生返利
	if s.settingService != nil {
		if durationDays := s.settingService.GetAffiliateRebateDurationDays(ctx); durationDays > 0 {
			if time.Now().After(inviteeSummary.CreatedAt.AddDate(0, 0, durationDays)) {
				return 0, nil
			}
		}
	}

	rebateRatePercent := s.resolveRebateRatePercent(ctx, inviterSummary)
	rebate := roundTo(baseRechargeAmount*(rebateRatePercent/100), 8)
	if rebate <= 0 {
		return 0, nil
	}

	// 单人上限检查：精确截断到剩余额度
	if s.settingService != nil {
		if perInviteeCap := s.settingService.GetAffiliateRebatePerInviteeCap(ctx); perInviteeCap > 0 {
			existing, err := s.repo.GetAccruedRebateFromInvitee(ctx, *inviteeSummary.InviterID, inviteeUserID)
			if err != nil {
				return 0, err
			}
			if existing >= perInviteeCap {
				return 0, nil
			}
			if remaining := perInviteeCap - existing; rebate > remaining {
				rebate = roundTo(remaining, 8)
			}
		}
	}

	// 邀请人自身充值门槛：
	//   1) requireInviterRecharge：邀请人没充过值就完全不返（双方都充值才返）；
	//   2) capByInviterRecharge：邀请人累计充值返利不超过其本人累计实充金额。
	// 两个开关都关闭时不查库，保持与历史完全一致的路径。
	var requireInviterRecharge, capByInviterRecharge bool
	if s.settingService != nil {
		requireInviterRecharge = s.settingService.IsAffiliateRequireInviterRecharged(ctx)
		capByInviterRecharge = s.settingService.IsAffiliateRebateCapByInviterRecharge(ctx)
	}
	if requireInviterRecharge || capByInviterRecharge {
		inviterRechargeTotal, err := s.repo.GetCompletedRechargeTotal(ctx, *inviteeSummary.InviterID)
		if err != nil {
			return 0, err
		}
		var inviterAccruedRebate float64
		if capByInviterRecharge {
			inviterAccruedRebate, err = s.repo.GetAccruedRebateTotal(ctx, *inviteeSummary.InviterID)
			if err != nil {
				return 0, err
			}
		}
		rebate = applyInviterRechargeGate(rebate, inviterRechargeTotal, inviterAccruedRebate, requireInviterRecharge, capByInviterRecharge)
		if rebate <= 0 {
			return 0, nil
		}
	}

	var freezeHours int
	if s.settingService != nil {
		freezeHours = s.settingService.GetAffiliateRebateFreezeHours(ctx)
	}
	applied, err := s.repo.AccrueQuota(ctx, *inviteeSummary.InviterID, inviteeUserID, rebate, freezeHours, sourceOrderID)
	if err != nil {
		return 0, err
	}
	if !applied {
		return 0, nil
	}
	return rebate, nil
}

// ClawbackInviteRebateForOrder 在订单退款/冲正成功时按比例扣回该订单产生的充值返利。
// ratio = 退款金额 / 订单原始金额，调用方保证落在 (0,1]。
// 这是纠错动作，不受 affiliate_enabled 开关影响：开关只控制新返利，不控制历史返利回收。
// 扣回失败由调用方记审计日志，不阻断退款主流程。
func (s *AffiliateService) ClawbackInviteRebateForOrder(ctx context.Context, orderID int64, ratio float64) (float64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	if orderID <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || ratio > 1 {
		return 0, nil
	}
	clawed, err := s.repo.ClawbackQuotaByOrder(ctx, orderID, ratio)
	if err != nil {
		return 0, err
	}
	return clawed, nil
}

// applyInviterRechargeGate 把「邀请人自己也充值」的两个开关作用到一笔待计提返利上：
//   - requireRecharge：邀请人累计实充为 0 时不产生返利（双方都充值才返）；
//   - capByRecharge：邀请人历史累计充值返利 alreadyAccrued 加上本笔不得超过其累计实充，
//     超出部分截断；额度用尽时返 0。
//
// 对应开关关闭时该约束不生效；两个都关闭时原样返回 rebate。
func applyInviterRechargeGate(rebate, inviterRechargeTotal, alreadyAccrued float64, requireRecharge, capByRecharge bool) float64 {
	if rebate <= 0 || math.IsNaN(rebate) || math.IsInf(rebate, 0) {
		return 0
	}
	if requireRecharge && inviterRechargeTotal <= 0 {
		return 0
	}
	if !capByRecharge {
		return rebate
	}
	remaining := roundTo(inviterRechargeTotal-alreadyAccrued, 8)
	if remaining <= 0 {
		return 0
	}
	if rebate > remaining {
		return remaining
	}
	return rebate
}

// resolveRebateRatePercent returns the inviter's exclusive rate when set,
// otherwise the global setting value (clamped to [Min, Max]).
func (s *AffiliateService) resolveRebateRatePercent(ctx context.Context, inviter *AffiliateSummary) float64 {
	if inviter != nil && inviter.AffRebateRatePercent != nil {
		v := *inviter.AffRebateRatePercent
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return s.globalRebateRatePercent(ctx)
		}
		return clampAffiliateRebateRate(v)
	}
	return s.globalRebateRatePercent(ctx)
}

// globalRebateRatePercent reads the system-wide rebate rate via SettingService,
// returning the documented default when SettingService is unavailable.
func (s *AffiliateService) globalRebateRatePercent(ctx context.Context) float64 {
	if s == nil || s.settingService == nil {
		return AffiliateRebateRateDefault
	}
	return s.settingService.GetAffiliateRebateRatePercent(ctx)
}

func (s *AffiliateService) TransferAffiliateQuota(ctx context.Context, userID int64) (float64, float64, error) {
	if s == nil || s.repo == nil {
		return 0, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}

	transferred, balance, err := s.repo.TransferQuotaToBalance(ctx, userID)
	if err != nil {
		return 0, 0, err
	}
	if transferred > 0 {
		s.invalidateAffiliateCaches(ctx, userID)
	}
	return transferred, balance, nil
}

func (s *AffiliateService) listInvitees(ctx context.Context, inviterID int64) ([]AffiliateInvitee, error) {
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	invitees, err := s.repo.ListInvitees(ctx, inviterID, AffiliateInviteeRecordLimit)
	if err != nil {
		return nil, err
	}
	for i := range invitees {
		invitees[i].Email = maskEmail(invitees[i].Email)
	}
	return invitees, nil
}

func roundTo(v float64, scale int) float64 {
	factor := math.Pow10(scale)
	return math.Round(v*factor) / factor
}

func maskEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	at := strings.Index(email, "@")
	if at <= 0 || at >= len(email)-1 {
		return "***"
	}

	local := email[:at]
	domain := email[at+1:]
	dot := strings.LastIndex(domain, ".")

	maskedLocal := maskSegment(local)
	if dot <= 0 || dot >= len(domain)-1 {
		return maskedLocal + "@" + maskSegment(domain)
	}

	domainName := domain[:dot]
	tld := domain[dot:]
	return maskedLocal + "@" + maskSegment(domainName) + tld
}

func maskSegment(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return "***"
	}
	if len(r) == 1 {
		return string(r[0]) + "***"
	}
	return string(r[0]) + "***"
}

func (s *AffiliateService) invalidateAffiliateCaches(ctx context.Context, userID int64) {
	if s.authCacheInvalidator != nil {
		s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
	if s.billingCacheService != nil {
		if err := s.billingCacheService.InvalidateUserBalance(ctx, userID); err != nil {
			logger.LegacyPrintf("service.affiliate", "[Affiliate] Failed to invalidate billing cache for user %d: %v", userID, err)
		}
	}
}

// =========================
// Admin: 专属配置管理
// =========================

// validateExclusiveRate ensures a per-user override is finite and within
// [Min, Max]. nil is always valid (means "clear / fall back to global").
func validateExclusiveRate(ratePercent *float64) error {
	if ratePercent == nil {
		return nil
	}
	v := *ratePercent
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return infraerrors.BadRequest("INVALID_RATE", "invalid rebate rate")
	}
	if v < AffiliateRebateRateMin || v > AffiliateRebateRateMax {
		return infraerrors.BadRequest("INVALID_RATE", "rebate rate out of range")
	}
	return nil
}

// AdminUpdateUserAffCode 管理员改写用户的邀请码（专属邀请码）。
func (s *AffiliateService) AdminUpdateUserAffCode(ctx context.Context, userID int64, rawCode string) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if !isValidAffiliateCodeFormat(code) {
		return ErrAffiliateCodeInvalid
	}
	return s.repo.UpdateUserAffCode(ctx, userID, code)
}

// AdminResetUserAffCode 重置用户邀请码为系统随机码。
func (s *AffiliateService) AdminResetUserAffCode(ctx context.Context, userID int64) (string, error) {
	if s == nil || s.repo == nil {
		return "", infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ResetUserAffCode(ctx, userID)
}

// AdminSetUserRebateRate 设置/清除用户专属返利比例。ratePercent==nil 表示清除。
func (s *AffiliateService) AdminSetUserRebateRate(ctx context.Context, userID int64, ratePercent *float64) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := validateExclusiveRate(ratePercent); err != nil {
		return err
	}
	return s.repo.SetUserRebateRate(ctx, userID, ratePercent)
}

// AdminBatchSetUserRebateRate 批量设置/清除用户专属返利比例。
func (s *AffiliateService) AdminBatchSetUserRebateRate(ctx context.Context, userIDs []int64, ratePercent *float64) error {
	if s == nil || s.repo == nil {
		return infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	if err := validateExclusiveRate(ratePercent); err != nil {
		return err
	}
	cleaned := make([]int64, 0, len(userIDs))
	for _, uid := range userIDs {
		if uid > 0 {
			cleaned = append(cleaned, uid)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	return s.repo.BatchSetUserRebateRate(ctx, cleaned, ratePercent)
}

// AdminWithdrawQuota 登记一笔已在站外打款的线下提现：从用户可提取返利额度
// 中扣除 amount，并写入 action=withdraw 的流水。冻结期内的额度不可扣除。
// 金额按返利流水精度保留 8 位小数，舍入后必须为正。
//
// idempotencyKey 标识一次登记且必填：同一个键只扣减一次，重复请求在用户与金额
// 一致时返回首次登记的结果，不一致时返回 ErrIdempotencyKeyConflict。
func (s *AffiliateService) AdminWithdrawQuota(ctx context.Context, userID int64, amount float64, idempotencyKey string) (*AffiliateWithdrawResult, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	key, err := NormalizeIdempotencyKey(idempotencyKey)
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, ErrIdempotencyKeyRequired
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, ErrAffiliateWithdrawAmountInvalid
	}
	amount = roundTo(amount, 8)
	if amount <= 0 || math.IsInf(amount, 0) {
		return nil, ErrAffiliateWithdrawAmountInvalid
	}
	return s.repo.WithdrawQuota(ctx, userID, amount, affiliateWithdrawOperationID(key))
}

// affiliateWithdrawOperationID 把线下提现登记的幂等键映射为流水的 operation_id，
// 同一个键始终得到同一个值。
func affiliateWithdrawOperationID(idempotencyKey string) string {
	sum := sha256.Sum256([]byte("admin.affiliates.withdraw\x00" + idempotencyKey))
	return hex.EncodeToString(sum[:])
}

// AdminListCustomUsers 列出有专属配置的用户。
func (s *AffiliateService) AdminListCustomUsers(ctx context.Context, filter AffiliateAdminFilter) ([]AffiliateAdminEntry, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListUsersWithCustomSettings(ctx, filter)
}

func (s *AffiliateService) AdminListInviteRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateInviteRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateInviteRecords(ctx, normalizeAffiliateRecordFilter(filter))
}

func (s *AffiliateService) AdminListRebateRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateRebateRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateRebateRecords(ctx, normalizeAffiliateRecordFilter(filter))
}

func (s *AffiliateService) AdminListTransferRecords(ctx context.Context, filter AffiliateRecordFilter) ([]AffiliateTransferRecord, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	return s.repo.ListAffiliateTransferRecords(ctx, normalizeAffiliateRecordFilter(filter))
}

func (s *AffiliateService) AdminGetUserOverview(ctx context.Context, userID int64) (*AffiliateUserOverview, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER", "invalid user")
	}
	if s == nil || s.repo == nil {
		return nil, infraerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", "affiliate service unavailable")
	}
	overview, err := s.repo.GetAffiliateUserOverview(ctx, userID)
	if err != nil {
		return nil, err
	}
	if overview != nil {
		if !overview.RebateRateCustom {
			overview.RebateRatePercent = s.globalRebateRatePercent(ctx)
		}
		overview.RebateRatePercent = clampAffiliateRebateRate(overview.RebateRatePercent)
	}
	return overview, nil
}

func normalizeAffiliateRecordFilter(filter AffiliateRecordFilter) AffiliateRecordFilter {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 100 {
		filter.PageSize = 100
	}
	filter.Search = strings.TrimSpace(filter.Search)
	filter.SortBy = strings.TrimSpace(filter.SortBy)
	return filter
}
