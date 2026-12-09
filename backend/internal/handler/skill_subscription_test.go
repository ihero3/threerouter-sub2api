package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// B4：订阅与同步。验收口径来自方案 §3.5：
// 重复同步幂等、跨团队拿 id 订阅一律 404、不可见包不下发内容。

func doSkillPost(router *gin.Engine, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	raw, _ := json.Marshal(body)
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, req)
	var payload map[string]any
	_ = json.Unmarshal(recorder.Body.Bytes(), &payload)
	return recorder, payload
}

// 订阅端点也要求登录：订阅关系是"我的数据"，没有匿名场景。
func TestSkillSubscriptionRequiresLogin(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	router := newSkillRouter(t, repo, 0, false, nil)

	recorder, _ := doSkillPost(router, "/api/v1/skills/subscribe", gin.H{"packSlug": "official-basic"})
	require.Equal(t, http.StatusUnauthorized, recorder.Code)

	recorder, _ = doSkillRequest(router, "/api/v1/skills/sync")
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}

// 订阅 → 同步 → 取消订阅：清单形状、计数与幂等。
func TestSkillSubscribeAndSyncIdempotent(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	router := newSkillRouter(t, repo, 42, false, nil)

	recorder, payload := doSkillPost(router, "/api/v1/skills/subscribe", gin.H{"packSlug": "official-basic"})
	require.Equal(t, http.StatusOK, recorder.Code, fmt.Sprint(payload))
	subscription := payload["subscription"].(map[string]any)
	require.Equal(t, "official-basic", subscription["packSlug"])
	require.Equal(t, true, subscription["available"])
	require.Equal(t, "官方基础包", subscription["name"])
	require.Equal(t, "1.0", subscription["version"])
	require.Equal(t, "", subscription["lockedVersion"], "没指定版本就是跟随最新")
	require.Equal(t, false, subscription["outdated"])
	require.NotEmpty(t, subscription["fingerprint"])
	counts := subscription["counts"].(map[string]any)
	require.Equal(t, float64(1), counts["skills"])
	require.Equal(t, float64(0), counts["prompts"])

	// 重复订阅同一版本：不新增行，也不产生 UPDATE（否则"是否变化"就失去依据）。
	recorder, _ = doSkillPost(router, "/api/v1/skills/subscribe", gin.H{"packSlug": "official-basic"})
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, repo.subCreateCalls, "重复订阅不该新增一行")
	require.Equal(t, 0, repo.subUpdateCalls, "内容没变不该产生 UPDATE")

	recorder, payload = doSkillRequest(router, "/api/v1/skills/sync")
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, float64(1), payload["total"])
	require.Equal(t, float64(0), payload["unavailable"])
	items := payload["subscriptions"].([]any)
	require.Len(t, items, 1)
	first := items[0].(map[string]any)
	require.Equal(t, "official-basic", first["packSlug"])
	require.Equal(t, true, first["available"])
	require.Equal(t, float64(1), first["counts"].(map[string]any)["skills"])

	// 再同步一次结果必须一致（幂等：不写库、不漂移）。
	beforeFingerprint := first["fingerprint"]
	_, payload = doSkillRequest(router, "/api/v1/skills/sync")
	require.Equal(t, beforeFingerprint, payload["subscriptions"].([]any)[0].(map[string]any)["fingerprint"])

	// 取消订阅：清单清空，重复取消仍成功（调用方重试不该报错）。
	recorder, payload = doSkillPost(router, "/api/v1/skills/subscribe", gin.H{
		"packSlug": "official-basic", "subscribed": false,
	})
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, false, payload["subscription"].(map[string]any)["available"])

	recorder, _ = doSkillPost(router, "/api/v1/skills/subscribe", gin.H{
		"packSlug": "official-basic", "subscribed": false,
	})
	require.Equal(t, http.StatusOK, recorder.Code, "取消未订阅的包应幂等成功")

	_, payload = doSkillRequest(router, "/api/v1/skills/sync")
	require.Equal(t, float64(0), payload["total"])
}

// 跨团队订阅：知道 slug 也一律 404（不是 403，不暴露"这个包存在"）。
func TestSkillSubscribeRejectsInvisiblePack(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	repo.packs["pack-team"] = &service.SkillPack{
		ID: "pack-team", Slug: "team-pack", Name: "团队包", Version: "1.0",
		Visibility: domain.SkillVisibilityTeam, TeamID: ptrInt64(9), AuthorUserID: 2,
	}

	outsider := newSkillRouter(t, repo, 42, false, nil)
	recorder, _ := doSkillPost(outsider, "/api/v1/skills/subscribe", gin.H{"packSlug": "team-pack"})
	require.Equal(t, http.StatusNotFound, recorder.Code)

	// 不存在的包同样 404；slug 形状不合法是 422（校验错误，不是"不存在"）。
	recorder, _ = doSkillPost(outsider, "/api/v1/skills/subscribe", gin.H{"packSlug": "nope"})
	require.Equal(t, http.StatusNotFound, recorder.Code)
	recorder, _ = doSkillPost(outsider, "/api/v1/skills/subscribe", gin.H{"packSlug": "bad slug!"})
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code)

	// 9 号团队成员可以订阅。
	member := newSkillRouter(t, repo, 42, false, []int64{9})
	recorder, payload := doSkillPost(member, "/api/v1/skills/subscribe", gin.H{"packSlug": "team-pack"})
	require.Equal(t, http.StatusOK, recorder.Code, fmt.Sprint(payload))
	require.Equal(t, true, payload["subscription"].(map[string]any)["available"])
}

