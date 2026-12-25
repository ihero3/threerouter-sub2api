package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// listRecordingMediaTaskRepo 只实现 ListFiltered 的仓储桩（其余方法走嵌入接口，未调用）。
type listRecordingMediaTaskRepo struct {
	service.MediaTaskRepo
	called    bool
	gotFilter service.MediaTaskListFilter
	gotLimit  int
	gotOffset int
	records   []*service.MediaTaskRecord
	total     int
	err       error
}

func (r *listRecordingMediaTaskRepo) ListFiltered(_ context.Context, filter service.MediaTaskListFilter, limit, offset int) ([]*service.MediaTaskRecord, int, error) {
	r.called = true
	r.gotFilter = filter
	r.gotLimit = limit
	r.gotOffset = offset
	if r.err != nil {
		return nil, 0, r.err
	}
	return r.records, r.total, nil
}

func newMediaTaskAdminListHandler(repo *listRecordingMediaTaskRepo) *MediaTaskAdminHandler {
	svc := service.NewMediaTaskService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	return NewMediaTaskAdminHandler(svc)
}

func performAdminMediaTaskList(t *testing.T, h *MediaTaskAdminHandler, rawQuery string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	url := "/admin/media-tasks"
	if rawQuery != "" {
		url += "?" + rawQuery
	}
	c.Request = httptest.NewRequest(http.MethodGet, url, nil)
	h.List(c)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return rec, body
}

func TestMediaTaskAdminListForwardsAllFiltersAndReturnsMediaURLs(t *testing.T) {
	now := time.Date(2026, 12, 25, 1, 2, 3, 0, time.UTC)
	repo := &listRecordingMediaTaskRepo{
		total: 1,
		records: []*service.MediaTaskRecord{{
			ID: 5, LocalID: "img_1", MediaKind: service.MediaKindImage,
			UserID: 7, APIKeyID: 8, AccountID: 9, PublicModel: "gpt-image-1",
			UpstreamModel: "gpt-image-1", Status: "succeeded",
			MediaURL:  "https://cdn.example.com/a.png",
			MediaURLs: []string{"https://cdn.example.com/a.png", "https://cdn.example.com/b.png"},
			CreatedAt: now, UpdatedAt: now,
		}},
	}
	h := newMediaTaskAdminListHandler(repo)

	rec, body := performAdminMediaTaskList(t, h, "page=2&page_size=10&user_id=7&api_key_id=8&account_id=9&status=succeeded&media_kind=image,video&model=gpt-image-1&start_date=2026-12-25&end_date=2026-12-26&timezone=UTC&only_with_url=true")

	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, repo.called)
	require.Equal(t, 10, repo.gotLimit)
	require.Equal(t, 10, repo.gotOffset)
	f := repo.gotFilter
	require.Equal(t, int64(7), f.UserID)
	require.Equal(t, int64(8), f.APIKeyID)
	require.Equal(t, int64(9), f.AccountID)
	require.Equal(t, "succeeded", f.Status)
	require.Equal(t, "", f.MediaKind)
	require.Equal(t, []string{"image", "video"}, f.MediaKinds)
	require.Equal(t, "gpt-image-1", f.Model)
	require.True(t, f.OnlyWithURL)
	require.NotNil(t, f.StartTime)
	require.Equal(t, time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), f.StartTime.UTC())
	require.NotNil(t, f.EndTime)
	require.Equal(t, time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), f.EndTime.UTC())

	// 响应原样带出多图 media_urls（不丢第二张）
	data := body["data"].(map[string]any)
	require.Equal(t, float64(1), data["total"])
	require.Equal(t, float64(2), data["page"])
	require.Equal(t, float64(10), data["page_size"])
	items := data["items"].([]any)
	require.Len(t, items, 1)
	item := items[0].(map[string]any)
	require.Equal(t, "https://cdn.example.com/a.png", item["media_url"])
	require.Equal(t, []any{"https://cdn.example.com/a.png", "https://cdn.example.com/b.png"}, item["media_urls"])
}

func TestMediaTaskAdminListSingleAndDedupedMediaKind(t *testing.T) {
	repo := &listRecordingMediaTaskRepo{}
	h := newMediaTaskAdminListHandler(repo)

	rec, _ := performAdminMediaTaskList(t, h, "media_kind=image")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "image", repo.gotFilter.MediaKind)
	require.Empty(t, repo.gotFilter.MediaKinds)

	rec, _ = performAdminMediaTaskList(t, h, "media_kind=image,,video,image")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "", repo.gotFilter.MediaKind)
	require.Equal(t, []string{"image", "video"}, repo.gotFilter.MediaKinds)
}

func TestMediaTaskAdminListDefaults(t *testing.T) {
	repo := &listRecordingMediaTaskRepo{}
	h := newMediaTaskAdminListHandler(repo)

	rec, _ := performAdminMediaTaskList(t, h, "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 20, repo.gotLimit)
	require.Equal(t, 0, repo.gotOffset)
	require.False(t, repo.gotFilter.OnlyWithURL)

	// page_size 超上限回落到默认 20
	rec, _ = performAdminMediaTaskList(t, h, "page_size=1000")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, 20, repo.gotLimit)
}

func TestMediaTaskAdminListRejectsInvalidParams(t *testing.T) {
	cases := []string{
		"start_date=2026/12/25",
		"end_date=bad-date",
		"only_with_url=maybe",
	}
	for _, query := range cases {
		t.Run(query, func(t *testing.T) {
			repo := &listRecordingMediaTaskRepo{}
			h := newMediaTaskAdminListHandler(repo)
			rec, _ := performAdminMediaTaskList(t, h, query)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.False(t, repo.called)
		})
	}
}
