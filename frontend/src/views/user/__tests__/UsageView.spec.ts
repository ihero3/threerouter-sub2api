import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import UsageView from '../UsageView.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'

const {
  query,
  getStats,
  getDashboardModels,
  getDashboardSnapshotV2,
  listMyErrorRequests,
  getDailyBonusUsage,
  listMyMediaURLs,
  list,
  getAvailable,
  showError,
  showWarning,
  showSuccess,
  showInfo,
} = vi.hoisted(() => ({
  query: vi.fn(),
  getStats: vi.fn(),
  getDashboardModels: vi.fn(),
  getDashboardSnapshotV2: vi.fn(),
  listMyErrorRequests: vi.fn(),
  getDailyBonusUsage: vi.fn(),
  listMyMediaURLs: vi.fn(),
  list: vi.fn(),
  getAvailable: vi.fn(),
  showError: vi.fn(),
  showWarning: vi.fn(),
  showSuccess: vi.fn(),
  showInfo: vi.fn(),
}))

const messages: Record<string, string> = {
  'admin.dashboard.timeRange': 'Time range',
  'admin.dashboard.granularity': 'Granularity',
  'admin.dashboard.day': 'Day',
  'admin.dashboard.hour': 'Hour',
  'admin.users.columnSettings': 'Columns',
  'admin.usage.group': 'Group',
  'admin.usage.billingType': 'Billing type',
  'admin.usage.billingMode': 'Billing mode',
  'admin.usage.allTypes': 'All types',
  'admin.usage.allBillingTypes': 'All billing types',
  'admin.usage.billingTypeBalance': 'Balance',
  'admin.usage.billingTypeSubscription': 'Subscription',
  'admin.usage.allBillingModes': 'All billing modes',
  'admin.usage.billingModeToken': 'Token',
  'admin.usage.billingModePerRequest': 'Per request',
  'admin.usage.billingModeImage': 'Image',
  'admin.usage.allGroups': 'All groups',
  'admin.usage.allModels': 'All models',
  'usage.allApiKeys': 'All API Keys',
  'usage.errors.allKeys': 'All API Keys',
  'usage.tabs.usage': 'Usage records',
  'usage.tabs.errors': 'Error records',
  'usage.tabs.bonus': 'Daily Bonus',
  'usage.mediaTaskDetail.detailColumn': 'Detail',
  'usage.mediaTaskDetail.viewDetail': 'View details',
  'usage.mediaTaskDetail.title': 'Media task detail',
  'usage.mediaTaskDetail.artifacts': 'Artifacts',
  'usage.mediaTaskDetail.prompt': 'Prompt',
  'usage.mediaTaskDetail.params': 'Other params',
  'usage.mediaTaskDetail.noArtifacts': 'No artifacts',
  'usage.mediaTaskDetail.noPrompt': 'No prompt',
  'usage.mediaTaskDetail.noParams': 'No params',
  'usage.mediaTaskDetail.notFound': 'Task detail not found',
  'usage.mediaTaskDetail.notApplicable': 'Not applicable',
  'usage.mediaTaskDetail.loadFailed': 'Failed to load task detail',
  'usage.mediaTaskDetail.copied': 'Copied',
  'usage.mediaTaskDetail.copyFailed': 'Copy failed',
  'usage.mediaTaskDetail.close': 'Close',
  'usage.mediaTaskDetail.resolution': 'Resolution',
  'usage.mediaTaskDetail.duration': 'Duration',
  'usage.dailyBonus.title': 'Today’s Bonus',
  'usage.dailyBonus.summaryHint': 'Daily bonus hint',
  'usage.dailyBonus.dailyGrantUsNote': 'Daily bonus is granted and expires by US Pacific Time (America/Los_Angeles).',
  'usage.dailyBonus.grantDate': 'Bonus day {date}',
  'usage.dailyBonus.statusClaimed': 'Claimed',
  'usage.dailyBonus.statusNotClaimed': 'Not claimed yet',
  'usage.dailyBonus.amountLabel': 'Daily amount',
  'usage.dailyBonus.remainingLabel': 'Remaining',
  'usage.dailyBonus.coveredLabel': 'Bonus used today',
  'usage.dailyBonus.requestsLabel': 'Requests covered',
  'usage.dailyBonus.listTitle': 'Requests covered by today’s bonus',
  'usage.dailyBonus.notClaimed': 'Claim today’s bonus on the Dashboard',
  'usage.dailyBonus.unclaimedRequests': 'Not claimed yet — listed below',
  'usage.dailyBonus.empty': 'No requests have used today’s bonus yet.',
  'usage.dailyBonus.loadFailed': 'Failed to load daily bonus records.',
  'common.loading': 'Loading',
  'usage.apiKeyFilter': 'API Key',
  'usage.model': 'Model',
  'usage.type': 'Type',
  'usage.ws': 'WS',
  'usage.stream': 'Stream',
  'usage.sync': 'Sync',
  'usage.compactionFilter': 'Request Kind',
  'usage.allCompactionTypes': 'All Requests',
  'usage.compactionOnly': 'Compaction Only',
  'usage.exporting': 'Exporting',
  'usage.exportCsv': 'Export CSV',
  'usage.failedToLoad': 'Failed to load',
  'usage.noDataToExport': 'No data',
  'usage.preparingExport': 'Preparing export',
  'usage.exportSuccess': 'Export success',
  'usage.exportFailed': 'Export failed',
  'usage.exportRateLimited': 'Rate limited',
  'common.refresh': 'Refresh',
  'common.reset': 'Reset',
}

