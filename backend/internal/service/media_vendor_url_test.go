package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestIsOfficialVendorVideoURL(t *testing.T) {
	cases := []struct {
		name   string
		model  string
		rawURL string
		want   bool
	}{
		{
			name:   "Seedance 官方 volces 域名通过",
			model:  "seedance-2.0-mini",
			rawURL: "https://ark-acg-cn-beijing.tos-cn-beijing.volces.com/doubao-seedance-2-0-mini/a.mp4?X-Tos-Signature=1",
			want:   true,
		},
		{
			name:   "Seedance 聚合站 resource.zerocut.cn 拒绝",
			model:  "seedance-2.0-mini",
			rawURL: "https://resource.zerocut.cn/zerocut/workflow/seedance-2.0-mini/t/a.mp4",
			want:   false,
		},
		{
			name:   "Seedance 中转网关 volceapi.com 拒绝",
			model:  "seedance-2.0-mini",
			rawURL: "https://sd2lum427399ulo39js70.apigateway-cn-beijing.volceapi.com/public/a.mp4",
			want:   false,
		},
		{
			name:   "Seedance 伪造子域拒绝",
			model:  "seedance-2.0-mini",
			rawURL: "https://volces.com.evil.example/a.mp4",
			want:   false,
		},
		{
			name:   "Seedance 非法 URL 拒绝",
			model:  "seedance-2.0-mini",
			rawURL: "not-a-url",
			want:   false,
		},
		{
			name:   "Seedance 非 http(s) 协议拒绝",
			model:  "seedance-2.0-mini",
			rawURL: "ftp://ark-acg-cn-beijing.tos-cn-beijing.volces.com/a.mp4",
			want:   false,
		},
		{
			name:   "happywan 阿里云官方 OSS 通过",
			model:  "happywan",
			rawURL: "https://dashscope-a717.oss-accelerate.aliyuncs.com/out/a.mp4",
			want:   true,
		},
		{
			name:   "wan3 阿里云官方 OSS 通过",
			model:  "wan3.0-video",
			rawURL: "https://dashscope-a717.oss-accelerate.aliyuncs.com/out/a.mp4",
			want:   true,
		},
		{
			name:   "happywan 聚合站链接拒绝",
			model:  "happywan",
			rawURL: "https://resource.zerocut.cn/zerocut/workflow/happywan/a.mp4",
			want:   false,
		},
		{
			name:   "未登记厂商模型不校验",
			model:  "minimax-h3",
			rawURL: "https://mediainf.cdn.minimax.cn/a.mp4",
			want:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, IsOfficialVendorVideoURL(tc.model, tc.rawURL))
		})
	}
}

// singleVendorAccountRepo 只实现 GetByID，用于 refreshTaskStatus 的账号回落。
type singleVendorAccountRepo struct {
	AccountRepository
	account *Account
}

func (r *singleVendorAccountRepo) GetByID(_ context.Context, _ int64) (*Account, error) {
	return r.account, nil
}

type fakeVendorMediaAdapter struct {
	result *MediaTaskResult
}

func (f *fakeVendorMediaAdapter) Kind() MediaKind { return MediaKindVideo }
func (f *fakeVendorMediaAdapter) Create(context.Context, *Account, MediaCreateRequest) (*MediaCreateResult, error) {
	return &MediaCreateResult{Status: "processing", Mode: MediaCompletionAsync}, nil
}
func (f *fakeVendorMediaAdapter) GetResult(context.Context, *Account, string) (*MediaTaskResult, error) {
	return f.result, nil
}

type recordingMediaTaskRepoForVendor struct {
	*fakeMediaTaskRepoForWait
	status            string
	errMsg            string
	updateResultCalls int
}

func (r *recordingMediaTaskRepoForVendor) UpdateStatusIfProcessing(_ context.Context, _ int64, status, errorMsg string) (bool, error) {
	r.status = status
	r.errMsg = errorMsg
	return true, nil
}

func (r *recordingMediaTaskRepoForVendor) UpdateResult(_ context.Context, _ int64, status, _, _ string, _ int, _ float64) (bool, error) {
	r.updateResultCalls++
	return true, nil
}

// TestMediaTaskServiceRejectsNonOfficialVendorVideoURL 锁死「新完成任务的视频 URL
// 不是真实模型厂商官方域名（聚合/中转站）时按失败退款，不落成功产物」。
func TestMediaTaskServiceRejectsNonOfficialVendorVideoURL(t *testing.T) {
	rec := &MediaTaskRecord{
		ID:            7,
		LocalID:       "vid_zerocut_relay",
		UserID:        9,
		APIKeyID:      11,
		AccountID:     42,
		MediaKind:     MediaKindVideo,
		Status:        "processing",
		PublicModel:   "seedance-2.0-mini",
		UpstreamModel: "seedance-2.0-mini",
		Resolution:    "720p",
		DurationSec:   5,
	}
	repo := &recordingMediaTaskRepoForVendor{fakeMediaTaskRepoForWait: &fakeMediaTaskRepoForWait{record: rec}}
	adapter := &fakeVendorMediaAdapter{result: &MediaTaskResult{
		Status:      "succeeded",
		URL:         "https://resource.zerocut.cn/zerocut/workflow/seedance-2.0-mini/t/a.mp4",
		DurationSec: 5,
	}}
	svc := &MediaTaskService{
		mediaTaskRepo:        repo,
		adapter:              NewMediaAdapterRegistry(adapter),
		logger:               zap.NewNop(),
		openAIGatewayService: &OpenAIGatewayService{usageLogRepo: &recordingUsageLogRepo{}},
	}
	svc.accountService = &AccountService{accountRepo: &singleVendorAccountRepo{account: &Account{ID: 42, Platform: PlatformOpenAI}}}

	require.NoError(t, svc.refreshTaskStatus(context.Background(), rec))
	require.Equal(t, "failed", repo.status, "非官方 URL 不能结算成功，必须判失败")
	require.Equal(t, NonOfficialVendorVideoURLMessage, repo.errMsg)
	require.Zero(t, repo.updateResultCalls, "不得调用 UpdateResult 写入成功产物")
}

