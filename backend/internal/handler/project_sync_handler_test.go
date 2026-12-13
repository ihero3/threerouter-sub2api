package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/routes"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 假仓储只实现 L2-C 编排需要的语义：乐观锁、角色、版本裁剪。
// 这里刻意不接 DB——端点映射/状态码/错误体必须能被独立钉死。
type fakeProjectSyncRepo struct {
	projects  map[string]*service.Project
	roles     map[string]map[int64]string
	revisions map[string][]*service.ProjectRevision
}

func newFakeProjectSyncRepo() *fakeProjectSyncRepo {
	return &fakeProjectSyncRepo{
		projects:  map[string]*service.Project{},
		roles:     map[string]map[int64]string{},
		revisions: map[string][]*service.ProjectRevision{},
	}
}

func (r *fakeProjectSyncRepo) CreateProject(_ context.Context, ownerUserID int64, clientKey, name string) (*service.Project, bool, error) {
	for _, p := range r.projects {
		if p.OwnerUserID == ownerUserID && p.ClientKey == clientKey {
			return p, false, nil
		}
	}
	p := &service.Project{
		ID:          fmt.Sprintf("pj_%d", len(r.projects)+1),
		OwnerUserID: ownerUserID,
		ClientKey:   clientKey,
		Name:        name,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	r.projects[p.ID] = p
	if r.roles[p.ID] == nil {
		r.roles[p.ID] = map[int64]string{}
	}
	r.roles[p.ID][ownerUserID] = domain.ProjectRoleOwner
	return p, true, nil
}

func (r *fakeProjectSyncRepo) ListProjectsByUser(ctx context.Context, userID int64) ([]*service.ProjectWithRole, error) {
	out := []*service.ProjectWithRole{}
	for _, p := range r.projects {
		if role := r.roles[p.ID][userID]; role != "" {
			out = append(out, &service.ProjectWithRole{Project: p, Role: role})
		}
	}
	return out, nil
}

func (r *fakeProjectSyncRepo) GetProject(ctx context.Context, projectID string, userID int64) (*service.ProjectWithRole, error) {
	p := r.projects[projectID]
	if p == nil {
		return nil, nil
	}
	role := r.roles[projectID][userID]
	if role == "" {
		return nil, nil
	}
	return &service.ProjectWithRole{Project: p, Role: role}, nil
}

func (r *fakeProjectSyncRepo) GetRole(ctx context.Context, projectID string, userID int64) (string, error) {
	return r.roles[projectID][userID], nil
}

func (r *fakeProjectSyncRepo) AdvanceRevision(ctx context.Context, in *service.ProjectSyncCommit) (int64, *service.ProjectRevision, error) {
	if in == nil || in.BaseRevision < 0 {
		return 0, nil, service.ErrProjectRevisionInvalid
	}
	p := r.projects[in.ProjectID]
	if p == nil {
		return 0, nil, service.ErrProjectNotFound
	}
	if p.Revision != in.BaseRevision {
		return 0, nil, service.ErrProjectConflict
	}
	p.Revision++
	p.UpdatedAt = time.Now()
	rev := &service.ProjectRevision{
		ID:          fmt.Sprintf("pr_%d", p.Revision),
		ProjectID:   p.ID,
		Revision:    p.Revision,
		ContentHash: in.ContentHash,
		SummaryJSON: in.SummaryJSON,
		SyncJSON:    in.SyncJSON,
		AccountName: in.AccountName,
		CreatedAt:   time.Now(),
	}
	list := append(r.revisions[p.ID], rev)
	if len(list) > domain.ProjectRevisionKeep {
		list = list[len(list)-domain.ProjectRevisionKeep:]
	}
	r.revisions[p.ID] = list
	return p.Revision, rev, nil
}

func (r *fakeProjectSyncRepo) GetRevision(ctx context.Context, projectID string, revision int64) (*service.ProjectRevision, error) {
	for _, rev := range r.revisions[projectID] {
		if rev.Revision == revision {
			return rev, nil
		}
	}
	return nil, nil
}

func (r *fakeProjectSyncRepo) LatestRevision(ctx context.Context, projectID string) (*service.ProjectRevision, error) {
	list := r.revisions[projectID]
	if len(list) == 0 {
		return nil, nil
	}
	return list[len(list)-1], nil
}

func (r *fakeProjectSyncRepo) ListRecentRevisions(ctx context.Context, projectID string, limit int) ([]*service.ProjectRevision, error) {
	list := r.revisions[projectID]
	out := make([]*service.ProjectRevision, 0, limit)
	for i := len(list) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, list[i])
	}
	return out, nil
}