vi.mock('@/api', () => ({
  usageAPI: {
    query,
    getStats,
    getDashboardModels,
    getDashboardSnapshotV2,
    listMyErrorRequests,
    getDailyBonusUsage,
    listMyMediaURLs,
  },
  keysAPI: {
    list,
  },
  userGroupsAPI: {
    getAvailable,
  },
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {},
}))

const appStoreState = vi.hoisted(() => ({
  cachedPublicSettings: { allow_user_view_error_requests: true } as Record<string, unknown>,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError, showWarning, showSuccess, showInfo,
    get cachedPublicSettings() {
      return appStoreState.cachedPublicSettings
    },
  }),
}))

const authStoreState = vi.hoisted(() => ({
  user: { balance: 200, frozen_balance: 17.23 } as Record<string, unknown>,
}))

vi.mock('@/stores/auth', () => ({ useAuthStore: () => authStoreState }))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const simpleStub = { template: '<div><slot /></div>' }
const chartStub = { template: '<div />' }

const usageLog = {
  id: 1,
  request_id: 'req-user-export',
  actual_cost: 0.092883,
  daily_credit_cost: 0,
  total_cost: 0.092883,
  rate_multiplier: 1,
  service_tier: 'priority',
  input_cost: 0.020285,
  output_cost: 0.00303,
  cache_creation_cost: 0.000001,
  cache_read_cost: 0.069568,
  input_tokens: 4057,
  output_tokens: 101,
  cache_creation_tokens: 4,
  cache_read_tokens: 278272,
  cache_creation_5m_tokens: 0,
  cache_creation_1h_tokens: 0,
  image_count: 0,
  image_size: null,
  first_token_ms: 12,
  duration_ms: 345,
  created_at: '2026-03-08T00:00:00Z',
  model: 'gpt-5.4',
  reasoning_effort: null,
  ip_address: '203.0.113.10',
  api_key: { name: 'demo-key' },
  billing_mode: 'token',
  request_type: 'sync',
  stream: false,
  native_compaction_v2: false,
}

function mountUsageView() {
  return mount(UsageView, {
    global: {
      stubs: {
        AppLayout: simpleStub,
        Pagination: true,
        Select: true,
        DateRangePicker: true,
        Icon: true,
        UsageStatsCards: chartStub,
        UsageTable: { ...chartStub, props: ['columns', 'data', 'showBalanceInCost'] },
        UserErrorRequestsTable: chartStub,
        ModelDistributionChart: chartStub,
        GroupDistributionChart: chartStub,
        EndpointDistributionChart: chartStub,
        TokenUsageTrend: chartStub,
      },
    },
  })
}

