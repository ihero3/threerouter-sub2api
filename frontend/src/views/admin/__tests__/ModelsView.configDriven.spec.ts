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

  it('uses the public available-models endpoint for anonymous visitors', () => {
    expect(source).toContain('fetchPublicModels')
    expect(source).toContain("apiClient.get<{ data?: string[] }>('/models')")
  })
})
