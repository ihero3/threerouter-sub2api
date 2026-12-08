import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

const { getReview, listReviewNotes, postReviewNote, notesDownloadUrl } = vi.hoisted(() => ({
  getReview: vi.fn(),
  listReviewNotes: vi.fn(),
  postReviewNote: vi.fn(),
  notesDownloadUrl: vi.fn((id: string) => `/api/v1/reviews/${id}/notes.json`),
}))

vi.mock('@/api/review', () => ({
  getReview,
  listReviewNotes,
  postReviewNote,
  notesDownloadUrl,
  reviewErrorMessage: (_error: unknown, fallback: string) => fallback,
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key,
  }),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { id: 'rv_1' } }),
}))

import ReviewView from '../ReviewView.vue'

const detail = {
  reviewId: 'rv_1',
  projectName: '项目',
  timelineName: '第一集',
  durationMs: 6000,
  frameRate: 24,
  status: 'ready',
  expiresAt: '2026-12-31T00:00:00Z',
  targets: [
    { targetKind: 'shot' as const, targetId: 's1', index: 1, startMs: 0, endMs: 3000 },
    { targetKind: 'shot' as const, targetId: 's2', index: 2, startMs: 3000, endMs: 6000 },
  ],
  notes: [],
  media: {
    proxyUrl: 'https://s3.example/proxy.mp4?X-Amz-Signature=fake',
    vttUrl: '/api/v1/reviews/rv_1/subtitle.vtt',
  },
}

describe('ReviewView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getReview.mockResolvedValue({ ...detail, notes: [] })
    listReviewNotes.mockResolvedValue([])
    postReviewNote.mockImplementation(async (_id, input) => ({ id: 'n1', ...input }))
  })

  it('公开评审页加载详情并渲染视频与同源字幕', async () => {
    const wrapper = mount(ReviewView)
    await flushPromises()

    expect(getReview).toHaveBeenCalledWith('rv_1')
    expect(wrapper.find('video').attributes('src')).toBe(detail.media.proxyUrl)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('锚点落在当前镜头时提交带时间码的留言', async () => {
    const wrapper = mount(ReviewView)
    await flushPromises()

    const video = wrapper.find('video').element as HTMLVideoElement
    video.currentTime = 1.25
    await wrapper.find('video').trigger('timeupdate')
    await wrapper.find('select').setValue('shot:s1')
    await wrapper.find('textarea').setValue('请改镜头')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(postReviewNote).toHaveBeenCalledWith(
      'rv_1',
      expect.objectContaining({ targetKind: 'shot', targetId: 's1', atMs: 1250, body: '请改镜头' })
    )
    expect(wrapper.find('textarea').element.value).toBe('')
  })

  it('视频 403 时只重拉一次详情，再出错给出提示', async () => {
    const wrapper = mount(ReviewView)
    await flushPromises()

    await wrapper.find('video').trigger('error')
    await flushPromises()
    expect(getReview).toHaveBeenCalledTimes(2)

    await wrapper.find('video').trigger('error')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toContain('review.videoFailed')
  })
})
