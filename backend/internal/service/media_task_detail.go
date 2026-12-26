package service

// media_task_detail.go — 用量页「查看」弹窗（提示词与生成物）的数据抽取。
//
// 一条 usage_logs 行通过 request_id 反查媒体任务（见 MediaTaskLocalIDFromRequestID）：
//   media_tasks(media-image:<local_id> / video-task:<local_id>) 或 video_tasks(video-task:<local_id>)。
// 任务表里的 request_body 保存了用户原始请求的快照；这里只做「读出 + 脱敏 + 摘要」，
// 不改变任何上游/计费行为。
//
// 安全口径：
//   - 用户端点绝不下发 上游模型 / 账号 / 错误详情；只给用户自己的提交内容。
//   - data: / base64 内联素材统一替换为占位符，避免弹窗塞进几 MB 的 base64。
//   - 提示词里出现疑似密钥的片段按 request_preview 同一套规则打码。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

// mediaTaskRequestIDPrefixes 是 usage_logs.request_id 里媒体任务计费幂等键的前缀，
// 与 media_image_billing.go / video_task_billing.go / media_audio_billing.go 的常量保持一致。
var mediaTaskRequestIDPrefixes = []string{
	mediaImageBillingRequestIDPrefix, // "media-image:"
	videoTaskBillingRequestIDPrefix,  // "video-task:"
	mediaAudioBillingRequestIDPrefix, // "media-audio:"
}

// isMediaTaskNotFoundErr 判断仓储 GetByLocalID 返回的是不是「任务不存在」。
// 仓储层用 ent 的 Only()，不存在时返回 ent.NotFoundError（fmt 包裹后仍是同一类型）；
// 测试桩可能直接返回不同的错误文案，这里一并识别，便于降级成「无详情」而不是 500。
func isMediaTaskNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	if dbent.IsNotFound(err) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found") || strings.Contains(msg, "no rows")
}

// MediaTaskLocalIDFromRequestID 从 usage_logs.request_id 反解媒体任务 local_id。
// 非媒体任务请求（普通 token 计费行）返回 ("", false)。
func MediaTaskLocalIDFromRequestID(requestID string) (string, bool) {
	trimmed := strings.TrimSpace(requestID)
	for _, prefix := range mediaTaskRequestIDPrefixes {
		if strings.HasPrefix(trimmed, prefix) {
			localID := strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
			if localID == "" {
				return "", false
			}
			return localID, true
		}
	}
	return "", false
}

// MediaTaskURLs 返回任务的全部产物 URL（多图时取 media_urls，否则回落 media_url），按原序去重。
func MediaTaskURLs(mediaURL string, mediaURLs []string) []string {
	out := make([]string, 0, len(mediaURLs)+1)
	seen := make(map[string]struct{}, len(mediaURLs)+1)
	appendOne := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	for _, u := range mediaURLs {
		appendOne(u)
	}
	appendOne(mediaURL)
	return out
}

// MediaTaskPrompt 从 request_body 快照里取出用户提示词。
// 优先级与 parseMediaCreateRequest 一致：顶层 prompt → input.prompt → （仅音频）input.text/text_prompt → text。
// 提示词按 request_preview 同一套规则脱敏（Bearer / 疑似 api key / 邮箱），避免弹窗回显凭据。
func MediaTaskPrompt(kind MediaKind, body map[string]any) string {
	prompt := rawMediaTaskPrompt(kind, body)
	if prompt == "" {
		return ""
	}
	return sanitizeRequestPreview(prompt)
}

