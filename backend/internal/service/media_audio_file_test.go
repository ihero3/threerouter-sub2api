package service

// media_audio_file_test.go — 音频文件端点（/v1/audio/transcriptions、/v1/audio/translations）
// 的换号、计费幂等键与时长估算回归。
//
// 背景：这两条端点上原先只转发上游，不校验额度、不结算、不写用量，等于「语音接口免费」。
// 本测试锁死：
//  1. 上游账号不可用时自动换号（503/401 冷却并重选），最终返回命中账号与上游模型；
//  2. 参数类错误（400）不换号，直接返回错误；
//  3. 计费幂等键按 (用户 + 端点 + 模型 + 音频摘要 + 关键参数) 派生：同请求稳定、
//     跨用户/跨内容不串键；
//  4. 时长估算有下界，保证按量计费不为 0。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// audioFileTestSettingRepo 是最小的 SettingRepository 实现（测试用：所有设置项读空）。
type audioFileTestSettingRepo struct{}

func (audioFileTestSettingRepo) Get(context.Context, string) (*Setting, error)    { return nil, nil }
func (audioFileTestSettingRepo) GetValue(context.Context, string) (string, error) { return "", nil }
func (audioFileTestSettingRepo) Set(context.Context, string, string) error        { return nil }
func (audioFileTestSettingRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (audioFileTestSettingRepo) SetMultiple(context.Context, map[string]string) error { return nil }
func (audioFileTestSettingRepo) GetAll(context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}
func (audioFileTestSettingRepo) Delete(context.Context, string) error { return nil }

type audioFileTestGroupRepo struct {
	groups map[int64]*Group
}

func (r *audioFileTestGroupRepo) GetByID(ctx context.Context, id int64) (*Group, error) {
	return r.GetByIDLite(ctx, id)
}

func (r *audioFileTestGroupRepo) GetByIDLite(_ context.Context, id int64) (*Group, error) {
	if g, ok := r.groups[id]; ok {
		return g, nil
	}
	return nil, ErrGroupNotFound
}

func (r *audioFileTestGroupRepo) Create(ctx context.Context, group *Group) error { return nil }
func (r *audioFileTestGroupRepo) Update(ctx context.Context, group *Group) error { return nil }
func (r *audioFileTestGroupRepo) Delete(ctx context.Context, id int64) error     { return nil }
func (r *audioFileTestGroupRepo) DeleteCascade(ctx context.Context, id int64) ([]int64, error) {
	return nil, nil
}
func (r *audioFileTestGroupRepo) List(ctx context.Context, params pagination.PaginationParams) ([]Group, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *audioFileTestGroupRepo) ListWithFilters(ctx context.Context, params pagination.PaginationParams, platform, status, search string, isExclusive *bool) ([]Group, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *audioFileTestGroupRepo) ListActive(ctx context.Context) ([]Group, error) { return nil, nil }
func (r *audioFileTestGroupRepo) ListActiveByPlatform(ctx context.Context, platform string) ([]Group, error) {
	return nil, nil
}
func (r *audioFileTestGroupRepo) ExistsByName(ctx context.Context, name string) (bool, error) {
	return false, nil
}
func (r *audioFileTestGroupRepo) GetAccountCount(ctx context.Context, groupID int64) (int64, int64, error) {
	return 0, 0, nil
}
func (r *audioFileTestGroupRepo) DeleteAccountGroupsByGroupID(ctx context.Context, groupID int64) (int64, error) {
	return 0, nil
}
func (r *audioFileTestGroupRepo) GetAccountIDsByGroupIDs(ctx context.Context, groupIDs []int64) ([]int64, error) {
	return nil, nil
}
func (r *audioFileTestGroupRepo) BindAccountsToGroup(ctx context.Context, groupID int64, accountIDs []int64) error {
	return nil
}
func (r *audioFileTestGroupRepo) UpdateSortOrders(ctx context.Context, updates []GroupSortOrderUpdate) error {
	return nil
}

// audioFileTestAccountRepo 只实现调度与失败记录所需的最小 AccountRepository 子集。
type audioFileTestAccountRepo struct {
	accounts []Account
	mu       sync.Mutex
	tempIDs  map[int64]time.Time
	errMsgs  map[int64]string
}

func (r *audioFileTestAccountRepo) ListSchedulableByPlatform(_ context.Context, platform string) ([]Account, error) {
	out := make([]Account, 0, len(r.accounts))
	for _, a := range r.accounts {
		if a.Platform == platform {
			out = append(out, a)
		}
	}
	return out, nil
}

func (r *audioFileTestAccountRepo) ListSchedulableByGroupIDAndPlatform(ctx context.Context, _ int64, platform string) ([]Account, error) {
	return r.ListSchedulableByPlatform(ctx, platform)
}

func (r *audioFileTestAccountRepo) ListSchedulableUngroupedByPlatform(ctx context.Context, platform string) ([]Account, error) {
	return r.ListSchedulableByPlatform(ctx, platform)
}

func (r *audioFileTestAccountRepo) ListSchedulableByPlatforms(ctx context.Context, platforms []string) ([]Account, error) {
	var out []Account
	for _, p := range platforms {
		accs, _ := r.ListSchedulableByPlatform(ctx, p)
		out = append(out, accs...)
	}
	return out, nil
}

func (r *audioFileTestAccountRepo) ListSchedulableByGroupIDAndPlatforms(ctx context.Context, _ int64, platforms []string) ([]Account, error) {
	return r.ListSchedulableByPlatforms(ctx, platforms)
}

func (r *audioFileTestAccountRepo) ListSchedulableUngroupedByPlatforms(ctx context.Context, platforms []string) ([]Account, error) {
	return r.ListSchedulableByPlatforms(ctx, platforms)
}

func (r *audioFileTestAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	for i := range r.accounts {
		if r.accounts[i].ID == id {
			a := r.accounts[i]
			return &a, nil
		}
	}
	return nil, ErrAccountNotFound
}

func (r *audioFileTestAccountRepo) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	out := make([]*Account, 0, len(ids))
	for _, id := range ids {
		if a, err := r.GetByID(ctx, id); err == nil {
			out = append(out, a)
		}
	}
	return out, nil
}

