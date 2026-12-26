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

// mediaTaskDetailRecordingRepo 只实现 GetByLocalID 的仓储桩。
type mediaTaskDetailRecordingRepo struct {
	service.MediaTaskRepo
	record *service.MediaTaskRecord
	err    error
	calls  int
}

func (r *mediaTaskDetailRecordingRepo) GetByLocalID(_ context.Context, localID string) (*service.MediaTaskRecord, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}
	if r.record == nil || r.record.LocalID != localID {
		return nil, context.Canceled // 非 not-found，模拟故障；测试明确控制
	}
	return r.record, nil
}

// mediaTaskNotFoundRepo 返回 ent 风格 not found 文案。
type mediaTaskNotFoundRepo struct{ service.MediaTaskRepo }

func (r *mediaTaskNotFoundRepo) GetByLocalID(_ context.Context, _ string) (*service.MediaTaskRecord, error) {
	return nil, errMediaTaskNotFound
}

type mediaTaskErr string

func (e mediaTaskErr) Error() string { return string(e) }

const errMediaTaskNotFound = mediaTaskErr("ent: media_task not found")

func newUsageHandlerWithMediaDetailRepo(repo service.MediaTaskRepo) *UsageHandler {
	h := NewUsageHandler(nil, nil, nil, nil)
	h.SetMediaTaskService(service.NewMediaTaskService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil))
	return h
}

func performMyMediaTaskDetail(t *testing.T, h *UsageHandler, rawQuery string, userID int64) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	url := "/api/v1/usage/media-task-detail"
	if rawQuery != "" {
		url += "?" + rawQuery
	}
	c.Request = httptest.NewRequest(http.MethodGet, url, nil)
	if userID > 0 {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
	}
	h.GetMyMediaTaskDetail(c)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return rec, body
}

func TestGetMyMediaTaskDetailRequiresAuth(t *testing.T) {
	repo := &mediaTaskDetailRecordingRepo{}
	h := newUsageHandlerWithMediaDetailRepo(repo)
	rec, _ := performMyMediaTaskDetail(t, h, "request_id=video-task:vid_1", 0)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Equal(t, 0, repo.calls)
}

func TestGetMyMediaTaskDetailReturnsOwnedTask(t *testing.T) {
	now := time.Date(2026, 12, 26, 8, 5, 7, 0, time.UTC)
	repo := &mediaTaskDetailRecordingRepo{record: &service.MediaTaskRecord{
		ID: 21, LocalID: "vid_21", MediaKind: service.MediaKindVideo,
		UserID: 42, AccountID: 9, PublicModel: "seedance-2.0-mini", UpstreamModel: "seedance-up",
		Status: "succeeded", Resolution: "1080p", DurationSec: 15,
		MediaURL: "https://cdn.example.com/out.mp4",
		RequestBody: map[string]any{
			"model":        "seedance-2.0-mini",
			"prompt":       "anime train in space",
			"duration":     float64(15),
			"aspect_ratio": "16:9",
		},
		CreatedAt: now,
	}}
	h := newUsageHandlerWithMediaDetailRepo(repo)

	rec, body := performMyMediaTaskDetail(t, h, "request_id=video-task:vid_21", 42)
	require.Equal(t, http.StatusOK, rec.Code)
	data := body["data"].(map[string]any)
	require.Equal(t, "vid_21", data["local_id"])
	require.Equal(t, "anime train in space", data["prompt"])
	require.Equal(t, []any{"https://cdn.example.com/out.mp4"}, data["urls"])
	params := data["params"].([]any)
	require.Len(t, params, 2)
	require.Equal(t, "aspect_ratio", params[0].(map[string]any)["key"])
	// 用户端不下发上游模型/账号
	require.NotContains(t, data, "upstream_model")
	require.NotContains(t, data, "account_id")
}

func TestGetMyMediaTaskDetailOtherUsersTaskIs404(t *testing.T) {
	repo := &mediaTaskDetailRecordingRepo{record: &service.MediaTaskRecord{
		ID: 21, LocalID: "vid_21", MediaKind: service.MediaKindVideo, UserID: 7,
		PublicModel: "seedance-2.0-mini", Status: "succeeded",
		RequestBody: map[string]any{"prompt": "secret"},
	}}
	h := newUsageHandlerWithMediaDetailRepo(repo)
	rec, _ := performMyMediaTaskDetail(t, h, "request_id=video-task:vid_21", 42)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.NotContains(t, rec.Body.String(), "secret")
}

func TestGetMyMediaTaskDetailMissingAndNonMediaRequestIDs(t *testing.T) {
	h := newUsageHandlerWithMediaDetailRepo(&mediaTaskNotFoundRepo{})

	rec, _ := performMyMediaTaskDetail(t, h, "request_id=video-task:vid_missing", 42)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// 非媒体任务（普通 token 计费行）不查库直接 404
	rec, _ = performMyMediaTaskDetail(t, h, "request_id=req_abc123", 42)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// 缺 request_id → 400
	rec, _ = performMyMediaTaskDetail(t, h, "", 42)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
