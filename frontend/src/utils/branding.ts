import { sanitizeUrl } from '@/utils/url'

const LEGACY_BRAND_PATTERN = /(^|[^A-Za-z0-9_.@-])(Threerouter|ThreeRouter|Three Router|三路由)(?=$|[^A-Za-z0-9_.@-])/gi

export function resolveSiteOrigin(apiBaseUrl?: string, fallback?: string): string {
  if (apiBaseUrl) {
    try {
      return new URL(apiBaseUrl).origin
    } catch {
      // Fall through to the current deployment origin.
    }
  }
  if (fallback) return fallback.replace(/\/+$/, '')
  if (typeof window !== 'undefined') return window.location.origin
  return ''
}

export function resolveSiteImageUrl(logoUrl: string, fallbackOrigin: string): string {
  if (!logoUrl) return `${fallbackOrigin}/logo.webp`
  if (logoUrl.startsWith('data:')) return ''
  try {
    return new URL(logoUrl, `${fallbackOrigin}/`).toString()
  } catch {
    return `${fallbackOrigin}/logo.webp`
  }
}

export function applySiteBrandingToText(value: string, siteName: string): string {
  const normalizedName = siteName.trim() || 'Sub2API'
  return value.replace(LEGACY_BRAND_PATTERN, (_match, prefix: string) => `${prefix}${normalizedName}`)
}

export function applySiteBrandingToMessages<T>(value: T, siteName: string): T {
  if (typeof value === 'string') {
    return applySiteBrandingToText(value, siteName) as T
  }
  if (Array.isArray(value)) {
    return value.map((item) => applySiteBrandingToMessages(item, siteName)) as T
  }
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value as Record<string, unknown>).map(([key, item]) => [
        key,
        applySiteBrandingToMessages(item, siteName),
      ])
    ) as T
  }
  return value
}

export function updateFavicon(logoUrl: string): void {
  const sanitizedLogoUrl = sanitizeUrl(logoUrl, {
    allowRelative: true,
    allowDataUrl: true,
  })
  if (!sanitizedLogoUrl) {
    return
  }

  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }

  const isSvg = sanitizedLogoUrl.endsWith('.svg') || sanitizedLogoUrl.startsWith('data:image/svg+xml')
  link.type = isSvg ? 'image/svg+xml' : 'image/x-icon'
  link.href = sanitizedLogoUrl
}