func (r *audioFileTestAccountRepo) SetTempUnschedulable(_ context.Context, id int64, until time.Time, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tempIDs == nil {
		r.tempIDs = map[int64]time.Time{}
	}
	r.tempIDs[id] = until
	return nil
}

func (r *audioFileTestAccountRepo) SetError(_ context.Context, id int64, msg string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errMsgs == nil {
		r.errMsgs = map[int64]string{}
	}
	r.errMsgs[id] = msg
	return nil
}

// --- AccountRepository 其余方法（非本测试路径，全部返回零值） ---

func (r *audioFileTestAccountRepo) Create(context.Context, *Account) error { return nil }
func (r *audioFileTestAccountRepo) Update(context.Context, *Account) error { return nil }
func (r *audioFileTestAccountRepo) Delete(context.Context, int64) error    { return nil }
func (r *audioFileTestAccountRepo) ExistsByID(context.Context, int64) (bool, error) {
	return false, nil
}
func (r *audioFileTestAccountRepo) GetByCRSAccountID(context.Context, string) (*Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) FindByExtraField(context.Context, string, any) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) ListCRSAccountIDs(context.Context) (map[string]int64, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) List(context.Context, pagination.PaginationParams) ([]Account, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *audioFileTestAccountRepo) ListWithFilters(context.Context, pagination.PaginationParams, string, string, string, string, int64, string) ([]Account, *pagination.PaginationResult, error) {
	return nil, nil, nil
}
func (r *audioFileTestAccountRepo) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) ListByGroup(context.Context, int64) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) ListActive(context.Context) ([]Account, error) { return nil, nil }
func (r *audioFileTestAccountRepo) ListByPlatform(context.Context, string) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) UpdateLastUsed(context.Context, int64) error { return nil }
func (r *audioFileTestAccountRepo) BatchUpdateLastUsed(context.Context, map[int64]time.Time) error {
	return nil
}
func (r *audioFileTestAccountRepo) ClearError(context.Context, int64) error { return nil }
func (r *audioFileTestAccountRepo) SetSchedulable(context.Context, int64, bool) error {
	return nil
}
func (r *audioFileTestAccountRepo) AutoPauseExpiredAccounts(context.Context, time.Time) (int64, error) {
	return 0, nil
}
func (r *audioFileTestAccountRepo) AutoRecoverFailoverDisabledAccounts(context.Context, time.Time) (int64, error) {
	return 0, nil
}
func (r *audioFileTestAccountRepo) BindGroups(context.Context, int64, []int64) error { return nil }
func (r *audioFileTestAccountRepo) ListSchedulable(context.Context) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) ListSchedulableByGroupID(context.Context, int64) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) ListModelAvailabilityCandidates(context.Context, *int64, []string, bool) ([]Account, error) {
	return nil, nil
}
func (r *audioFileTestAccountRepo) SetRateLimited(context.Context, int64, time.Time) error {
	return nil
}
func (r *audioFileTestAccountRepo) SetModelRateLimit(context.Context, int64, string, time.Time, ...string) error {
	return nil
}
func (r *audioFileTestAccountRepo) SetOverloaded(context.Context, int64, time.Time) error { return nil }
func (r *audioFileTestAccountRepo) ClearTempUnschedulable(context.Context, int64) error   { return nil }
func (r *audioFileTestAccountRepo) ClearRateLimit(context.Context, int64) error           { return nil }
func (r *audioFileTestAccountRepo) ClearAntigravityQuotaScopes(context.Context, int64) error {
	return nil
}
func (r *audioFileTestAccountRepo) ClearModelRateLimits(context.Context, int64) error { return nil }
func (r *audioFileTestAccountRepo) UpdateSessionWindow(context.Context, int64, *time.Time, *time.Time, string) error {
	return nil
}
func (r *audioFileTestAccountRepo) UpdateSessionWindowEnd(context.Context, int64, time.Time) error {
	return nil
}
func (r *audioFileTestAccountRepo) UpdateExtra(context.Context, int64, map[string]any) error {
	return nil
}
func (r *audioFileTestAccountRepo) UpdateCredentials(context.Context, int64, map[string]any) error {
	return nil
}
func (r *audioFileTestAccountRepo) BulkUpdate(context.Context, []int64, AccountBulkUpdate) (int64, error) {
	return 0, nil
}
func (r *audioFileTestAccountRepo) IncrementQuotaUsed(context.Context, int64, float64) error {
	return nil
}
func (r *audioFileTestAccountRepo) ResetQuotaUsedAndClearRateLimitCooldown(context.Context, int64) error {
	return nil
}
func (r *audioFileTestAccountRepo) RevertProxyFallback(context.Context, int64) error { return nil }
func (r *audioFileTestAccountRepo) ListShadowsByParent(context.Context, int64) ([]*Account, error) {
	return nil, nil
}

