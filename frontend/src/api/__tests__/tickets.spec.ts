import { beforeEach, describe, expect, it, vi } from 'vitest'

const { post } = vi.hoisted(() => ({ post: vi.fn() }))

vi.mock('@/api/client', () => ({
  apiClient: { post },
}))

import ticketsAPI from '../tickets'

describe('tickets API', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    post.mockResolvedValue({ data: { id: 1, title: 'pp public' } })
  })

  it('always submits tickets through the authenticated endpoint', async () => {
    const payload = { contact: 'a@example.com', title: 'pp public', content: 'hello' }
    const result = await ticketsAPI.create(payload)

    expect(post).toHaveBeenCalledWith('/tickets', payload)
    expect(result.id).toBe(1)
  })
})
