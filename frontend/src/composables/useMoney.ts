import { computed, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { formatMoney, moneySymbol, normalizeBalanceCurrency } from '@/utils/money'

/**
 * 组件统一从这里取金额符号。刻意只用组件上下文：
 * - locale 走 useI18n()，语言切换即时生效，不在模块加载时初始化 i18n 单例
 *   （部分单测会只 mock useI18n，导入 '@/i18n' 会直接炸掉）；
 * - pinia 未激活或 store 被 mock 时安全降级为 USD，不改变既有测试断言，也不影响 A 站。
 */
export function useMoney() {
  let store: ReturnType<typeof useAppStore> | null = null
  try {
    store = useAppStore()
  } catch {
    store = null
  }

  let localeRef: Ref<string> | null = null
  try {
    localeRef = (useI18n()?.locale as Ref<string> | undefined) ?? null
  } catch {
    localeRef = null
  }

  const currency = computed(() => normalizeBalanceCurrency(store?.cachedPublicSettings?.balance_currency))
  const locale = computed(() => String(localeRef?.value ?? 'en'))
  const symbol = computed(() => moneySymbol(currency.value, locale.value))

  const format = (amount: number | null | undefined, fractionDigits = 2): string =>
    formatMoney(amount, fractionDigits, currency.value, locale.value)

  return { currency, symbol, format }
}
