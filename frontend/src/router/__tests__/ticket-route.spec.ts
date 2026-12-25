import { describe, expect, it } from 'vitest'
import router from '@/router'

describe('ticket routes', () => {
  it('requires authentication to open the new ticket form', () => {
    const route = router.getRoutes().find((item) => item.name === 'TicketNew')
    expect(route).toBeDefined()
    expect(route?.meta.requiresAuth).toBe(true)
  })
})
