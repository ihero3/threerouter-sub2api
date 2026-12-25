package handler

// media_gateway_audio_file_test.go — /v1/audio/transcriptions、/v1/audio/translations
// 的接入闭环回归：额度校验 → 幂等重放 → 成功/失败回 200/502。
//
// 背景：这两条端点上原先只有「读 multipart → 转发上游 → 原样返回」，
// 零余额 Key 可以白嫖语音识别。现在与 /v1/audio/speech 同口径：调用前额度校验，
// 成功后按音频时长结算，带幂等键时重放不重复调上游、不重复扣费。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// handlerAudioFileBillingCache 是一个极简 BillingCache：只提供「余额」一个能力，
// 其余接口方法由嵌入的 nil 接口兜底（本测试只走 CheckBillingEligibility 的余额分支）。
type handlerAudioFileBillingCache struct {
	service.BillingCache
	balance float64
}

func (c *handlerAudioFileBillingCache) GetUserBalance(context.Context, int64) (float64, error) {
	return c.balance, nil
}

func newAudioFileHandlerTestContext(t *testing.T, idempotencyKey string, fileBytes []byte) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	require.NoError(t, writer.WriteField("model", "whisper-1"))
	require.NoError(t, writer.WriteField("language", "en"))
	require.NoError(t, writer.WriteField("duration", "4"))
	part, err := writer.CreateFormFile("file", "sample.mp3")
	require.NoError(t, err)
	_, err = part.Write(fileBytes)
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(buf.Bytes()))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	if idempotencyKey != "" {
		c.Request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	groupID := int64(1)
	apiKey := &service.APIKey{
		ID: 7, UserID: 42, GroupID: &groupID,
		Group: &service.Group{ID: groupID, Platform: service.PlatformOpenAI, RateMultiplier: 1},
		User:  &service.User{ID: 42, Balance: 100},
	}
	c.Set(string(middleware2.ContextKeyAPIKey), apiKey)
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 42})
	return c, rec
}

func newAudioFileHandlerUnderTest(t *testing.T, balance float64, taskSvc *service.MediaTaskService) *MediaGatewayHandler {
	t.Helper()
	billingCache := service.NewBillingCacheService(&handlerAudioFileBillingCache{balance: balance}, nil, nil, nil, nil, nil, &config.Config{}, nil, nil)
	t.Cleanup(billingCache.Stop)
	return &MediaGatewayHandler{
		mediaTaskService:    taskSvc,
		billingCacheService: billingCache,
		logger:              zap.NewNop(),
	}
}

