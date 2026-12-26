package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// media_temp_url.go — 内联（data:）参考素材的临时公网 URL 中转。
//
// 背景（2026-12-26 用户拍板）：客户端把本地参考图/参考视频以 data:...;base64
// 形式提交，火山 Seedance 等上游只接受公网可访问的 http(s) URL，会直接拒：
// "base64 image is not supported for video submission; please provide a public
// image URL"。对象存储（image_storage）现网未配置，也不能要求用户自己找图床。
//
// 方案：在本地服务器 {dataDir}/uploads/media-temp/ 下落地临时文件，通过公开
// 只读路由 /api/v1/public/uploads/media-temp/<name> 提供下载；上游提交前由
// service 把请求里的 data URI 自动替换成本机生成的公网 URL，用户无感知。
// 文件 24 小时后由后台清理任务自动删除（每次重用时刷新 mtime，从最后一次使用
// 起算）。用户提交 http(s) URL 时原样透传，不做任何处理。
//
// 安全：文件名由内容 sha256 生成（不可枚举），只接受图片/视频/音频白名单
// 类型（拒绝 svg/html 等可执行同源内容）；单文件有体积上限。

const (
	// MediaTempURLPathPrefix 是临时素材文件的公开访问路径前缀（与 handler 路由一致）。
	MediaTempURLPathPrefix = "/api/v1/public/uploads/media-temp/"

	// mediaTempURLTTL 临时文件保留时长：自最后一次写入/引用起 24 小时。
	mediaTempURLTTL = 24 * time.Hour

	// mediaTempURLCleanupInterval 后台清理扫描间隔。
	mediaTempURLCleanupInterval = 10 * time.Minute

	// mediaTempURLMaxBytes 单个内联素材允许落盘的最大原始字节数。
	mediaTempURLMaxBytes = 128 << 20
)

// mediaTempURLContentTypes 白名单：data URI 声明的 MIME → 落盘扩展名。
// 刻意不接受 image/svg+xml 等可携带脚本的类型，避免同源 XSS。
var mediaTempURLContentTypes = map[string]string{
	"image/jpeg":      ".jpg",
	"image/jpg":       ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"image/gif":       ".gif",
	"video/mp4":       ".mp4",
	"video/webm":      ".webm",
	"video/quicktime": ".mov",
	"video/x-m4v":     ".m4v",
	"video/mpeg":      ".mpeg",
	"audio/mpeg":      ".mp3",
	"audio/mp3":       ".mp3",
	"audio/wav":       ".wav",
	"audio/x-wav":     ".wav",
	"audio/ogg":       ".ogg",
	"audio/mp4":       ".m4a",
	"audio/x-m4a":     ".m4a",
	"audio/m4a":       ".m4a",
	"audio/flac":      ".flac",
	"audio/aac":       ".aac",
}

// MediaTempURLStore 负责把 data: URI 落盘并生成 24 小时有效的公网 URL。
type MediaTempURLStore struct {
	dir     string
	baseURL string // 站点对外基址（来自后台/配置），为空时退回请求 origin
	ttl     time.Duration
	maxSize int64
	now     func() time.Time

	startOnce sync.Once
}

// NewMediaTempURLStore 创建临时素材存储。baseURLs 依次取第一个非空值作为对外基址
// （兼容误配成 https://host/v1 的 API 基址，自动剥掉 /v1）。
func NewMediaTempURLStore(dataDir string, baseURLs ...string) *MediaTempURLStore {
	base := ""
	for _, candidate := range baseURLs {
		c := strings.TrimSpace(candidate)
		if c != "" {
			base = c
			break
		}
	}
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(strings.ToLower(base), "/v1") {
		base = strings.TrimSuffix(base[:len(base)-len("/v1")], "/")
	}
	return &MediaTempURLStore{
		dir:     filepath.Join(dataDir, "uploads", "media-temp"),
		baseURL: base,
		ttl:     mediaTempURLTTL,
		maxSize: mediaTempURLMaxBytes,
		now:     time.Now,
	}
}

