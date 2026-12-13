/**
 * 项目成片库 API（P2-4 L3-A 网页端只读侧）。
 *
 * 路径在**根** `/v1/projects`（与审片 `/v1/reviews` 同族，不走 `/api/v1`），
 * 所以每次请求都用 `baseURL: ''` 把 axios 拉回根路径；鉴权与 401 刷新仍复用
 * `apiClient` 的拦截器（localStorage 里的 `auth_token`）。
 *
 * 这个页面**只读**：这里没有任何写入口（提交与编辑都在工作台插件里），
 * 唯一"写"的动作也不在这——上传成片只从插件发起。
 */
import { apiClient } from './client'

/** `GET /v1/projects` 的一行。 */
export interface CloudProjectItem {
  id: string
  clientKey: string
  name: string
  role: string
  latestRevision: number
  updatedAt?: string
}

/** `GET /v1/projects/:id/sync` 的快照。 */
export interface CloudProjectSnapshot {
  revision: number
  contentHash: string
  summary: ProjectSummary | null
  syncJson: string
  accountName: string
  createdAt: string
}

/** 插件写进 summary 的字段（缺字段按 0 处理，网页端不假设一定齐全）。 */
export interface ProjectSummary {
  projectName?: string
  assets?: number
  timelines?: number
  workflows?: number
  totalDurationMs?: number
  missing?: number
  pluginVersion?: string
}

/** `GET /v1/projects/:id/revisions` 的一行（不含正文）。 */
export interface CloudProjectRevisionItem {
  revision: number
  summary: ProjectSummary | null
  accountName: string
  createdAt: string
}

/** `GET /v1/projects/usage`：账号级成片用量（按 owner 统计，不含项目 id）。 */
export interface ProjectMediaUsage {
  usedBytes: number
  limitBytes: number
}

/** `GET /v1/projects/:id/media` 的一行；`url` 是现签的短过期地址。 */
export interface CloudProjectMediaItem {
  id: string
  kind: string
  fileName: string
  bytes: number
  durationMs: number
  width: number
  height: number
  revision: number
  accountName: string
  createdAt: string
  url?: string
}

/** 从 axios 错误里挖一句可展示的话（后端是裸 `{code,message}`，没有统一壳）。 */
export function projectErrorMessage(error: unknown, fallback: string): string {
  const value = (error ?? {}) as {
    message?: string
    response?: { data?: { message?: string; error?: { message?: string } } }
  }
  return value.response?.data?.error?.message || value.response?.data?.message || value.message || fallback
}

/** 根路径请求：覆盖掉 apiClient 的 `/api/v1` 前缀（axios 不会把 '' 当成缺省）。 */
const ROOT = { baseURL: '' } as const

export async function listProjects(): Promise<CloudProjectItem[]> {
  const { data } = await apiClient.get<{ projects: CloudProjectItem[] }>('/v1/projects', ROOT)
  return data.projects ?? []
}

/** 账号额度用量：不接 projectId——服务端按 owner 汇总，传项目 id 只会多一个越权面。 */
export async function getProjectUsage(): Promise<ProjectMediaUsage> {
  const { data } = await apiClient.get<ProjectMediaUsage>('/v1/projects/usage', ROOT)
  return data
}

export async function getProjectSnapshot(projectId: string): Promise<CloudProjectSnapshot> {
  const { data } = await apiClient.get<CloudProjectSnapshot>(
    `/v1/projects/${encodeURIComponent(projectId)}/sync`,
    ROOT,
  )
  return data
}

export async function listProjectRevisions(projectId: string): Promise<CloudProjectRevisionItem[]> {
  const { data } = await apiClient.get<{ revisions: CloudProjectRevisionItem[] }>(
    `/v1/projects/${encodeURIComponent(projectId)}/revisions`,
    ROOT,
  )
  return data.revisions ?? []
}

export async function listProjectMedia(projectId: string): Promise<CloudProjectMediaItem[]> {
  const { data } = await apiClient.get<{ media: CloudProjectMediaItem[] }>(
    `/v1/projects/${encodeURIComponent(projectId)}/media`,
    ROOT,
  )
  return data.media ?? []
}

/** 时间码：`mm:ss` / `h:mm:ss`（成片与时间轴共用）。 */
export function timecode(ms: number): string {
  const total = Math.max(0, Math.round(ms / 1000))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  const pad = (value: number): string => String(value).padStart(2, '0')
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${minutes}:${pad(seconds)}`
}

/** 字节数：MB 为主，GB 进位（成片动辄几百 MB，KB 精度没意义）。 */
export function fileBytes(bytes: number): string {
  if (bytes >= 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
  return `${Math.max(1, Math.round(bytes / 1024))} KB`
}

/**
 * 成片规格文案：`0:30 · 1280×720`。
 *
 * 三项都可能为 0——服务端确认只做 HEAD（拿字节数），时长/分辨率是**插件上传时
 * 探测后送来的**；插件没探到（没装 ffmpeg / 格式不认识）或历史行都是 0。
 * 0 一律不显示，绝不出 "0:00" 这种看起来像"零秒成片"的假信息。
 * 两项都缺时返回空串，调用方据此整段隐藏。
 */
export function mediaSpecText(item: { durationMs?: number; width?: number; height?: number }): string {
  const parts: string[] = []
  const durationMs = item.durationMs ?? 0
  if (durationMs > 0) parts.push(timecode(durationMs))
  const width = item.width ?? 0
  const height = item.height ?? 0
  if (width > 0 && height > 0) parts.push(`${width}×${height}`)
  return parts.join(' · ')
}

export const projectsAPI = {
  listProjects,
  getProjectUsage,
  getProjectSnapshot,
  listProjectRevisions,
  listProjectMedia,
}

export default projectsAPI
