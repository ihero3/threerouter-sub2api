package service

import (
	"net/url"
	"strings"
)

// NonOfficialVendorVideoURLMessage 是上游返回的视频产物 URL 不属于模型真实厂商官方域名时，
// 落库（error_message）并回给客户端的英文文案。客户端可见错误文案一律纯英语。
const NonOfficialVendorVideoURLMessage = "upstream returned a video URL that is not from the official model provider"

// videoVendorURLRule 描述「模型家族 → 真实厂商官方产物域名」的收口规则。
// 行为口径（2026-12-26 用户拍板）：
//   - Seedance 系（含经 ZeroCut 等中转返回）的产物 URL 必须属于 volces.com（火山引擎官方 TOS/Ark 域名）；
//   - wan / happywan 系（含经 ZeroCut 后续提供）的产物 URL 必须属于阿里云官方域名；
//   - 中转站/聚合站域名（如 resource.zerocut.cn、*.volceapi.com）一律不算官方产物地址；
//   - 未登记规则的模型不校验，避免误伤其他厂商与未来新增模型。
type videoVendorURLRule struct {
	vendor       string
	modelNeedles []string
	hostSuffixes []string
}

var videoVendorURLRules = []videoVendorURLRule{
	{
		vendor:       "Seedance",
		modelNeedles: []string{"seedance"},
		hostSuffixes: []string{"volces.com"},
	},
	{
		vendor:       "Wan",
		modelNeedles: []string{"happywan", "wan"},
		hostSuffixes: []string{"aliyuncs.com", "aliyun.com"},
	},
}

func videoVendorURLRuleForModel(model string) (videoVendorURLRule, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return videoVendorURLRule{}, false
	}
	for _, rule := range videoVendorURLRules {
		for _, needle := range rule.modelNeedles {
			if strings.Contains(m, needle) {
				return rule, true
			}
		}
	}
	return videoVendorURLRule{}, false
}

// VideoVendorModelForURL 选出用于厂商 URL 校验的模型名：优先用户侧公开模型名，
// 缺失时退回上游模型名。
func VideoVendorModelForURL(publicModel, upstreamModel string) string {
	if strings.TrimSpace(publicModel) != "" {
		return publicModel
	}
	return upstreamModel
}

// VideoVendorForModel 返回模型命中的厂商名（未登记规则返回空串），仅用于日志与判据展示。
func VideoVendorForModel(model string) string {
	rule, ok := videoVendorURLRuleForModel(model)
	if !ok {
		return ""
	}
	return rule.vendor
}

// IsOfficialVendorVideoURL 判断视频产物 URL 是否来自模型真实厂商的官方域名。
// 未登记厂商规则的模型直接放行（返回 true）；已登记模型必须是 http(s) 且 host
// 精确等于或为官方域名的子域，防止 volces.com.evil.com 这类前缀伪造。
func IsOfficialVendorVideoURL(model, rawURL string) bool {
	rule, enforced := videoVendorURLRuleForModel(model)
	if !enforced {
		return true
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return false
	}
	for _, suffix := range rule.hostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// VideoURLHostForLog 只提取产物 URL 的 host 供日志定位，避免把带签名的完整 URL 写进日志。
func VideoURLHostForLog(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
