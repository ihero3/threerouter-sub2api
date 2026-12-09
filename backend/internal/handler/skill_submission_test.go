package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// B5 投稿审核的端到端用例：投稿 → 待审区 → 审核 → 晋升。
//
// 全部走 HTTP（而不是直接调 service），因为要钉住的东西里有一半在 handler：
// 状态码、错误码、pending 包的可见性、审核人拿到的全文。

const submissionTeamID = int64(7)

func doSkillJSON(router *gin.Engine, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, req)
	var payload map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &payload)
	return recorder, payload
}

func submitBody(teamID int64, name, version string) string {
	payload := map[string]any{
		"teamId":  teamID,
		"name":    name,
		"version": version,
		"skills": []map[string]any{
			{
				"id":          "shot-list",
				"kind":        domain.SkillKindDirector,
				"name":        "分镜拆解（投稿）",
				"description": "把剧本拆成镜头表",
				"prompt":      "你是分镜师，请按场次拆镜头……",
			},
		},
		"prompts": []map[string]any{
			{"id": "hook", "name": "开场钩子", "text": "三秒内给出冲突"},
		},
	}
	encoded, _ := json.Marshal(payload)
	return string(encoded)
}

// 未登录投稿一律 401。
func TestSkillSubmitRequiresLogin(t *testing.T) {
	repo := newFakeSkillRepo()
	router := newSkillRouter(t, repo, 0, false, nil)

	recorder, _ := doSkillJSON(router, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "投稿包", "1.0"))
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}

// 不是团队成员不能往这个团队投稿。
func TestSkillSubmitRequiresTeamMembership(t *testing.T) {
	repo := newFakeSkillRepo()
	// 用户 42 不属于 7 号团队。
	router := newSkillRouter(t, repo, 42, false, []int64{8})

	recorder, payload := doSkillJSON(router, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "投稿包", "1.0"))
	require.Equal(t, http.StatusForbidden, recorder.Code)
	require.Equal(t, "FORBIDDEN", payload["error"].(map[string]any)["code"])
}

// 投稿成功：包进 pending、可见性 private、条目带命名空间前缀。
func TestSkillSubmitCreatesPendingPack(t *testing.T) {
	repo := newFakeSkillRepo()
	router := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})

	recorder, payload := doSkillJSON(router, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿", "1.0"))
	require.Equal(t, http.StatusCreated, recorder.Code)

	pack := payload["pack"].(map[string]any)
	require.Equal(t, domain.SkillPackStatusPending, pack["status"])
	require.Equal(t, domain.SkillVisibilityPrivate, pack["visibility"])
	require.Equal(t, float64(42), pack["authorUserId"])
	require.Equal(t, "我的投稿", pack["name"])
	require.True(t, strings.HasPrefix(pack["slug"].(string), "sub-"), "投稿包 slug 必须带命名空间前缀")

	// 条目进了库，且 slug 带同一个命名空间。
	require.Len(t, repo.definitions, 1)
	for _, entry := range repo.definitions {
		require.True(t, strings.HasPrefix(entry.Slug, "sub-"))
		require.Equal(t, domain.SkillVisibilityPrivate, entry.Visibility)
		require.Nil(t, entry.TeamID)
	}
	require.Len(t, repo.presets, 1)

	// 成员数量对得上：1 技能 + 1 提示词。
	require.Len(t, repo.items[pack["id"].(string)], 2)
}

// 未过审不出现在团队成员的列表里；作者自己能看到（那是他自己的投稿）。
func TestSkillPendingPackInvisibleToTeam(t *testing.T) {
	repo := newFakeSkillRepo()
	author := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})
	recorder, _ := doSkillJSON(author, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿", "1.0"))
	require.Equal(t, http.StatusCreated, recorder.Code)

	// 同团队的另一个成员：列表里没有这个包。
	mate := newSkillRouter(t, repo, 43, false, []int64{submissionTeamID})
	recorder, payload := doSkillRequest(mate, "/api/v1/skills/packs")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, payload["packs"].([]any), 0)

	// 作者自己看得到。
	recorder, payload = doSkillRequest(author, "/api/v1/skills/packs")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, payload["packs"].([]any), 1)
}

