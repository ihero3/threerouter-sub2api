import { describe, expect, it } from 'vitest'

import { PROMOTION_TIMEZONE, formatUsPacificDateTime } from '../format'

describe('formatUsPacificDateTime', () => {
  it('uses America/Los_Angeles by default and handles PST (UTC-8)', () => {
    expect(PROMOTION_TIMEZONE).toBe('America/Los_Angeles')
    // 2026-01-15 09:05 UTC = 01:05 PST
    expect(formatUsPacificDateTime(new Date('2026-01-15T09:05:00Z'))).toBe('2026-01-15 01:05')
  })

  it('handles PDT (UTC-7) and the date boundary correctly', () => {
    // 2026-07-15 06:05 UTC = 2026-07-14 23:05 PDT
    expect(formatUsPacificDateTime(new Date('2026-07-15T06:05:00Z'))).toBe('2026-07-14 23:05')
  })

  it('returns an empty string when the input is missing or invalid', () => {
    expect(formatUsPacificDateTime(null)).toBe('')
    expect(formatUsPacificDateTime('not-a-date')).toBe('')
  })
})
