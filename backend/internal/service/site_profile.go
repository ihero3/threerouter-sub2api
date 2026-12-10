package service

import "encoding/json"

// SitePromoConfig holds the backend-configurable promotion banner content for
// one frontend site. It is rendered by PromoBanner from the active profile.
type SitePromoConfig struct {
	Badge string   `json:"badge"`
	Title string   `json:"title"`
	CTA   string   `json:"cta"`
	Items []string `json:"items"`
	// Enabled controls whether the promo/campaign banner is rendered site-wide.
	// Pointer so a missing key in legacy config means "show" (default true),
	// while an explicit false hides the banner everywhere.
	Enabled *bool `json:"enabled,omitempty"`
}

// PromoEnabled reports whether the promo banner should be rendered. Absent
// config (nil) defaults to true so existing deployments keep the banner until
// an admin explicitly turns it off.
func (c SitePromoConfig) PromoEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// SiteProfile groups the backend-configurable branding content of one frontend
// site (site_a / site_b). The homepage layout itself lives in dedicated Vue
// components; this struct only carries content admins need to edit.
// Logo is an optional override: when empty, the frontend falls back to the
// global "site_logo" uploaded in general settings.
type SiteProfile struct {
	Name       string          `json:"name"`
	Logo       string          `json:"logo"`
	Subtitle   string          `json:"subtitle"`
	FooterHTML string          `json:"footer_html"`
	Promo      SitePromoConfig `json:"promo"`
}

// legacyDefaultSiteLogo was written into every profile by older versions.
// It is treated as "not set" on read so it no longer shadows the logo uploaded
// under general settings.
const legacyDefaultSiteLogo = "/logo.webp"

// defaultSiteProfilesJSON seeds two sites: site_a keeps the existing English
// Three Router branding, site_b is a Chinese-branded site. Logos stay empty so
// both inherit the global site logo unless an admin sets an explicit override.
const defaultSiteProfilesJSON = `{
  "site_a": {
    "name": "Three Router",
    "logo": "",
    "subtitle": "AI API Gateway Platform",
    "footer_html": "",
    "promo": {
      "badge": "",
      "title": "",
      "cta": "",
      "items": [],
      "enabled": true
    }
  },
  "site_b": {
    "name": "三路由",
    "logo": "",
    "subtitle": "安全合规的 AI API 网关服务平台",
    "footer_html": "© 三路由 · 保留所有权利 · 安全合规的 AI API 服务",
    "promo": {
      "badge": "限时特惠",
      "title": "注册即送免费额度",
      "cta": "立即开始",
      "items": ["无隐藏费用", "即时开通 API", "7×24 小时支持"],
      "enabled": true
    }
  }
}`

// parseSiteProfiles decodes the JSON setting into a profiles map, falling back
// to built-in defaults when the value is empty or malformed. Built-in keys are
// always backfilled so the frontend never sees a partially configured site.
func parseSiteProfiles(raw string) map[string]SiteProfile {
	result := map[string]SiteProfile{}
	_ = json.Unmarshal([]byte(raw), &result)
	defaults := map[string]SiteProfile{}
	_ = json.Unmarshal([]byte(defaultSiteProfilesJSON), &defaults)
	for key, profile := range defaults {
		if _, ok := result[key]; !ok {
			result[key] = profile
		}
	}
	// 兼容历史数据：旧版本把 /logo.webp 写进了 profile.logo，导致通用设置
	// 上传的 Logo 永远不会生效。读取时清空该值，回退到全局 Logo。
	for key, profile := range result {
		if profile.Logo == legacyDefaultSiteLogo {
			profile.Logo = ""
			result[key] = profile
		}
	}
	if len(result) == 0 {
		return defaults
	}
	return result
}

// ParseSiteProfiles is the exported form used by the admin handler to turn the
// stored JSON string into the map shape returned by the settings API.
func ParseSiteProfiles(raw string) map[string]SiteProfile {
	return parseSiteProfiles(raw)
}

// DefaultSiteProfilesJSON is exposed for seeding/testing consumers.
const DefaultSiteProfilesJSON = defaultSiteProfilesJSON

// normalizeActiveSite returns a site key that actually exists in profiles.
func normalizeActiveSite(raw string, profiles map[string]SiteProfile) string {
	if raw != "" {
		if _, ok := profiles[raw]; ok {
			return raw
		}
	}
	if _, ok := profiles["site_a"]; ok {
		return "site_a"
	}
	for key := range profiles {
		return key
	}
	return "site_a"
}