// 待审区：成员能看到列表与全文，非成员 403 / 404。
func TestSkillSubmissionReviewQueue(t *testing.T) {
	repo := newFakeSkillRepo()
	author := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})
	recorder, created := doSkillJSON(author, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿", "1.0"))
	require.Equal(t, http.StatusCreated, recorder.Code)
	packID := created["pack"].(map[string]any)["id"].(string)

	// 审核人（member）能列出待审。
	reviewer := newSkillRouter(t, repo, 43, false, []int64{submissionTeamID})
	recorder, payload := doSkillRequest(reviewer, "/api/v1/skills/submissions?teamId=7")
	require.Equal(t, http.StatusOK, recorder.Code)
	submissions := payload["submissions"].([]any)
	require.Len(t, submissions, 1)
	require.Equal(t, packID, submissions[0].(map[string]any)["id"])

	// 全文：审核人按可见性看不见作者私有条目，但审核路径必须给全文。
	recorder, payload = doSkillRequest(reviewer, "/api/v1/skills/submissions/"+packID)
	require.Equal(t, http.StatusOK, recorder.Code)
	skills := payload["skills"].([]any)
	require.Len(t, skills, 1)
	require.Contains(t, skills[0].(map[string]any)["prompt"], "分镜师")
	require.Len(t, payload["prompts"].([]any), 1)

	// 非成员：列表 403，直查 404（不告诉他这份投稿存在）。
	outsider := newSkillRouter(t, repo, 99, false, []int64{8})
	recorder, _ = doSkillRequest(outsider, "/api/v1/skills/submissions?teamId=7")
	require.Equal(t, http.StatusForbidden, recorder.Code)
	recorder, _ = doSkillRequest(outsider, "/api/v1/skills/submissions/"+packID)
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// 审核通过：包与条目一起翻成团队可见；观察者不能审。
func TestSkillReviewApproveFlipsVisibility(t *testing.T) {
	repo := newFakeSkillRepo()
	author := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})
	_, created := doSkillJSON(author, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿", "1.0"))
	packID := created["pack"].(map[string]any)["id"].(string)

	// 观察者（viewer）：可以看待审区，但不能审核。
	viewerRouter := newSkillRouterWithRoles(t, repo, 44, false, []int64{submissionTeamID}, map[int64]string{submissionTeamID: "viewer"})
	body := `{"packId":"` + packID + `","decision":"approve"}`
	recorder, payload := doSkillJSON(viewerRouter, http.MethodPost, "/api/v1/skills/review", body)
	require.Equal(t, http.StatusForbidden, recorder.Code)
	require.Contains(t, payload["error"].(map[string]any)["message"], "观察者")

	// 普通成员审核通过。
	memberRouter := newSkillRouter(t, repo, 43, false, []int64{submissionTeamID})
	recorder, payload = doSkillJSON(memberRouter, http.MethodPost, "/api/v1/skills/review", body)
	require.Equal(t, http.StatusOK, recorder.Code)
	pack := payload["pack"].(map[string]any)
	require.Equal(t, domain.SkillPackStatusApproved, pack["status"])
	require.Equal(t, domain.SkillVisibilityTeam, pack["visibility"])
	require.Equal(t, float64(43), pack["reviewedBy"])
	require.Equal(t, false, pack["selfReviewed"])

	// 条目跟着翻：另一个团队成员现在能在技能列表里看到。
	mateRouter := newSkillRouter(t, repo, 45, false, []int64{submissionTeamID})
	recorder, payload = doSkillRequest(mateRouter, "/api/v1/skills/definitions")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, payload["skills"].([]any), 1)
	for _, entry := range repo.definitions {
		require.Equal(t, domain.SkillVisibilityTeam, entry.Visibility)
		require.NotNil(t, entry.TeamID)
	}

	// 幂等：重复 approve 不冲突，可见性保持团队。
	recorder, _ = doSkillJSON(memberRouter, http.MethodPost, "/api/v1/skills/review", body)
	require.Equal(t, http.StatusOK, recorder.Code)
}