var activeMediaTempURLStore atomic.Pointer[MediaTempURLStore]

// ConfigureMediaTempURLStore 注册进程级临时素材存储（wire_gen 启动时调用）。
func ConfigureMediaTempURLStore(store *MediaTempURLStore) {
	if store == nil {
		activeMediaTempURLStore.Store(nil)
		return
	}
	activeMediaTempURLStore.Store(store)
}

// CurrentMediaTempURLStore 返回当前进程注册的临时素材存储，未注册时为 nil。
func CurrentMediaTempURLStore() *MediaTempURLStore {
	return activeMediaTempURLStore.Load()
}

// Start 启动后台清理任务：立即清一次，之后每 10 分钟删除超过 24 小时的文件。
func (s *MediaTempURLStore) Start() {
	if s == nil {
		return
	}
	s.startOnce.Do(func() {
		go func() {
			_, _ = s.CleanupExpired(s.now())
			ticker := time.NewTicker(mediaTempURLCleanupInterval)
			defer ticker.Stop()
			for range ticker.C {
				_, _ = s.CleanupExpired(s.now())
			}
		}()
	})
}

// CleanupExpired 删除超过 TTL 未被引用的临时文件，返回删除数量。
func (s *MediaTempURLStore) CleanupExpired(now time.Time) (int, error) {
	if s == nil || strings.TrimSpace(s.dir) == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	cutoff := now.Add(-s.ttl)
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(s.dir, entry.Name())) == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// Materialize 把 data: URI 落盘并返回公网 URL；非 data URI 原样返回（materialized=false）。
// fallbackBase 仅在存储未配置对外基址时使用（请求 origin）。
func (s *MediaTempURLStore) Materialize(rawURL, fallbackBase string) (string, bool, error) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return trimmed, false, nil
	}
	if s == nil {
		return "", false, &MediaInvalidRequestError{
			Reason: "inline base64 media is not supported: temporary media storage is not configured",
		}
	}
	base := strings.TrimRight(strings.TrimSpace(s.baseURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(fallbackBase), "/")
	}
	if base == "" {
		return "", false, &MediaInvalidRequestError{
			Reason: "inline base64 media requires a public server URL; send a publicly reachable http(s) URL instead",
		}
	}

	data, ext, err := decodeInlineMediaDataURI(trimmed, s.maxSize)
	if err != nil {
		return "", false, err
	}

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return "", false, fmt.Errorf("media temp url: create dir: %w", err)
	}
	name := mediaTempFileName(data, ext)
	dst := filepath.Join(s.dir, name)
	now := s.now()

	if info, statErr := os.Stat(dst); statErr == nil && !info.IsDir() {
		// 同内容已存在：刷新 mtime，把 24h 保留期从本次使用起重新计算。
		if err := os.Chtimes(dst, now, now); err != nil {
			return "", false, fmt.Errorf("media temp url: refresh mtime: %w", err)
		}
		return base + MediaTempURLPathPrefix + name, true, nil
	}

	// 先写临时文件再 rename，避免并发上游拉取读到半截内容。
	tmp, err := os.CreateTemp(s.dir, "tmp-*")
	if err != nil {
		return "", false, fmt.Errorf("media temp url: create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", false, fmt.Errorf("media temp url: write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", false, fmt.Errorf("media temp url: close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		// 并发同内容写入时 rename 可能被抢占；目标已存在视为成功。
		if _, statErr := os.Stat(dst); statErr == nil {
			_ = os.Chtimes(dst, now, now)
			return base + MediaTempURLPathPrefix + name, true, nil
		}
		return "", false, fmt.Errorf("media temp url: rename temp file: %w", err)
	}
	return base + MediaTempURLPathPrefix + name, true, nil
}

// ResolveFile 校验并返回临时素材的磁盘路径（公开只读路由用）。
// 只接受 "hex + 白名单扩展名" 的纯文件名，拒绝任何路径成分。
func (s *MediaTempURLStore) ResolveFile(name string) (string, bool) {
	if s == nil || name == "" || strings.ContainsAny(name, "/\\\x00") || strings.Contains(name, "..") {
		return "", false
	}
	ext := strings.ToLower(filepath.Ext(name))
	allowed := false
	for _, want := range mediaTempURLContentTypes {
		if ext == want {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", false
	}
	base := strings.TrimSuffix(name, ext)
	if len(base) < 16 {
		return "", false
	}
	for _, r := range base {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", false
		}
	}
	full := filepath.Join(s.dir, name)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return "", false
	}
	if s.ttl > 0 && s.now().Sub(info.ModTime()) > s.ttl {
		return "", false
	}
	return full, true
}

// Dir 返回临时素材目录（清理任务/测试用）。
func (s *MediaTempURLStore) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// mediaTempFileName 由内容哈希生成稳定文件名，同一参考素材重复提交复用同一 URL。
func mediaTempFileName(data []byte, ext string) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16]) + ext
}

