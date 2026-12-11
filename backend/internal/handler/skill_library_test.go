package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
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

// fakeSkillRepo 是内存版 SkillLibraryRepository。
//
// 它复刻的是**语义**而不是 SQL：可见性过滤按 viewer.CanRead 做、同 (slug, version)
// 冲突返回 ErrSkillEntryConflict、成员顺序按 sort_order。真正的 WHERE 拼装在
// repository 包（那边由集成/手工验证覆盖），这里只证明 service 与 handler 的行为。
type fakeSkillRepo struct {
	definitions   map[string]*service.SkillDefinition
	presets       map[string]*service.SkillPreset
	workflows     map[string]*service.SkillWorkflow
	packs         map[string]*service.SkillPack
	items         map[string][]*service.SkillPackItem
	subscriptions map[string]*service.SkillSubscription

	createCalls int
	updateCalls int
	// 订阅的写入次数：用来证明"重复订阅同一版本不产生 UPDATE"。
	subCreateCalls int
	subUpdateCalls int
}

func newFakeSkillRepo() *fakeSkillRepo {
	return &fakeSkillRepo{
		definitions:   map[string]*service.SkillDefinition{},
		presets:       map[string]*service.SkillPreset{},
		workflows:     map[string]*service.SkillWorkflow{},
		packs:         map[string]*service.SkillPack{},
		items:         map[string][]*service.SkillPackItem{},
		subscriptions: map[string]*service.SkillSubscription{},
	}
}

func canSee(viewer service.SkillViewer, visibility string, teamID *int64, authorID int64) bool {
	return viewer.CanRead(visibility, teamID, authorID)
}

