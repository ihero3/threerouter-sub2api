package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// P2-4 L3-A 成片台账的"过期待确认"清理（设计 §8 风险表口径）。
//
// 这里验的是 SQL 端的两件事：筛选条件（bytes<=0 且 created_at 早于 cutoff）
// 与返回值（被删行的 object_key 要回给 service 删对象）。SQLite 内存库只用来
// 固定条件语义，生产走 PostgreSQL（条件全是通用比较，两端一致）。
func newProjectMediaTestRepo(t *testing.T) (service.ProjectMediaRepository, *ent.Client) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:project_media_repo_test?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(drv)))
	t.Cleanup(func() { _ = client.Close() })
	return NewProjectMediaRepository(client), client
}

func mediaRow(projectID, mediaID, kind string, bytes int64, age time.Duration) *service.ProjectMedia {
	return &service.ProjectMedia{
		ID:        mediaID,
		ProjectID: projectID,
		Kind:      kind,
		ObjectKey: domain.ProjectMediaObjectKey(projectID, mediaID, "mp4"),
		FileName:  mediaID + ".mp4",
		Bytes:     bytes,
		CreatedAt: time.Now().Add(-age),
	}
}

func TestProjectMedia_DeleteStalePending(t *testing.T) {
	repo, _ := newProjectMediaTestRepo(t)
	ctx := context.Background()
	const projectID = "pj_11111111-2222-3333-4444-555555555555"
	const otherProject = "pj_99999999-8888-7777-6666-555555555555"
	ttl := domain.ProjectMediaPendingTTL

	// 三种待确认：超期的成片 / 超期的封面（PruneVideos 管不到 cover），以及刚签的正常行。
	staleVideo := mediaRow(projectID, "pm_stale_video", domain.ProjectMediaKindVideo, 0, ttl+time.Hour)
	staleCover := mediaRow(projectID, "pm_stale_cover", domain.ProjectMediaKindCover, 0, 30*24*time.Hour)
	fresh := mediaRow(projectID, "pm_fresh", domain.ProjectMediaKindVideo, 0, time.Hour)
	// 已确认的老成片：年龄很大但 bytes>0，绝不能被当残留清掉。
	confirmed := mediaRow(projectID, "pm_confirmed", domain.ProjectMediaKindVideo, 4096, 40*24*time.Hour)
	// 别的项目里同样超期的行：清理是按项目的，不能跨项目删。
	foreign := mediaRow(otherProject, "pm_foreign", domain.ProjectMediaKindVideo, 0, ttl+time.Hour)
	for _, row := range []*service.ProjectMedia{staleVideo, staleCover, fresh, confirmed, foreign} {
		require.NoError(t, repo.Create(ctx, row))
	}

	keys, err := repo.DeleteStalePending(ctx, projectID, time.Now().Add(-ttl))
	require.NoError(t, err)
	require.ElementsMatch(t, []string{staleVideo.ObjectKey, staleCover.ObjectKey}, keys)

	for _, gone := range []*service.ProjectMedia{staleVideo, staleCover} {
		row, err := repo.Get(ctx, projectID, gone.ID)
		require.NoError(t, err)
		require.Nil(t, row, "超期待确认行该被删: %s", gone.ID)
	}
	for _, kept := range []*service.ProjectMedia{fresh, confirmed, foreign} {
		row, err := repo.Get(ctx, kept.ProjectID, kept.ID)
		require.NoError(t, err)
		require.NotNil(t, row, "不该被删: %s", kept.ID)
	}

	// 幂等：再清一次不该有东西可删，也不会报错。
	again, err := repo.DeleteStalePending(ctx, projectID, time.Now().Add(-ttl))
	require.NoError(t, err)
	require.Empty(t, again)
}

// 空项目 / 没有残留时也必须返回 (nil, nil)，别让调用方分不清"没东西删"和"出错"。
func TestProjectMedia_DeleteStalePendingNoop(t *testing.T) {
	repo, _ := newProjectMediaTestRepo(t)
	keys, err := repo.DeleteStalePending(context.Background(), "pj_11111111-2222-3333-4444-555555555555", time.Now())
	require.NoError(t, err)
	require.Empty(t, keys)
}
