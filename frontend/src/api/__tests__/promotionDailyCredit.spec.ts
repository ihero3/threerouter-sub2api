import { beforeEach, describe, expect, it, vi } from 'vitest'

const apiClient = {
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
}

vi.mock('@/api/client', () => ({ apiClient }))

describe('promotion daily credit api contracts', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('reads and writes admin promotion settings at the dedicated endpoint', async () => {
    const {
      getPromotionDailyCreditSettings,
      updatePromotionDailyCreditSettings,
    } = await import('@/api/admin/settings')

    const settings = { enabled: true, amount_usd: 2.5, timezone: 'UTC' }
    apiClient.get.mockResolvedValueOnce({ data: settings })
    apiClient.put.mockResolvedValueOnce({ data: settings })

    await expect(getPromotionDailyCreditSettings()).resolves.toEqual(settings)
    expect(apiClient.get).toHaveBeenCalledWith('/admin/settings/promotion-daily-credit')

    await expect(updatePromotionDailyCreditSettings(settings)).resolves.toEqual(settings)
    expect(apiClient.put).toHaveBeenCalledWith('/admin/settings/promotion-daily-credit', settings)
  })

  it('reads and writes admin free access window settings at the dedicated endpoint', async () => {
    const {
      getPromotionFreeAccessWindowSettings,
      updatePromotionFreeAccessWindowSettings,
    } = await import('@/api/admin/settings')

    const settings = { enabled: true, start_hour: 19, end_hour: 20, timezone: 'America/Los_Angeles' }
    apiClient.get.mockResolvedValueOnce({ data: settings })
    apiClient.put.mockResolvedValueOnce({ data: settings })

    await expect(getPromotionFreeAccessWindowSettings()).resolves.toEqual(settings)
    expect(apiClient.get).toHaveBeenCalledWith('/admin/settings/promotion-free-access-window')

    await expect(updatePromotionFreeAccessWindowSettings(settings)).resolves.toEqual(settings)
    expect(apiClient.put).toHaveBeenCalledWith('/admin/settings/promotion-free-access-window', settings)
  })

  it('reads status and claims today credit at the user endpoints', async () => {
    const {
      getPromotionDailyCredit,
      claimPromotionDailyCredit,
    } = await import('@/api/user')

    const status = {
      enabled: true,
      amount_usd: 1,
      timezone: 'America/Los_Angeles',
      grant_date: '2026-12-14',
      claimed: false,
      remaining_usd: 0,
    }
    apiClient.get.mockResolvedValueOnce({ data: status })
    apiClient.post.mockResolvedValueOnce({ data: { ...status, claimed: true, remaining_usd: 1 } })

    await expect(getPromotionDailyCredit()).resolves.toEqual(status)
    expect(apiClient.get).toHaveBeenCalledWith('/user/promotion/daily-credit')

    const claimed = await claimPromotionDailyCredit()
    expect(claimed.claimed).toBe(true)
    expect(claimed.remaining_usd).toBe(1)
    expect(apiClient.post).toHaveBeenCalledWith('/user/promotion/daily-credit/claim')
  })
})
