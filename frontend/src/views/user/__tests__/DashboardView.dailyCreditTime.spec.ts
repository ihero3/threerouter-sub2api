import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const {
  getDashboardStats,
  getDashboardTrend,
  getDashboardModels,
  getByDateRange,
  getMyPlatformQuotas,
  getPromotionDailyCredit,
  claimPromotionDailyCredit,
} = vi.hoisted(() => ({
  getDashboardStats: vi.fn(),
  getDashboardTrend: vi.fn(),
  getDashboardModels: vi.fn(),
  getByDateRange: vi.fn(),
  getMyPlatformQuotas: vi.fn(),
  getPromotionDailyCredit: vi.fn(),
  claimPromotionDailyCredit: vi.fn(),
}))

vi.mock('@/api/usage', () => ({
  usageAPI: { getDashboardStats, getDashboardTrend, getDashboardModels, getByDateRange },
}))
vi.mock('@/api/user', () => ({
  getMyPlatformQuotas,
  getPromotionDailyCredit,
  claimPromotionDailyCredit,
}))
vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ user: { balance: 0 }, isSimpleMode: false, refreshUser: vi.fn(), isAdmin: false }),
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }),
}))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params: Record<string, unknown> = {}) =>
        key === 'dashboard.dailyCredit.expiresUs'
          ? `Unused credit expires after ${params.datetime} (US Pacific Time, America/Los_Angeles)`
          : key === 'dashboard.dailyCredit.dailyResetHint'
            ? `Each daily credit is granted and expires by US Pacific Time, now ${params.now}.`
            : key,
    }),
  }
})

import DashboardView from '../DashboardView.vue'

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  LoadingSpinner: true,
  UserDashboardStats: true,
  UserDashboardCharts: true,
  UserDashboardRecentUsage: true,
  UserDashboardQuickActions: true,
}

describe('DashboardView daily credit card time display', () => {
  beforeEach(() => {
    getDashboardStats.mockReset()
    getDashboardTrend.mockReset()
    getDashboardModels.mockReset()
    getByDateRange.mockReset()
    getMyPlatformQuotas.mockReset()
    getPromotionDailyCredit.mockReset()
    getDashboardStats.mockResolvedValue({})
    getDashboardTrend.mockResolvedValue({ trend: [] })
    getDashboardModels.mockResolvedValue({ models: [] })
    getByDateRange.mockResolvedValue({ items: [] })
    getMyPlatformQuotas.mockResolvedValue({ platform_quotas: [] })
  })

  it('shows the US Pacific expiry time and current Pacific time on the daily credit card only', async () => {
    getPromotionDailyCredit.mockResolvedValue({
      enabled: true,
      amount_usd: 1,
      timezone: 'America/Los_Angeles',
      grant_date: '2026-12-22',
      claimed: false,
      remaining_usd: 0,
      currency: 'USD',
    })

    const wrapper = mount(DashboardView, { global: { stubs } })
    await flushPromises()

    const card = wrapper.get('[data-testid="daily-credit-card"]')
    // 过期时间按美西运营日展示到分钟，并明确标注美西时间
    expect(card.get('[data-testid="daily-credit-expires"]').text()).toContain('2026-12-22 23:59')
    expect(card.get('[data-testid="daily-credit-expires"]').text()).toContain('America/Los_Angeles')
    // 当前美西时间：形如 YYYY-MM-DD HH:mm
    const hint = card.get('[data-testid="daily-credit-pacific-hint"]').text()
    expect(hint).toMatch(/\d{4}-\d{2}-\d{2} \d{2}:\d{2}/)
    wrapper.unmount()
  })
})
