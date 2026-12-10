package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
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

// ---- L2-C：编排层（HTTP 无关的纯 service，handler 只负责序列化） ----

// ProjectSyncUserLookup 只取账号名/邮箱，避免编排层依赖整个 UserRepository。
// repository.ProvideUserLookupRepository 的产物天然满足这个窄接口。
type ProjectSyncUserLookup interface {
	GetByID(ctx context.Context, id int64) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
}

// ProjectSyncError 是编排层唯一对外的失败形态。
// Status/Code 直接决定 HTTP 响应；Conflict 只在 409 时有值（P.3 要带远端 syncJson）。
type ProjectSyncError struct {
	Status   int
	Code     string
	Message  string
	Conflict *ProjectSyncConflict
}

func (e *ProjectSyncError) Error() string { return e.Code + ": " + e.Message }

func projectSyncFail(status int, code, message string) *ProjectSyncError {
	return &ProjectSyncError{Status: status, Code: code, Message: message}
}

func projectSyncInternal() *ProjectSyncError {
	return projectSyncFail(http.StatusInternalServerError, "INTERNAL", "云端项目服务内部错误")
}

// ProjectSyncConflict 的 YoursSummary 只是客户端自报的条目计数；
// 服务端不算语义 diff，也不替用户选边（I-4 / P.3）。
type ProjectSyncConflict struct {
	Current      *ProjectSyncSnapshot
	YoursSummary json.RawMessage
}

// ProjectSyncSnapshot 是一次提交的完整对外视图（GET /sync 与 409 current 共用）。
type ProjectSyncSnapshot struct {
	Revision    int64           `json:"revision"`
	ContentHash string          `json:"contentHash"`
	Summary     json.RawMessage `json:"summary"`
	SyncJSON    string          `json:"syncJson"`
	AccountName string          `json:"accountName"`
	CreatedAt   time.Time       `json:"createdAt"`
}

// ProjectSyncView 是项目列表/建项目响应的项目视图。
// UpdatedAt 用指针是为了让建项目响应不带这个字段（列表才带）。
type ProjectSyncView struct {
	ID             string     `json:"id"`
	ClientKey      string     `json:"clientKey"`
	Name           string     `json:"name"`
	Role           string     `json:"role"`
	LatestRevision int64      `json:"latestRevision"`
	UpdatedAt      *time.Time `json:"updatedAt,omitempty"`
}

// ProjectRevisionView 是版本列表项，刻意不含 syncJson 正文。
type ProjectRevisionView struct {
	Revision    int64           `json:"revision"`
	Summary     json.RawMessage `json:"summary"`
	AccountName string          `json:"accountName"`
	CreatedAt   time.Time       `json:"createdAt"`
}

// ProjectMemberView 是成员管理响应。
type ProjectMemberView struct {
	ProjectID string `json:"projectId"`
	UserID    int64  `json:"userId"`
	Email     string `json:"email"`
	Role      string `json:"role"`
}

// ProjectSyncCommitInput 是 PUT /sync 的入参（不含署名：署名只从登录态取）。
type ProjectSyncCommitInput struct {
	BaseRevision int64
	ContentHash  string
	Summary      json.RawMessage
	SyncJSON     string
}

// ProjectSyncService 编排权限校验、字段兜底与仓储调用。
type ProjectSyncService struct {
	repo  ProjectSyncRepository
	users ProjectSyncUserLookup
}

func NewProjectSyncService(repo ProjectSyncRepository, users ProjectSyncUserLookup) *ProjectSyncService {
	return &ProjectSyncService{repo: repo, users: users}
}

// Create 按 (owner, clientKey) 幂等建项目；created=false 表示返回的是既有项目。
func (s *ProjectSyncService) Create(ctx context.Context, userID int64, name, clientKey string) (*ProjectSyncView, bool, error) {
	name, clientKey = strings.TrimSpace(name), strings.TrimSpace(clientKey)
	if name == "" || clientKey == "" {
		return nil, false, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "name 与 clientKey 必填")
	}
	if len(name) > domain.MaxProjectNameLength {
		return nil, false, projectSyncFail(http.StatusUnprocessableEntity, "INVALID_FIELD", "项目名过长")
	}
	if len(clientKey) > domain.MaxProjectClientKeyLength {
		return nil, false, projectSyncFail(http.StatusUnprocessableEntity, "INVALID_FIELD", "clientKey 过长")
	}
	p, created, err := s.repo.CreateProject(ctx, userID, clientKey, name)
	if err != nil {
		return nil, false, projectSyncInternal()
	}
	return projectSyncViewFrom(p, domain.ProjectRoleOwner, false), created, nil
}

