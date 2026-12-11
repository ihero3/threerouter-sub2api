package service

import (
	"time"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID             int64
	Email          string
	Username       string
	Notes          string
	AvatarURL      string
	AvatarSource   string
	AvatarMIME     string
	AvatarByteSize int
	AvatarSHA256   string
	PasswordHash   string
	Role           string
	Balance        float64
	FrozenBalance  float64
	Concurrency    int
	Status         string
	AllowedGroups  []int64
	// RestrictPublicGroups narrows the public groups this user may bind to the
	// ones listed in AllowedGroups. False keeps the default, where every public
	// group is bindable.
	RestrictPublicGroups bool
	TokenVersion         int64 // Incremented on password change to invalidate existing tokens
	// TokenVersionResolved indicates TokenVersion already contains the fingerprint-derived
	// value expected in JWT claims and refresh-token state.
	TokenVersionResolved bool
	SignupSource         string
	// RegisterIP/RegisterCountry 注册时的客户端 IP 与 GeoIP 国家 ISO 代码。
	// 仅对采集启用后的新注册用户有值，存量用户为空（不回填）。
	RegisterIP      string
	RegisterCountry string
	// RiskLevel/RiskReasons 邀请注册风险标记（见迁移 245）。
	// suspect = 待人工复核，abnormal = 已判定异常：两者会拦截建 Key 与网关调用
	// （见 user_risk_access.go 的 RiskAccessBlocked），abnormal 还会同步停用账号。
	// 管理端复核放行会清空标记并恢复账号。
	RiskLevel     string
	RiskReasons   string
	RiskUpdatedAt *time.Time
	// ReviewedAt 非 nil 表示该用户已被管理员人工复核放行（已复核状态，迁移 253）。
	// 数据来自 user_risk_review_exemptions，与自动风控豁免同源：命中即豁免一切自动
	// 处罚。注意这是「已复核」凭据而非风险等级，与 RiskLevel 正交；已复核用户仍可
	// 被管理员手动禁用。仅用于管理端展示，不参与鉴权/限流/计费。
	ReviewedAt *time.Time
	// LookedCount 管理员人工跟进标记（见迁移 246）。
	// 仅用于管理端展示，不参与鉴权、限流或返利结算。
	LookedCount int
	// Recharged 表示「充过值」：累计充值金额 > 0，或历史上存在成功的正数充值记录。
	// 由仓储层在列表查询时按充值记录判定，仅用于管理端标注与筛选，不参与业务逻辑。
	Recharged    bool
	LastLoginAt  *time.Time
	LastActiveAt *time.Time
	LastUsedAt   *time.Time
	// LastUsedIP 用户最近一次 API 调用使用的客户端 IP（取自 usage_logs 最近一条有效记录）。
	// 仅用于管理端展示与风控研判，不参与鉴权、限流或计费。
	LastUsedIP string
	// LastUsedIPShared 表示该 IP 是否同时被其他用户使用过（≥5 个不同用户使用过）。
	// 仅用于管理端风控打标（Suspect），不参与业务逻辑。
	LastUsedIPShared bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time // 非 nil 表示用户已软删除

	// GroupRates 用户专属分组倍率配置
	// map[groupID]rateMultiplier
	GroupRates map[int64]float64

	// TOTP 双因素认证字段
	TotpSecretEncrypted *string    // AES-256-GCM 加密的 TOTP 密钥
	TotpEnabled         bool       // 是否启用 TOTP
	TotpEnabledAt       *time.Time // TOTP 启用时间

	// 余额不足通知
	BalanceNotifyEnabled       bool
	BalanceNotifyThresholdType string // "fixed" (default) | "percentage"
	BalanceNotifyThreshold     *float64
	BalanceNotifyExtraEmails   []NotifyEmailEntry
	TotalRecharged             float64

	// RPMLimit 用户级每分钟请求数上限（0 = 不限制）。仅在所用分组未设置 rpm_limit
	// 且该 (用户, 分组) 无 rpm_override 时作为全局兜底生效，计数键 rpm:u:{userID}:{min}。
	RPMLimit int

	// UserGroupRPMOverride 来自 auth cache snapshot 的 (user, group) RPM 覆盖值。
	// nil = 该 API Key 对应的 (user, group) 无 override；非 nil 时 checkRPM 直接使用，
	// 避免每请求查 DB。字段不持久化到数据库。
	UserGroupRPMOverride *int

	APIKeys       []APIKey
	Subscriptions []UserSubscription
}

func (u *User) IsAdmin() bool {
	return u.Role == RoleAdmin
}

func (u *User) IsActive() bool {
	return u.Status == StatusActive
}

// CanBindGroup checks whether a user can bind to a given group.
// For standard groups:
//   - Public groups (non-exclusive): bindable by every user, unless the user has
//     RestrictPublicGroups set, in which case the group must be in AllowedGroups
//   - Exclusive groups: only users with the group in AllowedGroups can bind
func (u *User) CanBindGroup(groupID int64, isExclusive bool) bool {
	// 公开分组（非专属）：默认所有用户都可以绑定；仅当该用户开启了公开分组
	// 限制时，才需要落在 AllowedGroups 中。
	if !isExclusive && !u.RestrictPublicGroups {
		return true
	}
	// 专属分组，以及受限用户的公开分组：需要在 AllowedGroups 中
	for _, id := range u.AllowedGroups {
		if id == groupID {
			return true
		}
	}
	return false
}

func (u *User) SetPassword(password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	u.PasswordHash = string(hash)
	return nil
}

func (u *User) CheckPassword(password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
}
