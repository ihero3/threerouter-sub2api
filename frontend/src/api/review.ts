/**
 * 审片 API。
 *
 * 公开评审端点在**根** `/v1/reviews/*`（不是 `/api/v1`——原因见下面 `ROOT` 的注释），
 * 团队面板端点在 `/api/v1/team/reviews`。审片后端的错误是裸 JSON
 * { error: { code, message } }，与面板 { code, message } 不同，统一在此解析。
 */
import { apiClient } from './client'

export interface ReviewTarget {
  targetKind: 'shot' | 'clip' | 'timeline'
  targetId: string
  index: number
  startMs: number
  endMs: number
}

export interface ReviewNote {
  id: string
  targetKind: string
  targetId: string
  atMs?: number
  author: string
  body: string
  createdAt: string
  resolved?: boolean
}

export interface ReviewDetail {
  reviewId: string
  projectName: string
  timelineName: string
  durationMs: number
  frameRate: number
  status: string
  expiresAt: string
  targets: ReviewTarget[]
  notes: ReviewNote[]
  media: {
    proxyUrl?: string
    vttUrl?: string
  }
}

export interface ReviewNoteInput {
  targetKind: string
  targetId: string
  atMs?: number
  author?: string
  body: string
}

export interface TeamReviewItem {
  reviewId: string
  projectName: string
  timelineName: string
  teamId: number
  teamName: string
  status: string
  noteCount: number
  durationMs: number
  createdAt: string
  expiresAt: string
  reviewUrl: string
}

interface ApiErrorLike {
  status?: number
  code?: string
  message?: string
  error?: { code?: string; message?: string }
}

/**
 * 公开评审端点在**根** `/v1/reviews/*`，不在 `/api/v1` 下。
 *
 * 这不是笔误：审片并入主站后端时路由注册在根 `/v1/reviews`（与网关 `/v1/chat` 同级），
 * nginx 也没有 `/api` → `/` 的重写，所以任何 `/api/v1/reviews/...` 都是 404。
 * 2026-12-11 真机抓到：评审页打开就报 404、播放器没有 src（元数据都没拿到）。
 * 因此这里显式把 axios 的 baseURL 覆盖成空串，直接打根路径——与 `api/projects.ts`
 * 的 `ROOT` 同一手法（L2/L3 的项目库端点也在根上）。
 *
 * 团队面板端点 `/api/v1/team/reviews` 则是真的在 `/api/v1` 下，不要一起改。
 */
const ROOT = { baseURL: '' } as const

/** 评审人可见的公开路径（根前缀）。集中一处，别再各调用点手拼。 */
function publicPath(reviewId: string, suffix = ''): string {
  return `/v1/reviews/${encodeURIComponent(reviewId)}${suffix}`
}

/** 把两种错误包统一成一句可展示的话；fallback 由调用方给本地化文案。 */
export function reviewErrorMessage(error: unknown, fallback: string): string {
  const value = (error ?? {}) as ApiErrorLike
  return value.error?.message || value.message || fallback
}

export function notesDownloadUrl(reviewId: string): string {
  return publicPath(reviewId, '/notes.json')
}

export async function getReview(reviewId: string): Promise<ReviewDetail> {
  const { data } = await apiClient.get<ReviewDetail>(publicPath(reviewId), ROOT)
  return data
}

export async function listReviewNotes(reviewId: string): Promise<ReviewNote[]> {
  const { data } = await apiClient.get<{ notes: ReviewNote[] }>(publicPath(reviewId, '/notes.json'), ROOT)
  return data.notes ?? []
}

export async function postReviewNote(reviewId: string, input: ReviewNoteInput): Promise<ReviewNote> {
  const { data } = await apiClient.post<{ note: ReviewNote }>(publicPath(reviewId, '/notes'), input, ROOT)
  return data.note
}

export async function listTeamReviews(): Promise<TeamReviewItem[]> {
  const { data } = await apiClient.get<{ items: TeamReviewItem[] }>('/team/reviews')
  return data.items ?? []
}

export async function deleteTeamReview(reviewId: string, teamId: number): Promise<void> {
  await apiClient.delete(`/team/reviews/${encodeURIComponent(reviewId)}`, {
    params: { team_id: teamId },
  })
}

export const reviewAPI = {
  getReview,
  listReviewNotes,
  postReviewNote,
  listTeamReviews,
  deleteTeamReview,
}

export default reviewAPI
