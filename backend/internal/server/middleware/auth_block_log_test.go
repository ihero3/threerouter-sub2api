package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// capturingOpsRepo 是 OpsRepository 的测试替身：实现监测落库所需的两个写入方法，
// 并把每条错误日志抓获到 entries，供断言校验。其余接口方法由内嵌的接口零值兜底。
type capturingOpsRepo struct {
	service.OpsRepository
	mu      sync.Mutex
	entries []*service.OpsInsertErrorLogInput
}

func (r *capturingOpsRepo) InsertErrorLog(_ context.Context, entry *service.OpsInsertErrorLogInput) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, entry)
	return 0, nil
}

func (r *capturingOpsRepo) BatchInsertErrorLogs(_ context.Context, entries []*service.OpsInsertErrorLogInput) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, entries...)
	return 0, nil
}

func (r *capturingOpsRepo) snapshot() []*service.OpsInsertErrorLogInput {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*service.OpsInsertErrorLogInput, len(r.entries))
	copy(out, r.entries)
	return out
}

// newCapturingOpsService 构造带捕获型仓库的 OpsService；显式开启监测以绕过 fail-open，
// 使 recordCountryBlock / recordIPBlock 经 EnqueueError 异步落库的条目可被断言。
func newCapturingOpsService() (*service.OpsService, *capturingOpsRepo) {
	repo := &capturingOpsRepo{}
	cfg := &config.Config{}
	cfg.Ops.Enabled = true
	ops := service.NewOpsService(repo, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	return ops, repo
}

// newCountryGuardTestRouterWithOps 同 newCountryGuardTestRouter，但注入可捕获落库的 OpsService。
func newCountryGuardTestRouterWithOps(t *testing.T, settingsJSON string, geoIP CountryLookup, ops *service.OpsService) (*gin.Engine, *service.SettingService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	repo := &panelRateLimitStubRepo{}
	if settingsJSON != "" {
		repo.values = map[string]string{service.SettingKeySecurityCountryBlocklist: settingsJSON}
	}
	svc := service.NewSettingService(repo, &config.Config{})
	guard := NewCountryGuard(svc, geoIP, ops)
	if guard.blockLogs != nil {
		// 测试里把聚合窗口缩到 100ms，避免为了断言等 10 分钟。
		guard.blockLogs.window = 100 * time.Millisecond
	}
	router := gin.New()
	router.Use(guard.Middleware())
	for _, path := range []string{
		"/api/v1/auth/register",
		"/api/v1/auth/login",
		"/v1/chat/completions",
		"/v1beta/models",
		"/api/v1/admin/settings",
		"/api/v1/payment/webhook/easypay",
		"/health",
		"/assets/index.js",
		"/favicon.ico",
		"/blog/593",
		"/blog/597",
		"/",
	} {
		router.GET(path, func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
		router.POST(path, func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	}
	return router, svc
}

// newIPBlacklistTestRouterWithOps 同 newIPBlacklistTestRouter，但注入可捕获落库的 OpsService。
func newIPBlacklistTestRouterWithOps(t *testing.T, settingsJSON string, ops *service.OpsService) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(NewIPBlacklistGuard(newIPBlacklistTestService(t, settingsJSON), ops).Middleware())
	for _, path := range []string{
		"/api/v1/auth/register",
		"/api/v1/auth/login",
		"/v1/chat/completions",
		"/v1beta/models",
		"/api/v1/admin/settings",
		"/api/v1/payment/webhook/easypay",
		"/health",
		"/assets/index.js",
		"/",
	} {
		router.GET(path, func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		router.POST(path, func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
	}
	return router
}

// TestCountryGuardBlockRecordsOpsErrorLog 验证国家/地区封禁命中时：
//   - 登录/注册入口 403 文案点名登录/注册；
//   - 窗口到期后写入一条聚合的「错误请求」日志，归属兜底记为 admin(id=1)，
//     phase=auth，type=region_blocked，文案带命中次数；
//   - 网关路径单独一个 bucket 落库，但 platform 留空。
func TestCountryGuardBlockRecordsOpsErrorLog(t *testing.T) {
	geo := &fakeCountryLookup{available: true, country: "CN"}
	ops, repo := newCapturingOpsService()
	router, _ := newCountryGuardTestRouterWithOps(t, `{"enabled":true,"countries":["CN"]}`, geo, ops)

	// 登录入口被封禁：文案点名登录/注册
	resp := performCountryGuardRequest(router, http.MethodPost, "/api/v1/auth/login", "203.0.113.9:1000")
	require.Equal(t, http.StatusForbidden, resp.Code)
	require.Contains(t, resp.Body.String(), "login")
	require.Contains(t, resp.Body.String(), "registration")

	// 异步落库：等待兜底记为 admin(id=1) 的「错误请求」日志出现
	require.Eventually(t, func() bool {
		return len(repo.snapshot()) >= 1
	}, 3*time.Second, 10*time.Millisecond)

	entries := repo.snapshot()
	require.Len(t, entries, 1)
	entry := entries[0]
	require.NotNil(t, entry.UserID, "登录封禁无法确定用户，必须兜底归属 admin")
	require.Equal(t, int64(authErrorDefaultUserID), *entry.UserID)
	require.Equal(t, "auth", entry.ErrorPhase)
	require.Equal(t, "region_blocked", entry.ErrorType)
	require.Equal(t, http.StatusForbidden, entry.StatusCode)
	require.Contains(t, entry.ErrorMessage, "Region blocked")
	require.Contains(t, entry.ErrorMessage, "CN")
	require.Contains(t, entry.ErrorMessage, "1 requests in")
	require.NotNil(t, entry.ClientIP)
	require.Equal(t, "panel", entry.Platform, "面板认证路径落库 platform 应标记 panel")

	// 网关路径同样落库，但 platform 留空（非面板）
	resp = performCountryGuardRequest(router, http.MethodPost, "/v1/chat/completions", "203.0.113.9:1000")
	require.Equal(t, http.StatusForbidden, resp.Code)
	require.Eventually(t, func() bool {
		return len(repo.snapshot()) >= 2
	}, 3*time.Second, 10*time.Millisecond)
	entries = repo.snapshot()
	require.Len(t, entries, 2)
	require.Equal(t, "", entries[1].Platform, "网关路径落库 platform 应留空")
	require.Equal(t, "region_blocked", entries[1].ErrorType)
}

// TestCountryGuardBlockLogAggregatesNoisyPaths 覆盖「背景流量不刷屏」：
// 同一聚合窗口内，favicon / 博客文章等静态请求归同一个 bucket，登录入口单独一个
// bucket；每个 bucket 只写一条带次数的日志，而不是每个被拒请求都落库。
func TestCountryGuardBlockLogAggregatesNoisyPaths(t *testing.T) {
	geo := &fakeCountryLookup{available: true, country: "CN"}
	ops, repo := newCapturingOpsService()
	router, _ := newCountryGuardTestRouterWithOps(t, `{"enabled":true,"countries":["CN"]}`, geo, ops)

	for _, path := range []string{
		"/favicon.ico", "/favicon.ico", "/favicon.ico", "/favicon.ico", "/favicon.ico",
		"/blog/593", "/blog/597", "/blog/593",
		"/api/v1/auth/login", "/api/v1/auth/login",
	} {
		resp := performCountryGuardRequest(router, http.MethodGet, path, "198.51.100.7:1000")
		require.Equal(t, http.StatusForbidden, resp.Code)
	}

	require.Eventually(t, func() bool {
		return len(repo.snapshot()) >= 2
	}, 3*time.Second, 10*time.Millisecond)
	entries := repo.snapshot()
	require.Len(t, entries, 2, "10 blocked requests must collapse into 2 aggregated entries")

	byPath := make(map[string]string, len(entries))
	for _, entry := range entries {
		byPath[entry.RequestPath] = entry.ErrorMessage
	}
	require.Contains(t, byPath["web/static"], "8 requests", "favicon + blog hits share one bucket")
	require.Contains(t, byPath["/api/v1/auth/*"], "2 requests", "auth endpoints keep their own bucket")
}

// TestCountryGuardAuditLogAggregatedPerWindow 覆盖「系统日志也不刷屏」：
// 同一国家 + 路径组在窗口内只写一条审计日志（warn 级会进 ops_system_logs），
// 避免背景流量每个被拒请求都灌一行数据库日志；但 403 仍逐次返回。
func TestCountryGuardAuditLogAggregatedPerWindow(t *testing.T) {
	sink := initMiddlewareTestLogger(t)
	geo := &fakeCountryLookup{available: true, country: "CN"}
	ops, _ := newCapturingOpsService()
	router, _ := newCountryGuardTestRouterWithOps(t, `{"enabled":true,"countries":["CN"]}`, geo, ops)

	for i := 0; i < 20; i++ {
		resp := performCountryGuardRequest(router, http.MethodGet, "/favicon.ico", "198.51.100.7:1000")
		require.Equal(t, http.StatusForbidden, resp.Code)
	}

	warns := 0
	for _, event := range sink.list() {
		if event.Level == "warn" && strings.Contains(event.Message, "country blocklist") {
			warns++
		}
	}
	require.Equal(t, 1, warns, "同一窗口内 20 次命中只应写一条审计日志")
}

// TestIPBlacklistBlockRecordsOpsErrorLog 验证 IP 黑名单命中时写入「错误请求」日志，
// 归属兜底记为 admin(id=1)，phase=auth，type=ip_blocked。
func TestIPBlacklistBlockRecordsOpsErrorLog(t *testing.T) {
	ops, repo := newCapturingOpsService()
	router := newIPBlacklistTestRouterWithOps(t, `{"enabled":true,"blacklist":["203.0.113.9"]}`, ops)

	// 注册入口被封禁：文案点名注册
	resp := performIPBlacklistRequest(router, http.MethodPost, "/api/v1/auth/register", "203.0.113.9:1000")
	require.Equal(t, http.StatusForbidden, resp.Code)
	require.Contains(t, resp.Body.String(), "registration")

	require.Eventually(t, func() bool {
		return len(repo.snapshot()) >= 1
	}, 3*time.Second, 10*time.Millisecond)

	entries := repo.snapshot()
	require.Len(t, entries, 1)
	entry := entries[0]
	require.NotNil(t, entry.UserID, "注册封禁无法确定用户，必须兜底归属 admin")
	require.Equal(t, int64(authErrorDefaultUserID), *entry.UserID)
	require.Equal(t, "auth", entry.ErrorPhase)
	require.Equal(t, "ip_blocked", entry.ErrorType)
	require.Equal(t, http.StatusForbidden, entry.StatusCode)
	require.Contains(t, entry.ErrorMessage, "IP blocked")
	require.Contains(t, entry.ErrorMessage, "203.0.113.9")
	require.NotNil(t, entry.ClientIP)
	require.Equal(t, "panel", entry.Platform)
}