func (r *fakeProjectSyncRepo) AddMember(ctx context.Context, projectID string, userID int64, role string) error {
	if r.roles[projectID] == nil {
		r.roles[projectID] = map[int64]string{}
	}
	if r.roles[projectID][userID] == "" {
		r.roles[projectID][userID] = role
	}
	return nil
}

type fakeProjectSyncUsers struct {
	byID    map[int64]*service.User
	byEmail map[string]*service.User
}

func (u *fakeProjectSyncUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	return u.byID[id], nil
}

func (u *fakeProjectSyncUsers) GetByEmail(_ context.Context, email string) (*service.User, error) {
	return u.byEmail[email], nil
}

func newProjectSyncRouter() (*gin.Engine, *fakeProjectSyncRepo) {
	repo := newFakeProjectSyncRepo()
	users := &fakeProjectSyncUsers{
		byID: map[int64]*service.User{1: {ID: 1, Username: "alice", Email: "alice@example.com"}},
		byEmail: map[string]*service.User{
			"editor@example.com": {ID: 2, Username: "editor", Email: "editor@example.com"},
			"viewer@example.com": {ID: 3, Username: "viewer", Email: "viewer@example.com"},
		},
	}
	svc := service.NewProjectSyncService(repo, users)
	router := gin.New()
	// 测试里的 jwtAuth 替身：没登录态就 401，证明六个端点都过了中间件。
	jwtAuth := func(c *gin.Context) {
		if raw := c.GetHeader("X-Test-User"); raw != "" {
			var userID int64
			if _, err := fmt.Sscan(raw, &userID); err == nil && userID > 0 {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
			}
		}
		c.Next()
	}
	routes.RegisterProjectSyncRoutes(
		router,
		handler.NewProjectSyncHandler(svc),
		handler.NewProjectMediaHandler(nil),
		jwtAuth,
	)
	return router, repo
}

