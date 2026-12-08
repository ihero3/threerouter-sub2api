import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post, del } = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  del: vi.fn(),
}))

vi.mock('@/api/client', () => ({
  apiClient: { get, post, delete: del },
}))

vi.mock('@/api/url', () => ({
  buildApiUrl: (path: string) => `/api/v1${path}`,
}))

import {
  deleteTeamReview,
  getReview,
  listReviewNotes,
  listTeamReviews,
  notesDownloadUrl,
  postReviewNote,
  reviewErrorMessage,
} from '../review'

describe('审片 API', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('评审详情与留言走 /api/v1/reviews 下的公开端点', async () => {
    get.mockResolvedValueOnce({ data: { reviewId: 'rv_1', notes: [] } })
    await getReview('rv_1')
    expect(get).toHaveBeenCalledWith('/reviews/rv_1')

    get.mockResolvedValueOnce({ data: { notes: [{ id: 'n1' }] } })
    expect(await listReviewNotes('rv_1')).toEqual([{ id: 'n1' }])
    expect(get).toHaveBeenCalledWith('/reviews/rv_1/notes.json')

    post.mockResolvedValueOnce({ data: { note: { id: 'n2' } } })
    const input = { targetKind: 'shot', targetId: 's1', atMs: 1234, author: '甲', body: '好' }
    expect(await postReviewNote('rv_1', input)).toEqual({ id: 'n2' })
    expect(post).toHaveBeenCalledWith('/reviews/rv_1/notes', input)
  })

  it('团队列表与删除走面板端点，删除带 team_id', async () => {
    get.mockResolvedValueOnce({ data: { items: [{ reviewId: 'rv_1' }] } })
    expect(await listTeamReviews()).toEqual([{ reviewId: 'rv_1' }])
    expect(get).toHaveBeenCalledWith('/team/reviews')

    del.mockResolvedValueOnce({ data: {} })
    await deleteTeamReview('rv_1', 7)
    expect(del).toHaveBeenCalledWith('/team/reviews/rv_1', { params: { team_id: 7 } })
  })

  it('评论下载地址不暴露 manageToken，错误包兼容两种格式', () => {
    expect(notesDownloadUrl('rv_1')).toBe('/api/v1/reviews/rv_1/notes.json')
    expect(reviewErrorMessage({ error: { message: '正文超过 2000 字' } }, 'fallback')).toBe('正文超过 2000 字')
    expect(reviewErrorMessage({ message: 'boom' }, 'fallback')).toBe('boom')
    expect(reviewErrorMessage(undefined, 'fallback')).toBe('fallback')
  })
})
