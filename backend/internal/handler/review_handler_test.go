package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/routes"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

type fakeReviewRepo struct {
	reviews map[string]*service.Review
	targets map[string][]*service.ReviewTarget
	notes   map[string][]*service.ReviewNote
}

func newFakeReviewRepo() *fakeReviewRepo {
	return &fakeReviewRepo{
		reviews: map[string]*service.Review{},
		targets: map[string][]*service.ReviewTarget{},
		notes:   map[string][]*service.ReviewNote{},
	}
}

func (f *fakeReviewRepo) Create(_ context.Context, r *service.Review) error {
	f.reviews[r.ID] = r
	return nil
}
func (f *fakeReviewRepo) Get(_ context.Context, id string) (*service.Review, error) {
	r, ok := f.reviews[id]
	if !ok {
		return nil, service.ErrReviewNotFound
	}
	return r, nil
}
func (f *fakeReviewRepo) SetProxy(_ context.Context, id, key string, size int64) error {
	r := f.reviews[id]
	r.ProxyKey, r.Bytes = &key, size
	return nil
}
func (f *fakeReviewRepo) SetSubtitleKey(_ context.Context, id, key string) error {
	f.reviews[id].SubtitleKey = &key
	return nil
}
func (f *fakeReviewRepo) SetVttKey(_ context.Context, id, key string) error {
	f.reviews[id].VttKey = &key
	return nil
}
func (f *fakeReviewRepo) SetReady(_ context.Context, id string) error {
	f.reviews[id].Status = domain.ReviewStatusReady
	return nil
}
func (f *fakeReviewRepo) Delete(_ context.Context, id string) error {
	delete(f.reviews, id)
	delete(f.targets, id)
	delete(f.notes, id)
	return nil
}
func (f *fakeReviewRepo) ListByTeam(_ context.Context, teamID int64, _ int) ([]*service.Review, error) {
	out := []*service.Review{}
	for _, r := range f.reviews {
		if r.TeamID == teamID {
			out = append(out, r)
		}
	}
	return out, nil
}
func (f *fakeReviewRepo) ListExpired(_ context.Context, before time.Time) ([]*service.Review, error) {
	return nil, nil
}
func (f *fakeReviewRepo) CreateTargets(_ context.Context, targets []*service.ReviewTarget) error {
	for _, target := range targets {
		f.targets[target.ReviewID] = append(f.targets[target.ReviewID], target)
	}
	return nil
}
func (f *fakeReviewRepo) ListTargets(_ context.Context, id string) ([]*service.ReviewTarget, error) {
	return f.targets[id], nil
}
func (f *fakeReviewRepo) CountNotes(_ context.Context, id string) (int, error) {
	return len(f.notes[id]), nil
}
func (f *fakeReviewRepo) CreateNotes(_ context.Context, notes []*service.ReviewNote) error {
	for _, note := range notes {
		f.notes[note.ReviewID] = append(f.notes[note.ReviewID], note)
	}
	return nil
}
func (f *fakeReviewRepo) ListNotes(_ context.Context, id string) ([]*service.ReviewNote, error) {
	return f.notes[id], nil
}

type fakeReviewBlob struct {
	objects map[string][]byte
}

func newFakeReviewBlob() *fakeReviewBlob { return &fakeReviewBlob{objects: map[string][]byte{}} }

func (f *fakeReviewBlob) PresignProxyUpload(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://s3.example/" + key + "?X-Amz-Signature=fake", nil
}
func (f *fakeReviewBlob) PresignProxyDownload(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://s3.example/" + key + "?X-Amz-Signature=fake", nil
}
func (f *fakeReviewBlob) PutSubtitle(_ context.Context, key string, data []byte) error {
	f.objects[key] = data
	return nil
}
func (f *fakeReviewBlob) GetSubtitle(_ context.Context, key string) ([]byte, error) {
	data, ok := f.objects[key]
	if !ok {
		return nil, service.ErrReviewObjectNotFound
	}
	return data, nil
}
func (f *fakeReviewBlob) StatObject(_ context.Context, key string) (int64, error) {
	data, ok := f.objects[key]
	if !ok {
		return 0, service.ErrReviewObjectNotFound
	}
	return int64(len(data)), nil
}
func (f *fakeReviewBlob) Delete(_ context.Context, key string) error {
	delete(f.objects, key)
	return nil
}

