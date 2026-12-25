package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// newMediaTaskFilterRepo 复用 order 测试的 sqlite 内存库构造（独立 dsn，避免共享缓存串数据）。
func newMediaTaskFilterRepo(t *testing.T) *mediaTaskRepository {
	t.Helper()
	return newMediaTaskOrderRepo(t)
}

// seedMediaTaskFilterFixtures 造 5 条覆盖各筛选维度的任务：
//
//	A: user1 image  model m1 succeeded 有 URL  apiKey10 account100
//	B: user2 video  model m1 succeeded 有 URL  apiKey11 account100
//	C: user1 video  model m2 succeeded 有 URL  apiKey10 account101
//	D: user1 image  model m1 failed    无 URL  apiKey10 account100
//	E: user3 audio  model m3 succeeded 有 URL  apiKey11 account101
func seedMediaTaskFilterFixtures(t *testing.T, repo *mediaTaskRepository) map[string]int64 {
	t.Helper()
	ctx := context.Background()

	specs := []struct {
		key       string
		localID   string
		kind      string
		userID    int64
		apiKeyID  int64
		accountID int64
		model     string
		status    string
		mediaURL  string
		mediaURLs []string
	}{
		{"A", "img_a", string(service.MediaKindImage), 1, 10, 100, "m1", "succeeded", "https://cdn/a.png", []string{"https://cdn/a.png", "https://cdn/a2.png"}},
		{"B", "vid_b", string(service.MediaKindVideo), 2, 11, 100, "m1", "succeeded", "https://cdn/b.mp4", nil},
		{"C", "vid_c", string(service.MediaKindVideo), 1, 10, 101, "m2", "succeeded", "https://cdn/c.mp4", nil},
		{"D", "img_d", string(service.MediaKindImage), 1, 10, 100, "m1", "failed", "", nil},
		{"E", "aud_e", string(service.MediaKindAudio), 3, 11, 101, "m3", "succeeded", "https://cdn/e.mp3", nil},
	}

	ids := make(map[string]int64, len(specs))
	for _, s := range specs {
		rec, err := repo.Create(ctx, &service.MediaTaskRecord{
			LocalID:       s.localID,
			MediaKind:     service.MediaKind(s.kind),
			UserID:        s.userID,
			APIKeyID:      s.apiKeyID,
			AccountID:     s.accountID,
			PublicModel:   s.model,
			UpstreamModel: s.model,
			Status:        s.status,
			MediaURL:      s.mediaURL,
			MediaURLs:     s.mediaURLs,
		})
		require.NoError(t, err)
		ids[s.key] = rec.ID
	}
	return ids
}

func collectLocalIDs(records []*service.MediaTaskRecord) []string {
	out := make([]string, 0, len(records))
	for _, r := range records {
		out = append(out, r.LocalID)
	}
	return out
}

