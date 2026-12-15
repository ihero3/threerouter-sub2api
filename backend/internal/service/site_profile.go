package service

import (
	"encoding/json"
	"strings"
)

// 余额记账币种。balance 数值本身就是该币种的元（site_b: 1 balance = ¥1），
// 展示层只换符号、不做换算；site_a 保持历史 USD 口径不变。
const (
	BalanceCurrencyUSD = "USD"
	BalanceCurrencyCNY = "CNY"
)

func normalizeBalanceCurrency(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case BalanceCurrencyCNY, "RMB":
		return BalanceCurrencyCNY
	default:
		return BalanceCurrencyUSD
	}
}

// defaultBalanceCurrencyForSite 给历史配置补默认值：site_b 是人民币站，
// 其余（含 site_a 与自定义站点）保持美元，确保 A 站行为零变化。
func defaultBalanceCurrencyForSite(site string) string {
	if site == "site_b" {
		return BalanceCurrencyCNY
	}
	return BalanceCurrencyUSD
}

// balanceCurrencyForActiveSite 从站点设置 map 中解析当前激活站点的余额币种。
// 供支付配置复用，避免各处重复解析 site_profiles。
func balanceCurrencyForActiveSite(vals map[string]string) string {
	profiles := parseSiteProfiles(vals[SettingKeySiteProfiles])
	active := normalizeActiveSite(vals[SettingKeyActiveSite], profiles)
	return normalizeBalanceCurrency(profiles[active].BalanceCurrency)
}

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
	Name       string `json:"name"`
	Logo       string `json:"logo"`
	Subtitle   string `json:"subtitle"`
	FooterHTML string `json:"footer_html"`
	// BalanceCurrency 是本站余额/充值的记账币种（USD / CNY）。空值由
	// parseSiteProfiles 按站点回填，历史配置无需迁移。
	BalanceCurrency string          `json:"balance_currency,omitempty"`
	Promo           SitePromoConfig `json:"promo"`
}

// legacyDefaultSiteLogo was written into every profile by older versions.
// It is treated as "not set" on read so it no longer shadows the logo uploaded
// under general settings.
const legacyDefaultSiteLogo = "/logo.webp"

// defaultSiteProfilesJSON seeds two sites: site_a keeps the existing English
// Three Router branding, site_b uses ThreeVideo branding. Logos stay empty so
// both inherit the global site logo unless an admin sets an explicit override.
const defaultSiteProfilesJSON = `{
  "site_a": {
    "name": "Three Router",
    "logo": "",
    "subtitle": "AI API Gateway Platform",
    "footer_html": "",
    "balance_currency": "USD",
    "promo": {
      "badge": "",
      "title": "",
      "cta": "",
      "items": [],
      "enabled": true
    }
  },
  "site_b": {
    "name": "ThreeVideo",
    "logo": "",
    "subtitle": "安全合规的 AI API 网关服务平台",
    "footer_html": "© ThreeVideo · 保留所有权利 · 安全合规的 AI API 服务",
    "balance_currency": "CNY",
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
	// 同理，历史 site_profiles 没有 balance_currency，按站点补默认值，
	// 这样 B 站无需迁移即可拿到 CNY，A 站保持 USD。
	for key, profile := range result {
		changed := false
		if profile.Logo == legacyDefaultSiteLogo {
			profile.Logo = ""
			changed = true
		}
		normalized := normalizeBalanceCurrency(profile.BalanceCurrency)
		if strings.TrimSpace(profile.BalanceCurrency) == "" {
			normalized = defaultBalanceCurrencyForSite(key)
		}
		if profile.BalanceCurrency != normalized {
			profile.BalanceCurrency = normalized
			changed = true
		}
		if changed {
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
