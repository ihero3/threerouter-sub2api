package domain

import (
	"strings"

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
	return "projects/" + projectID + "/media/" + mediaID + "." + clean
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

// ProjectMediaExtFor 按 kind + 文件名推扩展名；推不出就返回空串（调用方拒绝）。
func ProjectMediaExtFor(kind, fileName string) string {
	ext := ""
	if idx := strings.LastIndex(fileName, "."); idx >= 0 {
		ext = strings.ToLower(fileName[idx+1:])
	}
	if validMediaExt(ext) {
		return ext
	}
	switch kind {
	case ProjectMediaKindVideo:
		return "mp4"
	case ProjectMediaKindCover:
		return "png"
	case ProjectMediaKindSubtitle:
		return "srt"
	default:
		return ""
	}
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
