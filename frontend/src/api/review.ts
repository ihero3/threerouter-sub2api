/**
 * 审片 API。
 *
 * 公开评审端点在 /api/v1/reviews/*（apiClient 的 baseURL 已含 /api/v1），
 * 团队面板端点在 /api/v1/team/reviews。审片后端的错误是裸 JSON
 * { error: { code, message } }，与面板 { code, message } 不同，统一在此解析。
 */
import { apiClient } from './client'
import { buildApiUrl } from './url'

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

/** 把两种错误包统一成一句可展示的话；fallback 由调用方给本地化文案。 */
export function reviewErrorMessage(error: unknown, fallback: string): string {
  const value = (error ?? {}) as ApiErrorLike
  return value.error?.message || value.message || fallback
}

export function notesDownloadUrl(reviewId: string): string {
  return buildApiUrl(`/reviews/${encodeURIComponent(reviewId)}/notes.json`)
}

export async function getReview(reviewId: string): Promise<ReviewDetail> {
  const { data } = await apiClient.get<ReviewDetail>(`/reviews/${encodeURIComponent(reviewId)}`)
  return data
}

export async function listReviewNotes(reviewId: string): Promise<ReviewNote[]> {
  const { data } = await apiClient.get<{ notes: ReviewNote[] }>(
    `/reviews/${encodeURIComponent(reviewId)}/notes.json`
  )
  return data.notes ?? []
}

export async function postReviewNote(reviewId: string, input: ReviewNoteInput): Promise<ReviewNote> {
  const { data } = await apiClient.post<{ note: ReviewNote }>(
    `/reviews/${encodeURIComponent(reviewId)}/notes`,
    input
  )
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
