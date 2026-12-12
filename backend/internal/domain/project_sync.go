package domain

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// P2-3 L2 云端元数据镜像的领域常量与 ID 生成。
//
// 这里的长度上限必须与 ent schema 的 MaxLen 一致：本地 ProjectRecord.id
// 形如 prj-<base36时间>-<6位随机>，64 留了余量；项目名上限照抄本地
// MAX_PROJECT_NAME_LENGTH（客户端强制非空且限长，服务端只做兜底）。

const (
	// MaxProjectClientKeyLength 是 clientKey（本地项目 id）的最大长度。
	MaxProjectClientKeyLength = 64
	// MaxProjectNameLength 是项目名最大长度，与 workbench/records.ts 的
	// MAX_PROJECT_NAME_LENGTH = 60 逐字对齐（改一端必须改另一端）。
	MaxProjectNameLength = 60

	// ProjectRoleOwner 可管成员、可提交/拉取、可删除项目。
	ProjectRoleOwner = "owner"
	// ProjectRoleEditor 可提交/拉取，不能管成员。
	ProjectRoleEditor = "editor"
	// ProjectRoleViewer 只读，不能提交。
	ProjectRoleViewer = "viewer"

	// ProjectRevisionKeep 是保留的最近版本数。
	ProjectRevisionKeep = 10
	// MaxProjectSyncBytes 是 sync.json 正文上限（2 MB）。
	MaxProjectSyncBytes = 2 * 1024 * 1024
)

// NewProjectID 生成不可枚举的项目 id。
func NewProjectID() string { return "pj_" + uuid.NewString() }

// NewProjectRevisionID 生成版本快照行 id。
func NewProjectRevisionID() string { return "pr_" + uuid.NewString() }

// ValidProjectRole 判断角色是否是三档之一。
func ValidProjectRole(role string) bool {
	switch role {
	case ProjectRoleOwner, ProjectRoleEditor, ProjectRoleViewer:
		return true
	default:
		return false
	}
}

// ProjectRoleCanSubmit 判断角色是否能提交 sync.json。
func ProjectRoleCanSubmit(role string) bool {
	return role == ProjectRoleOwner || role == ProjectRoleEditor
}

// ---- P2-4 L3-A 项目成片库 -------------------------------------------------

const (
	// ProjectMediaKindVideo 是成片主文件。
	ProjectMediaKindVideo = "video"
	// ProjectMediaKindCover 是封面图。
	ProjectMediaKindCover = "cover"
	// ProjectMediaKindSubtitle 是字幕原文。
	ProjectMediaKindSubtitle = "subtitle"

	// MaxProjectMediaBytes 是单个成片上限（1 GB）。超出提示传 720p 代理，
	// 不硬塞——4K 十分钟成片常见 1–2 GB，1 GB 已覆盖绝大多数交付件。
	MaxProjectMediaBytes int64 = 1 << 30

	// ProjectMediaVideoKeep 是每个项目保留的成片个数，超出按时间删最老。
	ProjectMediaVideoKeep = 5

	// ProjectMediaPendingTTL 是「签了直传地址却一直没确认」的行能活多久。
	//
	// 签地址的有效期只有 2 小时（putExpiry），这里给到 24 小时是让
	// 「慢网 / 中途关客户端 / 第二天再来确认」都还有救；超过它仍 bytes=0，
	// 说明这次上传已经废了：行连同可能残留的对象一起清掉，否则表里会
	// 一直堆着看不见的幽灵行（List 跳过它们，永远没人删）。
	ProjectMediaPendingTTL = 24 * time.Hour

	// MaxProjectMediaAccountBytes 是单个账号（项目 owner）名下所有项目成片的
	// 存储总额上限，20 GiB。
	//
	// 为什么需要它：单项目只限「5 个视频 × 1 GB」，但项目数不封顶，且封面/字幕
	// 不受 videoKeep 约束——不限账号就等于不限存储，一个账号可以把桶塞满。
	// 20 GiB 的尺度：720p 代理成片通常 100–300 MB，够放 ~80 部；按 OSS 标准
	// 存储 0.12 元/GB/月算，满额约 2.4 元/月/账号，仍在"不靠它赚钱、但要挡住
	// 误用与滥用"的区间。数值要调就改这里（与 ProjectMediaVideoKeep 同口径，
	// 不做成每账号可配的运营参数）。
	MaxProjectMediaAccountBytes int64 = 20 << 30
)

// NewProjectMediaID 生成不可枚举的成片 id。
func NewProjectMediaID() string { return "pm_" + uuid.NewString() }

