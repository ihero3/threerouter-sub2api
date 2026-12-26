import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import IntervalRow from '../IntervalRow.vue'
import type { IntervalFormEntry } from '../types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const interval: IntervalFormEntry = {
  min_tokens: 0, max_tokens: null, tier_label: '', sort_order: 0,
  input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
  input_multiplier: null, output_multiplier: null, cache_write_multiplier: null,
  cache_read_multiplier: null, per_request_price: null,
}

describe('pricing interval input/output prices', () => {
  it.each(['image', 'video'] as const)('splits %s mode into input and output price fields', async (mode) => {
    const wrapper = mount(IntervalRow, { props: { interval, mode } })
    const labels = wrapper.findAll('label').map(label => label.text())
    expect(labels.some(label => label.includes(mode === 'video'
      ? 'admin.channels.form.perRequestVideoInputPrice'
      : 'admin.channels.form.perRequestInputPrice'))).toBe(true)
    expect(labels.some(label => label.includes(mode === 'video'
      ? 'admin.channels.form.perRequestVideoOutputPrice'
      : 'admin.channels.form.perRequestOutputPrice'))).toBe(true)
    expect(labels.some(label => label.includes('admin.channels.form.perRequestPrice'))).toBe(false)

    const priceInputs = wrapper.findAll('input[type="number"]').slice(2)
    expect(priceInputs).toHaveLength(2)
    await priceInputs[0].setValue('0.02')
    await priceInputs[1].setValue('0.05')
    expect(wrapper.emitted('update')?.[0]?.[0]).toMatchObject({ per_request_input_price: '0.02' })
    expect(wrapper.emitted('update')?.[1]?.[0]).toMatchObject({ per_request_output_price: '0.05' })
  })

  it('keeps a single price field for per_request mode', () => {
    const wrapper = mount(IntervalRow, { props: { interval, mode: 'per_request' } })
    const labels = wrapper.findAll('label').map(label => label.text())
    expect(labels.some(label => label.includes('admin.channels.form.perRequestPrice'))).toBe(true)
    expect(labels.some(label => label.includes('admin.channels.form.perRequestInputPrice'))).toBe(false)
    expect(wrapper.findAll('input[type="number"]')).toHaveLength(3)
  })
})

describe('pricing interval token bounds', () => {
  it.each([
    ['1e6', 1000000, 1000000],
    ['2.72e5', 272000, 272000],
    ['128000', 128000, 128000],
    ['', 0, null],
  ])('parses %s without losing the exponent', async (value, min, max) => {
    const wrapper = mount(IntervalRow, { props: { interval, mode: 'token' } })
    const inputs = wrapper.findAll('input[type="number"]')
    await inputs[0].setValue(value)
    await inputs[1].setValue(value)
    expect(wrapper.emitted('update')?.[0]?.[0]).toMatchObject({ min_tokens: min })
    expect(wrapper.emitted('update')?.[1]?.[0]).toMatchObject({ max_tokens: max })
  })
})