func newAudioFileTestGateway(accounts ...Account) (*GatewayService, *audioFileTestAccountRepo, *RateLimitService) {
	repo := &audioFileTestAccountRepo{accounts: accounts}
	settingsRepo := audioFileTestSettingRepo{}
	rateLimitService := NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	rateLimitService.SetSettingService(NewSettingService(settingsRepo, &config.Config{}))
	gw := &GatewayService{
		accountRepo:      repo,
		cfg:              &config.Config{},
		rateLimitService: rateLimitService,
		settingService:   NewSettingService(settingsRepo, &config.Config{}),
		groupRepo: &audioFileTestGroupRepo{groups: map[int64]*Group{
			1: {ID: 1, Platform: PlatformOpenAI},
		}},
	}
	return gw, repo, rateLimitService
}

func newAudioFileUpstreamServer(t *testing.T, body string, status *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" && r.URL.Path != "/v1/audio/translations" {
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if got := r.FormValue("model"); got == "" {
			t.Errorf("upstream did not receive model field")
		}
		code := http.StatusOK
		if status != nil {
			code = int(status.Load())
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newAudioFileTestService(gw *GatewayService) *MediaTaskService {
	return &MediaTaskService{gatewayService: gw}
}

// TestResolveAudioTranscriptionResult_FailoverToNextAccount 第一个账号 401（不可用），
// 第二个账号成功：必须自动换号并把命中账号带回给 handler 做结算。
func TestResolveAudioTranscriptionResult_FailoverToNextAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var firstStatus atomic.Int32
	firstStatus.Store(http.StatusUnauthorized)
	bad := newAudioFileUpstreamServer(t, `{"error":"unauthorized"}`, &firstStatus)
	good := newAudioFileUpstreamServer(t, `{"text":"hello world"}`, nil)

	a1 := Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 1,
		Credentials: map[string]any{"base_url": bad.URL, "api_key": "k1"},
	}
	a2 := Account{
		ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 2,
		Credentials: map[string]any{"base_url": good.URL, "api_key": "k2"},
	}
	gw, repo, _ := newAudioFileTestGateway(a1, a2)
	svc := newAudioFileTestService(gw)

	// 注：recordMediaUpstreamFailure 冷却走的是 s.rateLimitService（*MediaTaskService 的字段，
	// 非 GatewayService 的）。测试里绑定同一实例，才能验证 401 账号确实被记上临时不可调度。
	svc.rateLimitService = gw.rateLimitService

	groupID := int64(1)
	res, err := svc.ResolveAudioTranscriptionResult(nil, context.Background(), &groupID, "whisper-1",
		"/v1/audio/transcriptions", []byte("fake-audio-bytes"), "a.mp3", "audio/mpeg", map[string]string{"language": "en"})
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Equal(t, int64(2), res.Account.ID, "第一个账号 401 后必须换到第二个可用账号")
	require.Equal(t, "whisper-1", res.UpstreamModel)
	require.JSONEq(t, `{"text":"hello world"}`, string(res.Body))

	repo.mu.Lock()
	_, cooled := repo.tempIDs[1]
	repo.mu.Unlock()
	require.True(t, cooled, "401 账号必须被记上临时不可调度，避免下次继续打到它")
}

