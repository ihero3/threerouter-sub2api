import { describe, expect, it } from 'vitest'
import {
  approximateTokensPerDollar,
  resolveDisplayPrice,
  type DisplayPriceInput,
} from '../modelPricing'

const input: DisplayPriceInput = {
  input: 0.03,   // USD per MTokens
  output: 0.10,
  cacheRead: 0.03,
  cacheWrite: 0.02,
}

describe('model plaza display pricing', () => {
  it('uses channel price as the current price and catalog price as the struck-through original', () => {
    const resolved = resolveDisplayPrice('deepseek-v4-pro', input, { input: 0.66, output: 1.98 })
    expect(resolved.currentInput).toBe(0.03)
    expect(resolved.currentOutput).toBe(0.10)
    expect(resolved.originalInput).toBe(0.66)
    expect(resolved.originalOutput).toBe(1.98)
    expect(resolved.discountPct).toBeGreaterThan(0)
  })

  it('keeps DeepSeek approx at the 29.53M floor on A站 when the computed value is smaller', () => {
    expect(approximateTokensPerDollar('deepseek-v4-pro', input, { deepseekFloor: true })).toBe('29.53M')
  })

  it('uses the computed approx for DeepSeek on B站 (no floor)', () => {
    const result = approximateTokensPerDollar('deepseek-v4-pro', input, { deepseekFloor: false })
    expect(result).not.toBe('29.53M')
    expect(parseFloat(result)).toBeLessThan(30)
  })

  it('uses the computed approx for DeepSeek when it exceeds 30M', () => {
    const cheap: DisplayPriceInput = { input: 0.005, output: 0.01 }
    const result = approximateTokensPerDollar('deepseek-v4-pro', cheap, { deepseekFloor: true })
    expect(result).not.toBe('29.53M')
    expect(parseFloat(result)).toBeGreaterThan(30)
  })

  it('always computes approx automatically for non-DeepSeek models', () => {
    const result = approximateTokensPerDollar('claude-opus-5', { input: 0.60, output: 2.00 }, { deepseekFloor: true })
    expect(parseFloat(result)).toBeGreaterThan(0)
  })

  it('does not show a discount when the catalog price is missing or not higher', () => {
    const noCatalog = resolveDisplayPrice('glm-5.3', input, null)
    expect(noCatalog.originalInput).toBeNull()
    expect(noCatalog.discountPct).toBe(0)
    const cheaperCatalog = resolveDisplayPrice('glm-5.3', input, { input: 0.01, output: 0.02 })
    expect(cheaperCatalog.discountPct).toBe(0)
  })
})
