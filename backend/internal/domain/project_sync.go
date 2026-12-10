package domain

import (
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
