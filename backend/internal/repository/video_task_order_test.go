package repository

import (
	"context"
	"database/sql"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "modernc.org/sqlite"
)

func newVideoTaskOrderRepo(t *testing.T) *videoTaskRepository {
	t.Helper()
	db, err := sql.Open("sqlite", "file:video_task_order?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)

	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	driver := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(driver)))
	t.Cleanup(func() { _ = client.Close() })
	return &videoTaskRepository{client: client}
}

func TestVideoTaskListsUseStableNewestOrder(t *testing.T) {
	repo := newVideoTaskOrderRepo(t)
	ctx := context.Background()
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	first, err := repo.Create(ctx, &service.VideoTaskRecord{
		LocalID: "first", UserID: 8, PublicModel: "grok-imagine-video",
		UpstreamModel: "grok-imagine-video", AccountID: 11, Status: "succeeded", CreatedAt: t0,
	})
	require.NoError(t, err)
	second, err := repo.Create(ctx, &service.VideoTaskRecord{
		LocalID: "second", UserID: 8, PublicModel: "grok-imagine-video",
		UpstreamModel: "grok-imagine-video", AccountID: 11, Status: "succeeded", CreatedAt: t0,
	})
	require.NoError(t, err)

	tasks, total, err := repo.ListAdmin(ctx, 0, "", 10, 0)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, tasks, 2)
	require.Equal(t, second.ID, tasks[0].ID)
	require.Equal(t, first.ID, tasks[1].ID)
}