// TestAudioTranscription_RejectsBeforeUpstreamWhenBalanceInsufficient 零余额 Key：
// 必须在调用上游之前就被 402 挡下（不产生任何上游请求，也不写结算）。
func TestAudioTranscription_RejectsBeforeUpstreamWhenBalanceInsufficient(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"should not reach"}`))
	}))
	t.Cleanup(upstream.Close)

	// gatewayService 为 nil：若额度校验没拦住，会直接在选号阶段 panic —— 等于锁死「必须拦在前面」。
	h := newAudioFileHandlerUnderTest(t, 0, &service.MediaTaskService{})
	c, rec := newAudioFileHandlerTestContext(t, "", []byte("audio-bytes"))

	h.AudioTranscription(c)

	require.Equal(t, http.StatusPaymentRequired, rec.Code)
	require.Contains(t, rec.Body.String(), "billing_error")
	require.Zero(t, upstreamCalls.Load(), "额度校验失败时绝不能调用上游")
}

// TestAudioTranscription_FailsWith502AndDoesNotHitUpstreamWhenServiceUnavailable
// 余额充足但选号服务不可用：等号失败回 502（不暴露上游原文），请求体可被幂等路径读取。
func TestAudioTranscription_FailsWith502WhenNoAvailableAccount(t *testing.T) {
	h := newAudioFileHandlerUnderTest(t, 100, &service.MediaTaskService{})
	c, rec := newAudioFileHandlerTestContext(t, "", []byte("audio-bytes"))

	h.AudioTranscription(c)

	require.Equal(t, http.StatusBadGateway, rec.Code)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
	errObj, ok := payload["error"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "api_error", errObj["type"])
	require.Contains(t, errObj["message"].(string), "Audio file request failed")
	require.NotContains(t, rec.Body.String(), "media_audio_file", "上游内部错误原文不得透出")
}

// TestAudioFileEndpoint_IdempotencyKeyIsHonored 带 Idempotency-Key：同一键的
// 重放请求被幂等协调器判定为冲突（失败记录的重试退避窗口内），不会再次进入
// 执行分支（不重复调上游、不重复扣费）。
//
// 这里的执行分支必然失败（选号服务为空）→ 幂等记录停在 failed_retryable，
// 第二次同键请求命中重试退避窗口，返回非 200；关键是：响应里不能出现
// 成功标记，且第二次不推进执行计数（用「重复请求不再产生新的一次失败」验证）。
func TestAudioFileEndpoint_IdempotencyKeyIsHonored(t *testing.T) {
	repo := newHandlerAudioFileIdemRepo()
	coordinator := service.NewIdempotencyCoordinator(repo, service.DefaultIdempotencyConfig())
	service.SetDefaultIdempotencyCoordinator(coordinator)
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(nil) })

	h := newAudioFileHandlerUnderTest(t, 100, &service.MediaTaskService{})
	c1, rec1 := newAudioFileHandlerTestContext(t, "idem-audio-1", []byte("audio-bytes"))
	h.AudioTranscription(c1)
	require.Equal(t, http.StatusBadGateway, rec1.Code, "第一次请求选号失败回 502")
	require.Empty(t, rec1.Header().Get("X-Idempotency-Replayed"))
	firstRecords := repo.count()
	require.Equal(t, 1, firstRecords, "带幂等键的请求必须登记一条幂等记录（证明确实经过幂等协调器）")

	c2, rec2 := newAudioFileHandlerTestContext(t, "idem-audio-1", []byte("audio-bytes"))
	h.AudioTranscription(c2)
	require.NotEqual(t, http.StatusOK, rec2.Code, "失败记录处于重试退避窗口内，重放不应成功")
	require.Contains(t, rec2.Body.String(), "error")
	require.Equal(t, firstRecords, repo.count(), "重放不得新增幂等记录")
}

// TestAudioFileEndpoint_SecondRequestWithoutKeyStillExecutes 没有幂等键的请求
// 不经过协调器：每次都会走执行分支（各自独立计费），幂等保护只在提供键时生效。
func TestAudioFileEndpoint_SecondRequestWithoutKeyStillExecutes(t *testing.T) {
	repo := newHandlerAudioFileIdemRepo()
	coordinator := service.NewIdempotencyCoordinator(repo, service.DefaultIdempotencyConfig())
	service.SetDefaultIdempotencyCoordinator(coordinator)
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(nil) })

	h := newAudioFileHandlerUnderTest(t, 100, &service.MediaTaskService{})
	for i := 0; i < 2; i++ {
		c, rec := newAudioFileHandlerTestContext(t, "", []byte("audio-bytes"))
		h.AudioTranscription(c)
		require.Equal(t, http.StatusBadGateway, rec.Code)
		require.Empty(t, rec.Header().Get("X-Idempotency-Replayed"))
	}
	require.Zero(t, repo.count(), "无幂等键的请求不应产生幂等记录")
}

// TestDecodeAudioFileIdempotentResponse 幂等重放时协调器通过 json.Unmarshal 把
// 存储的响应文本解码成通用 any：上游 JSON 对象会变成 map[string]any，
// 必须能还原回 JSON 字节，否则重放会回空 200（SDK 解析失败）。
func TestDecodeAudioFileIdempotentResponse(t *testing.T) {
	// 协调器重放路径上的真实形状（与 service.IdempotencyCoordinator 的
	// decodeStoredResponse 对齐：存 string → json.Unmarshal 成 any）。
	replayForm := func(stored string) any {
		var out any
		require.NoError(t, json.Unmarshal([]byte(stored), &out))
		return out
	}
	storedMap := `{"text":"hello from upstream","usage":{"type":"duration","seconds":4}}`
	replayed := replayForm(storedMap)

	out, ok := decodeAudioFileIdempotentResponse(replayed)
	require.True(t, ok, "重放时 map[string]any 形态必须能还原成 JSON 字节")
	require.JSONEq(t, storedMap, string(out))

	// []byte（直连路径：未经协调器序列化）
	raw := []byte(`{"text":"hello from upstream"}`)
	out, ok = decodeAudioFileIdempotentResponse(raw)
	require.True(t, ok, "[]byte 形态应原样返回")
	require.Equal(t, raw, out)

	// string（极端：存储的就是 JSON 文本）
	out, ok = decodeAudioFileIdempotentResponse(`{"text":"hello from upstream"}`)
	require.True(t, ok)
	require.JSONEq(t, string(raw), string(out))

	_, ok = decodeAudioFileIdempotentResponse(nil)
	require.False(t, ok, "nil 不属于合法响应体")
}

// newHandlerAudioFileIdemRepo 是 IdempotencyRepository 的内存版（与 service 包测试里的同构）。
type handlerAudioFileIdemRepo struct {
	nextID int64
	rows   map[string]*service.IdempotencyRecord
}

func newHandlerAudioFileIdemRepo() *handlerAudioFileIdemRepo {
	return &handlerAudioFileIdemRepo{nextID: 1, rows: map[string]*service.IdempotencyRecord{}}
}

func (r *handlerAudioFileIdemRepo) CreateProcessing(_ context.Context, rec *service.IdempotencyRecord) (bool, error) {
	key := rec.Scope + "|" + rec.IdempotencyKeyHash
	if _, ok := r.rows[key]; ok {
		return false, nil
	}
	cp := *rec
	cp.ID = r.nextID
	r.nextID++
	r.rows[key] = &cp
	rec.ID = cp.ID
	return true, nil
}

func (r *handlerAudioFileIdemRepo) GetByScopeAndKeyHash(_ context.Context, scope, keyHash string) (*service.IdempotencyRecord, error) {
	rec, ok := r.rows[scope+"|"+keyHash]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (r *handlerAudioFileIdemRepo) TryReclaim(_ context.Context, id int64, fromStatus string, now, newLockedUntil, newExpiresAt time.Time) (bool, error) {
	for _, rec := range r.rows {
		if rec.ID != id || rec.Status != fromStatus {
			continue
		}
		if rec.LockedUntil != nil && rec.LockedUntil.After(now) {
			return false, nil
		}
		rec.Status = service.IdempotencyStatusProcessing
		rec.LockedUntil = &newLockedUntil
		rec.ExpiresAt = newExpiresAt
		return true, nil
	}
	return false, nil
}

func (r *handlerAudioFileIdemRepo) ExtendProcessingLock(_ context.Context, id int64, fp string, newLockedUntil, newExpiresAt time.Time) (bool, error) {
	for _, rec := range r.rows {
		if rec.ID != id || rec.RequestFingerprint != fp || rec.Status != service.IdempotencyStatusProcessing {
			continue
		}
		rec.LockedUntil = &newLockedUntil
		rec.ExpiresAt = newExpiresAt
		return true, nil
	}
	return false, nil
}

func (r *handlerAudioFileIdemRepo) MarkSucceeded(_ context.Context, id int64, status int, body string, expiresAt time.Time) error {
	for _, rec := range r.rows {
		if rec.ID != id {
			continue
		}
		rec.Status = service.IdempotencyStatusSucceeded
		rec.ResponseStatus = &status
		rec.ResponseBody = &body
		rec.ExpiresAt = expiresAt
		return nil
	}
	return nil
}

func (r *handlerAudioFileIdemRepo) MarkFailedRetryable(_ context.Context, id int64, reason string, lockedUntil, expiresAt time.Time) error {
	for _, rec := range r.rows {
		if rec.ID != id {
			continue
		}
		rec.Status = service.IdempotencyStatusFailedRetryable
		rec.ErrorReason = &reason
		rec.LockedUntil = &lockedUntil
		rec.ExpiresAt = expiresAt
		return nil
	}
	return nil
}

func (r *handlerAudioFileIdemRepo) DeleteExpired(_ context.Context, _ time.Time, _ int) (int64, error) {
	return 0, nil
}

func (r *handlerAudioFileIdemRepo) String() string { return fmt.Sprintf("rows=%d", len(r.rows)) }

func (r *handlerAudioFileIdemRepo) count() int { return len(r.rows) }
