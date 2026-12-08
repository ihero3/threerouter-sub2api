package domain

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// 审片（review）领域规则。
//
// 这些常量必须与本地插件 `dsh-image-video/src/workbench/review-package.ts`
// 及独立审片服务 `dsh-image-video/deploy/p2-3-server/server.mjs` 逐字一致。
// 两端不一致的表现是"本地能进、云端拒"，且用户拿不到可诊断的报错。
// review_rules_test.go 钉住了这里的每个字面量。

const (
	// 审片链接 id：128 bit 随机 → base32 26 字符，链接即凭据，不可枚举。
	ReviewIDPrefix = "rv_"
	// 作者侧写凭证前缀，哈希后入库。
	ReviewManageTokenPrefix = "mt_"
	// 评论 id 前缀。
	ReviewNoteIDPrefix = "nt_"
)

const (
	ReviewStatusPending = "pending"
	ReviewStatusReady   = "ready"
)

const (
	ReviewTargetKindShot     = "shot"
	ReviewTargetKindClip     = "clip"
	ReviewTargetKindTimeline = "timeline"
)

const (
	ReviewNoteSourceImported = "imported"
	ReviewNoteSourceWeb      = "web"
)

const (
	// 单条评论正文上限（字符数，与 TS 的 string.length 口径一致）。
	MaxReviewBody = 2000
	// 作者名上限。
	MaxReviewAuthor = 60
	// 一包最多收多少条评论（挡住畸形载荷）。
	MaxReviewNotes = 500
)

const (
	// 代理视频档位：只求看得清、传得动。
	ReviewProxyBitrateKbps = 800
	ReviewProxyMaxSide     = 640
	// 单个代理视频上限（300 MB）。Go 侧不接收这个文件（走 presigned 直传），
	// 但校验与本地必须同源。
	MaxReviewProxyBytes = 300 * 1024 * 1024
	// 字幕原文上限（2 MB）。字幕走 Go 中转，不占全局 256 MiB 请求体上限，
	// 但仍要有自己的上限，避免畸形载荷把内存吃满。
	MaxReviewSubtitleBytes = 2 * 1024 * 1024
)

const (
	// 审片链接有效期。
	ReviewTTLDays = 90
	ReviewTTL     = ReviewTTLDays * 24 * time.Hour
)

// ReviewNoteReasons 是拒收评论的六个原因，顺序与 server.mjs 的 REASONS 一致。
var ReviewNoteReasons = [...]string{
	"empty-body",
	"body-too-long",
	"unknown-target-kind",
	"unknown-target",
	"out-of-range",
	"too-many",
}

var reviewNoteReasonSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(ReviewNoteReasons))
	for _, reason := range ReviewNoteReasons {
		set[reason] = struct{}{}
	}
	return set
}()

var reviewTargetKindSet = map[string]struct{}{
	ReviewTargetKindShot:     {},
	ReviewTargetKindClip:     {},
	ReviewTargetKindTimeline: {},
}

var reviewNoteSourceSet = map[string]struct{}{
	ReviewNoteSourceImported: {},
	ReviewNoteSourceWeb:      {},
}

// IsValidReviewNoteReason 判断后端拒收原因是否在约定的六个字符串里。
func IsValidReviewNoteReason(reason string) bool {
	_, ok := reviewNoteReasonSet[reason]
	return ok
}

// IsValidReviewTargetKind 判断评论锚点类型。建包时 targets 只接受 shot/clip，
// timeline 只有评论能用（不定位到某一段）。
func IsValidReviewTargetKind(kind string) bool {
	_, ok := reviewTargetKindSet[kind]
	return ok
}

// IsValidReviewTargetKindForTarget 判断建包锚点类型（不含 timeline）。
func IsValidReviewTargetKindForTarget(kind string) bool {
	return kind == ReviewTargetKindShot || kind == ReviewTargetKindClip
}

// IsValidReviewNoteSource 判断评论来源。
func IsValidReviewNoteSource(source string) bool {
	_, ok := reviewNoteSourceSet[source]
	return ok
}

// reviewIDBodyLength 是 base32(16 bytes) 无填充的编码长度。
const reviewIDBodyLength = 26

// IsValidReviewID 校验审片 id 的形态。handler 从 URL 拿到的 id 是外部输入，
// 直接拼进 S3 key 会造成路径穿越；所有拼 key 的地方都必须先过这一关。
func IsValidReviewID(id string) bool {
	if len(id) != len(ReviewIDPrefix)+reviewIDBodyLength || !strings.HasPrefix(id, ReviewIDPrefix) {
		return false
	}
	for _, ch := range id[len(ReviewIDPrefix):] {
		if !(ch >= 'a' && ch <= 'z' || ch >= '2' && ch <= '7') {
			return false
		}
	}
	return true
}

// ReviewObjectPrefix 返回单包在对象存储里的目录前缀。非法 id 返回空串，
// 让 blob store 拒绝而不落到桶根——比在存储层再解析一次 id 更不容易漏。
func ReviewObjectPrefix(reviewID string) string {
	if !IsValidReviewID(reviewID) {
		return ""
	}
	return "reviews/" + reviewID + "/"
}

// ReviewProxyObjectKey 是代理视频的直传目标 key。
func ReviewProxyObjectKey(reviewID string) string {
	prefix := ReviewObjectPrefix(reviewID)
	if prefix == "" {
		return ""
	}
	return prefix + "proxy.mp4"
}

// ReviewSubtitleObjectKey 是字幕原文的 key（≤2MB，走 Go 中转，不直传）。
func ReviewSubtitleObjectKey(reviewID string) string {
	prefix := ReviewObjectPrefix(reviewID)
	if prefix == "" {
		return ""
	}
	return prefix + "subtitle.srt"
}

// ReviewSubtitleVTTObjectKey 是转码后 VTT 的 key，评审页输出 VTT 时用。
func ReviewSubtitleVTTObjectKey(reviewID string) string {
	prefix := ReviewObjectPrefix(reviewID)
	if prefix == "" {
		return ""
	}
	return prefix + "subtitle.vtt"
}

// NewReviewID 生成不可枚举的审片 id（与 server.mjs 的 newReviewId 同算法）。
func NewReviewID() string {
	return ReviewIDPrefix + randomBase32(16)
}

// NewReviewNoteID 生成评论 id。
func NewReviewNoteID() string {
	return ReviewNoteIDPrefix + uuid.NewString()
}

// NewReviewTargetID 为复合主键生成稳定的 ent id。
// targetId 用 hex 编码，避免它自己含分隔符时撞键。
func NewReviewTargetID(reviewID, kind, targetID string) string {
	return fmt.Sprintf("%s|%s|%s", reviewID, kind, hex.EncodeToString([]byte(targetID)))
}

func randomBase32(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("review: crypto/rand failed: %v", err))
	}
	// 与 server.mjs 的 alphabet 'abcdefghijklmnopqrstuvwxyz234567' 一致。
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf))
}
