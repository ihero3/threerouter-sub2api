import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const source = readFileSync(resolve('src/views/admin/ModelsView.vue'), 'utf8')

describe('admin model square is driven by real channel configuration', () => {
  it('derives model cards from configured channel entries, not a hardcoded catalog', () => {
    expect(source).toContain('channelModelEntries.value.map(entry =>')
    expect(source).toContain('fetchChannelPrices')
    expect(source).toContain("channelsAPI.list(1, 1000)")
  })

  it('does not hardcode model cards by name', () => {
    // These used to be a hardcoded base catalog. They must never come back as
    // card definitions — descriptions/pricing lookup tables are fine, but the
    // card list itself must come from channel config.
    expect(source).not.toMatch(/\{\s*id:\s*'\d+',\s*name:\s*'(deepseek-v4-pro|gpt-5\.5|claude-opus-4-5-20251101)'/)
    expect(source).not.toContain('isThreerouterDomain')
  })

  it('keeps vendor-prefixed names collapsed into one card', () => {
    expect(source).toContain('normalizeChannelModelName')
    expect(source).toMatch(/lastIndexOf\('\/'\)/)
  })

  it('uses the gateway-root public models endpoint for non-admin visitors', () => {
    expect(source).toContain('fetchPublicModels')
    expect(source).toContain("apiClient.get<{ data?: string[] }>(buildGatewayUrl('/models'))")
    expect(source).not.toContain("apiClient.get<{ data?: string[] }>('/models')")
  })

  it('never sends a logged-in non-admin to admin-only channel endpoints', () => {
    // isAuthenticated is not enough: a normal logged-in user still gets 403 on
    // /admin/channels and /admin/channels/model-pricing, which used to be
    // swallowed and left the plaza empty.
    // isAuthenticated is fine for the "log in for discounts" banner, but must
    // never decide which API endpoint is used.
    expect(source).not.toContain('authStore.isAuthenticated ?')
    expect(source).not.toContain('if (!authStore.isAuthenticated) return')
    expect(source).not.toContain('if (authStore.isAuthenticated) {')
    expect(source).toContain('if (!authStore.isAdmin) return')
    expect(source).toContain("authStore.isAdmin ? '/admin/channels/model-pricing' : '/models/pricing'")
    expect(source).toContain('if (authStore.isAdmin) {')
  })

  it('reads display prices from the channel-config aggregation for every visitor', () => {
    expect(source).toContain("apiClient.get<Record<string, PublicChannelPricing>>('/models/channel-pricing')")
    expect(source).toContain('await fetchPublicChannelPricing()')
    // Admin channel prices still win when available; public data is the fallback.
    expect(source).toContain('channelExactPrices.value[key] || publicChannelPrices.value[key]')
  })

  it('consumes /models/channel-pricing without double-unwrapping the API envelope', () => {
    // apiClient 的响应拦截器已把 { code, message, data } 解包成 response.data 本身。
    // 此处若再取 data?.data 会恒为 undefined，渠道聚合价恒为空，
    // 展示价就回退成计费目录价（deepseek-v4-pro output 1.98 / qwen3.8-max 无价）。
    const block = source.slice(
      source.indexOf('const fetchPublicChannelPricing'),
      source.indexOf('const getChannelAgg'),
    )
    expect(block).toContain('const raw = data || {}')
    expect(block).not.toContain('data?.data')
  })

  it('does not hardcode model prices or fake discount tiers', () => {
    expect(source).not.toContain('modelUsdTokenRates')
    expect(source).not.toContain('dualPricingModels')
    expect(source).not.toContain('getDualPricing')
    expect(source).not.toContain('fallbackPriceFromRate')
    expect(source).toContain('approximateTokensPerDollar')
    expect(source).toContain('resolveDisplayPrice')
  })

  it('renders the real discount from catalog-vs-channel comparison', () => {
    expect(source).toContain('model.display.discountPct')
    expect(source).toContain("t('admin.models.pricing.discount', { percent: model.display.discountPct })")
  })

  it('formats every price with the site currency symbol, never a hardcoded dollar', () => {
    // B站 balance_currency=CNY，中文界面应显示 ¥；A站仍为 $。
    expect(source).toContain("import { useMoney } from '@/composables/useMoney'")
    expect(source).toContain('const { symbol: moneySymbol } = useMoney()')
    expect(source).toContain('${moneySymbol.value}${price.toFixed(2)}/MTokens')
    // 模板里不再有裸的 $ 金额前缀
    expect(source).not.toContain('1$≈')
    expect(source).not.toContain("}$ {{ unitLabel")
    expect(source).not.toContain('0.3$ {{')
    expect(source).not.toContain('0.9$ {{')
  })
})