func (f *fakeReviewBlob) HealthCheck(context.Context) error { return nil }

func newTestRouter() (*gin.Engine, *fakeReviewRepo, *fakeReviewBlob) {
	repo, blob := newFakeReviewRepo(), newFakeReviewBlob()
	svc := service.NewReviewService(repo, blob, "https://www.threevideo.com", "https://www.threevideo.com", 2*time.Hour)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		c.Next()
	})
	routes.RegisterReviewRoutes(router, handler.NewReviewHandler(svc, nil), func(c *gin.Context) { c.Next() })
	return router, repo, blob
}

func createPayload() map[string]any {
	return map[string]any{
		"projectName": "测试项目", "timelineId": "tl-1", "timelineName": "第一集",
		"durationMs": 12000, "frameRate": 24,
		"proxy": map[string]any{"width": 640, "height": 360, "bitrateKbps": 800},
		"targets": []map[string]any{
			{"targetKind": "shot", "targetId": "s1", "startMs": 0, "endMs": 3000},
			{"targetKind": "clip", "targetId": "c1", "index": 2, "startMs": 3000, "endMs": 6000},
		},
	}
}

func doRequest(router http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestReviewRoutes_CreateAndFinalize(t *testing.T) {
	payload, _ := json.Marshal(createPayload())
	router, repo, blob := newTestRouter()

	w := doRequest(router, http.MethodPost, "/v1/reviews", string(payload), "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created struct {
		ReviewID        string `json:"reviewId"`
		ReviewURL       string `json:"reviewUrl"`
		UploadURL       string `json:"uploadUrl"`
		UploadExpiresAt string `json:"uploadExpiresAt"`
		ManageToken     string `json:"manageToken"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.True(t, domain.IsValidReviewID(created.ReviewID))
	require.Equal(t, "https://www.threevideo.com/review/"+created.ReviewID, created.ReviewURL)
	require.Contains(t, created.UploadURL, domain.ReviewProxyObjectKey(created.ReviewID))
	require.NotEmpty(t, created.UploadExpiresAt)
	require.True(t, domain.ReviewManageTokenMatches(created.ManageToken, repo.reviews[created.ReviewID].ManageTokenHash))
	require.Len(t, repo.targets[created.ReviewID], 2)
	require.Equal(t, 1, repo.targets[created.ReviewID][0].Idx)
	require.Equal(t, 2, repo.targets[created.ReviewID][1].Idx)

	// 没带 manageToken 写字幕 → 403
	subtitle := "1\n00:00:00,000 --> 00:00:01,000\n你好\n"
	w = doRequest(router, http.MethodPut, "/v1/reviews/"+created.ReviewID+"/subtitle", subtitle, "")
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "BAD_MANAGE_TOKEN")

	// 带 token 写字幕 → 204
	w = doRequest(router, http.MethodPut, "/v1/reviews/"+created.ReviewID+"/subtitle", subtitle, created.ManageToken)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	require.NotEmpty(t, blob.objects[domain.ReviewSubtitleObjectKey(created.ReviewID)])

	// 建包就该把代理对象 key 落库：finalize 与公开读都靠它定位对象，
	// 漏写会让收尾永远 409「还没上传代理视频」（真机踩过）。
	key := domain.ReviewProxyObjectKey(created.ReviewID)
	require.NotNil(t, repo.reviews[created.ReviewID].ProxyKey, "建包必须写入 proxyKey")
	require.Equal(t, key, *repo.reviews[created.ReviewID].ProxyKey)
	require.NoError(t, repo.SetProxy(context.Background(), created.ReviewID, key, 1024))
	w = doRequest(router, http.MethodPost, "/v1/reviews/"+created.ReviewID+"/finalize", "{}", created.ManageToken)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.JSONEq(t, `{"reviewUrl":"`+created.ReviewURL+`"}`, w.Body.String())
	vtt := string(blob.objects[domain.ReviewSubtitleVTTObjectKey(created.ReviewID)])
	require.True(t, strings.HasPrefix(vtt, "WEBVTT\n\n1\n00:00:00.000 --> 00:00:01.000"), vtt)
	require.Equal(t, domain.ReviewStatusReady, repo.reviews[created.ReviewID].Status)

	// 公开读：媒体地址现签，不落库
	w = doRequest(router, http.MethodGet, "/v1/reviews/"+created.ReviewID, "", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var detail struct {
		Media map[string]string `json:"media"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &detail))
	require.Contains(t, detail.Media["proxyUrl"], "X-Amz-Signature=fake")
	require.Equal(t, "https://www.threevideo.com/v1/reviews/"+created.ReviewID+"/subtitle.vtt", detail.Media["vttUrl"])

	// 字幕走同源 Go 中转，不走 presigned GET（浏览器 <track> 会撞 S3 CORS）
	w = doRequest(router, http.MethodGet, "/v1/reviews/"+created.ReviewID+"/subtitle.vtt", "", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Contains(t, w.Header().Get("Content-Type"), "text/vtt")
	require.Equal(t, vtt, w.Body.String())
}

func TestReviewRoutes_ValidationAndNotes(t *testing.T) {
	router, repo, _ := newTestRouter()

	// 缺字段 → 422
	bad := map[string]any{"projectName": "", "timelineId": "", "timelineName": ""}
	body, _ := json.Marshal(bad)
	w := doRequest(router, http.MethodPost, "/v1/reviews", string(body), "")
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	require.Contains(t, w.Body.String(), "MISSING_FIELD")

	// 正常建包 + 随包评论（含一条拒收）
	payload := createPayload()
	payload["notes"] = []map[string]any{
		{"targetKind": "shot", "targetId": "s1", "author": "甲", "body": "第一条"},
		{"targetKind": "shot", "targetId": "not-there", "body": "第二条"},
	}
	body, _ = json.Marshal(payload)
	w = doRequest(router, http.MethodPost, "/v1/reviews", string(body), "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var created struct {
		ReviewID string `json:"reviewId"`
		Import   struct {
			Imported int `json:"imported"`
			Skipped  []struct {
				Reason string `json:"reason"`
			} `json:"skipped"`
		} `json:"import"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.Equal(t, 1, created.Import.Imported)
	require.Len(t, created.Import.Skipped, 1)
	require.Equal(t, "unknown-target", created.Import.Skipped[0].Reason)

	// 公开留言 → 201（即便还没 ready，也能先测端点；这里先把状态推到 ready）
	repo.reviews[created.ReviewID].Status = domain.ReviewStatusReady
	w = doRequest(router, http.MethodPost, "/v1/reviews/"+created.ReviewID+"/notes",
		`{"targetKind":"timeline","body":"网页留言","resolved":true}`, "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var noteResponse struct {
		Note map[string]any `json:"note"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &noteResponse))
	require.Equal(t, "网页留言", noteResponse.Note["body"])
	_, hasResolved := noteResponse.Note["resolved"]
	require.False(t, hasResolved, "网页留言不能标记已解决")

	// 空留言 → 422 + 六串原因
	w = doRequest(router, http.MethodPost, "/v1/reviews/"+created.ReviewID+"/notes",
		`{"targetKind":"timeline","body":"  "}`, "")
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
	require.Contains(t, w.Body.String(), `"reason":"empty-body"`)

	// notes.json 回收：两条评论都在
	w = doRequest(router, http.MethodGet, "/v1/reviews/"+created.ReviewID+"/notes.json", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	var list struct {
		Notes []map[string]any `json:"notes"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Notes, 2)

	// 删除需要 token
	w = doRequest(router, http.MethodDelete, "/v1/reviews/"+created.ReviewID, "", "")
	require.Equal(t, http.StatusForbidden, w.Code)
}

func TestReviewRoutes_NotFound(t *testing.T) {
	router, _, _ := newTestRouter()
	w := doRequest(router, http.MethodGet, "/v1/reviews/rv_bad", "", "")
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Contains(t, w.Body.String(), "REVIEW_NOT_FOUND")
}

func TestReviewError_As(t *testing.T) {
	err := service.NewReviewError(http.StatusConflict, "NO_PROXY", "还没上传")
	var reviewErr *service.ReviewError
	require.True(t, errors.As(err, &reviewErr))
	require.Equal(t, "NO_PROXY", reviewErr.Code)
}

// 面板用例：只覆盖本轮新增的列表与删除，其余方法用嵌入接口顶住，避免假实现膨胀。
type fakeReviewTeamService struct {
	service.TeamService
	teams []*service.Team
}

func (f *fakeReviewTeamService) ListTeams(context.Context, int64) ([]*service.Team, error) {
	return f.teams, nil
}

type fakeReviewTeamMemberRepo struct {
	service.TeamMemberRepository
	role string
}

func (f *fakeReviewTeamMemberRepo) GetByTeamAndUser(context.Context, int64, int64) (*service.TeamMember, error) {
	return &service.TeamMember{Status: "active", Role: f.role}, nil
}

func newPanelTestRouter(role string) (*gin.Engine, *fakeReviewRepo) {
	repo, blob := newFakeReviewRepo(), newFakeReviewBlob()
	svc := service.NewReviewService(repo, blob, "https://www.threevideo.com", "https://www.threevideo.com", 2*time.Hour)
	teams := &fakeReviewTeamService{teams: []*service.Team{{ID: 7, Name: "制作组"}}}
	h := handler.NewReviewHandler(svc, teams)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
		c.Next()
	})
	routes.RegisterReviewPanelRoutes(router.Group("/api/v1"), h, func(c *gin.Context) { c.Next() },
		&fakeReviewTeamMemberRepo{role: role})
	return router, repo
}

func TestReviewPanel_ListAndDelete(t *testing.T) {
	router, repo := newPanelTestRouter("admin")
	review := &service.Review{
		ID: domain.NewReviewID(), ProjectName: "测试项目", TimelineName: "第一集",
		Status: domain.ReviewStatusReady, TeamID: 7, OwnerUserID: 42,
		CreatedAt: time.Now().Add(-time.Hour), ExpiresAt: time.Now().Add(time.Hour),
	}
	require.NoError(t, repo.Create(context.Background(), review))

	w := doRequest(router, http.MethodGet, "/api/v1/team/reviews", "", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var listed struct {
		Data struct {
			Items []struct {
				ReviewID  string `json:"reviewId"`
				TeamID    int64  `json:"teamId"`
				NoteCount int    `json:"noteCount"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listed))
	require.Len(t, listed.Data.Items, 1)
	require.Equal(t, review.ID, listed.Data.Items[0].ReviewID)
	require.Equal(t, int64(7), listed.Data.Items[0].TeamID)

	// 非本团队 team_id → 拒绝，审片还在
	w = doRequest(router, http.MethodDelete, "/api/v1/team/reviews/"+review.ID+"?team_id=8", "", "")
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Contains(t, repo.reviews, review.ID)

	// 团队管理员 + 正确 team_id → 删除
	w = doRequest(router, http.MethodDelete, "/api/v1/team/reviews/"+review.ID+"?team_id=7", "", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotContains(t, repo.reviews, review.ID)
}

func TestReviewPanel_DeleteRequiresAdmin(t *testing.T) {
	router, repo := newPanelTestRouter("member")
	review := &service.Review{
		ID: domain.NewReviewID(), ProjectName: "测试项目", TimelineName: "第一集",
		Status: domain.ReviewStatusReady, TeamID: 7,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}
	require.NoError(t, repo.Create(context.Background(), review))

	w := doRequest(router, http.MethodDelete, "/api/v1/team/reviews/"+review.ID+"?team_id=7", "", "")
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Contains(t, repo.reviews, review.ID)
}
