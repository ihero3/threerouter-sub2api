package repository

import (
	"context"
	"database/sql"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// 乐观锁的三条核心语义（设计 §3.3 / 验收 L2-2、L2-3）：
//  1. baseRevision 等于当前 → 接受，revision+1
//  2. 不等 → ErrProjectConflict，且不产生任何版本行
//  3. 冲突后重放同一请求 N 次 → revision 始终不变，版本行数不变
//
// SQLite 内存库只用来验「条件 UPDATE 的 RowsAffected 语义」，
// 生产走 PostgreSQL；SQL 里已统一用 CURRENT_TIMESTAMP（两端都支持）。
func newProjectSyncTestRepo(t *testing.T) (service.ProjectSyncRepository, *ent.Client) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:project_sync_repo_test?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(drv)))
	return NewProjectSyncRepository(client), client
}

func TestProjectSync_AdvanceRevision(t *testing.T) {
	repo, client := newProjectSyncTestRepo(t)
	ctx := context.Background()

	// 建项目（幂等）：owner 成员行也在同事务插入。
	project, created, err := repo.CreateProject(ctx, 42, "prj-local-1", "测试项目")
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, int64(0), project.Revision)

	role, err := repo.GetRole(ctx, project.ID, 42)
	require.NoError(t, err)
	require.Equal(t, domain.ProjectRoleOwner, role)

	commit := func(base int64, hash string) (int64, error) {
		rev, _, err := repo.AdvanceRevision(ctx, &service.ProjectSyncCommit{
			ProjectID:    project.ID,
			UserID:       42,
			BaseRevision: base,
			ContentHash:  hash,
			SummaryJSON:  `{"shots":1}`,
			SyncJSON:     `{"version":1}`,
			AccountName:  "owner",
		})
		return rev, err
	}

	// 1. base == 当前 → 接受，revision = 1。
	rev, err := commit(0, "hash-1")
	require.NoError(t, err)
	require.Equal(t, int64(1), rev)

	// 2. 拿旧 base 重放 → 冲突，revision 不变，版本行数不变。
	for i := 0; i < 3; i++ {
		_, err := commit(0, "hash-conflict")
		require.ErrorIs(t, err, service.ErrProjectConflict)
	}
	got, err := repo.GetProject(ctx, project.ID, 42)
	require.NoError(t, err)
	require.Equal(t, int64(1), got.Project.Revision)
	count, err := client.ProjectRevision.Query().Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	// 用正确 base 再提一次 → 接受，revision = 2。
	rev, err = commit(1, "hash-2")
	require.NoError(t, err)
	require.Equal(t, int64(2), rev)

	// 快照正文只有一份，且可按 revision 取回。
	snap, err := repo.GetRevision(ctx, project.ID, 2)
	require.NoError(t, err)
	require.NotNil(t, snap)
	require.Equal(t, "hash-2", snap.ContentHash)
	require.Equal(t, `{"version":1}`, snap.SyncJSON)
}

func TestProjectSync_CreateProjectIdempotent(t *testing.T) {
	repo, _ := newProjectSyncTestRepo(t)
	ctx := context.Background()

	first, created, err := repo.CreateProject(ctx, 7, "prj-same", "第一版名字")
	require.NoError(t, err)
	require.True(t, created)

	second, created, err := repo.CreateProject(ctx, 7, "prj-same", "换个名字不该生效")
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, "第一版名字", second.Name, "幂等命中不应覆盖既有项目名")

	// 不同 owner 可以有相同 clientKey（唯一键带 owner）。
	other, created, err := repo.CreateProject(ctx, 8, "prj-same", "另一个人")
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, first.ID, other.ID)
}

func TestProjectSync_NotMemberGetsNothing(t *testing.T) {
	repo, _ := newProjectSyncTestRepo(t)
	ctx := context.Background()

	project, _, err := repo.CreateProject(ctx, 11, "prj-private", "私有项目")
	require.NoError(t, err)

	got, err := repo.GetProject(ctx, project.ID, 99)
	require.NoError(t, err)
	require.Nil(t, got, "非成员查项目应返回 nil（不泄露存在性）")

	role, err := repo.GetRole(ctx, project.ID, 99)
	require.NoError(t, err)
	require.Empty(t, role)
	// 提交权限由 service 层用 GetRole 拦（viewer/非成员 403/404），
	// repository 层不重复查——那是 L2-C 的验收范围。
}