describe('user UsageView', () => {
  beforeEach(() => {
    query.mockReset()
    getStats.mockReset()
    getDashboardModels.mockReset()
    getDashboardSnapshotV2.mockReset()
    listMyErrorRequests.mockReset()
    getDailyBonusUsage.mockReset()
    list.mockReset()
    getAvailable.mockReset()
    showError.mockReset()
    showWarning.mockReset()
    showSuccess.mockReset()
    showInfo.mockReset()

    query.mockResolvedValue({ items: [usageLog], total: 1, pages: 1 })
    getStats.mockResolvedValue({
      total_requests: 1,
      total_input_tokens: 10,
      total_output_tokens: 20,
      total_cache_tokens: 0,
      total_tokens: 30,
      total_cost: 0.1,
      total_actual_cost: 0.08,
      average_duration_ms: 12,
      endpoints: [],
      upstream_endpoints: [],
      endpoint_paths: [],
    })
    getDashboardModels.mockResolvedValue({
      models: [{ model: 'gpt-5.4', requests: 1, input_tokens: 10, output_tokens: 20, cache_creation_tokens: 0, cache_read_tokens: 0, total_tokens: 30, cost: 0.1, actual_cost: 0.08 }],
      start_date: '2026-03-08',
      end_date: '2026-03-08',
    })
    getDashboardSnapshotV2.mockResolvedValue({
      generated_at: '2026-03-08T00:00:00Z',
      start_date: '2026-03-08',
      end_date: '2026-03-08',
      granularity: 'hour',
      trend: [],
      groups: [],
    })
    listMyErrorRequests.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
    getDailyBonusUsage.mockResolvedValue({
      global: {
        enabled: false, amount_usd: 0, currency: 'USD', timezone: 'America/Los_Angeles',
        grant_date: '2026-12-21', claimed: false, remaining_usd: 0, request_count: 0, covered_total: 0,
      },
      records: [], total: 0, page: 1, page_size: 20, pages: 0,
    })
    list.mockResolvedValue({ items: [{ id: 1, name: 'demo-key' }], total: 1, page: 1, page_size: 100, pages: 1 })
    getAvailable.mockResolvedValue([{ id: 1, name: 'default' }])
  })

  it('passes through the true balance_after snapshot for usage rows', async () => {
    const newer = { ...usageLog, request_id: 'newer', created_at: '2026-03-08T00:00:00Z', actual_cost: 0.01, balance_after: 217.23 }
    const older = { ...usageLog, request_id: 'older', created_at: '2026-03-07T00:00:00Z', actual_cost: 0.02, balance_after: 217.24 }
    query.mockResolvedValue({ items: [older, newer], total: 2, pages: 1 })

    const wrapper = mountUsageView()
    await flushPromises()

    const table = wrapper.findComponent(UsageTable)
    const rows = table.props('data') as Array<{ request_id: string; balance_after: number | null }>
    expect(rows.map((row) => row.request_id)).toEqual(['older', 'newer'])
    expect(rows[0].balance_after).toBe(217.24)
    expect(rows[1].balance_after).toBe(217.23)
    expect(table.props('showBalanceInCost')).toBe(true)
  })

  it('keeps the true balance snapshots across pages without deriving from current balance', async () => {
    const page1 = [
      { ...usageLog, request_id: 'p1-older', created_at: '2026-03-07T00:00:00Z', actual_cost: 0.02, balance_after: 217.24 },
      { ...usageLog, request_id: 'p1-newer', created_at: '2026-03-08T00:00:00Z', actual_cost: 0.01, balance_after: 217.23 },
    ]
    const page2 = [
      { ...usageLog, request_id: 'p2-older', created_at: '2026-03-05T00:00:00Z', actual_cost: 0.04, balance_after: 217.31 },
      { ...usageLog, request_id: 'p2-newer', created_at: '2026-03-06T00:00:00Z', actual_cost: 0.03, balance_after: 217.27 },
    ]
    query.mockImplementation((params: any) => Promise.resolve({
      items: params.page === 2 ? page2 : page1,
      total: 4,
      pages: 2,
    }))

    const wrapper = mountUsageView()
    await flushPromises()

    let rows = wrapper.findComponent(UsageTable).props('data') as Array<{ request_id: string; balance_after: number | null }>
    expect(rows.find((r) => r.request_id === 'p1-newer')!.balance_after).toBe(217.23)
    expect(rows.find((r) => r.request_id === 'p1-older')!.balance_after).toBe(217.24)

    ;(wrapper.vm as any).handlePageChange(2)
    await flushPromises()
    rows = wrapper.findComponent(UsageTable).props('data') as Array<{ request_id: string; balance_after: number | null }>
    expect(rows.find((r) => r.request_id === 'p2-newer')!.balance_after).toBe(217.27)
    expect(rows.find((r) => r.request_id === 'p2-older')!.balance_after).toBe(217.31)

    ;(wrapper.vm as any).handlePageChange(1)
    await flushPromises()
    rows = wrapper.findComponent(UsageTable).props('data') as Array<{ request_id: string; balance_after: number | null }>
    expect(rows.find((r) => r.request_id === 'p1-newer')!.balance_after).toBe(217.23)
    wrapper.unmount()
  })

  it('returns to page 1 when filters change', async () => {
    query.mockImplementation((params: any) => Promise.resolve({
      items: [{ ...usageLog, request_id: `p${params.page}`, actual_cost: 0.01, balance_after: 217.23 - (params.page - 1) * 0.01 }],
      total: 3,
      pages: 3,
    }))

    const wrapper = mountUsageView()
    await flushPromises()
    ;(wrapper.vm as any).handlePageChange(2)
    await flushPromises()
    expect(query).toHaveBeenCalledWith(expect.objectContaining({ page: 2 }), expect.anything())

    ;(wrapper.vm as any).applyFilters()
    await flushPromises()
    expect(query).toHaveBeenCalledWith(expect.objectContaining({ page: 1 }), expect.anything())
    wrapper.unmount()
  })

  it('preserves null balance_after for historical rows without estimating', async () => {
    const newer = {
      ...usageLog,
      request_id: 'newer',
      created_at: '2026-03-08T00:00:00Z',
      actual_cost: 0.01,
      daily_credit_cost: 0.004,
      balance_after: 217.23,
    }
    const older = {
      ...usageLog,
      request_id: 'older',
      created_at: '2026-03-07T00:00:00Z',
      actual_cost: 0.02,
      daily_credit_cost: 0.02,
      balance_after: null,
    }
    query.mockResolvedValue({ items: [older, newer], total: 2, pages: 1 })

    const wrapper = mountUsageView()
    await flushPromises()

    const rows = wrapper.findComponent(UsageTable).props('data') as Array<{ request_id: string; balance_after: number | null }>
    expect(rows[1].balance_after).toBe(217.23)
    expect(rows[0].balance_after).toBeNull()
  })

  it('loads logs, stats, model stats, and snapshot on first render', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    expect(wrapper.findComponent(UsageTable).props('columns').map((column: { key: string }) => column.key)).toContain('latency')
    expect(query).toHaveBeenCalled()
    expect(getStats).toHaveBeenCalled()
    expect(getDashboardModels).toHaveBeenCalled()
    expect(getDashboardSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({
      include_trend: true,
      include_model_stats: false,
      include_group_stats: true,
    }))
    expect(list).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledWith(1, 100)
    expect(getAvailable).toHaveBeenCalled()
  })

  it('includes API keys after the first page in both record filters and queries by the selected key', async () => {
    const firstPageKeys = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      name: `key-${index + 1}`,
    }))
    const laterKey = { id: 101, name: 'key-from-second-page' }
    list
      .mockResolvedValueOnce({ items: firstPageKeys, total: 101, page: 1, page_size: 100, pages: 2 })
      .mockResolvedValueOnce({ items: [laterKey], total: 101, page: 2, page_size: 100, pages: 2 })

    const wrapper = mountUsageView()
    await flushPromises()

    expect(list.mock.calls).toEqual([[1, 100], [2, 100]])
    const usageKeySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(usageKeySelect.props('options')).toHaveLength(102)
    expect(usageKeySelect.props('options')).toContainEqual({ value: laterKey.id, label: laterKey.name })

    query.mockClear()
    usageKeySelect.vm.$emit('update:modelValue', laterKey.id)
    usageKeySelect.vm.$emit('change', laterKey.id)
    await flushPromises()

    expect(query).toHaveBeenCalledWith(
      expect.objectContaining({ api_key_id: laterKey.id, page: 1 }),
      expect.anything()
    )

    await wrapper.findAll('button').find((button) => button.text() === 'Error records')!.trigger('click')
    await flushPromises()

    const errorKeySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(errorKeySelect.props('options')).toHaveLength(102)
    expect(errorKeySelect.props('options')).toContainEqual({ value: laterKey.id, label: laterKey.name })

    listMyErrorRequests.mockClear()
    errorKeySelect.vm.$emit('update:modelValue', laterKey.id)
    errorKeySelect.vm.$emit('change', laterKey.id)
    await flushPromises()

    expect(listMyErrorRequests).toHaveBeenCalledWith(
      expect.objectContaining({ api_key_id: laterKey.id, page: 1 })
    )
    expect(list).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('does not request another API key page when the user has no keys', async () => {
    list.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100, pages: 0 })

    const wrapper = mountUsageView()
    await flushPromises()

    expect(list.mock.calls).toEqual([[1, 100]])
    const keySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(keySelect.props('options')).toEqual([{ value: null, label: 'All API Keys' }])
    expect(getAvailable).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('stops loading API keys when a later page is empty despite an outdated page count', async () => {
    const firstPageKeys = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      name: `key-${index + 1}`,
    }))
    list
      .mockResolvedValueOnce({ items: firstPageKeys, total: 201, page: 1, page_size: 100, pages: 3 })
      .mockResolvedValueOnce({ items: [], total: 201, page: 2, page_size: 100, pages: 3 })

    const wrapper = mountUsageView()
    await flushPromises()

    expect(list.mock.calls).toEqual([[1, 100], [2, 100]])
    const keySelect = wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
    )!
    expect(keySelect.props('options')).toHaveLength(101)
    expect(keySelect.props('options')).toContainEqual({ value: 100, label: 'key-100' })
    wrapper.unmount()
  })

  it('propagates and resets the native compaction filter across page requests', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    expect((wrapper.vm as any).compactionOptions).toEqual([
      { value: null, label: 'All Requests' },
      { value: true, label: 'Compaction Only' },
    ])

    query.mockClear()
    getStats.mockClear()
    getDashboardModels.mockClear()
    getDashboardSnapshotV2.mockClear()

    ;(wrapper.vm as any).filters.native_compaction_v2 = true
    ;(wrapper.vm as any).applyFilters()
    await flushPromises()

    expect(query).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: true }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getDashboardModels).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))
    expect(getDashboardSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: true }))

    query.mockClear()
    getStats.mockClear()
    getDashboardModels.mockClear()
    getDashboardSnapshotV2.mockClear()

    ;(wrapper.vm as any).resetFilters()
    await flushPromises()

    expect((wrapper.vm as any).filters.native_compaction_v2).toBeNull()
    expect(query).toHaveBeenCalledWith(
      expect.objectContaining({ native_compaction_v2: null }),
      expect.anything()
    )
    expect(getStats).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getDashboardModels).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
    expect(getDashboardSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({ native_compaction_v2: null }))
  })

  it('exports csv with current filters and without admin-only fields', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    ;(wrapper.vm as any).filters.native_compaction_v2 = true

    let exportedBlob: Blob | null = null
    let csvContent = ''
    const OriginalBlob = globalThis.Blob
    vi.stubGlobal('Blob', vi.fn((parts: BlobPart[], options?: BlobPropertyBag) => {
      csvContent = parts.map((part) => String(part)).join('')
      return new OriginalBlob(parts, options)
    }))
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn((blob: Blob | MediaSource) => {
      exportedBlob = blob as Blob
      return 'blob:usage-export'
    }) as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await (wrapper.vm as any).exportToCSV()

    expect(exportedBlob).not.toBeNull()
    expect(query).toHaveBeenCalledWith(expect.objectContaining({
      page_size: 1000,
      sort_by: 'created_at',
      sort_order: 'desc',
      native_compaction_v2: true,
    }))
    expect(clickSpy).toHaveBeenCalled()
    expect(showSuccess).toHaveBeenCalled()
    expect(csvContent.startsWith('\uFEFF')).toBe(true)
    expect(csvContent.slice(1)).toBe([
      'Time,API Key Name,Model,Reasoning Effort,Inbound Endpoint,IP Address,Type,Billing Mode,Input Tokens,Output Tokens,Cache Read Tokens,Cache Creation Tokens,Rate Multiplier,Billed Cost,Original Cost,First Token (ms),Duration (ms)',
      '2026-03-08T00:00:00Z,demo-key,gpt-5.4,-,,203.0.113.10,Sync,Token,4057,101,278272,4,1,0.09288300,0.09288300,12,345',
    ].join('\n'))
    expect(csvContent).toContain('IP Address')
    expect(csvContent).toContain('203.0.113.10')
    expect(csvContent).toContain('Billed Cost')
    expect(csvContent).toContain('Original Cost')
    expect(csvContent).not.toContain('Upstream Endpoint')
    expect(csvContent).not.toContain('account_cost')
    expect(csvContent).not.toContain('account_rate_multiplier')

    window.URL.createObjectURL = originalCreateObjectURL
    window.URL.revokeObjectURL = originalRevokeObjectURL
    vi.unstubAllGlobals()
    clickSpy.mockRestore()
  })

  it('keeps formula-injection protection for dangerous exported values', async () => {
    query.mockResolvedValue({
      items: [{ ...usageLog, api_key: { name: '-1+1' } }],
      total: 1,
      pages: 1,
    })
    const wrapper = mountUsageView()
    await flushPromises()

    let csvContent = ''
    const OriginalBlob = globalThis.Blob
    vi.stubGlobal('Blob', vi.fn((parts: BlobPart[], options?: BlobPropertyBag) => {
      csvContent = parts.map((part) => String(part)).join('')
      return new OriginalBlob(parts, options)
    }))
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export') as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await (wrapper.vm as any).exportToCSV()

    expect(csvContent).toContain(',"\'-1+1",gpt-5.4,-,')
    expect(showSuccess).toHaveBeenCalled()

    window.URL.createObjectURL = originalCreateObjectURL
    window.URL.revokeObjectURL = originalRevokeObjectURL
    vi.unstubAllGlobals()
    clickSpy.mockRestore()
    wrapper.unmount()
  })

  it('keeps the initial filters, sort, and filename while exporting multiple pages', async () => {
    const pageResponse = { items: [usageLog], total: 1001, pages: 2 }
    query.mockResolvedValue(pageResponse)
    const wrapper = mountUsageView()
    await flushPromises()

    const datePicker = wrapper.findComponent(DateRangePicker)
    datePicker.vm.$emit('change', { startDate: '2026-03-01', endDate: '2026-03-08', preset: null })
    await flushPromises()

    let resolveFirstPage!: (value: typeof pageResponse) => void
    const firstPage = new Promise<typeof pageResponse>((resolve) => { resolveFirstPage = resolve })
    query.mockClear()
    query.mockImplementation((params, options) =>
      !options && params.page === 1 ? firstPage : Promise.resolve(pageResponse)
    )
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export')
    window.URL.revokeObjectURL = vi.fn()
    let filename = ''
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function () {
      filename = this.download
    })

    try {
      await wrapper.findAll('button').find((button) => button.text() === 'Export CSV')!.trigger('click')
      const initialParams = { ...query.mock.calls[0][0] }
      expect(initialParams).toMatchObject({
        page: 1, page_size: 1000, start_date: '2026-03-01', end_date: '2026-03-08',
        sort_by: 'created_at', sort_order: 'desc',
      })

      const keySelect = wrapper.findAllComponents(Select).find((select) =>
        select.props('options').some((option: SelectOption) => option.label === 'All API Keys')
      )!
      keySelect.vm.$emit('update:modelValue', 1)
      keySelect.vm.$emit('change', 1)
      datePicker.vm.$emit('change', { startDate: '2026-04-01', endDate: '2026-04-08', preset: null })
      wrapper.findComponent(UsageTable).vm.$emit('sort', 'actual_cost', 'asc')
      await flushPromises()
      expect(query).toHaveBeenCalledWith(expect.objectContaining({
        api_key_id: 1, start_date: '2026-04-01', end_date: '2026-04-08',
        sort_by: 'actual_cost', sort_order: 'asc',
      }), expect.anything())

      resolveFirstPage(pageResponse)
      await flushPromises()

      const exportCalls = query.mock.calls.filter((call) => call.length === 1)
      expect.soft(exportCalls).toEqual([[initialParams], [{ ...initialParams, page: 2 }]])
      expect.soft(filename).toBe('usage_2026-03-01_to_2026-03-08.csv')
      expect(showSuccess).toHaveBeenCalledWith('Export success')
      expect(showError).not.toHaveBeenCalled()
    } finally {
      window.URL.createObjectURL = originalCreateObjectURL
      window.URL.revokeObjectURL = originalRevokeObjectURL
      clickSpy.mockRestore()
      wrapper.unmount()
    }
  })

  it('waits for Retry-After and retries the same page when export is rate limited', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockClear()
    query.mockRejectedValueOnce({ status: 429, code: 'RATE_LIMITED', retry_after_seconds: 2 })
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export') as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.useFakeTimers()

    try {
      const exporting = (wrapper.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(1999)
      expect(query).toHaveBeenCalledTimes(1)
      expect(showInfo).toHaveBeenCalledWith('Rate limited')

      await vi.advanceTimersByTimeAsync(1)
      await exporting
      expect(query).toHaveBeenCalledTimes(2)
      expect(query.mock.calls[1]).toEqual(query.mock.calls[0])
      expect(clickSpy).toHaveBeenCalled()
      expect(showSuccess).toHaveBeenCalledWith('Export success')
      expect(showError).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
      window.URL.createObjectURL = originalCreateObjectURL
      window.URL.revokeObjectURL = originalRevokeObjectURL
      clickSpy.mockRestore()
      wrapper.unmount()
    }
  })

  it('fails the export after repeated rate limiting', async () => {
    const wrapper = mountUsageView()
    await flushPromises()
    query.mockClear()
    query.mockRejectedValue({ status: 429, code: 'RATE_LIMITED', retry_after_seconds: 1 })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    vi.spyOn(console, 'error').mockImplementation(() => {})
    vi.useFakeTimers()

    try {
      const exporting = (wrapper.vm as any).exportToCSV()
      await vi.advanceTimersByTimeAsync(3000)
      await exporting
      expect(query).toHaveBeenCalledTimes(4)
      expect(clickSpy).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('Export failed')
      expect((wrapper.vm as any).exporting).toBe(false)
    } finally {
      vi.useRealTimers()
      vi.mocked(console.error).mockRestore()
      clickSpy.mockRestore()
      wrapper.unmount()
    }
  })

  it('exports historical image rows with image billing mode derived from image_count', async () => {
    query.mockResolvedValue({
      items: [
        {
          ...usageLog,
          request_id: 'req-user-export-legacy-image',
          actual_cost: 0.2,
          total_cost: 0.2,
          input_cost: 0,
          output_cost: 0,
          cache_creation_cost: 0,
          cache_read_cost: 0,
          input_tokens: 0,
          output_tokens: 0,
          cache_creation_tokens: 0,
          cache_read_tokens: 0,
          image_count: 1,
          model: 'gpt-image-2',
          billing_mode: null,
          ip_address: null,
        },
      ],
      total: 1,
      pages: 1,
    })

    const wrapper = mountUsageView()
    await flushPromises()

    let csvContent = ''
    const OriginalBlob = globalThis.Blob
    vi.stubGlobal('Blob', vi.fn((parts: BlobPart[], options?: BlobPropertyBag) => {
      csvContent = parts.map((part) => String(part)).join('')
      return new OriginalBlob(parts, options)
    }))
    const originalCreateObjectURL = window.URL.createObjectURL
    const originalRevokeObjectURL = window.URL.revokeObjectURL
    window.URL.createObjectURL = vi.fn(() => 'blob:usage-export') as typeof window.URL.createObjectURL
    window.URL.revokeObjectURL = vi.fn(() => {}) as typeof window.URL.revokeObjectURL
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    await (wrapper.vm as any).exportToCSV()

    expect(csvContent).toContain('Billing Mode')
    expect(csvContent).toContain('Image')
    expect(csvContent).not.toContain(',Token,0,0,0,0,')

    window.URL.createObjectURL = originalCreateObjectURL
    window.URL.revokeObjectURL = originalRevokeObjectURL
    vi.unstubAllGlobals()
    clickSpy.mockRestore()
  })
})