// 锁定版本 + 云端发新版：同步要报 outdated，且内容一变指纹就变。
func TestSkillSyncReportsOutdatedAndFingerprint(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	library := service.NewSkillLibraryService(repo, nil)
	viewer := service.SkillViewer{UserID: 42}

	// 锁定 1.0 订阅。
	_, err := library.Subscribe(context.Background(), viewer, &service.SubscribeInput{
		PackSlug: "official-basic", Version: "1.0",
	})
	require.NoError(t, err)

	// 云端发布 2.0（updated_at 更新，LatestPackBySlug 才会取到它）。
	base := time.Now()
	repo.packs["pack-official"].UpdatedAt = base
	repo.packs["pack-v2"] = &service.SkillPack{
		ID: "pack-v2", Slug: "official-basic", Name: "官方基础包", Version: "2.0",
		Visibility: domain.SkillVisibilityOfficial, AuthorUserID: 1, UpdatedAt: base.Add(time.Minute),
	}
	repo.items["pack-v2"] = []*service.SkillPackItem{
		{PackID: "pack-v2", ItemType: domain.SkillPackItemSkill, ItemID: "def-official", SortOrder: 0},
	}

	synced, err := library.Sync(context.Background(), viewer)
	require.NoError(t, err)
	require.Len(t, synced.Items, 1)
	require.True(t, synced.Items[0].Available)
	require.Equal(t, "2.0", synced.Items[0].Pack.Version)
	require.Equal(t, "1.0", synced.Items[0].Subscription.Version)
	require.True(t, synced.Items[0].Outdated, "锁定 1.0 而云端已是 2.0")
	oldFingerprint := synced.Items[0].Fingerprint

	// 内容没变 → 指纹不变（版本升了但正文一样，不该提示"要更新内容"）。
	synced, err = library.Sync(context.Background(), viewer)
	require.NoError(t, err)
	require.Equal(t, oldFingerprint, synced.Items[0].Fingerprint)

	// 正文变一条 → 指纹变。
	repo.definitions["def-official"].ContentSHA256 = "hash-2"
	synced, err = library.Sync(context.Background(), viewer)
	require.NoError(t, err)
	require.NotEqual(t, oldFingerprint, synced.Items[0].Fingerprint)
}

// 包被删 / 变得不可见：清单里留一条 available=false，不下发名字与内容。
func TestSkillSyncHidesUnavailableSubscriptions(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	library := service.NewSkillLibraryService(repo, nil)
	viewer := service.SkillViewer{UserID: 42}

	_, err := library.Subscribe(context.Background(), viewer, &service.SubscribeInput{PackSlug: "official-basic"})
	require.NoError(t, err)

	delete(repo.packs, "pack-official")
	delete(repo.items, "pack-official")

	synced, err := library.Sync(context.Background(), viewer)
	require.NoError(t, err)
	require.Equal(t, 1, synced.Unavailable)
	require.Len(t, synced.Items, 1)
	require.False(t, synced.Items[0].Available)
	require.Nil(t, synced.Items[0].Pack)
	require.Empty(t, synced.Items[0].Fingerprint)
}

// 订阅数量上限：满了再订报错，提示先取消（不是 500）。
func TestSkillSubscribeEnforcesLimit(t *testing.T) {
	repo := newFakeSkillRepo()
	seedOfficial(repo)
	library := service.NewSkillLibraryService(repo, nil)
	viewer := service.SkillViewer{UserID: 42}

	for i := 0; i < domain.MaxSkillSubscriptions; i++ {
		slug := fmt.Sprintf("pack-%d", i)
		repo.subscriptions[subscriptionKey(42, slug)] = &service.SkillSubscription{
			ID: fmt.Sprintf("sub-%d", i), UserID: 42, PackSlug: slug,
		}
	}
	_, err := library.Subscribe(context.Background(), viewer, &service.SubscribeInput{PackSlug: "official-basic"})
	require.Error(t, err)
	require.Contains(t, err.Error(), fmt.Sprint(domain.MaxSkillSubscriptions))
}