// decodeInlineMediaDataURI 解析 data:[<mime>][;base64],<payload>。
func decodeInlineMediaDataURI(raw string, maxBytes int64) ([]byte, string, error) {
	body := raw[len("data:"):]
	comma := strings.IndexByte(body, ',')
	if comma < 0 {
		return nil, "", &MediaInvalidRequestError{Reason: "invalid data URI: missing comma separator"}
	}
	meta, payload := body[:comma], body[comma+1:]
	parts := strings.Split(meta, ";")
	mediaType := strings.ToLower(strings.TrimSpace(parts[0]))
	if mediaType == "" {
		return nil, "", &MediaInvalidRequestError{
			Reason: "invalid data URI: media type is required (e.g. data:image/jpeg;base64,...)",
		}
	}
	ext, ok := mediaTempURLContentTypes[mediaType]
	if !ok {
		return nil, "", &MediaInvalidRequestError{
			Reason: fmt.Sprintf("unsupported inline media type %q: only jpeg/png/webp/gif images, mp4/webm/mov videos and mp3/wav/ogg/m4a/flac audio are supported", mediaType),
		}
	}
	isBase64 := false
	for _, part := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			isBase64 = true
			break
		}
	}
	if !isBase64 {
		return nil, "", &MediaInvalidRequestError{Reason: "invalid data URI: payload must be base64 encoded"}
	}
	cleanPayload := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\r', '\t':
			return -1
		}
		return r
	}, payload)
	data, err := base64.StdEncoding.DecodeString(cleanPayload)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(cleanPayload, "="))
		if err != nil {
			return nil, "", &MediaInvalidRequestError{Reason: "invalid data URI: base64 payload could not be decoded"}
		}
	}
	if len(data) == 0 {
		return nil, "", &MediaInvalidRequestError{Reason: "invalid data URI: empty payload"}
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, "", &MediaInvalidRequestError{
			Reason: fmt.Sprintf("inline media is too large (%d MB); maximum is %d MB, please use a smaller file or a public URL", len(data)>>20, maxBytes>>20),
		}
	}
	return data, ext, nil
}

// materializeCache 同一次请求内相同 data URI 只解析/落盘一次。
type materializeCache struct {
	store        *MediaTempURLStore
	fallbackBase string
	resolved     map[string]string
}

func newMaterializeCache(fallbackBase string) *materializeCache {
	return &materializeCache{store: CurrentMediaTempURLStore(), fallbackBase: fallbackBase}
}

func (m *materializeCache) resolve(raw string) (string, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return trimmed, false, nil
	}
	if cached, ok := m.resolved[trimmed]; ok {
		return cached, cached != trimmed, nil
	}
	url, changed, err := m.store.Materialize(trimmed, m.fallbackBase)
	if err != nil {
		return "", false, err
	}
	if m.resolved == nil {
		m.resolved = make(map[string]string)
	}
	m.resolved[trimmed] = url
	return url, changed, nil
}

func (m *materializeCache) replacePtr(slot *string, replacements map[string]string) (bool, error) {
	if slot == nil {
		return false, nil
	}
	original := *slot
	url, changed, err := m.resolve(original)
	if err != nil {
		return false, err
	}
	if !changed {
		return false, nil
	}
	*slot = url
	if replacements != nil {
		replacements[original] = url
	}
	return true, nil
}

