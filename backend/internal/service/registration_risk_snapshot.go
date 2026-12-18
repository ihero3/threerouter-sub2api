package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"strings"
	"time"
)

const (
	// RegistrationIPPrefix24LimitDefault 是同一 /24 在 24 小时窗口内允许注册的账号数。
	// 公司 NAT 多员工场景优先走 IP 白名单 / 人工复核，不放宽 /24 硬上限。
	RegistrationIPPrefix24LimitDefault = 8
	// RegistrationIPPrefix24Window 是 /24 注册配额与团伙扫描的统计窗口。
	RegistrationIPPrefix24Window = 24 * time.Hour
	// RegistrationIPPrefix16RiskThreshold 只产生风险分，不直接拦截，避免整段误封。
	RegistrationIPPrefix16RiskThreshold = 50
	// RegistrationIPPrefix16Window 是 /16 风险分统计窗口。
	RegistrationIPPrefix16Window = 24 * time.Hour
)

// RegistrationRiskSnapshot 是建号成功时固化的注册风险证据。
// 与 users 主表分开存放，避免为了风控证据改 ent schema。
type RegistrationRiskSnapshot struct {
	UserID           int64
	EmailDomain      string
	RegisterIP       string
	Prefix24         string
	Prefix16         string
	ASN              string
	UserAgentHash    string
	DeviceSignalHash string
	CaptchaRef       string
	RiskScore        int
	CreatedAt        time.Time
}

// RegistrationRiskSnapshotRepository 提供注册风险快照的读写能力。
// 独立窄接口：没有数据库的单测桩不实现时，整条风控静默跳过。
type RegistrationRiskSnapshotRepository interface {
	CreateRegistrationRiskSnapshot(ctx context.Context, snapshot *RegistrationRiskSnapshot) error
	GetRegistrationRiskSnapshot(ctx context.Context, userID int64) (*RegistrationRiskSnapshot, error)
}

// RegistrationIPPrefixRepository 提供按注册 IP 网段统计 / 列举账号的能力。
type RegistrationIPPrefixRepository interface {
	CountUsersByRegisterIPPrefix(ctx context.Context, prefix string, since time.Time) (int, error)
	ListUserIDsByRegisterIPPrefix(ctx context.Context, prefix string, since time.Time) ([]int64, error)
}

// RegistrationIPPrefix 把客户端 IP 归一成网段字符串。
// IPv4 使用 /24 与 /16；IPv6 使用 /48 与 /32，且返回 CIDR 形式。
// 非法 IP、私有 / 回环 / 链路本地地址返回空串，调用方据此跳过网段风控。
func RegistrationIPPrefix(clientIP string, bits int) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return ""
	}
	if addr.Is4() {
		if bits != 24 && bits != 16 {
			return ""
		}
		return netip.PrefixFrom(addr, bits).Masked().String()
	}
	if addr.Is6() {
		v6Bits := 48
		if bits == 16 {
			v6Bits = 32
		} else if bits != 24 {
			return ""
		}
		return netip.PrefixFrom(addr, v6Bits).Masked().String()
	}
	return ""
}

// RegistrationIPPrefixLike 把 CIDR 转成 SQL LIKE 前缀；只支持 IPv4。
// 服务层索引与迁移 288 的表达式索引口径一致。
func RegistrationIPPrefixLike(prefix string) string {
	p, err := netip.ParsePrefix(strings.TrimSpace(prefix))
	if err != nil || !p.Addr().Is4() {
		return ""
	}
	parts := strings.Split(p.Addr().String(), ".")
	switch p.Bits() {
	case 24:
		return parts[0] + "." + parts[1] + "." + parts[2] + ".%"
	case 16:
		return parts[0] + "." + parts[1] + ".%"
	default:
		return ""
	}
}

// RegistrationIPPrefixExpression 把 CIDR 转成迁移 288 表达式索引使用的等值键与掩码位数。
// /24 -> ("209.50.1", 24)，/16 -> ("209.50", 16)；非 IPv4 或非法掩码返回 ("", 0)。
// 返回串必须与迁移 288 的两个表达式索引逐字对应：
//
//	/24: split_part(register_ip,'.',1)||'.'||split_part(register_ip,'.',2)||'.'||split_part(register_ip,'.',3)
//	/16: split_part(register_ip,'.',1)||'.'||split_part(register_ip,'.',2)
//
// 为什么不用 LIKE：迁移 288 建的是表达式 B-tree 索引，只有查询里出现同样的表达式
// 才会命中；register_ip LIKE '209.50.1.%' 用的是裸列，永远走不到该索引。等值匹配
// 对参数化查询也稳定命中索引。
func RegistrationIPPrefixExpression(prefix string) (string, int) {
	p, err := netip.ParsePrefix(strings.TrimSpace(prefix))
	if err != nil || !p.Addr().Is4() {
		return "", 0
	}
	parts := strings.Split(p.Addr().String(), ".")
	switch p.Bits() {
	case 24:
		return parts[0] + "." + parts[1] + "." + parts[2], 24
	case 16:
		return parts[0] + "." + parts[1], 16
	default:
		return "", 0
	}
}

// HashRegistrationCaptchaRef 把验证码引用压成不可逆摘要，快照不存明文 token。
func HashRegistrationCaptchaRef(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:16])
}

type registrationRiskContextKey struct{}

// RegistrationRiskRequestValues 是 handler 侧收集的注册请求侧信号。
type RegistrationRiskRequestValues struct {
	UserAgentHash    string
	DeviceSignalHash string
	CaptchaRef       string
}

// WithRegistrationRiskRequestValues 把请求侧信号注入上下文，避免改动大量中间函数签名。
func WithRegistrationRiskRequestValues(ctx context.Context, values RegistrationRiskRequestValues) context.Context {
	if ctx == nil {
		return ctx
	}
	return context.WithValue(ctx, registrationRiskContextKey{}, values)
}

// RegistrationRiskRequestValuesFromContext 读取请求侧信号；缺失时返回零值。
func RegistrationRiskRequestValuesFromContext(ctx context.Context) RegistrationRiskRequestValues {
	if ctx == nil {
		return RegistrationRiskRequestValues{}
	}
	values, _ := ctx.Value(registrationRiskContextKey{}).(RegistrationRiskRequestValues)
	return values
}

// ShouldBlockRegistrationRiskFirstUse 判断首用是否命中高风险注册集群。
// 只有 risk_score>0 才启用强校验；普通用户与 VPN 场景不因 IP 不一致被单独阻断。
// comparePrefix24 更严格但只覆盖同 /24；comparePrefix16 作为代理池换 /24 的兜底。
func ShouldBlockRegistrationRiskFirstUse(snapshot *RegistrationRiskSnapshot, currentPrefix24, currentPrefix16, currentUserAgentHash string) bool {
	if snapshot == nil || snapshot.RiskScore <= 0 {
		return false
	}
	if snapshot.Prefix24 != "" && currentPrefix24 != "" && snapshot.Prefix24 != currentPrefix24 {
		return true
	}
	if snapshot.Prefix16 != "" && currentPrefix16 != "" && snapshot.Prefix16 != currentPrefix16 {
		return true
	}
	if snapshot.UserAgentHash != "" && currentUserAgentHash != "" && snapshot.UserAgentHash != currentUserAgentHash {
		return true
	}
	return false
}
