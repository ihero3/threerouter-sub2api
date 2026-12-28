import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import MediaTaskDetailModal from '../MediaTaskDetailModal.vue'

const { getMyMediaTaskDetail, getMediaTaskDetail, showSuccess, showError } = vi.hoisted(() => ({
  getMyMediaTaskDetail: vi.fn(),
  getMediaTaskDetail: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/usage', () => ({
  usageAPI: {
    getMyMediaTaskDetail: (...args: unknown[]) => getMyMediaTaskDetail(...args),
  },
}))

vi.mock('@/api/admin/usage', () => ({
  adminUsageAPI: {
    getMediaTaskDetail: (...args: unknown[]) => getMediaTaskDetail(...args),
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError }),
}))

// BaseDialog 不做真实 teleport/mask，只把 slot 透出来方便断言
vi.mock('@/components/common/BaseDialog.vue', () => ({
  default: {
    props: ['show', 'title', 'width'],
    template: '<div v-if="show" data-testid="base-dialog"><slot /><slot name="footer" /></div>',
  },
}))

vi.mock('@/components/icons/Icon.vue', () => ({
  default: { template: '<i class="icon" />' },
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  const messages: Record<string, string> = {
    'usage.mediaTaskDetail.title': '媒体任务详情',
    'usage.mediaTaskDetail.artifacts': '生成物',
    'usage.mediaTaskDetail.urlExpiryHint': '链接 12 小时内有效',
    'usage.mediaTaskDetail.prompt': '提示词',
    'usage.mediaTaskDetail.params': '其它参数',
    'usage.mediaTaskDetail.noArtifacts': '暂无生成物',
    'usage.mediaTaskDetail.noPrompt': '暂无提示词',
    'usage.mediaTaskDetail.noParams': '暂无其它参数',
    'usage.mediaTaskDetail.notFound': '未找到任务详情',
    'usage.mediaTaskDetail.notApplicable': '该记录不适用',
    'usage.mediaTaskDetail.loadFailed': '详情加载失败',
    'usage.mediaTaskDetail.copied': '已复制',
    'usage.mediaTaskDetail.copyFailed': '复制失败',
    'usage.mediaTaskDetail.close': '关闭',
    'usage.mediaTaskDetail.resolution': '分辨率',
    'usage.mediaTaskDetail.duration': '时长',
    'usage.mediaTaskDetail.userId': '用户',
    'usage.mediaTaskDetail.channelId': '渠道',
    'usage.mediaTaskDetail.upstreamModel': '上游模型',
    'usage.mediaTaskDetail.failureReason': '失败原因',
    'usage.mediaTaskDetail.status.succeeded': '成功',
    'usage.mediaTaskDetail.status.failed': '失败',
    'usage.mediaTaskDetail.status.processing': '处理中',
    'usage.mediaTaskDetail.status.cancelled': '已取消',
    'usage.mediaUrls.kindImage': '图片',
    'usage.mediaUrls.kindVideo': '视频',
    'usage.mediaUrls.model': '模型',
    'usage.mediaUrls.kind': '类型',
    'usage.mediaUrls.copy': '复制',
  }
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => messages[key] ?? key }),
  }
})

const videoDetail = (overrides: Record<string, unknown> = {}) => ({
  id: 11,
  local_id: 'vid_1',
  media_kind: 'video',
  public_model: 'seedance-2-0-mini',
  status: 'succeeded',
  resolution: 'auto',
  duration_sec: 15,
  urls: ['https://tos.example.com/a.mp4?X-Tos-Signature=1'],
  prompt: '高质量2D日系二次元动画\n第二行提示词',
  params: [
    { key: 'aspect_ratio', value: '16:9' },
    { key: 'duration', value: '15' },
  ],
  created_at: '2026-12-25T01:00:00Z',
  ...overrides,
})