// TestResolveAudioTranscriptionResult_ValidationStopsWithoutFailover 参数类错误（400）
// 不换号，直接把错误返回给调用方（换号也只会得到同样拒绝）。
func TestResolveAudioTranscriptionResult_ValidationStopsWithoutFailover(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var badStatus atomic.Int32
	badStatus.Store(http.StatusBadRequest)
	bad := newAudioFileUpstreamServer(t, `{"error":{"message":"invalid file format"}}`, &badStatus)

	a1 := Account{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 1,
		Credentials: map[string]any{"base_url": bad.URL, "api_key": "k1"},
	}
	gw, repo, _ := newAudioFileTestGateway(a1) // 池里只有这一个账号：400 若触发换号会落到「选号耗尽」而不是 400
	svc := newAudioFileTestService(gw)
	svc.rateLimitService = gw.rateLimitService
	groupID := int64(1)

	_, err := svc.ResolveAudioTranscriptionResult(nil, context.Background(), &groupID, "whisper-1",
		"/v1/audio/transcriptions", []byte("bad"), "a.mp3", "audio/mpeg", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "400")
	repo.mu.Lock()
	require.Empty(t, repo.tempIDs, "400 是请求参数问题，不得冷却账号")
	repo.mu.Unlock()
}

// TestResolveAudioTranscriptionResult_NoAccount 选号失败时返回错误（handler 写 0 费用日志）。
func TestResolveAudioTranscriptionResult_NoAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gw, _, _ := newAudioFileTestGateway()
	svc := newAudioFileTestService(gw)
	groupID := int64(1)

	_, err := svc.ResolveAudioTranscriptionResult(nil, context.Background(), &groupID, "whisper-1",
		"/v1/audio/transcriptions", []byte("x"), "a.mp3", "audio/mpeg", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "select account")
}

// TestDeriveAudioTranscriptionBillingLocalID_StableAndDistinct 锁死计费幂等键：
// 同请求稳定（重放只扣一次）、跨用户/跨内容/跨端点不串键、保留 audf_ 前缀。
func TestDeriveAudioTranscriptionBillingLocalID_StableAndDistinct(t *testing.T) {
	fileA := []byte("audio-content-a")
	fileB := []byte("audio-content-b")
	extra := map[string]string{"language": "en", "response_format": "json", "model": "whisper-1"}

	id1 := deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileA, extra)
	id2 := deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileA, map[string]string{"language": "en", "response_format": "json"})
	require.Equal(t, id1, id2, "同一请求（忽略字段顺序与 model 字段差异）必须派生同一个键")
	require.True(t, strings.HasPrefix(id1, "audf_"), "键必须保留 audf_ 前缀，got %q", id1)

	require.NotEqual(t, id1, deriveAudioTranscriptionBillingLocalID(43, "whisper-1", "/v1/audio/transcriptions", fileA, extra), "不同用户必须不串键")
	require.NotEqual(t, id1, deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileB, extra), "不同音频内容必须不串键")
	require.NotEqual(t, id1, deriveAudioTranscriptionBillingLocalID(42, "whisper-2", "/v1/audio/transcriptions", fileA, extra), "不同模型必须不串键")
	require.NotEqual(t, id1, deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/translations", fileA, extra), "不同端点必须不串键")
	require.NotEqual(t, id1, deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileA, map[string]string{"language": "zh"}), "关键参数不同必须不串键")
}

// TestEstimateAudioDurationSeconds 时长估算：显式 duration 优先，否则按体积估算，
// 且至少 1 秒——保证按量计费时费用不为 0。
func TestEstimateAudioDurationSeconds(t *testing.T) {
	require.Equal(t, 0, estimateAudioDurationSeconds(nil, nil))
	require.Equal(t, 1, estimateAudioDurationSeconds([]byte("x"), nil))
	require.Equal(t, 4, estimateAudioDurationSeconds(make([]byte, 8000), nil)) // 8000/2000
	require.Equal(t, 12, estimateAudioDurationSeconds(nil, map[string]string{"duration": "12.4"}))
	require.Equal(t, 7, estimateAudioDurationSeconds([]byte("x"), map[string]string{"duration": "6.6"}))
	require.Equal(t, 1, estimateAudioDurationSeconds([]byte("x"), map[string]string{"duration": "abc"}), "非法 duration 回退体积估算")
}

// TestDeriveAudioTranscriptionBillingLocalID_MatchesUsageRequestID 结算用键与
// handler 写失败日志用键必须同源：同一请求的 request_id 带 media-audio: 前缀。
func TestDeriveAudioTranscriptionBillingLocalID_MatchesUsageRequestID(t *testing.T) {
	fileBytes := []byte("same-audio")
	localID := deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileBytes, nil)
	require.Equal(t, "media-audio:"+localID, MediaAudioBillingRequestID(localID))
}