describe('UsageView daily bonus tab', () => {
  const dailyBonusResponse = (overrides: Record<string, unknown> = {}) => ({
    global: {
      enabled: true,
      amount_usd: 1,
      currency: 'USD',
      timezone: 'America/Los_Angeles',
      grant_date: '2026-12-21',
      claimed: true,
      remaining_usd: 0.7,
      request_count: 2,
      covered_total: 0.3,
    },
    records: [
      { ...usageLog, request_id: 'covered-1', actual_cost: 0.2, daily_credit_cost: 0.2, balance_after: 217.23, created_at: '2026-12-21T08:00:00Z' },
      { ...usageLog, request_id: 'covered-2', actual_cost: 0.1, daily_credit_cost: 0.1, balance_after: 217.23, created_at: '2026-12-21T07:00:00Z' },
    ],
    total: 2,
    page: 1,
    page_size: 20,
    pages: 1,
    ...overrides,
  })

  it('hides the tab button when the daily bonus activity is disabled', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    expect(wrapper.findAll('button').find((b) => b.text() === 'Daily Bonus')).toBeUndefined()
    expect(getDailyBonusUsage).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('shows today overview and covered requests using the shared Usage columns when enabled', async () => {
    getDailyBonusUsage.mockResolvedValue(dailyBonusResponse())

    const wrapper = mountUsageView()
    await flushPromises()

    const tab = wrapper.findAll('button').find((b) => b.text() === 'Daily Bonus')!
    expect(tab).toBeDefined()
    await tab.trigger('click')
    await flushPromises()

    expect(getDailyBonusUsage).toHaveBeenCalledWith({ page: 1, page_size: 20 }, expect.objectContaining({ signal: expect.anything() }))
    expect(wrapper.text()).toContain('Claimed')
    expect(wrapper.text()).toContain('Bonus day {date}')
    expect(wrapper.text()).toContain('$1.00')
    expect(wrapper.text()).toContain('$0.70')

    const tables = wrapper.findAllComponents(UsageTable)
    // Usage tab 的表格仍在（v-if 分支），每日赠送 tab 渲染的是第二个表格
    const bonusTable = tables[tables.length - 1]
    const rows = bonusTable.props('data') as Array<{ request_id: string; balance_after: number | null; covered_amount: number }>
    expect(rows.map((r) => r.request_id)).toEqual(['covered-1', 'covered-2'])
    // 两行都展示后端计费事务写入的真实总余额快照（全额被赠送抵扣，余额未变）
    expect(rows[0].balance_after).toBe(217.23)
    expect(rows[1].balance_after).toBe(217.23)
    // 与 Usage 同款列，且成本列开启「余额/成本」展示
    expect(bonusTable.props('columns').map((c: { key: string }) => c.key)).toContain('cost')
    expect(bonusTable.props('showBalanceInCost')).toBe(true)

    wrapper.unmount()
  })

  it('shows the unclaimed hint and empty state when no requests used the bonus', async () => {
    getDailyBonusUsage.mockResolvedValue(dailyBonusResponse({
      global: {
        enabled: true, amount_usd: 1, currency: 'USD', timezone: 'America/Los_Angeles',
        grant_date: '2026-12-21', claimed: false, remaining_usd: 0, request_count: 0, covered_total: 0,
      },
      records: [],
      total: 0,
      pages: 0,
    }))

    const wrapper = mountUsageView()
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text() === 'Daily Bonus')!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Claim today’s bonus on the Dashboard')
    expect(wrapper.text()).toContain('No requests have used today’s bonus yet.')
    expect(wrapper.findAllComponents(UsageTable)).toHaveLength(0) // 空态不渲染表格
    wrapper.unmount()
  })

  it('switches back to the usage tab when the activity is turned off while viewing it', async () => {
    getDailyBonusUsage.mockResolvedValueOnce(dailyBonusResponse())
    const wrapper = mountUsageView()
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text() === 'Daily Bonus')!.trigger('click')
    await flushPromises()
    expect((wrapper.vm as any).activeTab).toBe('bonus')

    // 第二次请求（刷新时）活动已关闭
    getDailyBonusUsage.mockResolvedValueOnce(dailyBonusResponse({
      global: { enabled: false, amount_usd: 1, currency: 'USD', timezone: 'America/Los_Angeles', grant_date: '2026-12-21', claimed: false, remaining_usd: 0, request_count: 0, covered_total: 0 },
      records: [], total: 0, pages: 0,
    }))
    ;(wrapper.vm as any).refreshData()
    await flushPromises()

    expect((wrapper.vm as any).activeTab).toBe('usage')
    expect(wrapper.findAll('button').find((b) => b.text() === 'Daily Bonus')).toBeUndefined()
    wrapper.unmount()
  })
})