// MediaAdapterNeedsPublicMediaURL 报告该媒体适配器是否只接受公网 http(s) 素材 URL。
//
// 只有 Ark/Seedance 协议适配器（火山 Seedance 与 ZeroCut 等 seedance 形式中转，
// 统一注册为 SeedanceVideoAdapter）需要把内联 data: base64 参考图/参考视频/参考音频
// 换成公网 URL；MiniMax、万相（happywan、wan）、千问（qwen）原生支持 data URI，
// 保持原样提交，不做转换。
func MediaAdapterNeedsPublicMediaURL(adapter MediaAdapter) bool {
	// MediaAdapter 与 VideoAdapter 的 Create 签名不同（MediaCreateRequest vs
	// VideoCreateRequest），不可能同时实现，这里只可能是桥接包装或独立图片/音频适配器。
	if a, ok := adapter.(*VideoAsMediaAdapter); ok && a != nil {
		return VideoAdapterNeedsPublicMediaURL(a.video)
	}
	// Ark 图片模型（seedream / seedance-image）适配器：原生支持 data URI，不在此列。
	return false
}

// VideoAdapterNeedsPublicMediaURL 同 MediaAdapterNeedsPublicMediaURL，服务旧视频链路。
func VideoAdapterNeedsPublicMediaURL(adapter VideoAdapter) bool {
	switch adapter.(type) {
	case *SeedanceVideoAdapter:
		return true
	}
	return false
}

// MaterializeMediaCreateRefs 把媒体创建请求里的内联参考素材（图/视频/音频）替换为
// 临时公网 URL，返回 原 data URI → 临时 URL 的映射供请求体落库时清理。
func MaterializeMediaCreateRefs(ctx context.Context, req *MediaCreateRequest, fallbackBase string) (map[string]string, error) {
	_ = ctx
	if req == nil {
		return nil, nil
	}
	cache := newMaterializeCache(fallbackBase)
	replacements := map[string]string{}
	for i := range req.Media {
		if _, err := cache.replacePtr(&req.Media[i].URL, replacements); err != nil {
			return nil, err
		}
	}
	replaceSlice := func(items []string) error {
		for i := range items {
			if _, err := cache.replacePtr(&items[i], replacements); err != nil {
				return err
			}
		}
		return nil
	}
	if err := replaceSlice(req.ImageRefURLs); err != nil {
		return nil, err
	}
	if err := replaceSlice(req.VideoRefURLs); err != nil {
		return nil, err
	}
	if err := replaceSlice(req.AudioRefURLs); err != nil {
		return nil, err
	}
	if len(replacements) == 0 {
		return nil, nil
	}
	return replacements, nil
}

// MaterializeVideoCreateRefs 与 MaterializeMediaCreateRefs 同口径，服务于旧视频任务链路。
func MaterializeVideoCreateRefs(ctx context.Context, req *VideoCreateRequest, fallbackBase string) (map[string]string, error) {
	_ = ctx
	if req == nil {
		return nil, nil
	}
	cache := newMaterializeCache(fallbackBase)
	replacements := map[string]string{}
	for i := range req.Media {
		if _, err := cache.replacePtr(&req.Media[i].URL, replacements); err != nil {
			return nil, err
		}
	}
	replaceSlice := func(items []string) error {
		for i := range items {
			if _, err := cache.replacePtr(&items[i], replacements); err != nil {
				return err
			}
		}
		return nil
	}
	if err := replaceSlice(req.ImageRefURLs); err != nil {
		return nil, err
	}
	if err := replaceSlice(req.VideoRefURLs); err != nil {
		return nil, err
	}
	if err := replaceSlice(req.AudioRefURLs); err != nil {
		return nil, err
	}
	if len(replacements) == 0 {
		return nil, nil
	}
	return replacements, nil
}

