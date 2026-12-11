import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))

vi.mock('@/api/client', () => ({
  apiClient: { get },
}))

import {
  fileBytes, getProjectSnapshot, listProjectMedia, listProjectRevisions, listProjects,
  projectErrorMessage, timecode,
} from '../projects'

describe('成片库 API（P2-4 L3-A）', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('四个只读端点都走根 /v1/projects（不是 /api/v1），并显式清空 baseURL', async () => {
    get.mockResolvedValueOnce({ data: { projects: [{ id: 'pj_1' }] } })
    expect(await listProjects()).toEqual([{ id: 'pj_1' }])
    expect(get).toHaveBeenCalledWith('/v1/projects', { baseURL: '' })

    get.mockResolvedValueOnce({ data: { revision: 3, syncJson: '{}' } })
    await getProjectSnapshot('pj_1')
    expect(get).toHaveBeenCalledWith('/v1/projects/pj_1/sync', { baseURL: '' })

    get.mockResolvedValueOnce({ data: { revisions: [] } })
    expect(await listProjectRevisions('pj_1')).toEqual([])
    expect(get).toHaveBeenCalledWith('/v1/projects/pj_1/revisions', { baseURL: '' })

    get.mockResolvedValueOnce({ data: { media: [] } })
    expect(await listProjectMedia('pj_1')).toEqual([])
    expect(get).toHaveBeenCalledWith('/v1/projects/pj_1/media', { baseURL: '' })
  })

  it('项目 id 走 encodeURIComponent，不把斜杠带进路径', async () => {
    get.mockResolvedValueOnce({ data: { media: [] } })
    await listProjectMedia('a/b c')
    expect(get).toHaveBeenCalledWith('/v1/projects/a%2Fb%20c/media', { baseURL: '' })
  })

  it('后端裸 {code,message} 与网关 {error:{message}} 两种错误体都能出一句话', () => {
    expect(projectErrorMessage({ response: { data: { message: '项目不存在' } } }, 'fallback')).toBe('项目不存在')
    expect(projectErrorMessage({ response: { data: { error: { message: 'UNAUTHORIZED' } } } }, 'fallback')).toBe('UNAUTHORIZED')
    expect(projectErrorMessage(new Error('boom'), 'fallback')).toBe('boom')
    expect(projectErrorMessage({}, 'fallback')).toBe('fallback')
  })

  it('时间码与字节数按展示口径格式化', () => {
    expect(timecode(0)).toBe('0:00')
    expect(timecode(65_000)).toBe('1:05')
    expect(timecode(3_725_000)).toBe('1:02:05')
    expect(fileBytes(2048)).toBe('2 KB')
    expect(fileBytes(5 * 1024 * 1024)).toBe('5.0 MB')
    expect(fileBytes(2 * 1024 * 1024 * 1024)).toBe('2.00 GB')
  })
})