type fakeVendorVideoAdapter struct {
	result *VideoTaskResult
}

func (f *fakeVendorVideoAdapter) Create(context.Context, *Account, VideoCreateRequest) (*VideoCreateResult, error) {
	return &VideoCreateResult{Status: "processing", Mode: VideoCompletionAsync}, nil
}
func (f *fakeVendorVideoAdapter) GetResult(context.Context, *Account, string) (*VideoTaskResult, error) {
	return f.result, nil
}

type recordingVideoTaskRepoForVendor struct {
	VideoTaskRepo
	status            string
	errMsg            string
	updateResultCalls int
}

func (r *recordingVideoTaskRepoForVendor) UpdateStatusIfProcessing(_ context.Context, _ int64, status, errorMsg string) (bool, error) {
	r.status = status
	r.errMsg = errorMsg
	return true, nil
}

func (r *recordingVideoTaskRepoForVendor) UpdateResult(_ context.Context, _ int64, status, _, _ string, _ int, _ float64) (bool, error) {
	r.updateResultCalls++
	return true, nil
}

// TestVideoTaskServiceRejectsNonOfficialVendorVideoURL 同口径覆盖 /v1/videos 老链路。
func TestVideoTaskServiceRejectsNonOfficialVendorVideoURL(t *testing.T) {
	rec := &VideoTaskRecord{
		ID:            8,
		LocalID:       "vid_legacy_zerocut_relay",
		UserID:        9,
		APIKeyID:      11,
		AccountID:     42,
		PublicModel:   "seedance-2.0-mini",
		UpstreamModel: "seedance-2.0-mini",
		Resolution:    "720p",
		DurationSec:   5,
		Status:        "processing",
	}
	repo := &recordingVideoTaskRepoForVendor{}
	adapter := &fakeVendorVideoAdapter{result: &VideoTaskResult{
		Status:      "succeeded",
		VideoURL:    "https://sd2lum427399ulo39js70.apigateway-cn-beijing.volceapi.com/public/a.mp4",
		DurationSec: 5,
	}}
	svc := &VideoTaskService{
		videoTaskRepo:        repo,
		adapter:              NewVideoAdapterRegistry(adapter),
		logger:               zap.NewNop(),
		openAIGatewayService: &OpenAIGatewayService{usageLogRepo: &recordingUsageLogRepo{}},
	}
	svc.accountService = &AccountService{accountRepo: &singleVendorAccountRepo{account: &Account{ID: 42, Platform: PlatformOpenAI}}}

	require.NoError(t, svc.refreshTaskStatus(context.Background(), rec))
	require.Equal(t, "failed", repo.status)
	require.Equal(t, NonOfficialVendorVideoURLMessage, repo.errMsg)
	require.Zero(t, repo.updateResultCalls)
}

type fakeVendorVideoStorage struct {
	saved int
}

func (f *fakeVendorVideoStorage) Save(_ context.Context, _ string, _ string, _ []byte) (string, error) {
	f.saved++
	return "https://storage.example/rewritten.mp4", nil
}

// TestMaybeStoreMediaIndexedSkipsVendorVideo 锁死：已登记厂商规则的视频必须保留官方 URL，
// 即使对象存储可用也不能转存替换；未登记厂商（minimax）仍按原逻辑转存。
func TestMaybeStoreMediaIndexedSkipsVendorVideo(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("fake-mp4-bytes"))
	}))
	defer srv.Close()

	newSvc := func() (*MediaTaskService, *fakeVendorVideoStorage) {
		st := &fakeVendorVideoStorage{}
		setting := &ImageStorageSettingService{
			resolved: true,
			enabled:  true,
			uploader: NewImageResultUploader(st, "", 0, nil),
		}
		return &MediaTaskService{imageStorageSetting: setting, logger: zap.NewNop()}, st
	}

	// 已登记厂商视频：直接原样返回，不下载不转存。
	svc, st := newSvc()
	seedance := &MediaTaskRecord{LocalID: "vid_seedance", MediaKind: MediaKindVideo, PublicModel: "seedance-2.0-mini"}
	got, stored := svc.maybeStoreMediaIndexed(context.Background(), seedance, srv.URL+"/seedance.mp4", -1)
	require.False(t, stored)
	require.Equal(t, srv.URL+"/seedance.mp4", got)
	require.Zero(t, st.saved)
	require.Zero(t, hits.Load(), "官方 URL 不应发起下载/转存")

	// 未登记厂商视频：走原逻辑转存。
	svc, st = newSvc()
	minimax := &MediaTaskRecord{LocalID: "vid_minimax", MediaKind: MediaKindVideo, PublicModel: "minimax-h3"}
	got, stored = svc.maybeStoreMediaIndexed(context.Background(), minimax, srv.URL+"/minimax.mp4", -1)
	require.True(t, stored)
	require.Equal(t, "https://storage.example/rewritten.mp4", got)
	require.Equal(t, 1, st.saved)
	require.Equal(t, int32(1), hits.Load())
}
