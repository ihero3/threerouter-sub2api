import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

const { listProjects, getProjectUsage, getProjectSnapshot, listProjectRevisions, listProjectMedia, push } = vi.hoisted(() => ({
  listProjects: vi.fn(),
  getProjectUsage: vi.fn(),
  getProjectSnapshot: vi.fn(),
  listProjectRevisions: vi.fn(),
  listProjectMedia: vi.fn(),
  push: vi.fn(),
}))

vi.mock('@/api/projects', async importOriginal => {
  const actual = await importOriginal<typeof import('@/api/projects')>()
  return {
    ...actual,
    listProjects,
    getProjectUsage,
    getProjectSnapshot,
    listProjectRevisions,
    listProjectMedia,
  }
})

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key,
  }),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push }),
  useRoute: () => ({ params: { id: 'pj_1' } }),
}))

vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<div><slot /></div>' },
}))
vi.mock('@/components/icons/Icon.vue', () => ({
  default: { template: '<i />' },
}))

import ProjectLibraryView from '../ProjectLibraryView.vue'
import ProjectDetailView from '../ProjectDetailView.vue'

const PROJECT = { id: 'pj_1', clientKey: 'prj-1', name: '测试项目', role: 'owner', latestRevision: 3, updatedAt: '2026-12-11T02:00:00Z' }
const MEDIA = {
  id: 'md_1', kind: 'video', fileName: '成片.mp4', bytes: 5 * 1024 * 1024,
  durationMs: 0, width: 0, height: 0, revision: 3,
  accountName: 'alice', createdAt: '2026-12-11T02:00:00Z', url: 'https://s3.example/md_1?sign=fake',
}
const SYNC = JSON.stringify({
  project: { name: '测试项目' },
  assets: [{ id: 'a1', localOnly: true }],
  timelines: [{ id: 't1', name: '第一集', durationMs: 8000, clips: [{ id: 'c1' }, { id: 'c2' }] }],
  workflows: [],
})

describe('成片库列表页（L3-A7）', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('没有云端项目时给空态提示，不渲染任何卡片', async () => {
    listProjects.mockResolvedValue([])
    const wrapper = mount(ProjectLibraryView)
    await flushPromises()
    expect(wrapper.text()).toContain('projectLibrary.empty')
    expect(wrapper.find('[data-project-item]').exists()).toBe(false)
  })

  it('有项目时按最新版本列出，点卡片跳详情', async () => {
    listProjects.mockResolvedValue([PROJECT])
    const wrapper = mount(ProjectLibraryView)
    await flushPromises()
    const card = wrapper.find('[data-project-item="pj_1"]')
    expect(card.exists()).toBe(true)
    expect(card.text()).toContain('测试项目')
    expect(card.text()).toContain('projectLibrary.revision:{"revision":3}')
    await card.trigger('click')
    expect(push).toHaveBeenCalledWith('/projects/pj_1')
  })
})

describe('成片库额度条（P2-4 L3-A8）', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listProjects.mockResolvedValue([PROJECT])
    getProjectUsage.mockResolvedValue({ usedBytes: 5 * 1024 ** 3, limitBytes: 20 * 1024 ** 3 })
  })

  it('显示已用/上限与百分比，进度条宽度取自服务端字节数', async () => {
    const wrapper = mount(ProjectLibraryView)
    await flushPromises()
    const bar = wrapper.find('[data-project-usage-bar]')
    expect(bar.exists()).toBe(true)
    expect(bar.attributes('style')).toContain('width: 25%')
    expect(wrapper.text()).toContain('5.00 GB')
    expect(wrapper.text()).toContain('20.00 GB')
    expect(wrapper.text()).toContain('"percent":25')
    // 25% 不该出现提醒文案
    expect(wrapper.find('[data-project-usage-warning]').exists()).toBe(false)
  })

  it('到 80% 出提醒，满额出满额提示（二者不同时出现）', async () => {
    getProjectUsage.mockResolvedValue({ usedBytes: 17 * 1024 ** 3, limitBytes: 20 * 1024 ** 3 })
    const warning = mount(ProjectLibraryView)
    await flushPromises()
    expect(warning.find('[data-project-usage-warning]').exists()).toBe(true)
    expect(warning.find('[data-project-usage-full]').exists()).toBe(false)

    getProjectUsage.mockResolvedValue({ usedBytes: 20 * 1024 ** 3, limitBytes: 20 * 1024 ** 3 })
    const full = mount(ProjectLibraryView)
    await flushPromises()
    expect(full.find('[data-project-usage-full]').exists()).toBe(true)
    expect(full.find('[data-project-usage-warning]').exists()).toBe(false)
    expect(full.find('[data-project-usage-bar]').attributes('style')).toContain('width: 100%')
  })

  it('额度接口失败只隐藏额度条，项目列表照常显示', async () => {
    getProjectUsage.mockRejectedValue(new Error('500'))
    const wrapper = mount(ProjectLibraryView)
    await flushPromises()
    expect(wrapper.find('[data-project-usage]').exists()).toBe(false)
    expect(wrapper.find('[data-project-item="pj_1"]').exists()).toBe(true)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })
})

describe('成片库详情页（L3-A7）', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getProjectSnapshot.mockResolvedValue({
      revision: 3, contentHash: 'h3', summary: { projectName: '测试项目', assets: 1, timelines: 1, workflows: 0, totalDurationMs: 8000, missing: 0 },
      syncJson: SYNC, accountName: 'alice', createdAt: '2026-12-11T02:00:00Z',
    })
    listProjectRevisions.mockResolvedValue([{ revision: 3, summary: null, accountName: 'alice', createdAt: '2026-12-11T02:00:00Z' }])
    listProjectMedia.mockResolvedValue([MEDIA])
  })

  it('默认播最新成片，并显示只读提示与版本历史', async () => {
    const wrapper = mount(ProjectDetailView)
    await flushPromises()
    const video = wrapper.find('video')
    expect(video.exists()).toBe(true)
    expect(video.attributes('src')).toBe(MEDIA.url)
    expect(wrapper.text()).toContain('projectLibrary.detail.readOnly')
    expect(wrapper.text()).toContain('v3')
    // 结构清单从 syncJson 只读渲染：时间轴名与片段数
    expect(wrapper.text()).toContain('第一集')
    expect(wrapper.find('[data-project-media="md_1"]').exists()).toBe(true)
  })

  it('没有成片时给出「去插件上传」的说明，而不是空播放器', async () => {
    listProjectMedia.mockResolvedValue([])
    const wrapper = mount(ProjectDetailView)
    await flushPromises()
    expect(wrapper.find('video').exists()).toBe(false)
    expect(wrapper.text()).toContain('projectLibrary.detail.noMediaHint')
  })

  it('项目还没提交过版本时不显示 Go 零值时间', async () => {
    // 真机踩过：没有任何提交时后端回 createdAt="0001-01-01T00:00:00Z"，
    // 直接格式化会渲染成 "1-01-01 08:05"。
    getProjectSnapshot.mockResolvedValue({
      revision: 0, contentHash: '', summary: { projectName: '空项目', assets: 0, timelines: 0, workflows: 0, totalDurationMs: 0, missing: 0 },
      syncJson: '', accountName: '', createdAt: '0001-01-01T00:00:00Z',
    })
    listProjectRevisions.mockResolvedValue([])
    const wrapper = mount(ProjectDetailView)
    await flushPromises()
    expect(wrapper.text()).toContain('projectLibrary.revision:{"revision":0}')
    expect(wrapper.text()).not.toContain('1-01-01')
    expect(wrapper.text()).not.toContain('projectLibrary.updatedAt')
  })
})