func projectSyncRequest(t *testing.T, router http.Handler, method, path, body string, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if userID > 0 {
		req.Header.Set("X-Test-User", fmt.Sprint(userID))
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func createProject(t *testing.T, router http.Handler, userID int64, clientKey string) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"name":"测试项目","clientKey":%q}`, clientKey)
	return projectSyncRequest(t, router, http.MethodPost, "/v1/projects", body, userID)
}

func decodeJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), "body=%s", w.Body.String())
	return out
}

func TestProjectSyncRoutes_CreateIdempotentAndList(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newProjectSyncRouter()

	first := createProject(t, router, 1, "prj-local-1")
	require.Equal(t, http.StatusCreated, first.Code, first.Body.String())
	project := decodeJSON(t, first)["project"].(map[string]any)
	require.Equal(t, "owner", project["role"])
	require.EqualValues(t, 0, project["latestRevision"])
	require.Contains(t, project, "id")
	require.NotContains(t, project, "updatedAt", "建项目响应不带 updatedAt")

	second := createProject(t, router, 1, "prj-local-1")
	require.Equal(t, http.StatusOK, second.Code, "同 clientKey 重复建项目必须幂等返回 200")
	require.Equal(t, project["id"], decodeJSON(t, second)["project"].(map[string]any)["id"])

	list := projectSyncRequest(t, router, http.MethodGet, "/v1/projects", "", 1)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	items := decodeJSON(t, list)["projects"].([]any)
	require.Len(t, items, 1)
	item := items[0].(map[string]any)
	require.Equal(t, "prj-local-1", item["clientKey"], "列表必须带 clientKey 才能反查远端 id")
	require.Contains(t, item, "updatedAt")
}

func TestProjectSyncRoutes_CommitPullAndNotModified(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, repo := newProjectSyncRouter()
	created := decodeJSON(t, createProject(t, router, 1, "prj-local-1"))["project"].(map[string]any)
	id := created["id"].(string)
	body := `{"baseRevision":0,"contentHash":"sha-1","summary":{"shots":2},"syncJson":"{\"v\":1}"}`

	commit := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync", body, 1)
	require.Equal(t, http.StatusOK, commit.Code, commit.Body.String())
	require.EqualValues(t, 1, decodeJSON(t, commit)["revision"])

	pull := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/"+id+"/sync", "", 1)
	require.Equal(t, http.StatusOK, pull.Code, pull.Body.String())
	snapshot := decodeJSON(t, pull)
	require.EqualValues(t, 1, snapshot["revision"])
	require.Equal(t, `{"v":1}`, snapshot["syncJson"])
	require.Equal(t, "alice", snapshot["accountName"], "署名必须来自登录用户，不采信客户端")
	require.NotEqual(t, "0", snapshot["contentHash"])

	cached := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/"+id+"/sync?revision=1", "", 1)
	require.Equal(t, http.StatusNotModified, cached.Code)
	require.Empty(t, cached.Body.String())

	revisions := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/"+id+"/revisions", "", 1)
	require.Equal(t, http.StatusOK, revisions.Code)
	items := decodeJSON(t, revisions)["revisions"].([]any)
	require.Len(t, items, 1)
	require.NotContains(t, items[0].(map[string]any), "syncJson", "版本列表不带正文")
	require.Len(t, repo.revisions[id], 1)
}

func TestProjectSyncRoutes_ConflictCarriesRemoteSyncJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, repo := newProjectSyncRouter()
	id := decodeJSON(t, createProject(t, router, 1, "prj-local-1"))["project"].(map[string]any)["id"].(string)
	require.Equal(t, http.StatusOK, projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync",
		`{"baseRevision":0,"contentHash":"sha-1","summary":{"shots":1},"syncJson":"remote-v1"}`, 1).Code)

	stale := `{"baseRevision":0,"contentHash":"sha-yours","summary":{"shots":9},"syncJson":"yours"}`
	for i := 0; i < 3; i++ {
		w := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync", stale, 1)
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		body := decodeJSON(t, w)
		require.Equal(t, "SYNC_CONFLICT", body["error"].(map[string]any)["code"])
		current := body["current"].(map[string]any)
		require.EqualValues(t, 1, current["revision"])
		require.Equal(t, "remote-v1", current["syncJson"], "P.3 字段级差异必须有远端正文")
		require.Equal(t, "sha-1", current["contentHash"])
		yours := body["yours"].(map[string]any)
		require.EqualValues(t, 9, yours["summary"].(map[string]any)["shots"])
		require.EqualValues(t, 1, repo.projects[id].Revision, "冲突重放不改变远端版本")
	}

	retry := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync",
		`{"baseRevision":1,"contentHash":"sha-2","summary":{"shots":3},"syncJson":"next"}`, 1)
	require.Equal(t, http.StatusOK, retry.Code, retry.Body.String())
	require.EqualValues(t, 2, decodeJSON(t, retry)["revision"])
}

func TestProjectSyncRoutes_PermissionsAndMemberManagement(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newProjectSyncRouter()
	id := decodeJSON(t, createProject(t, router, 1, "prj-local-1"))["project"].(map[string]any)["id"].(string)

	addEditor := projectSyncRequest(t, router, http.MethodPost, "/v1/projects/"+id+"/members",
		`{"email":"editor@example.com","role":"editor"}`, 1)
	require.Equal(t, http.StatusOK, addEditor.Code, addEditor.Body.String())
	require.Equal(t, "editor", decodeJSON(t, addEditor)["member"].(map[string]any)["role"])
	addViewer := projectSyncRequest(t, router, http.MethodPost, "/v1/projects/"+id+"/members",
		`{"email":"viewer@example.com","role":"viewer"}`, 1)
	require.Equal(t, http.StatusOK, addViewer.Code)

	commit := `{"baseRevision":0,"contentHash":"sha-1","summary":{"shots":1},"syncJson":"{}"}`
	viewerCommit := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync", commit, 3)
	require.Equal(t, http.StatusForbidden, viewerCommit.Code)
	require.Equal(t, "FORBIDDEN_ROLE", decodeJSON(t, viewerCommit)["error"].(map[string]any)["code"])

	editorCommit := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync", commit, 2)
	require.Equal(t, http.StatusOK, editorCommit.Code, editorCommit.Body.String())

	editorManage := projectSyncRequest(t, router, http.MethodPost, "/v1/projects/"+id+"/members",
		`{"email":"nobody@example.com","role":"viewer"}`, 2)
	require.Equal(t, http.StatusForbidden, editorManage.Code)

	unknownEmail := projectSyncRequest(t, router, http.MethodPost, "/v1/projects/"+id+"/members",
		`{"email":"nobody@example.com","role":"viewer"}`, 1)
	require.Equal(t, http.StatusNotFound, unknownEmail.Code)
	require.Equal(t, "USER_NOT_FOUND", decodeJSON(t, unknownEmail)["error"].(map[string]any)["code"])

	outsider := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/"+id+"/sync", "", 4)
	require.Equal(t, http.StatusNotFound, outsider.Code, "非成员 GET 必须 404，不泄露存在性")
	require.Equal(t, "PROJECT_NOT_FOUND", decodeJSON(t, outsider)["error"].(map[string]any)["code"])
}

func TestProjectSyncRoutes_ValidationAndSize(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, _ := newProjectSyncRouter()

	noClientKey := projectSyncRequest(t, router, http.MethodPost, "/v1/projects", `{"name":"x"}`, 1)
	require.Equal(t, http.StatusUnprocessableEntity, noClientKey.Code)
	require.Equal(t, "MISSING_FIELD", decodeJSON(t, noClientKey)["error"].(map[string]any)["code"])

	id := decodeJSON(t, createProject(t, router, 1, "prj-local-1"))["project"].(map[string]any)["id"].(string)
	noBase := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync",
		`{"summary":{"shots":1},"syncJson":"{}"}`, 1)
	require.Equal(t, http.StatusUnprocessableEntity, noBase.Code, "缺 baseRevision 不能当 0")
	noSummary := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync",
		`{"baseRevision":0,"syncJson":"{}"}`, 1)
	require.Equal(t, http.StatusUnprocessableEntity, noSummary.Code)

	tooLarge := fmt.Sprintf(`{"baseRevision":0,"summary":{"shots":1},"syncJson":%q}`, strings.Repeat("x", 2*1024*1024+1))
	oversized := projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync", tooLarge, 1)
	require.Equal(t, http.StatusRequestEntityTooLarge, oversized.Code)
	require.Equal(t, "SYNC_TOO_LARGE", decodeJSON(t, oversized)["error"].(map[string]any)["code"])

	badRevision := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/"+id+"/sync?revision=abc", "", 1)
	require.Equal(t, http.StatusUnprocessableEntity, badRevision.Code)

	anonymous := projectSyncRequest(t, router, http.MethodGet, "/v1/projects", "", 0)
	require.Equal(t, http.StatusUnauthorized, anonymous.Code)
	require.Equal(t, "UNAUTHORIZED", decodeJSON(t, anonymous)["error"].(map[string]any)["code"])

	// 前缀验收：端点只挂根 /v1/projects，不能出现在面板组里。
	wrongPrefix := projectSyncRequest(t, router, http.MethodGet, "/api/v1/projects", "", 1)
	require.Equal(t, http.StatusNotFound, wrongPrefix.Code)
}

func TestProjectSyncRoutes_RevisionWindowKeepsTen(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router, repo := newProjectSyncRouter()
	id := decodeJSON(t, createProject(t, router, 1, "prj-local-1"))["project"].(map[string]any)["id"].(string)
	for i := 0; i < 12; i++ {
		body := fmt.Sprintf(`{"baseRevision":%d,"contentHash":"sha-%d","summary":{"shots":%d},"syncJson":"v%d"}`, i, i, i, i)
		require.Equal(t, http.StatusOK, projectSyncRequest(t, router, http.MethodPut, "/v1/projects/"+id+"/sync", body, 1).Code)
	}
	require.Len(t, repo.revisions[id], domain.ProjectRevisionKeep)

	list := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/"+id+"/revisions", "", 1)
	items := decodeJSON(t, list)["revisions"].([]any)
	require.Len(t, items, domain.ProjectRevisionKeep)
	require.EqualValues(t, 12, items[0].(map[string]any)["revision"])
	require.EqualValues(t, 3, items[len(items)-1].(map[string]any)["revision"])
}

// 额度查询是只读端点：只验证登录态与「按 owner 汇总」的映射，不接 projectId。
// 只实现 Usage 会用到的一条方法，其余从 nil 接口提升，误调会立刻 panic 暴露。
type fakeMediaUsageRepo struct {
	service.ProjectMediaRepository
	used int64
}

func (f *fakeMediaUsageRepo) SumBytesByOwner(_ context.Context, _ int64) (int64, error) {
	return f.used, nil
}

func TestProjectUsageEndpoint(t *testing.T) {
	mediaSvc := service.NewProjectMediaService(
		&fakeMediaUsageRepo{used: 12345}, nil, nil, nil,
		time.Hour, time.Hour, 1<<30, 5, "",
	)
	router := gin.New()
	jwtAuth := func(c *gin.Context) {
		if raw := c.GetHeader("X-Test-User"); raw != "" {
			var userID int64
			if _, err := fmt.Sscan(raw, &userID); err == nil && userID > 0 {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
			}
		}
		c.Next()
	}
	routes.RegisterProjectSyncRoutes(
		router,
		handler.NewProjectSyncHandler(service.NewProjectSyncService(newFakeProjectSyncRepo(), &fakeProjectSyncUsers{})),
		handler.NewProjectMediaHandler(mediaSvc),
		jwtAuth,
	)

	anon := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/usage", "", 0)
	require.Equal(t, http.StatusUnauthorized, anon.Code)

	w := projectSyncRequest(t, router, http.MethodGet, "/v1/projects/usage", "", 1)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got service.ProjectMediaUsage
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Equal(t, int64(12345), got.UsedBytes)
	require.Equal(t, domain.MaxProjectMediaAccountBytes, got.LimitBytes)
}
