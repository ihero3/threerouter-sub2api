package service

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// media_client_error.go — 媒体链路面向调用方的错误原因整理。
//
// 口径（2026-12-26 用户拍板）：失败任务必须把上游给出的真实原因返回给调用方
// （例如时长/分辨率越界、参考图必须是公网 URL），否则用户只看到
// "Upstream request failed"，既不知道错在哪、也拿不到如何修正的线索。
//
// 只有在没有任何可读上游原因时才退回按 HTTP 状态码映射的平台统一英文话术
// （MediaUpstreamClientMessage）。返回前仍做最小安全处理：
//   - 递归拆开上游 JSON 包装（error / message / details / 嵌套 JSON 字符串），
//     只留下真正的原因句，避免整段原始 JSON 透给终端用户；
//   - 去掉密钥形态片段、内联 base64 媒体与 HTML 错误页；
//   - 折叠空白并按字符数截断，防止超大响应撑爆响应体。
//
// 上游文本多为英文；提取不到时回退的平台话术一律英文。

const maxMediaClientErrorRunes = 400

var (
	mediaSecretKeyPattern       = regexp.MustCompile(`sk-[A-Za-z0-9_-]{8,}`)
	mediaBearerPattern          = regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._~+/=-]+`)
	mediaInlineMediaPattern     = regexp.MustCompile(`data:(?:image|video|audio)/[A-Za-z0-9.+-]+;base64,[A-Za-z0-9+/=]+`)
	mediaCredentialAssignRegexp = regexp.MustCompile(`(?i)\b(api[_-]?key|secret|token)\b\s*[:=]\s*["']?[^\s,"']+`)
)

// MediaUpstreamRequestError 是上游明确拒绝/失败一次创建请求（且账号切换已耗尽）
// 时的错误。携带上游可读原因，供 handler 把真实原因展示给调用方；没有该类型的
// 普通错误仍走原有通用映射。
type MediaUpstreamRequestError struct {
	StatusCode int
	Message    string
}

func (e *MediaUpstreamRequestError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("media upstream request failed (status %d): %s", e.StatusCode, e.Message)
}

// MediaTaskClientErrorMessage 把任务失败落库的 ErrorMessage 转成调用方可见文案。
//
// 有可读的上游原因就返回整理后的原因；没有（空串、纯 HTML、无法解析的垃圾）
// 才退回平台统一话术（"Upstream request failed"）。
func MediaTaskClientErrorMessage(stored string) string {
	if msg := mediaReadableUpstreamError(stored); msg != "" {
		return msg
	}
	return mediaUpstreamClientErrorMessage(0)
}

// mediaReadableUpstreamError 提取并清理上游错误原文；没有可读原因返回空串。
func mediaReadableUpstreamError(raw string) string {
	return mediaSanitizeClientErrorText(mediaExtractErrorMessage(raw, 0))
}

// mediaExtractErrorMessage 从上游错误原文里递归提取原因句。
// 输入可能是纯 JSON、带前缀包装的 JSON（"Creation generation failed: {...}"）、
// 或 JSON 字符串里再套一层转义 JSON（details/error 字段）。
func mediaExtractErrorMessage(text string, depth int) string {
	if depth > 24 {
		return ""
	}
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	if s[0] == '{' || s[0] == '[' {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err == nil {
			return mediaMessageFromJSONValue(v, depth+1)
		}
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal([]byte(s), &str); err == nil {
			if msg := mediaExtractErrorMessage(str, depth+1); msg != "" {
				return msg
			}
		}
	}
	lower := strings.ToLower(s)
	// 已知包装前缀：剥掉后继续解析（上游中转网关常把内层 JSON 拼在这些句子后面）。
	for _, prefix := range []string{
		"creation generation failed:",
		"long-polling wait failed: error: task create error!",
		"task create error!",
		"upstream request failed:",
		"upstream error:",
	} {
		if strings.HasPrefix(lower, prefix) {
			rest := strings.TrimSpace(s[len(prefix):])
			if msg := mediaExtractErrorMessage(rest, depth+1); msg != "" {
				return msg
			}
		}
	}
	if strings.HasPrefix(lower, "recovered upstream error") {
		if idx := strings.Index(s, ":"); idx >= 0 {
			if msg := mediaExtractErrorMessage(strings.TrimSpace(s[idx+1:]), depth+1); msg != "" {
				return msg
			}
		}
	}
	// 任意位置内嵌 JSON（如 "long-polling wait failed: Error: Task create error! {...}"）。
	if idx := strings.Index(s, "{"); idx >= 0 {
		if msg := mediaExtractErrorMessage(s[idx:], depth+1); msg != "" {
			return msg
		}
	}
	return s
}

// mediaMessageFromJSONValue 按优先级从 JSON 值中取原因字段。
// error 优先于 message，兼容 OpenAI / MiniMax / 阿里 / 火山等不同错误体形态。
func mediaMessageFromJSONValue(v any, depth int) string {
	if depth > 24 {
		return ""
	}
	switch x := v.(type) {
	case string:
		return mediaExtractErrorMessage(x, depth+1)
	case []any:
		for _, item := range x {
			if msg := mediaMessageFromJSONValue(item, depth+1); msg != "" {
				return msg
			}
		}
	case map[string]any:
		for _, key := range []string{
			"error", "message", "error_message", "errmsg", "msg",
			"status_msg", "detail", "details", "reason",
		} {
			raw, ok := x[key]
			if !ok {
				continue
			}
			switch raw.(type) {
			case string, map[string]any, []any:
				if msg := mediaMessageFromJSONValue(raw, depth+1); msg != "" {
					return msg
				}
			}
		}
	}
	return ""
}

// mediaSanitizeClientErrorText 对最终展示给调用方的原因做最小安全清理。
func mediaSanitizeClientErrorText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	// HTML 错误页对用户没有可操作信息，视为"无上游错误信息"回退统一话术。
	if strings.Contains(lower, "<html") || strings.Contains(lower, "<!doctype") || strings.Contains(lower, "<body") {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		if unicode.IsSpace(r) {
			if prevSpace {
				continue
			}
			prevSpace = true
			b.WriteByte(' ')
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	s = strings.TrimSpace(b.String())
	if s == "" {
		return ""
	}
	s = mediaInlineMediaPattern.ReplaceAllString(s, "[inline media omitted]")
	s = mediaBearerPattern.ReplaceAllString(s, "Bearer ***")
	s = mediaSecretKeyPattern.ReplaceAllString(s, "sk-***")
	s = mediaCredentialAssignRegexp.ReplaceAllString(s, "$1=***")
	if utf8.RuneCountInString(s) > maxMediaClientErrorRunes {
		runes := []rune(s)
		s = strings.TrimSpace(string(runes[:maxMediaClientErrorRunes])) + "..."
	}
	return s
}
