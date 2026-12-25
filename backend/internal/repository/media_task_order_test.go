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

func newMediaTaskOrderRepo(t *testing.T) *mediaTaskRepository {
	t.Helper()
	db, err := sql.Open("sqlite", "file:media_task_order?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)

	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	driver := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(driver)))
	t.Cleanup(func() { _ = client.Close() })
	return &mediaTaskRepository{client: client}
}

func TestMediaTaskListUsesStableNewestOrder(t *testing.T) {
	repo := newMediaTaskOrderRepo(t)
	ctx := context.Background()
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	first, err := repo.Create(ctx, &service.MediaTaskRecord{
		LocalID: "first", MediaKind: service.MediaKindVideo, UserID: 7,
		PublicModel: "seedance-2.5", UpstreamModel: "seedance-2.5", AccountID: 9,
		Status: "processing", CreatedAt: t0,
	})
	require.NoError(t, err)
	second, err := repo.Create(ctx, &service.MediaTaskRecord{
		LocalID: "second", MediaKind: service.MediaKindVideo, UserID: 7,
		PublicModel: "seedance-2.5", UpstreamModel: "seedance-2.5", AccountID: 9,
		Status: "processing", CreatedAt: t0,
	})
	require.NoError(t, err)

	tasks, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{}, 10, 0)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, tasks, 2)
	require.Equal(t, second.ID, tasks[0].ID)
	require.Equal(t, first.ID, tasks[1].ID)

	userTasks, _, err := repo.ListByUserID(ctx, 7, 10, 0)
	require.NoError(t, err)
	require.Len(t, userTasks, 2)
	require.Equal(t, second.ID, userTasks[0].ID)
}
