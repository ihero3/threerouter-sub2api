import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import MediaURLsTab from '../MediaURLsTab.vue'

const { listMediaTasks, listMyMediaURLs, showError, showSuccess } = vi.hoisted(() => ({
  listMediaTasks: vi.fn(),
  listMyMediaURLs: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    mediaTasks: {
      list: (...args: unknown[]) => listMediaTasks(...args),
    },
  },
}))

vi.mock('@/api', () => ({
  usageAPI: {
    listMyMediaURLs: (...args: unknown[]) => listMyMediaURLs(...args),
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showSuccess }),
}))

vi.mock('@/utils/format', () => ({
  formatDateTime: (value: string) => value,
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  const messages: Record<string, string> = {
    'usage.mediaUrls.kindFilter': 'Type',
    'usage.mediaUrls.kindAll': 'Images & videos',
    'usage.mediaUrls.kindImage': 'Image',
    'usage.mediaUrls.kindVideo': 'Video',
    'usage.mediaUrls.time': 'Time',
    'usage.mediaUrls.user': 'User',
    'usage.mediaUrls.kind': 'Type',
    'usage.mediaUrls.model': 'Model',
    'usage.mediaUrls.url': 'URL',
    'usage.mediaUrls.copy': 'Copy',
    'usage.mediaUrls.copied': 'Copied',
    'usage.mediaUrls.copyFailed': 'Copy failed',
    'usage.mediaUrls.empty': 'No URLs',
    'usage.mediaUrls.loadFailed': 'Load failed',
    'usage.mediaUrls.hint': 'Hint',
    'common.refresh': 'Refresh',
    'common.loading': 'Loading',
  }
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const adminTask = (overrides: Record<string, unknown> = {}) => ({
  id: 1,
  local_id: 'img_1',
  media_kind: 'image',
  user_id: 7,
  api_key_id: 2,
  public_model: 'gpt-image-1',
  upstream_model: 'gpt-image-1',
  account_id: 3,
  upstream_task_id: '',
  status: 'succeeded',
  resolution: '1024x1024',
  duration_sec: 0,
  media_url: 'https://cdn.example.com/a.png',
  media_urls: ['https://cdn.example.com/a.png', 'https://cdn.example.com/b.png'],
  thumbnail_url: '',
  error_message: '',
  cost_usd: 0.01,
  created_at: '2026-12-25T01:00:00Z',
  updated_at: '2026-12-25T01:00:00Z',
  finished_at: '',
  ...overrides,
})

const mountTab = (props: Record<string, unknown> = {}) =>
  mount(MediaURLsTab, {
    props: {
      mode: 'admin',
      startDate: '2026-12-25',
      endDate: '2026-12-25',
      flat: true,
      ...props,
    },
    global: {
      stubs: {
        Pagination: true,
        Icon: true,
      },
    },
  })

describe('MediaURLsTab', () => {
  const writeText = vi.fn()

  beforeEach(() => {
    listMediaTasks.mockReset()
    listMyMediaURLs.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    writeText.mockReset().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })

    listMediaTasks.mockResolvedValue({
      items: [adminTask()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    listMyMediaURLs.mockResolvedValue({
      items: [{
        id: 21,
        local_id: 'vid_21',
        media_kind: 'video',
        public_model: 'seedance-2.5',
        status: 'succeeded',
        resolution: '720p',
        duration_sec: 5,
        media_url: 'https://cdn.example.com/v.mp4',
        created_at: '2026-12-25T02:00:00Z',
      }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
  })

  it('admin mode calls media-tasks with image,video + only_with_url + date range and lists every URL', async () => {
    const wrapper = mountTab({ userId: 9 })
    await flushPromises()

    expect(listMediaTasks).toHaveBeenCalledWith(expect.objectContaining({
      media_kind: 'image,video',
      only_with_url: true,
      start_date: '2026-12-25',
      end_date: '2026-12-25',
      user_id: 9,
      page: 1,
    }))

    const rows = wrapper.findAll('[data-testid="media-url-row"]')
    expect(rows).toHaveLength(1)
    // 管理端展示用户列
    expect(rows[0].text()).toContain('#7')

    // 多图全部列出（media_urls 优先，两个链接都在）
    const links = wrapper.findAll('[data-testid="media-url-link"]')
    expect(links).toHaveLength(2)
    expect(links.map((l) => l.attributes('href'))).toEqual([
      'https://cdn.example.com/a.png',
      'https://cdn.example.com/b.png',
    ])
  })

  it('user mode calls the user media-urls endpoint and hides the user column', async () => {
    const wrapper = mountTab({ mode: 'user' })
    await flushPromises()

    expect(listMyMediaURLs).toHaveBeenCalledWith(expect.objectContaining({
      media_kind: 'image,video',
      start_date: '2026-12-25',
      end_date: '2026-12-25',
      page: 1,
    }))
    expect(listMediaTasks).not.toHaveBeenCalled()

    const html = wrapper.text()
    expect(html).not.toContain('User')
    const links = wrapper.findAll('[data-testid="media-url-link"]')
    expect(links).toHaveLength(1)
    expect(links[0].attributes('href')).toBe('https://cdn.example.com/v.mp4')
  })

  it('falls back to media_url when media_urls is empty and copies URL to clipboard', async () => {
    listMediaTasks.mockResolvedValue({
      items: [adminTask({ media_urls: [] })],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = mountTab()
    await flushPromises()

    const links = wrapper.findAll('[data-testid="media-url-link"]')
    expect(links).toHaveLength(1)
    expect(links[0].attributes('href')).toBe('https://cdn.example.com/a.png')

    await wrapper.find('[data-testid="media-url-copy"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('https://cdn.example.com/a.png')
    expect(showSuccess).toHaveBeenCalledWith('Copied')
  })

  it('reloads from page 1 with the selected media kind', async () => {
    const wrapper = mountTab()
    await flushPromises()
    listMediaTasks.mockClear()

    await wrapper.find('[data-testid="media-urls-kind-filter"]').setValue('video')
    await flushPromises()

    expect(listMediaTasks).toHaveBeenCalledWith(expect.objectContaining({
      media_kind: 'video',
      page: 1,
    }))
  })

  it('shows the error message when loading fails', async () => {
    listMediaTasks.mockRejectedValueOnce(new Error('boom'))
    const wrapper = mountTab()
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('boom')
    expect(wrapper.find('[data-testid="media-urls-empty"]').exists()).toBe(true)
  })
})
