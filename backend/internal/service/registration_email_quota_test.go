package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// 白名单域名豁免域名配额：gmail/outlook 等主流邮箱在正常注册量下不应被每日配额误伤。
// 2026-12-18 曾把白名单改成「只放行、不豁免配额」，导致 gmail.com 每天全站只能注册 2 个，
// 第 3 个起全部被拒。这里是恢复原行为的契约测试。
func TestRegistrationEmailWhitelistedDomainExemptFromQuota(t *testing.T) {
	whitelist := []string{"@outlook.com", "@gmail.com"}

	require.True(t, IsRegistrationEmailSuffixAllowed("user@outlook.com", whitelist))
	require.False(t, IsRegistrationEmailSuffixLimited("user@outlook.com", whitelist))
	require.False(t, IsRegistrationEmailSuffixLimited("user@gmail.com", whitelist))
	// 白名单外域名仍受配额约束。
	require.True(t, IsRegistrationEmailSuffixLimited("user@suspicious.example", whitelist))
	// OAuth / Connect 合成邮箱不参与域名配额。
	require.False(t, IsRegistrationEmailSuffixLimited("user@oidc-connect.invalid", whitelist))
}
