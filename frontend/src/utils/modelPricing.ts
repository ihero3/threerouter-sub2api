/**
 * 模型广场的价格展示规则（仅展示，不改计费）。
 *
 * - current price 取渠道配置价；original price 取计费目录里的官方参考价，用于算真实折扣。
 * - Approx「1$≈X Tokens」把 input / output / cache 按典型占比折算成一个综合单价，
 *   再取倒数换算成每美元可买的百万 token 数。
 * - A站（site_a）的 DeepSeek 因为缓存计价占比高、波动大，自动算出的值小于 30M 时
 *   按 29.53M 保底展示；B站等其它站点直接用算出来的真实值。
 */

export interface DisplayPriceInput {
  input: number | null | undefined
  output: number | null | undefined
  cacheRead?: number | null
  cacheWrite?: number | null
}

export interface CatalogPrice {
  input: number | null | undefined
  output: number | null | undefined
}

export interface ResolvedDisplayPrice {
  currentInput: number | null
  currentOutput: number | null
  originalInput: number | null
  originalOutput: number | null
  discountPct: number
}

const DEEPSEEK_APPROX_FLOOR_M = 29.53
const DEEPSEEK_APPROX_CEILING_TRIGGER_M = 30

/** 典型 token 分布权重：input 七成（其中三成命中缓存），output 三成。 */
const INPUT_WEIGHT = 0.7
const CACHE_READ_SHARE_OF_INPUT = 0.3
const OUTPUT_WEIGHT = 0.3

const isDeepSeek = (model: string): boolean =>
  model.toLowerCase().includes('deepseek')

const firstPositive = (...values: Array<number | null | undefined>): number | null => {
  for (const v of values) {
    if (typeof v === 'number' && Number.isFinite(v) && v > 0) return v
  }
  return null
}

/**
 * 综合单价（USD / MTokens）：把缓存命中价折进 input，再与 output 加权。
 * 缺某项时用已有项补齐，全缺返回 null。
 */
export function blendedPricePerMTok(price: DisplayPriceInput): number | null {
  const input = firstPositive(price.input)
  const output = firstPositive(price.output)
  const cacheRead = firstPositive(price.cacheRead, price.cacheWrite)
  if (input === null && output === null && cacheRead === null) return null

  const effectiveInput = input ?? cacheRead ?? output ?? 0
  const effectiveCache = cacheRead ?? input ?? 0
  const effectiveOutput = output ?? input ?? cacheRead ?? 0
  const blendedInput = effectiveInput * (1 - CACHE_READ_SHARE_OF_INPUT) + effectiveCache * CACHE_READ_SHARE_OF_INPUT

  const blended = blendedInput * INPUT_WEIGHT + effectiveOutput * OUTPUT_WEIGHT
  return blended > 0 ? blended : null
}

/**
 * 1 美元约可买多少百万 token，形如 "29.53M"。
 *
 * `options.deepseekFloor` 为 true 时（仅 A站），DeepSeek 自动算出的值小于 30M
 * 时按 29.53M 保底展示；B站及其它站点直接用算出来的真实值（等同渠道价格）。
 */
export function approximateTokensPerDollar(
  model: string,
  price: DisplayPriceInput,
  options?: { deepseekFloor?: boolean },
): string {
  const blended = blendedPricePerMTok(price)
  if (blended === null) return '-'

  const tokensM = 1 / blended
  if (options?.deepseekFloor && isDeepSeek(model) && tokensM < DEEPSEEK_APPROX_CEILING_TRIGGER_M) {
    return `${DEEPSEEK_APPROX_FLOOR_M.toFixed(2)}M`
  }
  return `${tokensM.toFixed(2)}M`
}

/** 折扣百分比：现价明显低于官方目录价时才算折扣，否则 0（不显示划线价）。 */
export function resolveDisplayPrice(
  model: string,
  price: DisplayPriceInput,
  catalog: CatalogPrice | null | undefined,
): ResolvedDisplayPrice {
  const currentInput = firstPositive(price.input) ?? null
  const currentOutput = firstPositive(price.output) ?? null
  const catalogInput = firstPositive(catalog?.input) ?? null
  const catalogOutput = firstPositive(catalog?.output) ?? null
  void model

  const ratio = (current: number | null, original: number | null): number | null => {
    if (current === null || original === null || original <= 0) return null
    return current / original
  }
  // 只有现价确实低于目录价（< 0.9 倍）才算真实折扣，避免 ±几分的舍入噪声显示成 1% off。
  const ratios = [ratio(currentInput, catalogInput), ratio(currentOutput, catalogOutput)]
    .filter((v): v is number => v !== null && v >= 0 && v < 0.9)
  const discountPct = ratios.length > 0
    ? Math.round((1 - Math.min(...ratios)) * 100)
    : 0

  return {
    currentInput,
    currentOutput,
    originalInput: discountPct > 0 ? catalogInput : null,
    originalOutput: discountPct > 0 ? catalogOutput : null,
    discountPct,
  }
}
