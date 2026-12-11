import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post, del } = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  del: vi.fn(),
}))

vi.mock('@/api/client', () => ({
  apiClient: { get, post, delete: del },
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

  // 回归：后端把审片注册在**根** /v1/reviews，`/api/v1/reviews` 是 404
  // （2026-12-11 真机抓到：评审页打开就报 404、播放器没有 src）。
  // 所以公开端点必须显式覆盖 baseURL 成空串，直接打根路径。
  it('评审详情与留言走根 /v1/reviews（baseURL 覆盖成空串）', async () => {
    const root = { baseURL: '' }

    get.mockResolvedValueOnce({ data: { reviewId: 'rv_1', notes: [] } })
    await getReview('rv_1')
    expect(get).toHaveBeenCalledWith('/v1/reviews/rv_1', root)

    get.mockResolvedValueOnce({ data: { notes: [{ id: 'n1' }] } })
    expect(await listReviewNotes('rv_1')).toEqual([{ id: 'n1' }])
    expect(get).toHaveBeenCalledWith('/v1/reviews/rv_1/notes.json', root)

    post.mockResolvedValueOnce({ data: { note: { id: 'n2' } } })
    const input = { targetKind: 'shot', targetId: 's1', atMs: 1234, author: '甲', body: '好' }
    expect(await postReviewNote('rv_1', input)).toEqual({ id: 'n2' })
    expect(post).toHaveBeenCalledWith('/v1/reviews/rv_1/notes', input, root)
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
    // 下载链接是给浏览器直接点的，走根路径；丢了 baseURL 覆盖就会指到 404
    expect(notesDownloadUrl('rv_1')).toBe('/v1/reviews/rv_1/notes.json')
    expect(reviewErrorMessage({ error: { message: '正文超过 2000 字' } }, 'fallback')).toBe('正文超过 2000 字')
    expect(reviewErrorMessage({ message: 'boom' }, 'fallback')).toBe('boom')
    expect(reviewErrorMessage(undefined, 'fallback')).toBe('fallback')
  })
})
