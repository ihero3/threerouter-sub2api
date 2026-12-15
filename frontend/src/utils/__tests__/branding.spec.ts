import { beforeEach, describe, expect, it } from 'vitest'
import { applySiteBrandingToMessages, applySiteBrandingToText, resolveSiteImageUrl, updateFavicon } from '@/utils/branding'

describe('site branding', () => {
  it('replaces legacy brand tokens with the configured site name', () => {
    expect(applySiteBrandingToText('Welcome to ThreeRouter / Three Router / 三路由', 'ThreeVideo'))
      .toBe('Welcome to ThreeVideo / ThreeVideo / ThreeVideo')
  })

  it('does not rewrite brand tokens inside domains or email addresses', () => {
    expect(applySiteBrandingToText('https://status.threerouter.com support@threerouter.com', 'ThreeVideo'))
      .toBe('https://status.threerouter.com support@threerouter.com')
  })

  it('resolves relative logos and rejects data URLs for social previews', () => {
    expect(resolveSiteImageUrl('/logo.svg', 'https://threevideo.com'))
      .toBe('https://threevideo.com/logo.svg')
    expect(resolveSiteImageUrl('data:image/svg+xml;base64,abc', 'https://threevideo.com'))
      .toBe('')
  })

  it('applies branding recursively to locale messages', () => {
    const messages = { title: 'ThreeRouter Console', nested: ['Threerouter API'] }
    expect(applySiteBrandingToMessages(messages, 'Acme AI'))
      .toEqual({ title: 'Acme AI Console', nested: ['Acme AI API'] })
  })
})

describe('updateFavicon', () => {
  beforeEach(() => {
    document.head.innerHTML = '<link rel="icon" href="/logo.webp">'
  })

  it('replaces the default favicon with the configured logo', () => {
    updateFavicon('https://example.com/custom-logo.png')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.href).toBe('https://example.com/custom-logo.png')
  })

  it('recognizes SVG data URLs used by uploaded site logos', () => {
    updateFavicon('data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.type).toBe('image/svg+xml')
    expect(link?.getAttribute('href')).toBe('data:image/svg+xml;base64,PHN2Zz48L3N2Zz4=')
  })

  it('ignores unsafe logo URLs', () => {
    updateFavicon('javascript:alert(1)')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.getAttribute('href')).toBe('/logo.webp')
  })
})