describe('UsageView subscription feature flag', () => {
  afterEach(() => {
    appStoreState.cachedPublicSettings = { allow_user_view_error_requests: true }
  })

  function billingTypeSelect(wrapper: ReturnType<typeof mountUsageView>) {
    return wrapper.findAllComponents(Select).find((select) =>
      select.props('options').some((option: SelectOption) => option.label === 'Subscription')
    )
  }

  it('offers the balance / subscription billing-type filter by default', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    expect(billingTypeSelect(wrapper)).toBeDefined()
    expect(wrapper.text()).toContain('Billing type')
    wrapper.unmount()
  })

  it('hides the billing-type filter entirely when subscriptions are disabled', async () => {
    appStoreState.cachedPublicSettings = { allow_user_view_error_requests: true, subscription_enabled: false }

    const wrapper = mountUsageView()
    await flushPromises()

    expect(billingTypeSelect(wrapper)).toBeUndefined()
    expect(wrapper.text()).not.toContain('Billing type')
    wrapper.unmount()
  })
})

describe('UsageView media task detail (eye column)', () => {
  beforeEach(() => {
    query.mockReset().mockResolvedValue({ items: [usageLog], total: 1, pages: 1 })
    getStats.mockReset().mockResolvedValue({
      total_requests: 1, total_input_tokens: 10, total_output_tokens: 20,
      total_cache_tokens: 0, total_tokens: 30, total_cost: 0.1, total_actual_cost: 0.08,
      average_duration_ms: 12, endpoints: [], upstream_endpoints: [], endpoint_paths: [],
    })
    getDashboardModels.mockReset().mockResolvedValue({ models: [], start_date: '2026-03-08', end_date: '2026-03-08' })
    getDashboardSnapshotV2.mockReset().mockResolvedValue({
      generated_at: '2026-03-08T00:00:00Z', start_date: '2026-03-08', end_date: '2026-03-08',
      granularity: 'hour', trend: [], groups: [],
    })
    listMyErrorRequests.mockReset().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
    getDailyBonusUsage.mockReset().mockResolvedValue({
      global: {
        enabled: false, amount_usd: 0, currency: 'USD', timezone: 'America/Los_Angeles',
        grant_date: '2026-12-21', claimed: false, remaining_usd: 0, request_count: 0, covered_total: 0,
      },
      records: [], total: 0, page: 1, page_size: 20, pages: 0,
    })
    listMyMediaURLs.mockReset().mockResolvedValue({
      items: [{
        id: 11, local_id: 'img_11', media_kind: 'image', public_model: 'gpt-image-1',
        status: 'succeeded', resolution: '1024x1024', duration_sec: 0,
        media_url: 'https://cdn.example.com/u1.png',
        media_urls: ['https://cdn.example.com/u1.png', 'https://cdn.example.com/u2.png'],
        created_at: '2026-12-25T02:00:00Z',
      }],
      total: 1, page: 1, page_size: 20, pages: 1,
    })
    list.mockReset().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100, pages: 0 })
    getAvailable.mockReset().mockResolvedValue([])
    showError.mockReset()
    showSuccess.mockReset()
    showInfo.mockReset()
  })

  it('removes the URL tab and opens the detail modal from the eye column', async () => {
    const wrapper = mountUsageView()
    await flushPromises()

    // 独立“URL（12小时有效）”tab 已删除，不再出现在 tab 栏
    expect(wrapper.find('[data-testid="usage-tab-media-urls"]').exists()).toBe(false)

    // 详情入口改为 usage 表格每行的眼睛列
    const table = wrapper.findComponent(UsageTable)
    const columns = table.props('columns') as Array<{ key: string }>
    expect(columns[0].key).toBe('detail')
    expect(columns.some((column) => column.key === 'detail')).toBe(true)

    // 触发眼睛列事件 → 打开弹框并向当前用户拉取该条媒体任务详情
    table.vm.$emit('detailClick', usageLog)
    await flushPromises()

    expect((wrapper.vm as any).mediaTaskDetailVisible).toBe(true)
    expect((wrapper.vm as any).mediaTaskDetailRequestId).toBe(usageLog.request_id)
    expect(listMyMediaURLs).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