// TestAudioTranscription_SuccessAndFailureShareLocalID 成功结算与失败兜底日志
// 共用同一个 localID 派生（handler 调 Settle/WriteFailure 时都不传 localID，
// 各自在 service 内重新派生）：同请求的 request_id 一致，usage_logs 的
// ON CONFLICT (request_id, api_key_id) 保证同一请求只会有一行。
func TestAudioTranscription_SuccessAndFailureShareLocalID(t *testing.T) {
	fileBytes := []byte("one-and-the-same-audio")
	extra := map[string]string{"language": "en"}
	success := MediaAudioBillingRequestID(deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileBytes, extra))
	failure := MediaAudioBillingRequestID(deriveAudioTranscriptionBillingLocalID(42, "whisper-1", "/v1/audio/transcriptions", fileBytes, extra))
	require.Equal(t, success, failure)
	require.True(t, strings.HasPrefix(success, mediaAudioBillingRequestIDPrefix))
}

// recordingAudioFileUsageRepo 复用 recordingUsageLogRepo（media_failure_usage_test.go），
// 额外拦截 Apply 以记录扣费命令。

// TestWriteAudioTranscriptionFailureUsageLogWritesZeroCostRow 整单失败（选号耗尽/上游全失败）
// 必须留下一条 0 费用 usage_logs，且 request_id 带 media-audio: 前缀：否则用户在
// 「用量明细」里完全看不到这次调用，会误判为「没落库 / 没计费」。
func TestWriteAudioTranscriptionFailureUsageLogWritesZeroCostRow(t *testing.T) {
	usageRepo := &recordingUsageLogRepo{}
	svc := &MediaTaskService{
		openAIGatewayService: &OpenAIGatewayService{usageLogRepo: usageRepo},
	}

	svc.WriteAudioTranscriptionFailureLog(context.Background(),
		42, 7, "whisper-1", "/v1/audio/transcriptions",
		[]byte("some-audio-bytes"), map[string]string{"language": "en"})

	require.Len(t, usageRepo.logs, 1)
	log := usageRepo.logs[0]
	require.Equal(t, int64(42), log.UserID)
	require.Equal(t, int64(7), log.APIKeyID)
	require.Equal(t, "whisper-1", log.Model)
	require.Equal(t, "whisper-1", log.RequestedModel)
	require.Contains(t, log.RequestID, "media-audio:audf_")
	require.Equal(t, 0.0, log.TotalCost)
	require.Equal(t, 0.0, log.ActualCost)
	require.NotNil(t, log.BillingMode)
	require.Equal(t, string(BillingModePerRequest), *log.BillingMode)
	require.False(t, log.CreatedAt.IsZero())
}

// TestWriteAudioTranscriptionFailureUsageLogEmptyInputIsNoop 空输入（无文件）静默跳过，
// 不因为日志落库失败反过来影响错误返回。
func TestWriteAudioTranscriptionFailureUsageLogEmptyInputIsNoop(t *testing.T) {
	usageRepo := &recordingUsageLogRepo{}
	svc := &MediaTaskService{openAIGatewayService: &OpenAIGatewayService{usageLogRepo: usageRepo}}
	require.NotPanics(t, func() {
		svc.WriteAudioTranscriptionFailureLog(context.Background(), 1, 2, "whisper-1", "/v1/audio/transcriptions", nil, nil)
	})
	require.Empty(t, usageRepo.logs)
}

// audioFileBillingTestAccountRepo 复用 audioFileTestAccountRepo，只补充
// SetLastUsed/RecordUsage 之类计费调用可能触发的空实现（嵌入即可）。
// 计费链路在结算成功时走 usageBillingRepo.Apply，这里用一个记录桩断言「按秒扣费」。

type audioFileRecordingBillingRepo struct {
	applied []*UsageBillingCommand
}

func (r *audioFileRecordingBillingRepo) Apply(_ context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error) {
	r.applied = append(r.applied, cmd)
	return &UsageBillingApplyResult{Applied: true}, nil
}

func (r *audioFileRecordingBillingRepo) ReserveBatchImageBalance(context.Context, *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	return &BatchImageBalanceHoldResult{}, nil
}

func (r *audioFileRecordingBillingRepo) CaptureBatchImageBalance(context.Context, *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	return &BatchImageBalanceHoldResult{}, nil
}

func (r *audioFileRecordingBillingRepo) ReleaseBatchImageBalance(context.Context, *BatchImageBalanceHoldCommand) (*BatchImageBalanceHoldResult, error) {
	return &BatchImageBalanceHoldResult{}, nil
}

var _ UsageBillingRepository = (*audioFileRecordingBillingRepo)(nil)

// audioFileAPIKeyRepoStub 只为结算管线里 videoTaskLoadAPIKey 的 GetByID 服务。
type audioFileAPIKeyRepoStub struct {
	APIKeyRepository
	apiKey *APIKey
}

func (r *audioFileAPIKeyRepoStub) GetByID(context.Context, int64) (*APIKey, error) {
	return r.apiKey, nil
}

// audioFileOnlyUserRepo 只为结算管线里 gw.userRepo.GetByID 服务（其余方法走嵌入接口，本测试不会调到）。
type audioFileOnlyUserRepo struct {
	UserRepository
	user *User
}

