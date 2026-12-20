package service

import (
	"context"
)

// defaultUSDToCNYRate 是 USD 站点使用 CNY 网关时的兜底换算汇率（1 USD = 7.2 CNY）。
// CNY 站点的价格数字本身就是人民币，不走这个汇率。
const defaultUSDToCNYRate = 7.2

// BillingCurrency 描述当前站点面向用户的记账币种。
// 用户拍板口径：价格数字直接就是站点币种金额——CNY 站点的 0.201 表示 ¥0.201，
// 不再把模型价/视频价当成美元后乘汇率；因此 CNY 站点 Rate 恒为 1。
type BillingCurrency struct {
	Code string
	Rate float64
}

// USDToUserCurrency 保留历史兼容入口；当前口径下站点币种已直接体现在价格数字里，
// 不应再做汇率换算。返回原值，避免调用方误乘汇率导致双重计价。
func (c BillingCurrency) USDToUserCurrency(usd float64) float64 {
	return usd
}

// BillingCurrency 读取当前激活站点的用户记账币种。
// Rate 保留为兼容字段且恒为 1：价格数字本身已按站点币种计价，不再做汇率换算。
// 两个 key 均走 60s 进程内缓存，热路径不直查 DB。
func (s *SettingService) BillingCurrency(ctx context.Context) BillingCurrency {
	currency := BillingCurrency{Code: BalanceCurrencyUSD, Rate: 1}
	if s == nil || s.settingRepo == nil {
		return currency
	}

	activeRaw, _ := s.getCachedSettingValue(ctx, SettingKeyActiveSite)
	profilesRaw, _ := s.getCachedSettingValue(ctx, SettingKeySiteProfiles)
	profiles := parseSiteProfiles(profilesRaw)
	active := normalizeActiveSite(activeRaw, profiles)
	code := normalizeBalanceCurrency(profiles[active].BalanceCurrency)
	if code != BalanceCurrencyCNY {
		return currency
	}

	// CNY 站点价格数字直接是人民币，不读 SUBSCRIPTION_USD_TO_CNY_RATE，也不换算。
	return BillingCurrency{Code: BalanceCurrencyCNY, Rate: 1}
}
