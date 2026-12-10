package service

import (
	"context"
	"errors"
	"time"
)

// P2-3 L2 云端元数据镜像的领域对象与仓储接口（数据层，L2-B）。
//
// 编排与 HTTP 端点在 L2-C 做；这里只定义"数据长什么样、仓储能做什么"。
// 遵循本仓依赖倒置惯例：repository 实现这里的接口，service 不 import repository。

var (
	// ErrProjectNotFound 表示项目不存在或当前用户不是成员（两者合并，不泄露存在性）。
	ErrProjectNotFound = errors.New("project not found")
	// ErrProjectConflict 表示 baseRevision 与远端当前版本不符。
	ErrProjectConflict = errors.New("project revision conflict")
	// ErrProjectForbidden 表示角色无权提交（viewer）或管理成员（非 owner）。
	ErrProjectForbidden = errors.New("project role forbidden")
	// ErrProjectRevisionInvalid 表示 baseRevision 缺失/非法（不当 0 处理）。
	ErrProjectRevisionInvalid = errors.New("invalid base revision")
)

// Project 是云端项目（当前版本指针；syncJson 正文只在 ProjectRevision 里）。
type Project struct {
	ID          string
	OwnerUserID int64
	ClientKey   string
	Name        string
	Revision    int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ProjectRole 是某用户在某项目里的角色。
type ProjectRole struct {
	ProjectID string
	UserID    int64
	Role      string
}

// ProjectRevision 是一次提交的完整快照。
type ProjectRevision struct {
	ID          string
	ProjectID   string
	Revision    int64
	ContentHash string
	SummaryJSON string
	SyncJSON    string
	AccountName string
	CreatedAt   time.Time
}

// ProjectSyncCommit 是提交 sync.json 的入参。
//
// 注意 AccountName：**必须由 L2-C 的 service/handler 从登录用户填充**，
// 绝不能直接用客户端请求体里的值（那是自报的，能冒充别人）。
// repository 不校验来源，它只负责落库。
type ProjectSyncCommit struct {
	ProjectID    string
	UserID       int64
	BaseRevision int64
	ContentHash  string
	SummaryJSON  string
	SyncJSON     string
	AccountName  string
}

// ProjectSyncRepository 是 L2 的仓储契约。
//
// 关键：AdvanceRevision 必须是**条件 UPDATE 乐观锁**（`WHERE revision = base`），
// RowsAffected==0 即冲突；绝不能两步读再比对（并发下会双通过）。
type ProjectSyncRepository interface {
	// CreateProject 按 (owner, clientKey) 幂等建项目，并同事务插入 owner 成员行。
	// 已存在时返回既有项目与 (false, nil)。
	CreateProject(ctx context.Context, ownerUserID int64, clientKey, name string) (*Project, bool, error)

	// ListProjectsByUser 列出我参与的所有项目（含我在其中的角色）。
	ListProjectsByUser(ctx context.Context, userID int64) ([]*ProjectWithRole, error)

	// GetProject 取项目；非成员或不存在都返回 (nil, nil)（不泄露存在性）。
	GetProject(ctx context.Context, projectID string, viewerUserID int64) (*ProjectWithRole, error)

	// GetRole 取我在项目里的角色；不是成员返回空串。
	GetRole(ctx context.Context, projectID string, userID int64) (string, error)

	// AdvanceRevision 条件 UPDATE 提交新版本：成功返回新 revision 与写入的快照；
	// base 不符返回 ErrProjectConflict；项目不存在返回 ErrProjectNotFound。
	// 同事务内 INSERT project_revisions 并裁剪到最近 domain.ProjectRevisionKeep 条。
	AdvanceRevision(ctx context.Context, in *ProjectSyncCommit) (int64, *ProjectRevision, error)

	// GetRevision 取指定 revision 的快照；不存在返回 (nil, nil)。
	GetRevision(ctx context.Context, projectID string, revision int64) (*ProjectRevision, error)

	// LatestRevision 取最新快照；项目从未提交过返回 (nil, nil)。
	LatestRevision(ctx context.Context, projectID string) (*ProjectRevision, error)

	// ListRecentRevisions 取最近 N 条版本摘要（不含 syncJson 正文）。
	ListRecentRevisions(ctx context.Context, projectID string, limit int) ([]*ProjectRevision, error)

	// AddMember 由 owner 添加成员（role 非法 → 错误由调用方校验）。
	AddMember(ctx context.Context, projectID string, userID int64, role string) error
}

// ProjectWithRole 是项目 + 当前用户在其中的角色。
type ProjectWithRole struct {
	Project *Project
	Role    string
}