func (f *fakeSkillRepo) ListDefinitions(_ context.Context, viewer service.SkillViewer, filter service.SkillEntryFilter) ([]*service.SkillDefinition, error) {
	out := []*service.SkillDefinition{}
	for _, entry := range f.definitions {
		if !canSee(viewer, entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			continue
		}
		if filter.Kind != "" && entry.Kind != filter.Kind {
			continue
		}
		if filter.Visibility != "" && entry.Visibility != filter.Visibility {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func (f *fakeSkillRepo) ListPresets(_ context.Context, viewer service.SkillViewer, _ service.SkillEntryFilter) ([]*service.SkillPreset, error) {
	out := []*service.SkillPreset{}
	for _, entry := range f.presets {
		if canSee(viewer, entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) ListWorkflows(_ context.Context, viewer service.SkillViewer, _ service.SkillEntryFilter) ([]*service.SkillWorkflow, error) {
	out := []*service.SkillWorkflow{}
	for _, entry := range f.workflows {
		if canSee(viewer, entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) ListPacks(_ context.Context, viewer service.SkillViewer, _ service.SkillEntryFilter) ([]*service.SkillPack, error) {
	out := []*service.SkillPack{}
	for _, entry := range f.packs {
		if canSee(viewer, entry.Visibility, entry.TeamID, entry.AuthorUserID) {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) GetDefinitionBySlugVersion(_ context.Context, kind, slug, version string) (*service.SkillDefinition, error) {
	for _, entry := range f.definitions {
		if entry.Slug != slug || entry.Version != version {
			continue
		}
		if kind != "" && entry.Kind != kind {
			continue
		}
		return entry, nil
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) GetPresetBySlugVersion(_ context.Context, slug, version string) (*service.SkillPreset, error) {
	for _, entry := range f.presets {
		if entry.Slug == slug && entry.Version == version {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) GetWorkflowBySlugVersion(_ context.Context, slug, version string) (*service.SkillWorkflow, error) {
	for _, entry := range f.workflows {
		if entry.Slug == slug && entry.Version == version {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) GetPackBySlugVersion(_ context.Context, slug, version string) (*service.SkillPack, error) {
	for _, entry := range f.packs {
		if entry.Slug == slug && entry.Version == version {
			return entry, nil
		}
	}
	return nil, service.ErrSkillPackNotFound
}

func (f *fakeSkillRepo) GetPackByID(_ context.Context, id string) (*service.SkillPack, error) {
	if entry, ok := f.packs[id]; ok {
		return entry, nil
	}
	return nil, service.ErrSkillPackNotFound
}

func (f *fakeSkillRepo) LatestDefinitionBySlug(_ context.Context, slug string) (*service.SkillDefinition, error) {
	for _, entry := range f.definitions {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) LatestPresetBySlug(_ context.Context, slug string) (*service.SkillPreset, error) {
	for _, entry := range f.presets {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) LatestWorkflowBySlug(_ context.Context, slug string) (*service.SkillWorkflow, error) {
	for _, entry := range f.workflows {
		if entry.Slug == slug {
			return entry, nil
		}
	}
	return nil, service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) LatestPackBySlug(_ context.Context, slug string) (*service.SkillPack, error) {
	var latest *service.SkillPack
	for _, entry := range f.packs {
		if entry.Slug != slug {
			continue
		}
		// 与真实仓库同口径：按 updated_at 取最新，不按版本字符串排。
		if latest == nil || entry.UpdatedAt.After(latest.UpdatedAt) {
			latest = entry
		}
	}
	if latest == nil {
		return nil, service.ErrSkillPackNotFound
	}
	return latest, nil
}

// ---- 订阅关系（B4）替身 -----------------------------------------------------

func subscriptionKey(userID int64, packSlug string) string {
	return fmt.Sprintf("%d/%s", userID, packSlug)
}

func (f *fakeSkillRepo) ListSubscriptions(_ context.Context, userID int64) ([]*service.SkillSubscription, error) {
	out := []*service.SkillSubscription{}
	for _, entry := range f.subscriptions {
		if entry.UserID == userID {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) GetSubscription(_ context.Context, userID int64, packSlug string) (*service.SkillSubscription, error) {
	if entry, ok := f.subscriptions[subscriptionKey(userID, packSlug)]; ok {
		return entry, nil
	}
	return nil, nil
}

func (f *fakeSkillRepo) CountSubscriptions(_ context.Context, userID int64) (int, error) {
	count := 0
	for _, entry := range f.subscriptions {
		if entry.UserID == userID {
			count++
		}
	}
	return count, nil
}

func (f *fakeSkillRepo) CreateSubscription(_ context.Context, in *service.SkillSubscription) error {
	f.subCreateCalls++
	f.subscriptions[subscriptionKey(in.UserID, in.PackSlug)] = in
	return nil
}

func (f *fakeSkillRepo) UpdateSubscription(_ context.Context, id, packID, version string) error {
	f.subUpdateCalls++
	for _, entry := range f.subscriptions {
		if entry.ID == id {
			entry.PackID, entry.Version = packID, version
			return nil
		}
	}
	return service.ErrSkillEntryNotFound
}

func (f *fakeSkillRepo) DeleteSubscription(_ context.Context, userID int64, packSlug string) error {
	delete(f.subscriptions, subscriptionKey(userID, packSlug))
	return nil
}

func (f *fakeSkillRepo) CreateDefinition(_ context.Context, in *service.SkillDefinition) error {
	f.createCalls++
	f.definitions[in.ID] = in
	return nil
}

func (f *fakeSkillRepo) UpdateDefinitionContent(_ context.Context, id, name, description, prompt, hash string) error {
	f.updateCalls++
	entry, ok := f.definitions[id]
	if !ok {
		return service.ErrSkillEntryNotFound
	}
	entry.Name, entry.Description, entry.Prompt, entry.ContentSHA256 = name, description, prompt, hash
	return nil
}

func (f *fakeSkillRepo) DeleteDefinition(_ context.Context, id string) error {
	delete(f.definitions, id)
	return nil
}

func (f *fakeSkillRepo) CreatePreset(_ context.Context, in *service.SkillPreset) error {
	f.presets[in.ID] = in
	return nil
}

func (f *fakeSkillRepo) UpdatePresetContent(_ context.Context, id, name, text string, category *string, fields map[string]string, hash string) error {
	entry, ok := f.presets[id]
	if !ok {
		return service.ErrSkillEntryNotFound
	}
	entry.Name, entry.Text, entry.Category, entry.Fields, entry.ContentSHA256 = name, text, category, fields, hash
	return nil
}

func (f *fakeSkillRepo) DeletePreset(_ context.Context, id string) error {
	delete(f.presets, id)
	return nil
}

func (f *fakeSkillRepo) CreateWorkflow(_ context.Context, in *service.SkillWorkflow) error {
	f.workflows[in.ID] = in
	return nil
}

func (f *fakeSkillRepo) UpdateWorkflowContent(_ context.Context, id, name, description string, nodes, edges []any, hash string) error {
	entry, ok := f.workflows[id]
	if !ok {
		return service.ErrSkillEntryNotFound
	}
	entry.Name, entry.Description, entry.Nodes, entry.Edges, entry.ContentSHA256 = name, description, nodes, edges, hash
	return nil
}

func (f *fakeSkillRepo) DeleteWorkflow(_ context.Context, id string) error {
	delete(f.workflows, id)
	return nil
}

func (f *fakeSkillRepo) CreatePack(_ context.Context, in *service.SkillPack) error {
	f.packs[in.ID] = in
	return nil
}

func (f *fakeSkillRepo) UpdatePackMeta(_ context.Context, id, name, description string, labels []string) error {
	entry, ok := f.packs[id]
	if !ok {
		return service.ErrSkillPackNotFound
	}
	entry.Name, entry.Description, entry.Labels = name, description, labels
	return nil
}

func (f *fakeSkillRepo) DeletePack(_ context.Context, id string) error {
	delete(f.packs, id)
	delete(f.items, id)
	return nil
}

func (f *fakeSkillRepo) ListPackItems(_ context.Context, packID string) ([]*service.SkillPackItem, error) {
	return f.items[packID], nil
}

func (f *fakeSkillRepo) ReplacePackItems(_ context.Context, packID string, items []*service.SkillPackItem) error {
	f.items[packID] = items
	return nil
}

func (f *fakeSkillRepo) GetDefinitionsByIDs(_ context.Context, ids []string) ([]*service.SkillDefinition, error) {
	out := []*service.SkillDefinition{}
	for _, id := range ids {
		if entry, ok := f.definitions[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) GetPresetsByIDs(_ context.Context, ids []string) ([]*service.SkillPreset, error) {
	out := []*service.SkillPreset{}
	for _, id := range ids {
		if entry, ok := f.presets[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) GetWorkflowsByIDs(_ context.Context, ids []string) ([]*service.SkillWorkflow, error) {
	out := []*service.SkillWorkflow{}
	for _, id := range ids {
		if entry, ok := f.workflows[id]; ok {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) GetPackItemsByItem(_ context.Context, itemType, itemID string) ([]string, error) {
	out := []string{}
	for packID, items := range f.items {
		for _, item := range items {
			if item.ItemType == itemType && item.ItemID == itemID {
				out = append(out, packID)
			}
		}
	}
	return out, nil
}

// ---- 投稿审核（B5）替身 -----------------------------------------------------

func (f *fakeSkillRepo) CountPacksByTeamStatus(_ context.Context, teamID int64, status string) (int, error) {
	count := 0
	for _, pack := range f.packs {
		if pack.TeamID != nil && *pack.TeamID == teamID && pack.Status == status {
			count++
		}
	}
	return count, nil
}

func (f *fakeSkillRepo) ListPacksByTeamStatuses(_ context.Context, teamID int64, statuses []string, limit int) ([]*service.SkillPack, error) {
	out := []*service.SkillPack{}
	for _, pack := range f.packs {
		if pack.TeamID == nil || *pack.TeamID != teamID {
			continue
		}
		for _, status := range statuses {
			if pack.Status == status {
				out = append(out, pack)
				break
			}
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (f *fakeSkillRepo) UpdatePackStatus(_ context.Context, id, status, note string, reviewedBy int64, reviewedAt time.Time) error {
	pack, ok := f.packs[id]
	if !ok {
		return service.ErrSkillPackNotFound
	}
	pack.Status, pack.ReviewNote, pack.ReviewedBy = status, note, reviewedBy
	pack.ReviewedAt = &reviewedAt
	return nil
}

func (f *fakeSkillRepo) UpdatePackVisibility(_ context.Context, id, visibility string, teamID *int64) error {
	pack, ok := f.packs[id]
	if !ok {
		return service.ErrSkillPackNotFound
	}
	pack.Visibility, pack.TeamID = visibility, teamID
	return nil
}

func (f *fakeSkillRepo) UpdatePackEntryVisibility(_ context.Context, packID, visibility string, teamID *int64) error {
	for _, item := range f.items[packID] {
		switch item.ItemType {
		case domain.SkillPackItemSkill:
			if entry, ok := f.definitions[item.ItemID]; ok {
				entry.Visibility, entry.TeamID = visibility, teamID
			}
		case domain.SkillPackItemPreset:
			if entry, ok := f.presets[item.ItemID]; ok {
				entry.Visibility, entry.TeamID = visibility, teamID
			}
		case domain.SkillPackItemWorkflow:
			if entry, ok := f.workflows[item.ItemID]; ok {
				entry.Visibility, entry.TeamID = visibility, teamID
			}
		}
	}
	return nil
}

// seedOfficial 落一条官方技能 + 一份含该技能的官方包，供 handler 用例使用。
func seedOfficial(repo *fakeSkillRepo) {
	official := &service.SkillDefinition{
		ID:            "def-official",
		Slug:          "shot-list",
		Kind:          domain.SkillKindDirector,
		Name:          "分镜拆解",
		Description:   "把剧本拆成镜头表",
		Prompt:        "你是分镜师……",
		Version:       "1.0",
		ContentSHA256: "hash-1",
		Visibility:    domain.SkillVisibilityOfficial,
		AuthorUserID:  1,
		Origin:        domain.SkillOriginBuiltin,
	}
	repo.definitions[official.ID] = official
	repo.packs["pack-official"] = &service.SkillPack{
		ID:           "pack-official",
		Slug:         "official-basic",
		Name:         "官方基础包",
		Version:      "1.0",
		Visibility:   domain.SkillVisibilityOfficial,
		AuthorUserID: 1,
		Origin:       domain.SkillOriginBuiltin,
	}
	repo.items["pack-official"] = []*service.SkillPackItem{
		{PackID: "pack-official", ItemType: domain.SkillPackItemSkill, ItemID: official.ID, SortOrder: 0},
	}

	teamID := int64(7)
	repo.definitions["def-team"] = &service.SkillDefinition{
		ID:            "def-team",
		Slug:          "team-secret",
		Kind:          domain.SkillKindReverse,
		Name:          "团队私货",
		Prompt:        "只有 7 号团队能看",
		Version:       "1.0",
		ContentSHA256: "hash-team",
		Visibility:    domain.SkillVisibilityTeam,
		TeamID:        &teamID,
		AuthorUserID:  2,
		Origin:        domain.SkillOriginUser,
	}
	repo.definitions["def-private"] = &service.SkillDefinition{
		ID:            "def-private",
		Slug:          "my-notes",
		Kind:          domain.SkillKindDirector,
		Name:          "我的私藏",
		Prompt:        "只有作者 3 能看",
		Version:       "1.0",
		ContentSHA256: "hash-private",
		Visibility:    domain.SkillVisibilityPrivate,
		AuthorUserID:  3,
		Origin:        domain.SkillOriginUser,
	}
}

// newSkillRouter 搭一个只挂技能库路由的 gin 引擎。
// authUserID 为 0 时不注入登录态（用于 401 用例）；teams 是当前用户的团队 id。
func newSkillRouter(t *testing.T, repo service.SkillLibraryRepository, authUserID int64, admin bool, teams []int64) *gin.Engine {
	t.Helper()
	roles := make(map[int64]string, len(teams))
	for _, id := range teams {
		roles[id] = "member"
	}
	return newSkillRouterWithRoles(t, repo, authUserID, admin, teams, roles)
}

// newSkillRouterWithRoles 允许指定"我在各团队里的角色"（审核权限用例用）。
// teams 是可见性用的团队 id 列表，roles 是审核权限用的角色表，两者刻意分开：
// 可见性只看"是不是成员"，审核还看角色。
func newSkillRouterWithRoles(
	t *testing.T,
	repo service.SkillLibraryRepository,
	authUserID int64,
	admin bool,
	teams []int64,
	roles map[int64]string,
) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	library := service.NewSkillLibraryService(repo, fakeSkillTeamRoles{roles: roles})

	var teamService service.TeamService
	if teams != nil {
		members := make([]*service.Team, 0, len(teams))
		for _, id := range teams {
			members = append(members, &service.Team{ID: id})
		}
		teamService = &fakeTeamService{teams: members}
	}
	skillHandler := handler.NewSkillLibraryHandler(library, teamService)

	router := gin.New()
	jwtAuth := func(c *gin.Context) {
		if authUserID > 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: authUserID})
		}
		if admin {
			c.Set(string(middleware.ContextKeyUserRole), domain.RoleAdmin)
		}
		c.Next()
	}
	v1 := router.Group("/api/v1")
	routes.RegisterSkillLibraryRoutes(v1, skillHandler, jwtAuth)
	return router
}

// fakeTeamService 只实现 ListTeams，其余方法由内嵌接口兜底（用到就是用例写错了）。
type fakeTeamService struct {
	service.TeamService
	teams []*service.Team
}

func (f *fakeTeamService) ListTeams(context.Context, int64) ([]*service.Team, error) {
	return f.teams, nil
}

// fakeSkillTeamRoles 是审核权限用的角色表：teamID → role，缺省表示不是成员。
type fakeSkillTeamRoles struct {
	roles map[int64]string
}

func (f fakeSkillTeamRoles) TeamRole(_ context.Context, teamID, _ int64) (string, error) {
	return f.roles[teamID], nil
}

func doSkillRequest(router *gin.Engine, path string) (*httptest.ResponseRecorder, map[string]any) {
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	router.ServeHTTP(recorder, req)
	var payload map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &payload)
	return recorder, payload
}

// 未登录一律 401：技能库不发匿名数据。
func TestSkillLibraryRequiresLogin(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	router := newSkillRouter(t, repo, 0, false, nil)

	recorder, _ := doSkillRequest(router, "/api/v1/skills/definitions")
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}

// 可见性三档：official 全员可见、team 只给成员、private 只给作者。
func TestSkillLibraryVisibilityFiltering(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)

	// 普通用户 42：只看得到官方那条。
	outsider := newSkillRouter(t, repo, 42, false, nil)
	recorder, payload := doSkillRequest(outsider, "/api/v1/skills/definitions")
	require.Equal(t, http.StatusOK, recorder.Code)
	skills := payload["skills"].([]any)
	require.Len(t, skills, 1)
	require.Equal(t, "shot-list", skills[0].(map[string]any)["id"])

	// 7 号团队成员：官方 + 团队两条。
	member := newSkillRouter(t, repo, 42, false, []int64{7})
	recorder, payload = doSkillRequest(member, "/api/v1/skills/definitions")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, payload["skills"].([]any), 2)

	// 作者 3：官方 + 自己的私有。
	author := newSkillRouter(t, repo, 3, false, nil)
	recorder, payload = doSkillRequest(author, "/api/v1/skills/definitions")
	require.Equal(t, http.StatusOK, recorder.Code)
	ids := map[string]bool{}
	for _, raw := range payload["skills"].([]any) {
		ids[raw.(map[string]any)["id"].(string)] = true
	}
	require.True(t, ids["shot-list"])
	require.True(t, ids["my-notes"])
	require.False(t, ids["team-secret"])
}

// 包的可见性与成员条目可见性都要拦：official 包里塞了别人的 private 条目，
// 不能在拼包时漏出去。
func TestSkillLibraryPackVisibility(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	// 把私有条目也塞进官方包，验证成员级过滤。
	repo.items["pack-official"] = append(repo.items["pack-official"], &service.SkillPackItem{
		PackID: "pack-official", ItemType: domain.SkillPackItemSkill, ItemID: "def-private", SortOrder: 1,
	})

	outsider := newSkillRouter(t, repo, 42, false, nil)
	recorder, payload := doSkillRequest(outsider, "/api/v1/skills/packs/official-basic?version=1.0")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "官方基础包", payload["name"])
	skills := payload["skills"].([]any)
	require.Len(t, skills, 1, "别人的 private 条目不能随官方包漏出")
	require.Equal(t, "shot-list", skills[0].(map[string]any)["id"])

	// 不可见的包对非成员就是 404（不是 403：不暴露"这个包存在"）。
	teamPack := &service.SkillPack{
		ID: "pack-team", Slug: "team-pack", Name: "团队包", Version: "1.0",
		Visibility: domain.SkillVisibilityTeam, TeamID: ptrInt64(9), AuthorUserID: 2,
	}
	repo.packs[teamPack.ID] = teamPack
	recorder, _ = doSkillRequest(outsider, "/api/v1/skills/packs/team-pack?version=1.0")
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// 面板「导入此包」传的是列表里的 uuid + version：uuid 必须按主键查，
// 不能因为带 version 就把它当 slug 查（那会稳定 404「技能包不存在」）。
func TestSkillLibraryGetPackUUIDWithVersion(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	const packUUID = "de752200-098a-4e0b-830e-2c0e3ffe3c81"
	repo.packs[packUUID] = &service.SkillPack{
		ID: packUUID, Slug: "official-uuid", Name: "UUID 包", Version: "1.0.0",
		Visibility: domain.SkillVisibilityOfficial, AuthorUserID: 1, Origin: domain.SkillOriginBuiltin,
	}

	router := newSkillRouter(t, repo, 42, false, nil)
	recorder, payload := doSkillRequest(router, "/api/v1/skills/packs/"+packUUID+"?version=1.0.0")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "UUID 包", payload["name"])

	// uuid 指向固定一行，版本对不上按「没这份包」处理，不静默给最新版。
	recorder, _ = doSkillRequest(router, "/api/v1/skills/packs/"+packUUID+"?version=9.9.9")
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// 同 (kind, slug, version) 再写一次：默认冲突，显式 overwrite 才覆盖正文。
func TestSkillDefinitionVersionConflictAndOverwrite(t *testing.T) {
	repo := newFakeSkillRepo()
	library := service.NewSkillLibraryService(repo, nil)
	viewer := service.SkillViewer{UserID: 1, IsAdmin: true}

	first := &service.SaveDefinitionInput{
		Slug: "shot-list", Kind: domain.SkillKindDirector, Name: "分镜", Prompt: "第一版",
		Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	}
	saved, err := library.SaveDefinition(context.Background(), viewer, first)
	require.NoError(t, err)
	require.NotEmpty(t, saved.ID)

	// 同版本不加 overwrite：冲突，且不写库。
	second := *first
	second.Prompt = "第二版"
	_, err = library.SaveDefinition(context.Background(), viewer, &second)
	require.ErrorIs(t, err, service.ErrSkillEntryConflict)
	require.Equal(t, 1, repo.createCalls)

	// 加 overwrite：覆盖正文但保持同一行 id。
	second.Overwrite = true
	updated, err := library.SaveDefinition(context.Background(), viewer, &second)
	require.NoError(t, err)
	require.Equal(t, saved.ID, updated.ID)
	require.Equal(t, "第二版", updated.Prompt)
	require.Equal(t, 1, repo.updateCalls)

	// 相同内容再写一次不应触发更新（指纹没变）。
	third := second
	if _, err := library.SaveDefinition(context.Background(), viewer, &third); err != nil {
		t.Fatalf("重复写入相同内容应幂等: %v", err)
	}
	require.Equal(t, 1, repo.updateCalls, "内容未变时不该产生 UPDATE")
}

// 官方库只有管理员能写；团队条目要求成员身份。
func TestSkillDefinitionWritePermissions(t *testing.T) {
	repo := newFakeSkillRepo()
	library := service.NewSkillLibraryService(repo, nil)

	official := &service.SaveDefinitionInput{
		Slug: "x", Kind: domain.SkillKindDirector, Name: "x", Prompt: "p",
		Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	}
	_, err := library.SaveDefinition(context.Background(), service.SkillViewer{UserID: 9}, official)
	var forbidden *service.SkillForbiddenError
	require.ErrorAs(t, err, &forbidden)

	teamInput := &service.SaveDefinitionInput{
		Slug: "y", Kind: domain.SkillKindDirector, Name: "y", Prompt: "p",
		Version: "1.0", Visibility: domain.SkillVisibilityTeam, TeamID: ptrInt64(7),
	}
	_, err = library.SaveDefinition(context.Background(), service.SkillViewer{UserID: 9, TeamIDs: []int64{8}}, teamInput)
	require.ErrorAs(t, err, &forbidden)

	_, err = library.SaveDefinition(context.Background(), service.SkillViewer{UserID: 9, TeamIDs: []int64{7}}, teamInput)
	require.NoError(t, err)
}

// 上限一律以 domain 常量为准，超了直接拒（否则插件拼包时还会被逐条拒收）。
func TestSkillDefinitionRejectsOversizeInput(t *testing.T) {
	repo := newFakeSkillRepo()
	library := service.NewSkillLibraryService(repo, nil)
	viewer := service.SkillViewer{UserID: 1, IsAdmin: true}

	longPrompt := strings.Repeat("啊", domain.MaxSkillPromptLength+1)
	_, err := library.SaveDefinition(context.Background(), viewer, &service.SaveDefinitionInput{
		Slug: "long", Kind: domain.SkillKindDirector, Name: "长", Prompt: longPrompt,
		Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), fmt.Sprint(domain.MaxSkillPromptLength))

	_, err = library.SaveDefinition(context.Background(), viewer, &service.SaveDefinitionInput{
		Slug: "bad slug!", Kind: domain.SkillKindDirector, Name: "x", Prompt: "p",
		Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	})
	require.Error(t, err)

	_, err = library.SaveDefinition(context.Background(), viewer, &service.SaveDefinitionInput{
		Slug: "ok", Kind: "unknown", Name: "x", Prompt: "p",
		Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	})
	require.Error(t, err)
}

// 装配包成员：slug 解析成 id、顺序是"技能 → 提示词 → 工作流"。
func TestSavePackAssemblesMembersInOrder(t *testing.T) {
	repo := newFakeSkillRepo()
	library := service.NewSkillLibraryService(repo, nil)
	viewer := service.SkillViewer{UserID: 1, IsAdmin: true}
	ctx := context.Background()

	_, err := library.SaveDefinition(ctx, viewer, &service.SaveDefinitionInput{
		Slug: "shot", Kind: domain.SkillKindDirector, Name: "分镜", Prompt: "p",
		Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	})
	require.NoError(t, err)
	_, err = library.SavePreset(ctx, viewer, &service.SavePresetInput{
		Slug: "script", Name: "脚本", Text: "t", Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	})
	require.NoError(t, err)
	_, err = library.SaveWorkflow(ctx, viewer, &service.SaveWorkflowInput{
		Slug: "flow", Name: "流程", Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
	})
	require.NoError(t, err)

	pack, err := library.SavePack(ctx, viewer, &service.SavePackInput{
		Slug: "basic", Name: "基础包", Version: "1.0", Visibility: domain.SkillVisibilityOfficial,
		SkillSlugs: []string{"shot"}, PresetSlugs: []string{"script"}, WorkflowSlugs: []string{"flow"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, pack.ID)

	items, err := repo.ListPackItems(ctx, pack.ID)
	require.NoError(t, err)
	require.Len(t, items, 3)
	require.Equal(t, domain.SkillPackItemSkill, items[0].ItemType)
	require.Equal(t, domain.SkillPackItemPreset, items[1].ItemType)
	require.Equal(t, domain.SkillPackItemWorkflow, items[2].ItemType)
	require.Equal(t, []int{0, 1, 2}, []int{items[0].SortOrder, items[1].SortOrder, items[2].SortOrder})

	// 成员 slug 不存在时明确报错，不静默丢。
	_, err = library.SavePack(ctx, viewer, &service.SavePackInput{
		Slug: "basic", Name: "基础包", Version: "2.0", Visibility: domain.SkillVisibilityOfficial,
		SkillSlugs: []string{"not-exist"},
	})
	require.Error(t, err)
}

func ptrInt64(value int64) *int64 { return &value }
