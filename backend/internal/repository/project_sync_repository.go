package repository

import (
	"context"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/project"
	"github.com/Wei-Shaw/sub2api/ent/projectmember"
	"github.com/Wei-Shaw/sub2api/ent/projectrevision"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// projectSyncRepository 实现 service.ProjectSyncRepository（P2-3 L2）。
//
// 全仓最重要的并发正确性都压在 AdvanceRevision 上：用一条条件 UPDATE
// （WHERE id=$1 AND revision=$base）做乐观锁，RowsAffected==0 即冲突。
// 绝不能"先 SELECT 当前 revision 再比对"——两个并发请求会同时读到旧值、
// 都通过校验、都试图插入同号版本。
type projectSyncRepository struct {
	client *dbent.Client
}

var _ service.ProjectSyncRepository = (*projectSyncRepository)(nil)

// NewProjectSyncRepository 构造。
func NewProjectSyncRepository(client *dbent.Client) service.ProjectSyncRepository {
	return &projectSyncRepository{client: client}
}

// CreateProject 幂等建项目：同一 (owner, clientKey) 只建一行，并同事务插入 owner 成员行。
// 已存在时返回既有项目与 false（不覆盖 name、不重置 revision）。
func (r *projectSyncRepository) CreateProject(ctx context.Context, ownerUserID int64, clientKey, name string) (*service.Project, bool, error) {
	// 先查：命中即返回，避免每次重试都开事务（建项目是幂等操作）。
	existing, err := r.client.Project.Query().
		Where(project.OwnerUserID(ownerUserID), project.ClientKey(clientKey)).
		Only(ctx)
	if err == nil {
		return projectToService(existing), false, nil
	}
	if !dbent.IsNotFound(err) {
		return nil, false, err
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// 事务内再查一次：并发下两个请求可能都走到这里，唯一键兜底只有一个能建成功。
	existing, err = tx.Project.Query().
		Where(project.OwnerUserID(ownerUserID), project.ClientKey(clientKey)).
		Only(ctx)
	if err == nil {
		_ = tx.Rollback()
		return projectToService(existing), false, nil
	}
	if !dbent.IsNotFound(err) {
		return nil, false, err
	}

	created, err := tx.Project.Create().
		SetOwnerUserID(ownerUserID).
		SetClientKey(clientKey).
		SetName(name).
		Save(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := tx.ProjectMember.Create().
		SetProjectID(created.ID).
		SetUserID(ownerUserID).
		SetRole(domain.ProjectRoleOwner).
		Exec(ctx); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return projectToService(created), true, nil
}

// ListProjectsByUser 列出我参与的所有项目（按 project_members 过滤）。
func (r *projectSyncRepository) ListProjectsByUser(ctx context.Context, userID int64) ([]*service.ProjectWithRole, error) {
	members, err := r.client.ProjectMember.Query().
		Where(projectmember.UserID(userID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return []*service.ProjectWithRole{}, nil
	}
	ids := make([]string, 0, len(members))
	roleByID := make(map[string]string, len(members))
	for _, m := range members {
		ids = append(ids, m.ProjectID)
		roleByID[m.ProjectID] = m.Role
	}
	projects, err := r.client.Project.Query().Where(project.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.ProjectWithRole, 0, len(projects))
	for _, p := range projects {
		out = append(out, &service.ProjectWithRole{Project: projectToService(p), Role: roleByID[p.ID]})
	}
	return out, nil
}

// GetProject 取项目；非成员或不存在都返回 (nil, nil)（不泄露存在性）。
func (r *projectSyncRepository) GetProject(ctx context.Context, projectID string, viewerUserID int64) (*service.ProjectWithRole, error) {
	m, err := r.client.ProjectMember.Query().
		Where(projectmember.ProjectID(projectID), projectmember.UserID(viewerUserID)).
		Only(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	p, err := r.client.Project.Query().Where(project.ID(projectID)).Only(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &service.ProjectWithRole{Project: projectToService(p), Role: m.Role}, nil
}

// GetRole 取我在项目里的角色；不是成员返回空串。
func (r *projectSyncRepository) GetRole(ctx context.Context, projectID string, userID int64) (string, error) {
	m, err := r.client.ProjectMember.Query().
		Where(projectmember.ProjectID(projectID), projectmember.UserID(userID)).
		Only(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return "", nil
		}
		return "", err
	}
	return m.Role, nil
}

// AdvanceRevision 条件 UPDATE 乐观锁提交新版本。
//
// 顺序（同事务）：
//  1. UPDATE projects SET revision=revision+1 WHERE id=$1 AND revision=$base → RowsAffected
//  2. RowsAffected==0 → 区分"项目不存在"(404) 与"版本冲突"(409)
//  3. INSERT project_revisions（唯一键 (project_id, revision) 再兜一层）
//  4. DELETE 旧版本，只留最近 domain.ProjectRevisionKeep
func (r *projectSyncRepository) AdvanceRevision(ctx context.Context, in *service.ProjectSyncCommit) (int64, *service.ProjectRevision, error) {
	if in == nil || in.BaseRevision < 0 {
		return 0, nil, service.ErrProjectRevisionInvalid
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// 1+2. 乐观锁：一条 UPDATE 完成"比对 + 递增"，并发下只有一个能成功。
	result, err := tx.ExecContext(ctx, `
		UPDATE projects
		SET revision = revision + 1, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND revision = $2
	`, in.ProjectID, in.BaseRevision)
	if err != nil {
		return 0, nil, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, nil, err
	}
	if affected == 0 {
		// 区分项目不存在与版本冲突（baseRevision=0 时项目刚建、还没提交，仍是冲突而非 404）。
		exists, err := tx.Project.Query().Where(project.ID(in.ProjectID)).Exist(ctx)
		if err != nil {
			return 0, nil, err
		}
		if !exists {
			return 0, nil, service.ErrProjectNotFound
		}
		return 0, nil, service.ErrProjectConflict
	}

	newRevision := in.BaseRevision + 1

	// 3. 写快照（syncJson 正文只在这里存一份）。
	rev, err := tx.ProjectRevision.Create().
		SetProjectID(in.ProjectID).
		SetRevision(newRevision).
		SetContentHash(in.ContentHash).
		SetSummaryJSON(in.SummaryJSON).
		SetSyncJSON(in.SyncJSON).
		SetAccountName(in.AccountName).
		Save(ctx)
	if err != nil {
		return 0, nil, err
	}

	// 4. 裁剪到最近 10 条：用 ctid 作为行地址，避开没有唯一 id 排序的问题；
	// 保留 revision 最大的 N 条，其余删掉。
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM project_revisions
		WHERE project_id = $1 AND id NOT IN (
			SELECT id FROM project_revisions
			WHERE project_id = $1
			ORDER BY revision DESC
			LIMIT $2
		)
	`, in.ProjectID, domain.ProjectRevisionKeep); err != nil {
		return 0, nil, err
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return newRevision, projectRevisionToService(rev), nil
}

// GetRevision 取指定版本快照；不存在返回 (nil, nil)。
func (r *projectSyncRepository) GetRevision(ctx context.Context, projectID string, revision int64) (*service.ProjectRevision, error) {
	rev, err := r.client.ProjectRevision.Query().
		Where(projectrevision.ProjectID(projectID), projectrevision.Revision(revision)).
		Only(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return projectRevisionToService(rev), nil
}

// LatestRevision 取最新快照；从未提交过返回 (nil, nil)。
func (r *projectSyncRepository) LatestRevision(ctx context.Context, projectID string) (*service.ProjectRevision, error) {
	rev, err := r.client.ProjectRevision.Query().
		Where(projectrevision.ProjectID(projectID)).
		Order(dbent.Desc(projectrevision.FieldRevision)).
		First(ctx)
	if err != nil {
		if dbent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return projectRevisionToService(rev), nil
}

// ListRecentRevisions 取最近 limit 条版本摘要（含 syncJson——上层按需裁剪）。
func (r *projectSyncRepository) ListRecentRevisions(ctx context.Context, projectID string, limit int) ([]*service.ProjectRevision, error) {
	if limit <= 0 {
		limit = domain.ProjectRevisionKeep
	}
	revs, err := r.client.ProjectRevision.Query().
		Where(projectrevision.ProjectID(projectID)).
		Order(dbent.Desc(projectrevision.FieldRevision)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*service.ProjectRevision, 0, len(revs))
	for _, rev := range revs {
		out = append(out, projectRevisionToService(rev))
	}
	return out, nil
}

// AddMember 添加成员（重复添加由唯一键兜底，转为无操作成功）。
func (r *projectSyncRepository) AddMember(ctx context.Context, projectID string, userID int64, role string) error {
	_, err := r.client.ProjectMember.Create().
		SetProjectID(projectID).
		SetUserID(userID).
		SetRole(role).
		Save(ctx)
	if err != nil {
		if dbent.IsConstraintError(err) {
			// 已是成员：按幂等成功处理（不静默改角色，改角色是另一个动作）。
			return nil
		}
		return fmt.Errorf("add project member: %w", err)
	}
	return nil
}

// ---- 转换函数 ----

func projectToService(p *dbent.Project) *service.Project {
	return &service.Project{
		ID:          p.ID,
		OwnerUserID: p.OwnerUserID,
		ClientKey:   p.ClientKey,
		Name:        p.Name,
		Revision:    p.Revision,
		CreatedAt:   p.CreatedAt,
		UpdatedAt:   p.UpdatedAt,
	}
}

func projectRevisionToService(r *dbent.ProjectRevision) *service.ProjectRevision {
	return &service.ProjectRevision{
		ID:          r.ID,
		ProjectID:   r.ProjectID,
		Revision:    r.Revision,
		ContentHash: r.ContentHash,
		SummaryJSON: r.SummaryJSON,
		SyncJSON:    r.SyncJSON,
		AccountName: r.AccountName,
		CreatedAt:   r.CreatedAt,
	}
}
