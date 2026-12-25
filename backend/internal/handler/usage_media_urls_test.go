package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// myMediaURLRecordingRepo 只实现 ListFiltered 的仓储桩。
type myMediaURLRecordingRepo struct {
	service.MediaTaskRepo
	called    bool
	gotFilter service.MediaTaskListFilter
	gotLimit  int
	gotOffset int
	records   []*service.MediaTaskRecord
	total     int
}

func (r *myMediaURLRecordingRepo) ListFiltered(_ context.Context, filter service.MediaTaskListFilter, limit, offset int) ([]*service.MediaTaskRecord, int, error) {
	r.called = true
	r.gotFilter = filter
	r.gotLimit = limit
	r.gotOffset = offset
	return r.records, r.total, nil
}

func newUsageHandlerWithMediaRepo(repo service.MediaTaskRepo) *UsageHandler {
	h := NewUsageHandler(nil, nil, nil, nil)
	if repo != nil {
		h.SetMediaTaskService(service.NewMediaTaskService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil))
	}
	return h
}

func performMyMediaURLs(t *testing.T, h *UsageHandler, rawQuery string, userID int64) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	url := "/api/v1/usage/media-urls"
	if rawQuery != "" {
		url += "?" + rawQuery
	}
	c.Request = httptest.NewRequest(http.MethodGet, url, nil)
	if userID > 0 {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
	}
	h.GetMyMediaURLs(c)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return rec, body
}

func TestGetMyMediaURLsRequiresAuth(t *testing.T) {
	repo := &myMediaURLRecordingRepo{}
	h := newUsageHandlerWithMediaRepo(repo)

	rec, _ := performMyMediaURLs(t, h, "", 0)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.False(t, repo.called)
}

func TestGetMyMediaURLsForcesAuthUserAndFilters(t *testing.T) {
	now := time.Date(2026, 12, 25, 3, 4, 5, 0, time.UTC)
	repo := &myMediaURLRecordingRepo{
		total: 1,
		records: []*service.MediaTaskRecord{{
			ID: 12, LocalID: "vid_12", MediaKind: service.MediaKindVideo,
			UserID: 42, APIKeyID: 7, AccountID: 3, PublicModel: "seedance-2.5",
			UpstreamModel: "seedance-2.5-upstream", UpstreamTaskID: "up-1",
			Status: "succeeded", Resolution: "720p", DurationSec: 5,
			MediaURL:  "https://cdn.example.com/v.mp4",
			CreatedAt: now,
		}},
	}
	h := newUsageHandlerWithMediaRepo(repo)

	// 传入 user_id=999 必须被忽略，只按鉴权主体 UserID=42 查询
	rec, body := performMyMediaURLs(t, h, "user_id=999&page=2&page_size=5&media_kind=image,video&model=seedance-2.5&start_date=2026-12-25&end_date=2026-12-26&timezone=UTC", 42)

	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, repo.called)
	f := repo.gotFilter
	require.Equal(t, int64(42), f.UserID)
	require.Equal(t, []string{"image", "video"}, f.MediaKinds)
	require.Equal(t, "seedance-2.5", f.Model)
	require.True(t, f.OnlyWithURL)
	require.NotNil(t, f.StartTime)
	require.Equal(t, time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), f.StartTime.UTC())
	require.NotNil(t, f.EndTime)
	require.Equal(t, time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), f.EndTime.UTC())
	require.Equal(t, 5, repo.gotLimit)
	require.Equal(t, 5, repo.gotOffset)

	data := body["data"].(map[string]any)
	require.Equal(t, float64(1), data["total"])
	items := data["items"].([]any)
	require.Len(t, items, 1)
	item := items[0].(map[string]any)
	require.Equal(t, "vid_12", item["local_id"])
	require.Equal(t, "video", item["media_kind"])
	require.Equal(t, "seedance-2.5", item["public_model"])
	require.Equal(t, "https://cdn.example.com/v.mp4", item["media_url"])
	require.Equal(t, "2026-12-25T03:04:05Z", item["created_at"])

	// 用户端响应不得泄漏内部字段
	for _, forbidden := range []string{"user_id", "account_id", "upstream_model", "upstream_task_id", "cost_usd", "error_message"} {
		_, exists := item[forbidden]
		require.Falsef(t, exists, "response must not expose %s", forbidden)
	}
}

func TestGetMyMediaURLsReturnsEmptyWhenServiceMissing(t *testing.T) {
	h := newUsageHandlerWithMediaRepo(nil)
	rec, body := performMyMediaURLs(t, h, "", 42)
	require.Equal(t, http.StatusOK, rec.Code)
	data := body["data"].(map[string]any)
	require.Equal(t, float64(0), data["total"])
	require.Empty(t, data["items"])
}

func TestGetMyMediaURLsRejectsInvalidParams(t *testing.T) {
	for _, query := range []string{"only_with_url=maybe", "start_date=2026/12/25", "end_date=bad"} {
		t.Run(query, func(t *testing.T) {
			repo := &myMediaURLRecordingRepo{}
			h := newUsageHandlerWithMediaRepo(repo)
			rec, _ := performMyMediaURLs(t, h, query, 42)
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.False(t, repo.called)
		})
	}
}
