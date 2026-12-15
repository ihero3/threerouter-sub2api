import { describe, expect, it } from 'vitest'
import { formatMoney, moneySymbol, normalizeBalanceCurrency } from '../money'

describe('balance currency display', () => {
  it('normalizes balance currency to USD unless the site says CNY', () => {
    expect(normalizeBalanceCurrency(undefined)).toBe('USD')
    expect(normalizeBalanceCurrency('cny')).toBe('CNY')
    expect(normalizeBalanceCurrency(' RMB ')).toBe('CNY')
    expect(normalizeBalanceCurrency('BTC')).toBe('USD')
  })

  it('shows ¥ only for CNY in a Chinese interface, $ everywhere else', () => {
    expect(moneySymbol('CNY', 'zh-CN')).toBe('¥')
    expect(moneySymbol('CNY', 'zh')).toBe('¥')
    expect(moneySymbol('CNY', 'en')).toBe('$')
    expect(moneySymbol('CNY', 'en-US')).toBe('$')
    expect(moneySymbol('USD', 'zh-CN')).toBe('$')
    expect(moneySymbol(undefined, 'zh-CN')).toBe('$')
  })

  it('changes the symbol only, never the balance number', () => {
    expect(formatMoney(12.5, 2, 'CNY', 'zh-CN')).toBe('¥12.50')
    expect(formatMoney(12.5, 2, 'CNY', 'en-US')).toBe('$12.50')
    expect(formatMoney(12.5, 4, 'CNY', 'zh-CN')).toBe('¥12.5000')
    expect(formatMoney(null, 2, 'CNY', 'zh-CN')).toBe('¥0.00')
  })
})