func (r *audioFileOnlyUserRepo) GetByID(context.Context, int64) (*User, error) {
	return r.user, nil
}

// newAudioFileBillingTestService 组装一条最小的结算管线：
// gatewayService（选号）+ billingService + apiKeyService + openAIGatewayService（仓储与扣费）。
// 分组配了 AudioPricePerSec=0.01，以便断言「按秒计费且费用 > 0」。
func newAudioFileBillingTestService(t *testing.T, gw *GatewayService, usageRepo UsageLogRepository, billingRepo UsageBillingRepository) *MediaTaskService {
	t.Helper()
	perSec := 0.01
	return newAudioFileBillingTestServiceWithGroup(t, gw, usageRepo, billingRepo, &Group{
		ID: 1, Platform: PlatformOpenAI, RateMultiplier: 1, AudioPricePerSec: &perSec,
	})
}

// newAudioFileBillingTestServiceWithGroup 用给定分组（决定音频价字段口径）组装结算管线。
func newAudioFileBillingTestServiceWithGroup(t *testing.T, gw *GatewayService, usageRepo UsageLogRepository, billingRepo UsageBillingRepository, group *Group) *MediaTaskService {
	t.Helper()
	groupID := int64(1)
	if group == nil {
		group = &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1}
	}
	group.ID = groupID
	gw.groupRepo = &audioFileTestGroupRepo{groups: map[int64]*Group{groupID: group}}

	apiKey := &APIKey{ID: 7, UserID: 42, GroupID: &groupID, Group: group, User: &User{ID: 42, Balance: 100}}
	user := &User{ID: 42, Balance: 100}

	apiKeySvc := NewAPIKeyService(&audioFileAPIKeyRepoStub{apiKey: apiKey}, nil, nil, nil, nil, nil, &config.Config{})
	ogw := &OpenAIGatewayService{
		usageLogRepo:     usageRepo,
		usageBillingRepo: billingRepo,
		userRepo:         &audioFileOnlyUserRepo{user: user},
		cfg:              &config.Config{},
		deferredService:  NewDeferredService(gw.accountRepo, nil, time.Minute),
	}
	return &MediaTaskService{
		gatewayService:       gw,
		rateLimitService:     gw.rateLimitService,
		billingService:       NewBillingService(nil, nil),
		apiKeyService:        apiKeySvc,
		openAIGatewayService: ogw,
	}
}

// TestSettleAudioTranscriptionChargesPerSecond 结算成功路径：按分组 AudioPricePerSec
// 与实际时长算费，并通过 usageBillingRepo.Apply 扣费、写 usage_logs。
func TestSettleAudioTranscriptionChargesPerSecond(t *testing.T) {
	gin.SetMode(gin.TestMode)
	usageRepo := &recordingUsageLogRepo{}
	billingRepo := &audioFileRecordingBillingRepo{}
	gw, _, _ := newAudioFileTestGateway()
	svc := newAudioFileBillingTestService(t, gw, usageRepo, billingRepo)

	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	got := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, []byte("some-audio-bytes"), map[string]string{"duration": "10"})

	// 10 秒 × 0.01 = 0.1
	require.InDelta(t, 0.1, got, 1e-9, "按 AudioPricePerSec=0.01 × 10 秒计费")

	require.Len(t, billingRepo.applied, 1, "必须走 usageBillingRepo.Apply 扣费")
	cmd := billingRepo.applied[0]
	require.Equal(t, int64(42), cmd.UserID)
	require.Equal(t, int64(7), cmd.APIKeyID)
	require.Equal(t, int64(2), cmd.AccountID)
	require.InDelta(t, 0.1, cmd.BalanceCost, 1e-9)
	require.Contains(t, cmd.RequestID, "media-audio:audf_")

	require.Len(t, usageRepo.logs, 1, "必须写一条 usage_logs")
	log := usageRepo.logs[0]
	require.Equal(t, cmd.RequestID, log.RequestID)
	require.Equal(t, int64(42), log.UserID)
	require.Equal(t, int64(7), log.APIKeyID)
	require.Equal(t, int64(2), log.AccountID)
	require.Equal(t, "whisper-1", log.Model)
	require.Equal(t, "whisper-1", log.RequestedModel)
	require.InDelta(t, 0.1, log.ActualCost, 1e-9)
	require.InDelta(t, 0.1, log.TotalCost, 1e-9)
}

// TestSettleAudioTranscriptionLocalIDIsStableAcrossRetries 同一请求（同用户/同模型/同音频）
// 两次结算派生出同一个 request_id：客户端重试不会重复扣费。
func TestSettleAudioTranscriptionLocalIDIsStableAcrossRetries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	usageRepo := &recordingUsageLogRepo{}
	billingRepo := &audioFileRecordingBillingRepo{}
	gw, _, _ := newAudioFileTestGateway()
	svc := newAudioFileBillingTestService(t, gw, usageRepo, billingRepo)

	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive}
	file := []byte("same-audio-bytes")
	extra := map[string]string{"duration": "5", "language": "en"}
	svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, file, extra)
	svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, file, extra)

	require.Len(t, billingRepo.applied, 2)
	require.Equal(t, billingRepo.applied[0].RequestID, billingRepo.applied[1].RequestID,
		"同一请求重试必须得到同一个 request_id（ON CONFLICT 防重复扣费）")
	require.Len(t, usageRepo.logs, 2)
	require.Equal(t, usageRepo.logs[0].RequestID, usageRepo.logs[1].RequestID)
}

