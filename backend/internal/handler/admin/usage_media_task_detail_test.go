package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type adminDetailRepo struct {
	service.MediaTaskRepo
	record *service.MediaTaskRecord
}

func (r *adminDetailRepo) GetByLocalID(_ context.Context, localID string) (*service.MediaTaskRecord, error) {
	if r.record == nil || r.record.LocalID != localID {
		return nil, errAdminDetailNotFound
	}
	return r.record, nil
}

type errAdminDetail string

func (e errAdminDetail) Error() string { return string(e) }

const errAdminDetailNotFound = errAdminDetail("ent: media_task not found")

func TestAdminGetMediaTaskDetailIgnoresOwnerAndCarriesTriageFields(t *testing.T) {
	repo := &adminDetailRepo{record: &service.MediaTaskRecord{
		ID: 5, LocalID: "vid_5", MediaKind: service.MediaKindVideo, UserID: 77,
		AccountID: 3, PublicModel: "seedance-2.0-mini", UpstreamModel: "seedance-up-1",
		UpstreamTaskID: "up-9", Status: "succeeded",
		MediaURL:    "https://cdn.example.com/5.mp4",
		RequestBody: map[string]any{"prompt": "p", "aspect_ratio": "16:9"},
	}}
	svc := service.NewMediaTaskService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := NewUsageHandler(nil, nil, nil, nil)
	h.SetMediaTaskService(svc)

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage/media-task-detail?request_id=video-task:vid_5", nil)
	h.GetMediaTaskDetail(c)

	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	data := body["data"].(map[string]any)
	require.Equal(t, "p", data["prompt"])
	require.Equal(t, float64(77), data["user_id"])
	require.Equal(t, float64(3), data["account_id"])
	require.Equal(t, "seedance-up-1", data["upstream_model"])
	require.Equal(t, "up-9", data["upstream_task_id"])
}

func TestAdminGetMediaTaskDetailCarriesSanitizedErrorMessageOnFailure(t *testing.T) {
	repo := &adminDetailRepo{record: &service.MediaTaskRecord{
		ID: 6, LocalID: "vid_6", MediaKind: service.MediaKindVideo, UserID: 77,
		AccountID: 3, PublicModel: "seedance-2.0-mini", UpstreamModel: "seedance-up-1",
		Status:       "failed",
		ErrorMessage: `{"error":{"message":"reference image must be a public URL, key sk-secret1234567890"}}`,
		RequestBody:  map[string]any{"prompt": "p", "aspect_ratio": "16:9"},
	}}
	svc := service.NewMediaTaskService(repo, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := NewUsageHandler(nil, nil, nil, nil)
	h.SetMediaTaskService(svc)

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage/media-task-detail?request_id=video-task:vid_6", nil)
	h.GetMediaTaskDetail(c)

	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	data := body["data"].(map[string]any)
	require.Equal(t, "failed", data["status"])
	msg := data["error_message"].(string)
	require.Contains(t, msg, "reference image must be a public URL")
	// 密钥形态片段必须被脱敏，不能透出上游原文
	require.NotContains(t, msg, "sk-secret1234567890")
}

func TestAdminGetMediaTaskDetailNotFoundAndBadRequest(t *testing.T) {
	h := NewUsageHandler(nil, nil, nil, nil)
	h.SetMediaTaskService(service.NewMediaTaskService(&adminDetailRepo{}, nil, nil, nil, nil, nil, nil, nil, nil, nil))
	gin.SetMode(gin.TestMode)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage/media-task-detail?request_id=video-task:nope", nil)
	h.GetMediaTaskDetail(c)
	require.Equal(t, http.StatusNotFound, rec.Code)

	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage/media-task-detail?request_id=req_plain", nil)
	h.GetMediaTaskDetail(c)
	require.Equal(t, http.StatusNotFound, rec.Code)

	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/usage/media-task-detail", nil)
	h.GetMediaTaskDetail(c)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
