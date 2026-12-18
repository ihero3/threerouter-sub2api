package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRegistrationIPPrefix(t *testing.T) {
	require.Equal(t, "209.50.1.0/24", RegistrationIPPrefix("209.50.1.7", 24))
	require.Equal(t, "209.50.0.0/16", RegistrationIPPrefix("209.50.1.7", 16))
	// 私网 / 回环 / 非法 IP 不进入网段风控，避免公司内网或本机误伤。
	require.Empty(t, RegistrationIPPrefix("10.0.0.7", 24))
	require.Empty(t, RegistrationIPPrefix("127.0.0.1", 24))
	require.Empty(t, RegistrationIPPrefix("not-an-ip", 24))
}

func TestRegistrationIPPrefixLike(t *testing.T) {
	require.Equal(t, "209.50.1.%", RegistrationIPPrefixLike("209.50.1.0/24"))
	require.Equal(t, "209.50.%", RegistrationIPPrefixLike("209.50.0.0/16"))
	require.Empty(t, RegistrationIPPrefixLike("2001:db8::/48"))
}

func TestRegistrationIPPrefixExpression(t *testing.T) {
	// 等值串必须与迁移 288 的 split_part 表达式索引口径逐字一致。
	value, bits := RegistrationIPPrefixExpression("209.50.1.0/24")
	require.Equal(t, "209.50.1", value)
	require.Equal(t, 24, bits)

	value, bits = RegistrationIPPrefixExpression("209.50.0.0/16")
	require.Equal(t, "209.50", value)
	require.Equal(t, 16, bits)

	// IPv6 与非法输入不走网段聚合，返回空值让仓储侧跳过查询（fail-open）。
	value, bits = RegistrationIPPrefixExpression("2001:db8::/48")
	require.Empty(t, value)
	require.Zero(t, bits)
	value, bits = RegistrationIPPrefixExpression("not-a-cidr")
	require.Empty(t, value)
	require.Zero(t, bits)
	// /8 等非目标掩码不生成表达式，避免与索引口径不符。
	value, bits = RegistrationIPPrefixExpression("10.0.0.0/8")
	require.Empty(t, value)
	require.Zero(t, bits)
}

func TestShouldBlockRegistrationRiskFirstUse(t *testing.T) {
	snapshot := &RegistrationRiskSnapshot{
		Prefix24:      "209.50.1.0/24",
		Prefix16:      "209.50.0.0/16",
		UserAgentHash: "ua-hash",
		RiskScore:     1,
	}

	// 高风险快照：换 /24、换 /16、换 UA 任一命中即阻断。
	require.True(t, ShouldBlockRegistrationRiskFirstUse(snapshot, "209.50.2.0/24", "209.50.0.0/16", "ua-hash"))
	require.True(t, ShouldBlockRegistrationRiskFirstUse(snapshot, "209.50.1.0/24", "104.207.0.0/16", "ua-hash"))
	require.True(t, ShouldBlockRegistrationRiskFirstUse(snapshot, "209.50.1.0/24", "209.50.0.0/16", "other-ua"))

	// 普通用户 risk_score=0：即便 IP 与 UA 全部变化也不阻断，避免 VPN 注册后换网络使用被误伤。
	snapshot.RiskScore = 0
	require.False(t, ShouldBlockRegistrationRiskFirstUse(snapshot, "1.1.1.0/24", "1.1.0.0/16", "other-ua"))
}