// TestSettleAudioTranscriptionSkipsWhenAccountNil 账号信息缺失时安全返回 0（不扣费、不 panic）。
func TestSettleAudioTranscriptionSkipsWhenAccountNil(t *testing.T) {
	gin.SetMode(gin.TestMode)
	usageRepo := &recordingUsageLogRepo{}
	billingRepo := &audioFileRecordingBillingRepo{}
	gw, _, _ := newAudioFileTestGateway()
	svc := newAudioFileBillingTestService(t, gw, usageRepo, billingRepo)

	got := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", nil, []byte("x"), nil)
	require.Zero(t, got)
	require.Empty(t, billingRepo.applied)
}

// --- STT 每小时口径矩阵（遗留 2）---
//
// 状态矩阵（transcription = /audio/transcriptions|translations）：
//
//	配 STT 每小时价   → 按小时（"stt"）：hours = 秒/3600，单价 = audio_stt_price_per_hour
//	未配 STT 每小时价 → 回退既有口径：配 PerSec 按秒，否则按分钟（realtime 默认 0.05/min）
//
// /audio/speech 与 /v1/media 音频合成不走本分支（IsTranscription=false），
// 即便分组配了 STT 每小时价也不受影响 —— 见 TestCalculateAudioTaskCostBreakdownIgnoresSTTPrice。

// TestSettleAudioTranscriptionBillsHourlyWhenSTTPriceConfigured 3600 秒 × $0.10/小时 = $0.10。
func TestSettleAudioTranscriptionBillsHourlyWhenSTTPriceConfigured(t *testing.T) {
	gin.SetMode(gin.TestMode)
	usageRepo := &recordingUsageLogRepo{}
	billingRepo := &audioFileRecordingBillingRepo{}
	gw, _, _ := newAudioFileTestGateway()
	perHour := 0.10
	perSec := 0.01
	svc := newAudioFileBillingTestServiceWithGroup(t, gw, usageRepo, billingRepo, &Group{
		Platform: PlatformOpenAI, RateMultiplier: 1,
		AudioSTTPricePerHour: &perHour,
		AudioPricePerSec:     &perSec,
	})

	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	got := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, []byte("some-audio-bytes"), map[string]string{"duration": "3600"})

	require.InDelta(t, 0.10, got, 1e-9, "3600 秒 × $0.10/小时 必须按小时计费（优先于每秒价）")
	require.Len(t, billingRepo.applied, 1)
	require.InDelta(t, 0.10, billingRepo.applied[0].BalanceCost, 1e-9)
	require.Len(t, usageRepo.logs, 1)
	require.InDelta(t, 0.10, usageRepo.logs[0].ActualCost, 1e-9)
}

// TestSettleAudioTranscriptionHourlyScalesWithDuration 按小时口径必须随时长线性增长。
func TestSettleAudioTranscriptionHourlyScalesWithDuration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gw, _, _ := newAudioFileTestGateway()
	perHour := 0.36
	svc := newAudioFileBillingTestServiceWithGroup(t, gw, &recordingUsageLogRepo{}, &audioFileRecordingBillingRepo{}, &Group{
		Platform: PlatformOpenAI, RateMultiplier: 1, AudioSTTPricePerHour: &perHour,
	})
	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive}

	short := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, []byte("a"), map[string]string{"duration": "60"})
	long := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, []byte("b"), map[string]string{"duration": "600"})

	require.InDelta(t, 0.006, short, 1e-9, "60 秒 × 0.36/小时 = 0.006")
	require.InDelta(t, 0.06, long, 1e-9, "600 秒 × 0.36/小时 = 0.06")
}

// TestSettleAudioTranscriptionFallsBackWhenSTTPriceUnset 未配 STT 每小时价时保持既有口径：
// 配了 PerSec 就按秒（10 秒 × 0.01 = 0.1），不能被默认的 0.10/小时 静默接管。
func TestSettleAudioTranscriptionFallsBackWhenSTTPriceUnset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gw, _, _ := newAudioFileTestGateway()
	perSec := 0.01
	svc := newAudioFileBillingTestServiceWithGroup(t, gw, &recordingUsageLogRepo{}, &audioFileRecordingBillingRepo{}, &Group{
		Platform: PlatformOpenAI, RateMultiplier: 1, AudioPricePerSec: &perSec,
	})
	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive}

	got := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/transcriptions", account, []byte("a"), map[string]string{"duration": "10"})
	require.InDelta(t, 0.1, got, 1e-9, "未配 STT 每小时价 → 回退按秒（0.01 × 10）")
}

