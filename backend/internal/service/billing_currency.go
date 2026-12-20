package service

import (
	"context"
	"log/slog"
)

// defaultUSDToCNYRate 是 CNY 站点的兜底换算汇率（1 USD = 7.2 CNY）。
// 只在后台未配置或配置了明显非法值（<=1）时启用：正常路径必须读后台配置。
const defaultUSDToCNYRate = 7.2

// BillingCurrency 描述当前站点面向用户的记账币种。
// Rate = 1 USD 可兑换多少用户币种；USD 站点恒为 1。
type BillingCurrency struct {
	Code string
	Rate float64
}

// USDToUserCurrency 把内部 USD 成本换算成当前站点的用户币种金额。
// 金额非法或为 0 时保持 0，不产生负扣费。
func (c BillingCurrency) USDToUserCurrency(usd float64) float64 {
	if usd <= 0 || c.Rate <= 0 || c.Code == BalanceCurrencyUSD {
		return usd
	}
	return usd * c.Rate
}

// BillingCurrency 读取当前激活站点的用户记账币种与换算汇率。
// 三个 key 均走 60s 进程内缓存，热路径不直查 DB。
func (s *SettingService) BillingCurrency(ctx context.Context) BillingCurrency {
	currency := BillingCurrency{Code: BalanceCurrencyUSD, Rate: 1}
	if s == nil || s.settingRepo == nil {
		return currency
	}

	activeRaw, _ := s.getCachedSettingValue(ctx, SettingKeyActiveSite)
	profilesRaw, _ := s.getCachedSettingValue(ctx, SettingKeySiteProfiles)
	rateRaw, _ := s.getCachedSettingValue(ctx, SettingSubscriptionUSDToCNYRate)

	profiles := parseSiteProfiles(profilesRaw)
	active := normalizeActiveSite(activeRaw, profiles)
	code := normalizeBalanceCurrency(profiles[active].BalanceCurrency)
	if code != BalanceCurrencyCNY {
		return currency
	}

	rate := normalizeSubscriptionUSDToCNYRate(pcParseFloat(rateRaw, defaultUSDToCNYRate))
	if rate <= 1 {
		// 1 USD = 1 CNY 是历史误配置，不能继续按 1:1 扣人民币余额。
		slog.Warn("invalid USD to CNY rate for CNY billing site, using safe default",
			"configured_rate", rate,
			"fallback_rate", defaultUSDToCNYRate,
			"active_site", active,
		)
		rate = defaultUSDToCNYRate
	}
	return BillingCurrency{Code: BalanceCurrencyCNY, Rate: rate}
}