// MaterializeInlineMediaRefsInJSONBody 递归替换任意 JSON 请求体里的 data: URI
// （Seedance 原生 /contents/generations/tasks 的 content[].image_url.url 等）。
func MaterializeInlineMediaRefsInJSONBody(body []byte, fallbackBase string) ([]byte, bool, error) {
	if len(bytes.TrimSpace(body)) == 0 || !bytes.Contains(body, []byte("data:")) {
		return body, false, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		return body, false, nil // 非 JSON 原样交给下游
	}
	cache := newMaterializeCache(fallbackBase)
	updated, changed, err := cache.replaceJSONValue(parsed)
	if err != nil {
		return nil, false, err
	}
	if !changed {
		return body, false, nil
	}
	encoded, err := json.Marshal(updated)
	if err != nil {
		return nil, false, fmt.Errorf("media temp url: encode rewritten body: %w", err)
	}
	return encoded, true, nil
}

func (m *materializeCache) replaceJSONValue(v any) (any, bool, error) {
	switch x := v.(type) {
	case string:
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(x)), "data:") {
			return x, false, nil
		}
		url, changed, err := m.resolve(x)
		if err != nil {
			return nil, false, err
		}
		if !changed {
			return x, false, nil
		}
		return url, true, nil
	case []any:
		out := make([]any, len(x))
		changed := false
		for i, item := range x {
			nv, ch, err := m.replaceJSONValue(item)
			if err != nil {
				return nil, false, err
			}
			out[i] = nv
			changed = changed || ch
		}
		if !changed {
			return x, false, nil
		}
		return out, true, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		changed := false
		for k, item := range x {
			nv, ch, err := m.replaceJSONValue(item)
			if err != nil {
				return nil, false, err
			}
			out[k] = nv
			changed = changed || ch
		}
		if !changed {
			return x, false, nil
		}
		return out, true, nil
	default:
		return v, false, nil
	}
}

// ReplaceInlineMediaRefsInBody 把请求体里的 data URI 字符串替换成已生成的临时 URL，
// 让 media_tasks.request_body 不持久化数 MB 的 base64。返回新 map，不改调用方原始体。
func ReplaceInlineMediaRefsInBody(body map[string]any, replacements map[string]string) map[string]any {
	if len(replacements) == 0 || body == nil {
		return body
	}
	updated, changed := replaceInlineStrings(body, replacements)
	if !changed {
		return body
	}
	if m, ok := updated.(map[string]any); ok {
		return m
	}
	return body
}

func replaceInlineStrings(v any, replacements map[string]string) (any, bool) {
	switch x := v.(type) {
	case string:
		if n, ok := replacements[x]; ok {
			return n, true
		}
		return x, false
	case []any:
		out := make([]any, len(x))
		changed := false
		for i, item := range x {
			nv, ch := replaceInlineStrings(item, replacements)
			out[i] = nv
			changed = changed || ch
		}
		if !changed {
			return x, false
		}
		return out, true
	case []string:
		out := make([]string, len(x))
		changed := false
		for i, item := range x {
			if n, ok := replacements[item]; ok {
				out[i] = n
				changed = true
			} else {
				out[i] = item
			}
		}
		if !changed {
			return x, false
		}
		return out, true
	case map[string]any:
		out := make(map[string]any, len(x))
		changed := false
		for k, item := range x {
			nv, ch := replaceInlineStrings(item, replacements)
			out[k] = nv
			changed = changed || ch
		}
		if !changed {
			return x, false
		}
		return out, true
	default:
		return v, false
	}
}

// MediaTempFallbackBaseURL 从入站请求推导站点 origin，作为未配置对外基址时的兜底。
func MediaTempFallbackBaseURL(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" {
		host = strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	}
	if host == "" {
		return ""
	}
	scheme := "https"
	if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
		if idx := strings.IndexByte(proto, ','); idx >= 0 {
			proto = proto[:idx]
		}
		if p := strings.ToLower(strings.TrimSpace(proto)); p == "http" || p == "https" {
			scheme = p
		}
	} else if c.Request.TLS == nil {
		scheme = "http"
	}
	return scheme + "://" + host
}