func TestMediaTaskListFilteredPredicates(t *testing.T) {
	repo := newMediaTaskFilterRepo(t)
	ids := seedMediaTaskFilterFixtures(t, repo)
	ctx := context.Background()

	t.Run("only_with_url excludes empty media_url", func(t *testing.T) {
		records, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{OnlyWithURL: true}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 4, total)
		require.ElementsMatch(t, []string{"img_a", "vid_b", "vid_c", "aud_e"}, collectLocalIDs(records))
	})

	t.Run("single media_kind", func(t *testing.T) {
		records, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{MediaKind: string(service.MediaKindImage)}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 2, total)
		require.ElementsMatch(t, []string{"img_a", "img_d"}, collectLocalIDs(records))
	})

	t.Run("multiple media_kinds", func(t *testing.T) {
		records, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{
			MediaKinds: []string{string(service.MediaKindImage), string(service.MediaKindVideo)},
		}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 4, total)
		require.ElementsMatch(t, []string{"img_a", "vid_b", "vid_c", "img_d"}, collectLocalIDs(records))
	})

	t.Run("user / api_key / account / model / status", func(t *testing.T) {
		_, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{UserID: 1}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 3, total)

		_, total, err = repo.ListFiltered(ctx, service.MediaTaskListFilter{APIKeyID: 11}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 2, total)

		records, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{AccountID: 101}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 2, total)
		require.ElementsMatch(t, []string{"vid_c", "aud_e"}, collectLocalIDs(records))

		records, total, err = repo.ListFiltered(ctx, service.MediaTaskListFilter{Model: " m1 "}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 3, total)
		require.ElementsMatch(t, []string{"img_a", "vid_b", "img_d"}, collectLocalIDs(records))

		records, total, err = repo.ListFiltered(ctx, service.MediaTaskListFilter{Status: "succeeded"}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 4, total)
		require.ElementsMatch(t, []string{"img_a", "vid_b", "vid_c", "aud_e"}, collectLocalIDs(records))
	})

	t.Run("combined filters used by URL tab", func(t *testing.T) {
		records, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{
			UserID:      1,
			MediaKinds:  []string{string(service.MediaKindImage), string(service.MediaKindVideo)},
			OnlyWithURL: true,
		}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 2, total)
		require.ElementsMatch(t, []string{"img_a", "vid_c"}, collectLocalIDs(records))
	})

	t.Run("pagination keeps stable newest-first order", func(t *testing.T) {
		all, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{}, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 5, total)
		require.Len(t, all, 5)

		page1, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{}, 2, 0)
		require.NoError(t, err)
		require.Equal(t, 5, total)
		require.Len(t, page1, 2)

		page2, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{}, 2, 2)
		require.NoError(t, err)
		require.Equal(t, 5, total)
		require.Len(t, page2, 2)

		// 全量顺序 = id desc（同一 created_at 时按 id 兜底）
		require.Equal(t, all[0].ID, page1[0].ID)
		require.Equal(t, all[1].ID, page1[1].ID)
		require.Equal(t, all[2].ID, page2[0].ID)
		require.Equal(t, all[3].ID, page2[1].ID)
	})

	t.Run("media_urls jsonb round-trips", func(t *testing.T) {
		rec, err := repo.GetByID(ctx, ids["A"])
		require.NoError(t, err)
		require.Equal(t, []string{"https://cdn/a.png", "https://cdn/a2.png"}, rec.MediaURLs)
		require.Equal(t, "https://cdn/a.png", rec.MediaURL)
	})
}

func TestMediaTaskListFilteredTimeRange(t *testing.T) {
	repo := newMediaTaskFilterRepo(t)
	ctx := context.Background()

	first, err := repo.Create(ctx, &service.MediaTaskRecord{
		LocalID: "before", MediaKind: service.MediaKindImage, UserID: 1,
		PublicModel: "m1", UpstreamModel: "m1", AccountID: 1, Status: "succeeded",
		MediaURL: "https://cdn/before.png",
	})
	require.NoError(t, err)

	// 给 sqlite 的 created_at 留出可区分的时间间隔
	time.Sleep(15 * time.Millisecond)
	cut := time.Now()
	time.Sleep(15 * time.Millisecond)

	second, err := repo.Create(ctx, &service.MediaTaskRecord{
		LocalID: "after", MediaKind: service.MediaKindImage, UserID: 1,
		PublicModel: "m1", UpstreamModel: "m1", AccountID: 1, Status: "succeeded",
		MediaURL: "https://cdn/after.png",
	})
	require.NoError(t, err)

	// 半开区间 [cut, +∞) 只包含 after
	records, total, err := repo.ListFiltered(ctx, service.MediaTaskListFilter{StartTime: &cut}, 20, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, second.ID, records[0].ID)

	// (-∞, cut) 只包含 before
	records, total, err = repo.ListFiltered(ctx, service.MediaTaskListFilter{EndTime: &cut}, 20, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, records, 1)
	require.Equal(t, first.ID, records[0].ID)

	// 同时给出上下界命中区间内全部
	start, end := first.CreatedAt, second.CreatedAt.Add(time.Minute)
	records, total, err = repo.ListFiltered(ctx, service.MediaTaskListFilter{StartTime: &start, EndTime: &end}, 20, 0)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, records, 2)
}