// List 列出当前用户参与的全部项目。
func (s *ProjectSyncService) List(ctx context.Context, userID int64) ([]*ProjectSyncView, error) {
	items, err := s.repo.ListProjectsByUser(ctx, userID)
	if err != nil {
		return nil, projectSyncInternal()
	}
	out := make([]*ProjectSyncView, 0, len(items))
	for _, item := range items {
		out = append(out, projectSyncViewFrom(item.Project, item.Role, true))
	}
	return out, nil
}

// GetSync 拉取最新快照；revision 非空且等于当前版本时返回 notModified=true（304）。
func (s *ProjectSyncService) GetSync(ctx context.Context, userID int64, projectID string, revision *int64) (*ProjectSyncSnapshot, bool, error) {
	p, err := s.repo.GetProject(ctx, projectID, userID)
	if err != nil {
		return nil, false, projectSyncInternal()
	}
	if p == nil {
		return nil, false, projectSyncNotFound()
	}
	if revision != nil && *revision == p.Project.Revision {
		return nil, true, nil
	}
	latest, err := s.repo.LatestRevision(ctx, projectID)
	if err != nil {
		return nil, false, projectSyncInternal()
	}
	if latest == nil {
		// 项目存在但还没提交过任何 syncJson：给一个 revision=0 的空壳，不报 404。
		return &ProjectSyncSnapshot{Revision: p.Project.Revision, Summary: json.RawMessage("{}")}, false, nil
	}
	return projectSyncSnapshotFrom(latest), false, nil
}

// Commit 提交新版本。署名从登录用户取，绝不使用客户端自报值。
func (s *ProjectSyncService) Commit(ctx context.Context, userID int64, projectID string, in *ProjectSyncCommitInput) (int64, error) {
	if in == nil || in.BaseRevision < 0 {
		return 0, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "baseRevision 必填且不能为负")
	}
	if len(in.Summary) == 0 || string(in.Summary) == "null" {
		return 0, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "summary 必填")
	}
	if !json.Valid(in.Summary) {
		return 0, projectSyncFail(http.StatusUnprocessableEntity, "INVALID_FIELD", "summary 必须是 JSON")
	}
	if len(in.SyncJSON) > domain.MaxProjectSyncBytes {
		return 0, projectSyncFail(http.StatusRequestEntityTooLarge, "SYNC_TOO_LARGE", "syncJson 超过 2 MB")
	}

	role, err := s.repo.GetRole(ctx, projectID, userID)
	if err != nil {
		return 0, projectSyncInternal()
	}
	if role == "" {
		return 0, projectSyncNotFound()
	}
	if !domain.ProjectRoleCanSubmit(role) {
		return 0, projectSyncFail(http.StatusForbidden, "FORBIDDEN_ROLE", "当前角色不能提交")
	}

	revision, _, err := s.repo.AdvanceRevision(ctx, &ProjectSyncCommit{
		ProjectID:    projectID,
		UserID:       userID,
		BaseRevision: in.BaseRevision,
		ContentHash:  in.ContentHash,
		SummaryJSON:  string(in.Summary),
		SyncJSON:     in.SyncJSON,
		AccountName:  s.accountName(ctx, userID),
	})
	if err == nil {
		return revision, nil
	}
	switch {
	case errors.Is(err, ErrProjectRevisionInvalid):
		return 0, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "baseRevision 非法")
	case errors.Is(err, ErrProjectNotFound):
		return 0, projectSyncNotFound()
	case errors.Is(err, ErrProjectConflict):
		// 409 必须带远端 syncJson：P.3 的字段级差异展示完全依赖这份正文。
		latest, latestErr := s.repo.LatestRevision(ctx, projectID)
		if latestErr != nil {
			return 0, projectSyncInternal()
		}
		conflict := &ProjectSyncConflict{YoursSummary: append(json.RawMessage(nil), in.Summary...)}
		if latest != nil {
			conflict.Current = projectSyncSnapshotFrom(latest)
		}
		return 0, &ProjectSyncError{
			Status:   http.StatusConflict,
			Code:     "SYNC_CONFLICT",
			Message:  "远端已有更新版本",
			Conflict: conflict,
		}
	default:
		return 0, projectSyncInternal()
	}
}

