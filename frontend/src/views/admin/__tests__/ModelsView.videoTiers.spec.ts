import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const source = readFileSync(resolve('src/views/admin/ModelsView.vue'), 'utf8')

/**
 * `/admin/models` 的视频模型按渠道分辨率档位展示输入/输出每秒价（而不是只显示
 * 一个最低档的「大约 $X per second」），数据来自渠道配置的 intervals：
 * - 管理员路径：channelsAPI.list 返回的 model_pricing[].intervals
 * - 普通用户/匿名路径：/models/channel-pricing 聚合返回的 intervals
 *
 * 本仓库的按次定价已拆分为输入/输出两列：
 * - 输入单价 = per_request_input_price（输入参考图张数 / 视频输入秒）
 * - 输出单价 = per_request_output_price，缺省回退旧 per_request_price
 */
describe('ModelsView video tier pricing', () => {
  it('merges channel intervals into per-resolution tiers (input/output per second)', () => {
    expect(source).toContain('const mergePriceTiers')
    expect(source).toContain('iv.per_request_input_price')
    expect(source).toContain('iv.per_request_output_price')
    // 输出价优先取 per_request_output_price，其次回退旧列 per_request_price
    expect(source).toContain('const tierOutputPrice')
    expect(source).toContain('iv.per_request_output_price ?? iv.per_request_price')
    // 档位按高分辨率到低分辨率排序，便于对照海报/参考图
    expect(source).toContain("const order = ['4k', '2k', '1080p', '768p', '720p', '480p']")
    // 同一档位多渠道取最低价；大小写写法归并（"2K"/"2k"）
    expect(source).toContain('normalizeTierLabel')
    expect(source).toContain('minNum(found.input, input)')
    expect(source).toContain('minNum(found.output, output)')
  })

  it('keeps video tiers on both the admin channel path and the public pricing path', () => {
    // 管理员：entryAgg 里把 intervals 解析成 tiers
    expect(source).toContain("const tiers = entry.billing_mode === 'video' ? mergePriceTiers([], entry.intervals) : []")
    // 公开路径：PublicChannelPricing 带 intervals，video 模式才解析
    expect(source).toContain('intervals?: RawPricingInterval[] | null')
    expect(source).toContain("const tiers = (p.billing_mode || 'token') === 'video' ? mergePriceTiers([], p.intervals) : []")
    // 合并聚合与通配兜底时 tiers 也要合并，且回填时带上拆分后的两列
    expect(source).toContain(
      'cur.tiers.map(t => ({ tier_label: t.label, per_request_input_price: t.input, per_request_output_price: t.output }))'
    )
    // 通配兜底那条路径（+6 缩进）同样按拆分列回填
    expect(source).toContain(
      'next.tiers.map(t => ({ tier_label: t.label, per_request_input_price: t.input, per_request_output_price: t.output }))'
    )
  })

  it('renders resolution tiers with output/sec and input/sec columns', () => {
    expect(source).toContain("model.price && model.price.kind === 'video'")
    expect(source).toContain("{{ t('admin.models.pricing.output') }}/{{ t('admin.models.pricing.second') }}")
    expect(source).toContain("{{ t('admin.models.pricing.input') }}/{{ t('admin.models.pricing.second') }}")
    expect(source).toContain('formatPerSecond(tier.output)')
    expect(source).toContain('formatPerSecond(tier.input)')
    // 每秒价符号走 moneySymbol（A 站 $ / B 站 ¥），不硬编码
    expect(source).toContain('return `${moneySymbol.value}${parseFloat(price.toPrecision(4))}`')
  })

  it('falls back to the flat per-second price when a video model has no tiers configured', () => {
    expect(source).toContain('v-if="model.price.tiers.length > 0"')
    expect(source).toContain('v-else-if="model.price.price !== null"')
    expect(source).toContain("t('admin.models.pricing.perSecond')")
    expect(source).toContain("t('admin.models.pricing.notConfigured')")
  })
})
