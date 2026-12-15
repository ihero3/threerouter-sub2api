/**
 * 余额金额展示口径。
 *
 * balance 的数值就是记账币种的元（B 站 balance 1 = ¥1），这里只决定符号，
 * **不做汇率换算**，避免把已经按人民币入账的余额再乘一次汇率。
 *
 * 站点币种由后端 site_profiles.balance_currency 下发：
 *   - site_a（默认 / A 站）→ USD → 恒显示 $
 *   - site_b（B 站）→ CNY → 中文界面显示 ¥，英文界面仍显示 $（用户口径）
 */
export type BalanceCurrency = 'USD' | 'CNY'

export function normalizeBalanceCurrency(value?: string | null): BalanceCurrency {
  const normalized = String(value ?? '').trim().toUpperCase()
  return normalized === 'CNY' || normalized === 'RMB' ? 'CNY' : 'USD'
}

export function moneySymbol(currency?: string | null, locale?: string): string {
  const isChinese = String(locale ?? '').toLowerCase().startsWith('zh')
  return normalizeBalanceCurrency(currency) === 'CNY' && isChinese ? '¥' : '$'
}

/** 金额格式化：只拼符号与原有精度，不分组、不换算，保持历史数值展示不变。 */
export function formatMoney(
  amount: number | null | undefined,
  fractionDigits = 2,
  currency?: string | null,
  locale?: string,
): string {
  const value = typeof amount === 'number' && Number.isFinite(amount) ? amount : 0
  return `${moneySymbol(currency, locale)}${value.toFixed(fractionDigits)}`
}