// 驳回：必须写原因；正文留私有；作者可以再投一次（新包，旧包留审计）。
func TestSkillReviewRejectKeepsPrivate(t *testing.T) {
	repo := newFakeSkillRepo()
	author := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})
	_, created := doSkillJSON(author, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿", "1.0"))
	packID := created["pack"].(map[string]any)["id"].(string)

	reviewer := newSkillRouter(t, repo, 43, false, []int64{submissionTeamID})
	// 不写原因：422。
	recorder, _ := doSkillJSON(reviewer, http.MethodPost, "/api/v1/skills/review", `{"packId":"`+packID+`","decision":"reject"}`)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)

	recorder, payload := doSkillJSON(reviewer, http.MethodPost, "/api/v1/skills/review",
		`{"packId":"`+packID+`","decision":"reject","note":"缺少镜头时长"}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	pack := payload["pack"].(map[string]any)
	require.Equal(t, domain.SkillPackStatusRejected, pack["status"])
	require.Equal(t, "缺少镜头时长", pack["reviewNote"])
	// 驳回不改可见性：条目仍是作者私有。
	require.Equal(t, domain.SkillVisibilityPrivate, pack["visibility"])
	for _, entry := range repo.definitions {
		require.Equal(t, domain.SkillVisibilityPrivate, entry.Visibility)
	}

	// 作者再投一次：新包进待审，旧包状态不变。
	recorder, again := doSkillJSON(author, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿 v2", "1.1"))
	require.Equal(t, http.StatusCreated, recorder.Code)
	require.NotEqual(t, packID, again["pack"].(map[string]any)["id"])
	require.Len(t, repo.packs, 2)
}

// 晋升：只有平台管理员能调；未过审的包拒绝。
func TestSkillPromoteRequiresAdmin(t *testing.T) {
	repo := newFakeSkillRepo()
	author := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})
	_, created := doSkillJSON(author, http.MethodPost, "/api/v1/skills/submit", submitBody(submissionTeamID, "我的投稿", "1.0"))
	packID := created["pack"].(map[string]any)["id"].(string)

	// 未过审：连管理员也不能直接晋升。
	admin := newSkillRouter(t, repo, 1, true, nil)
	recorder, payload := doSkillJSON(admin, http.MethodPost, "/api/v1/skills/promote", `{"packId":"`+packID+`"}`)
	require.Equal(t, http.StatusConflict, recorder.Code)
	require.Equal(t, "NOT_PENDING", payload["error"].(map[string]any)["code"])

	// 过审。
	reviewer := newSkillRouter(t, repo, 43, false, []int64{submissionTeamID})
	recorder, _ = doSkillJSON(reviewer, http.MethodPost, "/api/v1/skills/review", `{"packId":"`+packID+`","decision":"approve"}`)
	require.Equal(t, http.StatusOK, recorder.Code)

	// 普通用户晋升：403。
	recorder, _ = doSkillJSON(reviewer, http.MethodPost, "/api/v1/skills/promote", `{"packId":"`+packID+`"}`)
	require.Equal(t, http.StatusForbidden, recorder.Code)

	// 管理员晋升：包与条目一起变官方。
	recorder, payload = doSkillJSON(admin, http.MethodPost, "/api/v1/skills/promote", `{"packId":"`+packID+`"}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	pack := payload["pack"].(map[string]any)
	require.Equal(t, domain.SkillVisibilityOfficial, pack["visibility"])
	require.Nil(t, pack["teamId"])
	for _, entry := range repo.definitions {
		require.Equal(t, domain.SkillVisibilityOfficial, entry.Visibility)
		require.Nil(t, entry.TeamID)
	}

	// 幂等：再晋升一次原样返回。
	recorder, _ = doSkillJSON(admin, http.MethodPost, "/api/v1/skills/promote", `{"packId":"`+packID+`"}`)
	require.Equal(t, http.StatusOK, recorder.Code)
}

// 待审数量闸门：一个团队挂满 100 条待审就拒绝新投稿。
func TestSkillSubmitPendingLimit(t *testing.T) {
	repo := newFakeSkillRepo()
	teamID := submissionTeamID
	for i := 0; i < domain.MaxSkillPendingPerTeam; i++ {
		id := fmt.Sprintf("pack-fill-%03d", i)
		repo.packs[id] = &service.SkillPack{
			ID: id, Slug: id, Name: "填满", Version: "1.0",
			Visibility: domain.SkillVisibilityPrivate, TeamID: &teamID,
			AuthorUserID: 42, Status: domain.SkillPackStatusPending,
		}
	}
	router := newSkillRouter(t, repo, 42, false, []int64{teamID})
	recorder, payload := doSkillJSON(router, http.MethodPost, "/api/v1/skills/submit", submitBody(teamID, "再来一个", "1.0"))
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)
	require.Contains(t, payload["error"].(map[string]any)["message"], "上限")
}

// 投稿里一条脏数据不能留下半份包：条目与包都要被清掉。
func TestSkillSubmitRollsBackOnBadEntry(t *testing.T) {
	repo := newFakeSkillRepo()
	router := newSkillRouter(t, repo, 42, false, []int64{submissionTeamID})

	body := `{"teamId":7,"name":"坏包","version":"1.0","skills":[` +
		`{"id":"ok-one","kind":"director","name":"好的","prompt":"正常内容"},` +
		`{"id":"bad-one","kind":"director","name":"坏的","prompt":""}]}`
	recorder, payload := doSkillJSON(router, http.MethodPost, "/api/v1/skills/submit", body)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)
	require.Contains(t, payload["error"].(map[string]any)["message"], "坏的")

	require.Len(t, repo.packs, 0, "投稿失败不能留下包")
	require.Len(t, repo.definitions, 0, "投稿失败不能留下条目")
}