// ValidProjectMediaKind 判断 kind 是否在三档之内。
func ValidProjectMediaKind(kind string) bool {
	switch kind {
	case ProjectMediaKindVideo, ProjectMediaKindCover, ProjectMediaKindSubtitle:
		return true
	default:
		return false
	}
}

// ProjectMediaObjectPrefix 是成片对象的公共前缀。
//
// 注意它挂在 reviews/ 下而不是顶层 projects/：生产桶的 RAM 授权只放开
// `threevideo/reviews/*` 的对象级 PutObject/GetObject/DeleteObject，顶层
// `projects/` 会被 OSS 以 "AccessDenied / bucket acl" 拒掉（2026-12-11 实测：
// PUT reviews/... 200，PUT projects/... 403，桶根 403）。当前 AK 没有桶管理权，
// 改不了策略，所以复用已授权前缀，并用 project-media/ 这一段与审片包隔离。
// object_key 是逐行落库的（不是每次现算），将来桶策略放开后换前缀只影响新行。
const ProjectMediaObjectPrefix = "reviews/project-media/"

// ProjectMediaObjectKey 是成片直传目标 key。id 非法（长得像路径、含分隔符、
// 过长）一律返回空串——空 key 在仓储层会被拒，绝不能把对象写到桶根或越权前缀。
func ProjectMediaObjectKey(projectID, mediaID, ext string) string {
	if !ValidProjectMediaID(projectID) || !ValidProjectMediaID(mediaID) {
		return ""
	}
	clean := strings.TrimPrefix(strings.ToLower(ext), ".")
	if !validMediaExt(clean) {
		return ""
	}
	return ProjectMediaObjectPrefix + projectID + "/" + mediaID + "." + clean
}

// ValidProjectMediaID 只放行 [A-Za-z0-9_-]，长度 1–40。
// 项目 id 是 pj_<uuid>、成片 id 是 pm_<uuid>，都在此范围内；
// 但本地 clientKey 里出现过点号，所以明确禁止 `.`，避免 `..` 逃逸。
func ValidProjectMediaID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

func validMediaExt(ext string) bool {
	switch ext {
	case "mp4", "mov", "webm", "m4v", "png", "jpg", "jpeg", "webp", "srt", "vtt":
		return true
	default:
		return false
	}
}

// mediaExtsForKind 是每种 kind 允许的扩展名。故意不含 mkv：浏览器 <video> 基本
// 放不了 matroska，收进来只会变成"能在列表里看到、点了放不了"的成片。
func mediaExtsForKind(kind string) []string {
	switch kind {
	case ProjectMediaKindVideo:
		return []string{"mp4", "mov", "webm", "m4v"}
	case ProjectMediaKindCover:
		return []string{"png", "jpg", "jpeg", "webp"}
	case ProjectMediaKindSubtitle:
		return []string{"srt", "vtt"}
	default:
		return nil
	}
}

// ProjectMediaSupportedExts 给错误信息用，例如 "mp4/mov/webm/m4v"。
func ProjectMediaSupportedExts(kind string) string {
	return strings.Join(mediaExtsForKind(kind), "/")
}

// ProjectMediaExtFor 按 kind + 文件名推扩展名；推不出就返回空串（调用方拒绝）。
//
// 规则分两种情况，不能混：
//   - 文件名根本没有扩展名 → 按 kind 取默认（成片 mp4 / 封面 png / 字幕 srt）。
//     这是为了照顾 `第01集 成片` 这种导出命名。
//   - 有扩展名但不在该 kind 的白名单里 → 返回空串让调用方 422。
//     绝不能回落成默认值：`a.exe` 回落成 mp4 就等于绕过白名单收任意文件。
func ProjectMediaExtFor(kind, fileName string) string {
	allowed := mediaExtsForKind(kind)
	if len(allowed) == 0 {
		return ""
	}
	defaultExt := allowed[0]
	ext := ""
	if idx := strings.LastIndex(fileName, "."); idx >= 0 {
		ext = strings.ToLower(fileName[idx+1:])
	}
	if ext == "" {
		return defaultExt
	}
	for _, candidate := range allowed {
		if candidate == ext {
			return ext
		}
	}
	return ""
}

// SanitizeProjectMediaFileName 压平路径分隔符并截断，只用于展示。
// 不参与 object key（key 只用 id + 扩展名），所以这里宽松一点也无害。
func SanitizeProjectMediaFileName(name string) string {
	flat := strings.NewReplacer("\\", "/", "\x00", "").Replace(strings.TrimSpace(name))
	if idx := strings.LastIndex(flat, "/"); idx >= 0 {
		flat = flat[idx+1:]
	}
	if flat == "" {
		flat = "media"
	}
	runes := []rune(flat)
	if len(runes) > 120 {
		flat = string(runes[len(runes)-120:])
	}
	return flat
}