describe('MediaTaskDetailModal', () => {
  beforeEach(() => {
    getMyMediaTaskDetail.mockReset()
    getMediaTaskDetail.mockReset()
    showSuccess.mockReset()
    showError.mockReset()
  })

  const mountModal = (props: Record<string, unknown> = {}) => mount(MediaTaskDetailModal, {
    props: { show: true, requestId: 'video-task:vid_1', ...props },
  })

  it('renders the three sections from the media task detail', async () => {
    getMyMediaTaskDetail.mockResolvedValue(videoDetail())
    const wrapper = mountModal()
    await flushPromises()

    expect(getMyMediaTaskDetail).toHaveBeenCalledWith('video-task:vid_1')

    const urls = wrapper.findAll('[data-testid="media-task-detail-url"]')
    expect(urls).toHaveLength(1)
    expect(urls[0].attributes('href')).toBe('https://tos.example.com/a.mp4?X-Tos-Signature=1')
    expect(urls[0].attributes('target')).toBe('_blank')

    expect(wrapper.get('[data-testid="media-task-detail-prompt-text"]').text())
      .toContain('高质量2D日系二次元动画')

    const values = wrapper.findAll('[data-testid="media-task-detail-param-value"]')
    expect(values.map((v) => v.text())).toEqual(['16:9', '15'])

    // 用户端不展示排障字段
    expect(wrapper.text()).not.toContain('上游模型')

    // 生成物标题下提示链接有效期（12 小时）
    expect(wrapper.get('[data-testid="media-task-detail-url-hint"]').text()).toBe('链接 12 小时内有效')
  })

  it('hides the url expiry hint when the record has no artifacts', async () => {
    getMyMediaTaskDetail.mockResolvedValue(videoDetail({ status: 'failed', urls: [] }))
    const wrapper = mountModal()
    await flushPromises()

    expect(wrapper.find('[data-testid="media-task-detail-url-hint"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="media-task-detail-artifacts"]').text()).toContain('暂无生成物')
  })

  it('shows admin-only troubleshooting fields when admin prop is set', async () => {
    getMediaTaskDetail.mockResolvedValue(videoDetail({
      user_id: 7, account_id: 3, upstream_model: 'doubao-seedance-2-0-mini-250928',
    }))
    const wrapper = mountModal({ admin: true })
    await flushPromises()

    expect(getMediaTaskDetail).toHaveBeenCalledWith('video-task:vid_1')
    const text = wrapper.text()
    expect(text).toContain('#7')
    expect(text).toContain('#3')
    expect(text).toContain('doubao-seedance-2-0-mini-250928')
  })

  it('shows task status badge and failure reason for admin on failed tasks', async () => {
    getMediaTaskDetail.mockResolvedValue(videoDetail({
      status: 'failed',
      urls: [],
      prompt: 'a cat on a train',
      error_message: 'Reference image must be a public URL',
      user_id: 7,
    }))
    const wrapper = mountModal({ admin: true })
    await flushPromises()

    expect(wrapper.get('[data-testid="media-task-detail-status"]').text()).toBe('失败')
    expect(wrapper.get('[data-testid="media-task-detail-error-message"]').text()).toContain('Reference image must be a public URL')
    // 失败任务无生成物，也不显示 12 小时有效期提示
    expect(wrapper.find('[data-testid="media-task-detail-url-hint"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="media-task-detail-artifacts"]').text()).toContain('暂无生成物')
  })

  it('never renders failure reason on the user side even if the payload carries it', async () => {
    getMyMediaTaskDetail.mockResolvedValue(videoDetail({
      status: 'failed',
      urls: [],
      error_message: 'should not be visible to user',
    }))
    const wrapper = mountModal()
    await flushPromises()

    expect(wrapper.get('[data-testid="media-task-detail-status"]').text()).toBe('失败')
    expect(wrapper.find('[data-testid="media-task-detail-error-message"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('should not be visible to user')
  })

  it('renders succeeded badge without failure reason on successful admin detail', async () => {
    getMediaTaskDetail.mockResolvedValue(videoDetail({ status: 'succeeded', user_id: 7 }))
    const wrapper = mountModal({ admin: true })
    await flushPromises()

    expect(wrapper.get('[data-testid="media-task-detail-status"]').text()).toBe('成功')
    expect(wrapper.find('[data-testid="media-task-detail-error-message"]').exists()).toBe(false)
  })

  it('does not request for non-media request ids and shows not-applicable empty state', async () => {
    const wrapper = mountModal({ requestId: 'req_abc123' })
    await flushPromises()

    expect(getMyMediaTaskDetail).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="media-task-detail-empty"]').text()).toBe('该记录不适用')
  })

  it('treats 404 as no detail instead of an error', async () => {
    getMyMediaTaskDetail.mockRejectedValue({ status: 404 })
    const wrapper = mountModal()
    await flushPromises()

    expect(wrapper.find('[data-testid="media-task-detail-error"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="media-task-detail-empty"]').text()).toBe('未找到任务详情')
  })

  it('surfaces non-404 load failures and copies prompt/url content', async () => {
    getMyMediaTaskDetail.mockRejectedValue(new Error('boom'))
    const failing = mountModal()
    await flushPromises()
    expect(failing.get('[data-testid="media-task-detail-error"]').text()).toBe('详情加载失败')

    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    getMyMediaTaskDetail.mockResolvedValue(videoDetail())

    const wrapper = mountModal()
    await flushPromises()

    await wrapper.get('[data-testid="media-task-detail-copy-prompt"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('高质量2D日系二次元动画\n第二行提示词')
    expect(showSuccess).toHaveBeenCalledWith('已复制')

    await wrapper.get('[data-testid="media-task-detail-copy-url"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenLastCalledWith('https://tos.example.com/a.mp4?X-Tos-Signature=1')
  })
})
