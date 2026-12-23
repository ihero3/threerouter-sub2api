import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PricingEntryCard from '../PricingEntryCard.vue'
import type { PricingFormEntry } from '../types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function createEntry(billing_mode: PricingFormEntry['billing_mode']): PricingFormEntry {
  return {
    models: ['qwen-image-3'],
    billing_mode,
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    per_request_input_price: null,
    per_request_output_price: null,
    intervals: [],
    time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [] },
  }
}

describe('PricingEntryCard media default prices', () => {
  it.each(['image', 'video'] as const)('renders separate input and output default prices for %s mode', (mode) => {
    const wrapper = mount(PricingEntryCard, {
      props: { entry: createEntry(mode) },
      global: {
        stubs: {
          ModelTagInput: true,
          IntervalRow: { template: '<div data-testid="interval-row" />' },
          TimePricingSection: true,
          Icon: true,
        },
      },
    })

    const labels = wrapper.findAll('label').map(label => label.text())
    expect(labels.some(text => text.includes('admin.channels.form.defaultPerRequestInputPrice'))).toBe(true)
    expect(labels.some(text => text.includes(mode === 'video'
      ? 'admin.channels.form.defaultVideoOutputPrice'
      : 'admin.channels.form.defaultPerRequestOutputPrice'))).toBe(true)
    expect(labels.some(text => text.includes('admin.channels.form.defaultImagePrice'))).toBe(false)
    expect(labels.some(text => text.includes('admin.channels.form.defaultVideoPrice'))).toBe(false)
  })

  it('keeps the single default price for per_request mode', () => {
    const wrapper = mount(PricingEntryCard, {
      props: { entry: createEntry('per_request') },
      global: {
        stubs: {
          ModelTagInput: true,
          IntervalRow: { template: '<div data-testid="interval-row" />' },
          TimePricingSection: true,
          Icon: true,
        },
      },
    })
    const labels = wrapper.findAll('label').map(label => label.text())
    expect(labels.some(text => text.includes('admin.channels.form.defaultPerRequestPrice'))).toBe(true)
    expect(labels.some(text => text.includes('admin.channels.form.defaultPerRequestInputPrice'))).toBe(false)
  })
})