// TestSettleAudioTranscriptionFallsBackToRealtimeWhenNoPerSecNoSTT 两个音频价都没配时
// 回退按分钟（默认 0.05 USD/min）：60 秒 = 0.05，不应变成 0 费用。
func TestSettleAudioTranscriptionFallsBackToRealtimeWhenNoPerSecNoSTT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gw, _, _ := newAudioFileTestGateway()
	svc := newAudioFileBillingTestServiceWithGroup(t, gw, &recordingUsageLogRepo{}, &audioFileRecordingBillingRepo{}, &Group{
		Platform: PlatformOpenAI, RateMultiplier: 1,
	})
	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive}

	got := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/translations", account, []byte("a"), map[string]string{"duration": "60"})
	require.InDelta(t, 0.05, got, 1e-9, "60 秒 × 默认 0.05/分钟 = 0.05")
}

// TestSettleAudioTranscriptionTranslationsUseSameHourlyRule /audio/translations 与
// transcriptions 共用同一 STT 小时价口径（不能只修一条端点）。
func TestSettleAudioTranscriptionTranslationsUseSameHourlyRule(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gw, _, _ := newAudioFileTestGateway()
	perHour := 0.10
	svc := newAudioFileBillingTestServiceWithGroup(t, gw, &recordingUsageLogRepo{}, &audioFileRecordingBillingRepo{}, &Group{
		Platform: PlatformOpenAI, RateMultiplier: 1, AudioSTTPricePerHour: &perHour,
	})
	account := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive}

	got := svc.SettleAudioTranscription(context.Background(), 42, 7, "whisper-1", "whisper-1",
		"/v1/audio/translations", account, []byte("a"), map[string]string{"duration": "3600"})
	require.InDelta(t, 0.10, got, 1e-9, "translations 3600 秒 × 0.10/小时 = 0.10")
}

// TestCalculateAudioTranscriptionCostBillsZeroWhenNoDuration 时长缺失（0）时按小时
// 口径下不应 panic、不应按 8 秒默认值乱收费（0 时长 → 0 费用）。
func TestCalculateAudioTranscriptionCostBillsZeroWhenNoDuration(t *testing.T) {
	perHour := 0.10
	group := &Group{Platform: PlatformOpenAI, RateMultiplier: 1, AudioSTTPricePerHour: &perHour}
	cost, _ := calculateAudioTranscriptionCostBreakdown(context.Background(), NewBillingService(nil, nil), nil,
		&APIKey{Group: group}, 0)
	require.NotNil(t, cost)
	require.Zero(t, cost.ActualCost, "0 时长不应产生费用（不能被默认 8 秒接管）")
}

// TestCalculateAudioTaskCostBreakdownIgnoresSTTPrice 关键回归：/audio/speech 与 /v1/media
// 的音频合成（calculateAudioTaskCostBreakdown）即便分组配了 STT 每小时价，也必须继续
// 走 tts / per-sec / realtime 口径——不能被 STT 小时价劫持。
func TestCalculateAudioTaskCostBreakdownIgnoresSTTPrice(t *testing.T) {
	perHour := 0.10
	perSec := 0.02
	perMin := 1.2
	group := &Group{ID: 1, RateMultiplier: 1, AudioSTTPricePerHour: &perHour,
		AudioPricePerSec: &perSec, AudioRealtimePricePerMin: &perMin}
	groupID := int64(1)
	apiKey := &APIKey{ID: 1, GroupID: &groupID, Group: group}
	billing := NewBillingService(nil, nil)

	cost, _ := calculateAudioTaskCostBreakdown(context.Background(), billing, nil, apiKey, "tts-1", 60, 60, 0)
	require.NotNil(t, cost)
	require.InDelta(t, 1.2, cost.ActualCost, 1e-9, "speech 链路 60 秒 × 每秒价 0.02 = 1.2（不受 STT 小时价影响）")

	// 只配 STT 小时价、不配 PerSec/PerMin 时，speech 链路仍按 realtime 默认 0.05/min。
	groupOnlySTT := &Group{ID: 1, RateMultiplier: 1, AudioSTTPricePerHour: &perHour}
	apiKeyOnlySTT := &APIKey{ID: 1, GroupID: &groupID, Group: groupOnlySTT}
	cost2, _ := calculateAudioTaskCostBreakdown(context.Background(), billing, nil, apiKeyOnlySTT, "tts-1", 60, 60, 0)
	require.NotNil(t, cost2)
	require.InDelta(t, 0.05, cost2.ActualCost, 1e-9, "只配 STT 小时价时 speech 仍按默认 0.05/min，不被劫持成 0.1/小时")
}
