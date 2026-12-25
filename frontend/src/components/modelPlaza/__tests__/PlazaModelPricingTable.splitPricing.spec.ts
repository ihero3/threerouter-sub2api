import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaModelPricingTable from '../PlazaModelPricingTable.vue'
import type { PlazaModel } from '@/api/modelPlaza'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } })
  }
})

// CNY 站点：价格符号必须来自 useMoney()，不能硬编码 $。
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    cachedPublicSettings: { balance_currency: 'CNY' }
  })
}))

function videoModel(overrides: Partial<PlazaModel['pricing']> = {}): PlazaModel {
  return {
    name: 'seedance-2.5',
    platform: 'byteplus',
    pricing: {
      billing_mode: 'video',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      per_request_input_price: 0.02,
      per_request_output_price: 0.3,
      intervals: [],
      ...overrides
    },
    official_pricing: null
  }
}

function mountTable(models: PlazaModel[], rateMultiplier = 1) {
  return mount(PlazaModelPricingTable, {
    props: { models, rateMultiplier }
  })
}

describe('PlazaModelPricingTable 拆分输入/输出价', () => {
  it('视频分辨率档位同时展示输入价与输出价，并使用站点货币符号', () => {
    const model = videoModel({
      per_request_input_price: null,
      per_request_output_price: null,
      intervals: [
        {
          min_tokens: 0,
          max_tokens: null,
          tier_label: '720p',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_read_price: null,
          per_request_price: null,
          per_request_input_price: 0.02,
          per_request_output_price: 0.30
        },
        {
          min_tokens: 0,
          max_tokens: null,
          tier_label: '1080p',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_read_price: null,
          per_request_price: 0.80,
          per_request_input_price: null,
          per_request_output_price: null
        }
      ]
    })
    const text = mountTable([model]).text()
    expect(text).toContain('720p')
    expect(text).toContain('modelPlaza.table.input')
    expect(text).toContain('modelPlaza.table.output')
    expect(text).toContain('¥0.02')
    expect(text).toContain('¥0.30')
    // 旧档位（只有 per_request_price）照常展示，不出现输入价标签
    expect(text).toContain('1080p')
    expect(text).toContain('¥0.80')
    expect(text).not.toContain('$')
  })

  it('无档位但配置了拆分列时同时展示输入价与输出价', () => {
    const text = mountTable([videoModel()]).text()
    expect(text).toContain('modelPlaza.table.input')
    expect(text).toContain('modelPlaza.table.output')
    expect(text).toContain('¥0.02')
    expect(text).toContain('¥0.30')
    expect(text).not.toContain('$')
  })

  it('仅输出价使用拆分列时按输出价展示，倍率生效', () => {
    const model = videoModel({ per_request_input_price: null, per_request_output_price: 0.50 })
    const text = mountTable([model], 0.5).find('tbody').text()
    expect(text).toContain('¥0.25')
    expect(text).not.toContain('modelPlaza.table.input')
  })
})
