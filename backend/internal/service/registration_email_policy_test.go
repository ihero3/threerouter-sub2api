//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeRegistrationEmailSuffixWhitelist(t *testing.T) {
	got, err := NormalizeRegistrationEmailSuffixWhitelist([]string{"example.com", "@EXAMPLE.COM", " @foo.bar ", "*.EDU.CN"})
	require.NoError(t, err)
	require.Equal(t, []string{"@example.com", "@foo.bar", "*.edu.cn"}, got)
}

func TestNormalizeRegistrationEmailSuffixWhitelist_Invalid(t *testing.T) {
	for _, item := range []string{"@invalid_domain", "*.", "*", "*.@", "*.foo"} {
		t.Run(item, func(t *testing.T) {
			_, err := NormalizeRegistrationEmailSuffixWhitelist([]string{item})
			require.Error(t, err)
		})
	}
}

func TestParseRegistrationEmailSuffixWhitelist(t *testing.T) {
	got := ParseRegistrationEmailSuffixWhitelist(`["example.com","@foo.bar","*.EDU.CN","@invalid_domain","*.foo"]`)
	require.Equal(t, []string{"@example.com", "@foo.bar", "*.edu.cn"}, got)
}

func TestIsRegistrationEmailDomainBlacklisted(t *testing.T) {
	blacklist := []string{"@my.id", "@spam.com", "*.bad.org"}
	// 精确域名
	require.True(t, IsRegistrationEmailDomainBlacklisted("user@my.id", blacklist))
	// 随机子域名：配置 my.id 即可拦截 abc.my.id 及其更深的子域名
	require.True(t, IsRegistrationEmailDomainBlacklisted("user@abc.my.id", blacklist))
	require.True(t, IsRegistrationEmailDomainBlacklisted("user@x.abc.my.id", blacklist))
	require.True(t, IsRegistrationEmailDomainBlacklisted("user@sub.bad.org", blacklist))
	// 近似域名不能误伤
	require.False(t, IsRegistrationEmailDomainBlacklisted("user@notmy.id", blacklist))
	require.False(t, IsRegistrationEmailDomainBlacklisted("user@my.id.com", blacklist))
	require.False(t, IsRegistrationEmailDomainBlacklisted("user@example.com", blacklist))
	// 空黑名单放行
	require.False(t, IsRegistrationEmailDomainBlacklisted("user@my.id", nil))
}

// TestIsRegistrationEmailBlacklisted_FullEmail 完整邮箱条目只精确拦截该地址，
// 即使其域名在白名单中放行。
func TestIsRegistrationEmailBlacklisted_FullEmail(t *testing.T) {
	blacklist := []string{"test@gmail.com"}
	whitelist := []string{"@gmail.com"}

	require.True(t, IsRegistrationEmailDomainBlacklisted("Test@Gmail.com", blacklist))
	require.True(t, IsRegistrationEmailDomainBlacklisted("test@gmail.com.", blacklist))
	// 同域名其他邮箱不受影响，且仍可正常通过白名单
	require.False(t, IsRegistrationEmailDomainBlacklisted("other@gmail.com", blacklist))
	require.True(t, IsRegistrationEmailSuffixAllowed("other@gmail.com", whitelist))
	// 完整邮箱不按域名后缀匹配子域名
	require.False(t, IsRegistrationEmailDomainBlacklisted("test@sub.gmail.com", blacklist))
}

func TestParseRegistrationEmailSuffixBlacklist(t *testing.T) {
	got := ParseRegistrationEmailSuffixBlacklist(
		`["my.id","@SPAM.COM","*.BAD.ORG","Test@Gmail.com","@invalid_domain",""]`,
	)
	require.Equal(t, []string{"@my.id", "@spam.com", "*.bad.org", "test@gmail.com"}, got)
}

func TestIsRegistrationEmailSuffixAllowed(t *testing.T) {
	require.True(t, IsRegistrationEmailSuffixAllowed("user@example.com", []string{"@example.com"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("user@example.com.", []string{"@example.com"}))
	require.False(t, IsRegistrationEmailSuffixAllowed("user@sub.example.com", []string{"@example.com"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("user@qq.com", []string{"@qq.com"}))
	require.False(t, IsRegistrationEmailSuffixAllowed("user@sub.qq.com", []string{"@qq.com"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("student@cs.edu.cn", []string{"*.edu.cn"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("student@edu.cn", []string{"*.edu.cn"}))
	require.False(t, IsRegistrationEmailSuffixAllowed("student@foo.cn", []string{"*.edu.cn"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("user@a.com", []string{"@a.com", "*.b.cn"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("user@school.b.cn", []string{"@a.com", "*.b.cn"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("user@b.cn", []string{"@a.com", "*.b.cn"}))
	require.False(t, IsRegistrationEmailSuffixAllowed("user@c.cn", []string{"@a.com", "*.b.cn"}))
	require.True(t, IsRegistrationEmailSuffixAllowed("user@any.com", []string{}))
}

func TestRegistrationEmailQuotaRejectsMalformedDomainWhenWhitelistConfigured(t *testing.T) {
	repo := &userRepoStub{}
	svc := newAuthService(repo, map[string]string{
		SettingKeyRegistrationEnabled:                 "true",
		SettingKeyRegistrationEmailSuffixWhitelist:    `["@example.com"]`,
		SettingKeyRegistrationEmailDomainQuotaEnabled: "true",
	}, nil, nil)

	_, _, err := svc.Register(context.Background(), "malformed-email", "password", "")

	require.ErrorIs(t, err, ErrEmailRiskRejected)
	require.Empty(t, repo.created)
}

func TestIsRegistrationEmailSuffixLimited(t *testing.T) {
	// 白名单域名豁免配额：2026-12-21 恢复 12-18 之前的原行为，
	// gmail 等主流邮箱在正常注册量下不应被每日配额误伤。
	// 白名单为空表示「不过滤」，所有域名都不局限额。
	require.False(t, IsRegistrationEmailSuffixLimited("user@custom.example", nil))
	// 白名单内域名豁免配额。
	require.False(t, IsRegistrationEmailSuffixLimited("user@example.com", []string{"@example.com"}))
	require.False(t, IsRegistrationEmailSuffixLimited("user@gmail.com", []string{"@gmail.com"}))
	// 白名单外域名仍受配额约束。
	require.True(t, IsRegistrationEmailSuffixLimited("user@custom.example", []string{"@example.com"}))
	// OAuth / Connect 合成邮箱不参与域名配额。
	require.False(t, IsRegistrationEmailSuffixLimited("user@oidc-connect.invalid", []string{"@example.com"}))
}

func TestRegistrationEmailDomainUsesRegistrableDomain(t *testing.T) {
	require.Equal(t, "abc.com", RegistrationEmailDomain("user@abc.com"))
	require.Equal(t, "abc.com", RegistrationEmailDomain("user@abcd.abc.com"))
	require.Equal(t, "example.co.uk", RegistrationEmailDomain("user@team.example.co.uk"))
	require.Equal(t, "example.com", RegistrationEmailDomain("user@example.com."))
	require.Equal(t, "example.com", RegistrationEmailDomain("user@team.example.com."))
}