func rawMediaTaskPrompt(kind MediaKind, body map[string]any) string {
	if len(body) == 0 {
		return ""
	}
	if v, ok := body["prompt"].(string); ok && strings.TrimSpace(v) != "" {
		return v
	}
	if input, ok := body["input"].(map[string]any); ok {
		if v, ok := input["prompt"].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
		if kind == MediaKindAudio {
			for _, key := range []string{"text", "text_prompt"} {
				if v, ok := input[key].(string); ok && strings.TrimSpace(v) != "" {
					return v
				}
			}
		}
	}
	if kind == MediaKindAudio {
		for _, key := range []string{"input", "text"} {
			if v, ok := body[key].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
	}
	return ""
}

// MediaTaskKeyValue 是生成参数的一条键值（按 JSON 原始字段顺序保留）。
type MediaTaskKeyValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// inlineMediaPlaceholder 是内联 base64 / data URL 素材在弹窗里的占位文案。
const inlineMediaPlaceholder = "<inline media omitted>"

// mediaTaskPromptKeys 是已单独展示（提示词/原始请求已含）的字段，其余参数里不再重复。
var mediaTaskPromptKeys = map[string]struct{}{
	"prompt": {}, "input": {}, "text": {}, "text_prompt": {},
}

// mediaTaskHiddenKeys 是永不回显给用户的字段：幂等标识、凭据、以及由客户端 SDK
// 附带的「生成设置」自由文本（它只是 prompt 的副本，不是参数）。
var mediaTaskHiddenKeys = map[string]struct{}{
	"model":               {},
	"request_id":          {},
	"idempotency_key":     {},
	"idempotency-key":     {},
	"api_key":             {},
	"authorization":       {},
	"generation_settings": {},
	"generationSettings":  {},
}

const mediaTaskRawSnapshotKey = "__raw_order"

// MediaTaskRawOrder 取任务记录上与 request_body 一起保存的原始键顺序（若有）。
func MediaTaskRawOrder(body map[string]any) []string {
	if len(body) == 0 {
		return nil
	}
	raw, ok := body[mediaTaskRawSnapshotKey]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// mergeMediaTaskOrder 合并调用方给的顺序与快照里的顺序（前者优先）。
func mergeMediaTaskOrder(order []string, body map[string]any) []string {
	if len(order) > 0 {
		return order
	}
	return MediaTaskRawOrder(body)
}

// FormatMediaTaskParams 把 request_body 快照折叠成有序的「其它参数」列表：
//   - 去掉提示词字段（单独展示）；
//   - data:/base64 内联素材折叠成占位符（只保留前缀，如 "data:image/png;base64 · 12KB"）；
//   - 嵌套对象/数组用 JSON 单行压缩展示。
//
// rawOrder 为原始 JSON 的顶层键顺序（可空，空则按字典序）。
func FormatMediaTaskParams(body map[string]any, rawOrder []string) []MediaTaskKeyValue {
	if len(body) == 0 {
		return []MediaTaskKeyValue{}
	}
	keys := orderedMediaTaskKeys(body, rawOrder)
	out := make([]MediaTaskKeyValue, 0, len(keys))
	for _, k := range keys {
		if _, skip := mediaTaskPromptKeys[k]; skip {
			continue
		}
		if _, skip := mediaTaskHiddenKeys[k]; skip {
			continue
		}
		v, ok := body[k]
		if !ok {
			continue
		}
		out = append(out, MediaTaskKeyValue{Key: k, Value: FormatMediaTaskParamValue(k, v)})
	}
	return out
}

// orderedMediaTaskKeys 优先按原始 JSON 的键顺序，缺失的键按字典序补齐，保证输出稳定。
func orderedMediaTaskKeys(body map[string]any, rawOrder []string) []string {
	seen := make(map[string]struct{}, len(body))
	out := make([]string, 0, len(body))
	for _, k := range rawOrder {
		if _, ok := body[k]; !ok {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	rest := make([]string, 0, len(body)-len(out))
	for k := range body {
		if _, ok := seen[k]; ok {
			continue
		}
		rest = append(rest, k)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// FormatMediaTaskParamValue 把一个参数值格式化为单行展示文本。
func FormatMediaTaskParamValue(key string, value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return formatMediaTaskStringValue(key, v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}

// formatMediaTaskStringValue 对字符串参数做两件事：
//  1. 内联素材（data URL / 裸 base64）折叠成「类型 · 大小」占位，不把整段数据塞进弹窗；
//  2. 超长的一行文本（如参考图 URL 列表）原样保留，由前端换行展示。
func formatMediaTaskStringValue(key, v string) string {
	lower := strings.ToLower(strings.TrimSpace(v))
	if strings.HasPrefix(lower, "data:") && strings.Contains(lower, ";base64,") {
		head := v
		if idx := strings.Index(head, ","); idx >= 0 {
			head = head[:idx]
		}
		return fmt.Sprintf("%s · %s", strings.TrimSpace(head), humanMediaBytes(len(v)))
	}
	if isBareBase64Payload(v) {
		return fmt.Sprintf("base64 · %s", humanMediaBytes(len(v)))
	}
	// 参考素材 URL 很长时保留完整值（前端换行 + 可复制），不做截断。
	_ = key
	return sanitizeRequestPreview(v)
}

// isBareBase64Payload 粗判一个字符串是不是整段 base64 素材（而非普通文本/URL）。
// 长度门槛足够高（1KB），普通提示词/URL 不会被误判。
func isBareBase64Payload(s string) bool {
	if len(s) < 1024 {
		return false
	}
	if strings.ContainsAny(s, " :/") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isB64 := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' || c == '\n' || c == '\r'
		if !isB64 {
			return false
		}
	}
	return true
}

func humanMediaBytes(n int) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1fMB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.1fKB", float64(n)/1024)
	default:
		return fmt.Sprintf("%dB", n)
	}
}

// MediaTaskDetail 是用量记录「查看」弹窗的展示数据（用户端 / 管理端共用基础结构）。
// 故意不包含 UserID / AccountID / UpstreamModel / 错误详情：用户端永远拿不到排障字段；
// 管理端需要时由 admin handler 另行拼装（见 usage_media_task_detail.go）。
type MediaTaskDetail struct {
	ID          int64               `json:"id"`
	LocalID     string              `json:"local_id"`
	MediaKind   string              `json:"media_kind"`
	PublicModel string              `json:"public_model"`
	Status      string              `json:"status"`
	Resolution  string              `json:"resolution"`
	DurationSec int                 `json:"duration_sec"`
	URLs        []string            `json:"urls"`
	Prompt      string              `json:"prompt"`
	Params      []MediaTaskKeyValue `json:"params"`
	CreatedAt   string              `json:"created_at"`
}

// MediaTaskDetailFromRecord 把任务记录折叠成弹窗展示结构。
func MediaTaskDetailFromRecord(rec *MediaTaskRecord, rawOrder []string) *MediaTaskDetail {
	if rec == nil {
		return nil
	}
	params := FormatMediaTaskParams(rec.RequestBody, mergeMediaTaskOrder(rawOrder, rec.RequestBody))
	return &MediaTaskDetail{
		ID:          rec.ID,
		LocalID:     rec.LocalID,
		MediaKind:   string(rec.MediaKind),
		PublicModel: rec.PublicModel,
		Status:      rec.Status,
		Resolution:  rec.Resolution,
		DurationSec: rec.DurationSec,
		URLs:        MediaTaskURLs(rec.MediaURL, rec.MediaURLs),
		Prompt:      MediaTaskPrompt(rec.MediaKind, rec.RequestBody),
		Params:      params,
		CreatedAt:   rec.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// MediaTaskDetailFromVideoTaskRecord 把旧视频任务（video_tasks 表）折叠成同一弹窗结构。
// 旧链路 /v1/video-tasks 的计费幂等键同样是 video-task:<local_id>，两条表共用 local_id
// 命名空间但不会重复（各自生成），查询时 media_tasks 优先、video_tasks 兜底。
func MediaTaskDetailFromVideoTaskRecord(rec *VideoTaskRecord, rawOrder []string) *MediaTaskDetail {
	if rec == nil {
		return nil
	}
	return &MediaTaskDetail{
		ID:          rec.ID,
		LocalID:     rec.LocalID,
		MediaKind:   string(MediaKindVideo),
		PublicModel: rec.PublicModel,
		Status:      rec.Status,
		Resolution:  rec.Resolution,
		DurationSec: rec.DurationSec,
		URLs:        MediaTaskURLs(rec.VideoURL, nil),
		Prompt:      MediaTaskPrompt(MediaKindVideo, rec.RequestBody),
		Params:      FormatMediaTaskParams(rec.RequestBody, mergeMediaTaskOrder(rawOrder, rec.RequestBody)),
		CreatedAt:   rec.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// MediaTaskRequestBodyOrder 从原始请求 JSON 里读取顶层键顺序（map 解码会丢序，
// 这里用 json.Decoder 的 token 流按出现顺序收集，嵌套对象的键不会混进来）。
//
// json.Decoder.Token() 会把整个数组/对象折叠成一个 Delim（'{'/'[' 然后直接接配对的 '}' / ']'，
// 不逐个返回内部 token），因此这里按「容器栈」跟踪：
//   - 栈顶是对象且 depth==1 的字符串 → 顶层键，记入顺序；
//   - 栈顶是数组 → 数组内元素（字符串/标量/嵌套容器）一律忽略，直到该数组闭合；
//   - 任何容器闭合后，栈顶回到父容器：对象期待下一个键、数组继续忽略元素。
func MediaTaskRequestBodyOrder(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil
	}
	order := make([]string, 0, 16)
	// stack 记录容器层级：true=对象，false=数组。
	stack := []bool{true}
	// expectKey 只在栈顶是对象时有意义：下一个字符串是键。
	expectKey := true
	for {
		tok, err := dec.Token()
		if err != nil {
			return order
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				stack = append(stack, true)
				expectKey = true
			case '[':
				stack = append(stack, false)
			case '}', ']':
				stack = stack[:len(stack)-1]
				if len(stack) == 0 {
					return order
				}
				// 容器作为值消费完毕：回到父容器的下一个位置。
				expectKey = true
			}
		case string:
			if !stack[len(stack)-1] {
				continue
			}
			if len(stack) == 1 && expectKey {
				order = append(order, t)
			}
			expectKey = !expectKey
		default:
			// 标量值（数字/布尔/null）占掉对象里的一个值位；数组内忽略。
			if stack[len(stack)-1] {
				expectKey = !expectKey
			}
		}
	}
}