// Revisions 列出最近 N 条版本摘要（不含正文）。
func (s *ProjectSyncService) Revisions(ctx context.Context, userID int64, projectID string) ([]*ProjectRevisionView, error) {
	p, err := s.repo.GetProject(ctx, projectID, userID)
	if err != nil {
		return nil, projectSyncInternal()
	}
	if p == nil {
		return nil, projectSyncNotFound()
	}
	revs, err := s.repo.ListRecentRevisions(ctx, projectID, domain.ProjectRevisionKeep)
	if err != nil {
		return nil, projectSyncInternal()
	}
	out := make([]*ProjectRevisionView, 0, len(revs))
	for _, rev := range revs {
		out = append(out, &ProjectRevisionView{
			Revision:    rev.Revision,
			Summary:     summaryRaw(rev.SummaryJSON),
			AccountName: rev.AccountName,
			CreatedAt:   rev.CreatedAt,
		})
	}
	return out, nil
}

// AddMember 仅 owner 可用；邮箱必须对应已注册 www 用户。
func (s *ProjectSyncService) AddMember(ctx context.Context, ownerUserID int64, projectID, email, role string) (*ProjectMemberView, error) {
	email, role = strings.TrimSpace(strings.ToLower(email)), strings.TrimSpace(role)
	if email == "" || role == "" {
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "MISSING_FIELD", "email 与 role 必填")
	}
	if !domain.ValidProjectRole(role) {
		return nil, projectSyncFail(http.StatusUnprocessableEntity, "INVALID_FIELD", "role 必须是 owner/editor/viewer")
	}
	currentRole, err := s.repo.GetRole(ctx, projectID, ownerUserID)
	if err != nil {
		return nil, projectSyncInternal()
	}
	if currentRole == "" {
		return nil, projectSyncNotFound()
	}
	if currentRole != domain.ProjectRoleOwner {
		return nil, projectSyncFail(http.StatusForbidden, "FORBIDDEN_ROLE", "只有 owner 能管理成员")
	}
	if s.users == nil {
		return nil, projectSyncFail(http.StatusNotFound, "USER_NOT_FOUND", "邮箱对应的 www 用户不存在")
	}
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil || user == nil {
		// 与 teamService 的口径一致：查不到就是 404，不区分查询错误（不泄露账号存在性）。
		return nil, projectSyncFail(http.StatusNotFound, "USER_NOT_FOUND", "邮箱对应的 www 用户不存在")
	}
	if err := s.repo.AddMember(ctx, projectID, user.ID, role); err != nil {
		return nil, projectSyncInternal()
	}
	return &ProjectMemberView{ProjectID: projectID, UserID: user.ID, Email: user.Email, Role: role}, nil
}

func projectSyncNotFound() *ProjectSyncError {
	// 项目不存在与非成员合并返回，不泄露存在性。
	return projectSyncFail(http.StatusNotFound, "PROJECT_NOT_FOUND", "项目不存在或无权限访问")
}

// accountName 只从登录态取，失败时退回 user-<id>（仍是不可自报的身份）。
// 客户端请求体里没有任何署名字段可走。
func (s *ProjectSyncService) accountName(ctx context.Context, userID int64) string {
	if s.users != nil {
		if user, err := s.users.GetByID(ctx, userID); err == nil && user != nil {
			if name := strings.TrimSpace(user.Username); name != "" {
				return name
			}
			if name := strings.TrimSpace(user.Email); name != "" {
				return name
			}
		}
	}
	return fmt.Sprintf("user-%d", userID)
}

func projectSyncViewFrom(p *Project, role string, withUpdatedAt bool) *ProjectSyncView {
	view := &ProjectSyncView{
		ID:             p.ID,
		ClientKey:      p.ClientKey,
		Name:           p.Name,
		Role:           role,
		LatestRevision: p.Revision,
	}
	if withUpdatedAt {
		updated := p.UpdatedAt
		view.UpdatedAt = &updated
	}
	return view
}

func projectSyncSnapshotFrom(rev *ProjectRevision) *ProjectSyncSnapshot {
	return &ProjectSyncSnapshot{
		Revision:    rev.Revision,
		ContentHash: rev.ContentHash,
		Summary:     summaryRaw(rev.SummaryJSON),
		SyncJSON:    rev.SyncJSON,
		AccountName: rev.AccountName,
		CreatedAt:   rev.CreatedAt,
	}
}

func summaryRaw(stored string) json.RawMessage {
	raw := json.RawMessage(strings.TrimSpace(stored))
	if len(raw) == 0 || string(raw) == "null" || !json.Valid(raw) {
		// 存量脏数据/空摘要不能让整个响应序列化失败。
		return json.RawMessage("{}")
	}
	return raw
}
