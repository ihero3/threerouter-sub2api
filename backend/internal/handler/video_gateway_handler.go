package handler

// video_gateway_handler.go — 用户侧视频生成网关 handler。
// 端点：
//   POST /v1/videos/generations  创建视频生成任务
//   GET  /v1/videos/:task_id      查询任务状态
//   GET  /v1/videos/:task_id/content  获取视频内容（302 重定向到 video_url）
// 低耦合：仅依赖 service.VideoTaskService，不直接访问 repository 或 adapter。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// reserveVideoCreateInflight 旧视频链路（/v1/video-tasks）创建端余额在途预留。
// 与 /v1/media 统一链路同一口径：返回 (done, release, hasRelease, err)。
// 未注入计费缓存 / 估算器、开关关闭、订阅模式、估算为 0、Redis 故障均 fail-open 返回 no-op。
func (h *VideoGatewayHandler) reserveVideoCreateInflight(
	c *gin.Context,
	apiKey *service.APIKey,
	subscription *service.UserSubscription,
	publicModel string,
	body map[string]any,
) (func(), func(), bool, error) {
	if h == nil || h.billingCacheService == nil || h.videoEstimator == nil {
		return inflightNoop, inflightNoop, false, nil
	}
	resolution, requestedSec, inputImageCount, hasVideoReference := videoInflightEstimate(body)
	estimate := h.videoEstimator.EstimateVideoWorstCaseCost(
		c.Request.Context(), apiKey.ID, publicModel, resolution, requestedSec, inputImageCount, hasVideoReference,
	)
	if estimate <= 0 {
		return inflightNoop, inflightNoop, false, nil
	}
	done, release, err := reserveInflightAmount(c, h.billingCacheService, apiKey, subscription, estimate)
	if err != nil {
		return inflightNoop, inflightNoop, false, err
	}
	return done, release, true, nil
}

// VideoGatewayHandler 用户侧视频生成网关 handler。
type VideoGatewayHandler struct {
	videoTaskService *service.VideoTaskService
	// billingCacheService / videoEstimator 供旧视频链路创建端余额在途预留使用；
	// 未注入时不做预留（fail-open，结算端 billing.max_balance_overdraft 仍生效）。
	billingCacheService *service.BillingCacheService
	videoEstimator      videoWorstCaseEstimator
	logger              *zap.Logger
}

// SetBillingCacheService 注入计费缓存服务（旧视频链路 /v1/video-tasks 创建端在途预留用）。
func (h *VideoGatewayHandler) SetBillingCacheService(svc *service.BillingCacheService) {
	h.billingCacheService = svc
}

// SetVideoWorstCaseEstimator 注入视频「最坏情况费用」估算器（创建端余额在途预留用）。
func (h *VideoGatewayHandler) SetVideoWorstCaseEstimator(est videoWorstCaseEstimator) {
	h.videoEstimator = est
}

// NewVideoGatewayHandler 创建 handler 实例。
func NewVideoGatewayHandler(videoTaskService *service.VideoTaskService) *VideoGatewayHandler {
	return &VideoGatewayHandler{
		videoTaskService: videoTaskService,
		logger:           logger.L(),
	}
}

// CreateTask POST /v1/videos/generations
// 请求体：{ "model": "seedance-2.5", "prompt": "...", "resolution": "720p", "duration": 5, ... }
// 响应体：{ "id": "vid_xxx", "status": "processing", "model": "seedance-2.5" }
func (h *VideoGatewayHandler) CreateTask(c *gin.Context) {
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		videoErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		videoErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}

	// 读取请求体
	bodyBytes, err := readVideoRequestBody(c)
	if err != nil {
		videoErrorResponse(c, http.StatusBadRequest, "invalid_request_error", mediaBodyErrorMessage(err))
		return
	}
	if len(bodyBytes) == 0 {
		videoErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}

	var body map[string]any
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		videoErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Invalid JSON body")
		return
	}

	// 提取 model 字段；未指定时与 /v1/videos/*、/v1/media* 同口径补默认视频模型，
	// 让在途预留、幂等载荷与任务落库使用同一个模型名。
	publicModel := resolveMediaCreateModel(body, DefaultVideoModel)

	reqLog := h.logger.With(
		zap.String("component", "handler.video_gateway"),
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
		zap.String("model", publicModel),
	)

	// 旧视频链路创建端余额在途预留（与 /v1/media 统一链路同一口径）：
	// 余额不足直接 402，不调用上游；开关关闭 / 估算失败 / Redis 故障 fail-open。
	subscription, _ := middleware2.GetSubscriptionFromContext(c)
	inflightDone, inflightRelease, hasInflightRelease, inflightErr := h.reserveVideoCreateInflight(c, apiKey, subscription, publicModel, body)
	if inflightErr != nil {
		reqLog.Info("video_gateway.inflight_reservation_rejected", zap.Error(inflightErr))
		status, code, message, retryAfter := billingErrorDetails(inflightErr, c.GetHeader("Accept-Language"))
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		videoErrorResponse(c, status, code, message)
		return
	}
	defer inflightDone()
	if hasInflightRelease {
		defer inflightRelease()
	}

	// 调用 service 创建任务（套幂等协调器，防客户端网络超时重试造成双创建/双扣费）
	record, err := h.createVideoTaskIdempotent(c, apiKey, subject, publicModel, body)
	if err != nil {
		reqLog.Error("video_gateway.create_task_failed", zap.Error(err))
		// 参数契约错误（如非法内联 data URI）直接 400，让客户端知道改哪里。
		var invalidReq *service.MediaInvalidRequestError
		if errors.As(err, &invalidReq) {
			videoErrorResponse(c, http.StatusBadRequest, "invalid_request_error", invalidReq.Reason)
			return
		}
		// 上游明确失败且账号切换耗尽：返回整理后的真实原因（非原始报文）。
		var upstreamErr *service.MediaUpstreamRequestError
		if errors.As(err, &upstreamErr) && strings.TrimSpace(upstreamErr.Message) != "" {
			videoErrorResponse(c, http.StatusBadGateway, "api_error", service.MediaTaskClientErrorMessage(upstreamErr.Message))
			return
		}
		if strings.Contains(err.Error(), "no available account") {
			videoErrorResponse(c, http.StatusServiceUnavailable, "capacity_error", "No available video generation channels")
			return
		}
		videoErrorResponse(c, http.StatusBadGateway, "api_error", "Video generation request failed")
		return
	}

	// 任务已落库：把异步引用登记到旧视频服务的释放表，由终态写点归还（创建即终态则立即归还）。
	if record != nil && hasInflightRelease {
		service.RegisterVideoInflightRelease(record.LocalID, inflightRelease)
		if record.Status == "succeeded" || record.Status == "failed" || record.Status == "cancelled" {
			inflightRelease()
		}
	}

	reqLog.Info("video_gateway.create_task_succeeded",
		zap.String("local_id", record.LocalID),
		zap.String("status", record.Status),
	)

	// 返回 OpenAI 风格异步任务响应
	response := videoTaskResponse{
		ID:        record.LocalID,
		Status:    record.Status,
		Model:     record.PublicModel,
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339),
	}
	if record.VideoURL != "" {
		response.URL = record.VideoURL
	}
	if record.ErrorMessage != "" {
		// 落库 ErrorMessage 保留上游原文供运营排障；客户端返回整理后的真实原因，
		// 提取不到可读原因时才回退平台统一话术（"Upstream request failed"）。
		response.Error = service.MediaTaskClientErrorMessage(record.ErrorMessage)
	}

	c.JSON(http.StatusAccepted, response)
}

// createVideoTaskIdempotent 包装视频任务创建，套用与 /v1/media 同口径的
// 幂等协调器：客户端未显式提供 Idempotency-Key 时，按 (用户 + 端点 + 请求体)
// 派生稳定兜底键，自动防网络超时重试造成的双创建/双扣费。带显式键的客户端
// 走原路径，行为不变。
func (h *VideoGatewayHandler) createVideoTaskIdempotent(c *gin.Context, apiKey *service.APIKey, subject middleware2.AuthSubject, publicModel string, body map[string]any) (*service.VideoTaskRecord, error) {
	coordinator := service.DefaultIdempotencyCoordinator()
	if coordinator == nil {
		// 协调器不可用（退化路径）：直接创建，与未引入幂等前行为一致。
		return h.videoTaskService.CreateTask(c, apiKey.GroupID, subject.UserID, apiKey.ID, publicModel, body)
	}
	actorScope := "user:" + strconv.FormatInt(subject.UserID, 10)
	key := resolveMediaIdempotencyKey(c.GetHeader("Idempotency-Key"), body)
	if key == "" {
		key = deriveMediaAutoIdempotencyKey(actorScope, c.Request.Method, c.FullPath(), body)
	}
	var record *service.VideoTaskRecord
	result, err := coordinator.Execute(c.Request.Context(), service.IdempotencyExecuteOptions{
		Scope:          "video_create",
		ActorScope:     actorScope,
		Method:         c.Request.Method,
		Route:          c.FullPath(),
		IdempotencyKey: key,
		Payload:        body,
		RequireKey:     false,
	}, func(ctx context.Context) (any, error) {
		rec, e := h.videoTaskService.CreateTask(c, apiKey.GroupID, subject.UserID, apiKey.ID, publicModel, body)
		if e != nil {
			return nil, e
		}
		record = rec
		return rec, nil
	})
	if result != nil {
		if rec, ok := result.Data.(*service.VideoTaskRecord); ok {
			record = rec
		} else if rec := decodeVideoTaskRecord(result.Data); rec != nil {
			record = rec
		}
	}
	if record != nil {
		// 任务一旦落库（可能已预扣）就必须返回 local_id，否则用户付费却拿不到产物。
		return record, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("video gateway: create result missing task record")
}

// decodeVideoTaskRecord 在幂等重放时把存储的 JSON 数据（map)还原为 VideoTaskRecord，
// 与 media_gateway_handler.go 的 decodeMediaTaskRecord 同职责。
func decodeVideoTaskRecord(data any) *service.VideoTaskRecord {
	if data == nil {
		return nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	var rec service.VideoTaskRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil
	}
	return &rec
}

// GetTask GET /v1/videos/:task_id
// 响应体：{ "id": "vid_xxx", "status": "succeeded", "model": "seedance-2.5", "video_url": "..." }
func (h *VideoGatewayHandler) GetTask(c *gin.Context) {
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		videoErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		videoErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}

	taskID := videoTaskIDParam(c)
	if taskID == "" {
		videoErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "task_id is required")
		return
	}

	record, err := h.videoTaskService.GetTask(c.Request.Context(), taskID, subject.UserID)
	if err != nil {
		h.logger.Warn("video_gateway.get_task_failed",
			zap.String("task_id", taskID),
			zap.Int64("user_id", subject.UserID),
			zap.Int64("api_key_id", apiKey.ID),
			zap.Error(err),
		)
		videoErrorResponse(c, http.StatusNotFound, "not_found_error", "Video task not found")
		return
	}

	response := videoTaskResponse{
		ID:        record.LocalID,
		Status:    record.Status,
		Model:     record.PublicModel,
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339),
	}
	if record.VideoURL != "" {
		response.URL = record.VideoURL
	}
	if record.ThumbnailURL != "" {
		response.ThumbnailURL = record.ThumbnailURL
	}
	if record.DurationSec > 0 {
		response.DurationSec = record.DurationSec
	}
	if record.Resolution != "" {
		response.Resolution = record.Resolution
	}
	if record.ErrorMessage != "" {
		// 落库 ErrorMessage 保留上游原文供运营排障；客户端返回整理后的真实原因，
		// 提取不到可读原因时才回退平台统一话术（"Upstream request failed"）。
		response.Error = service.MediaTaskClientErrorMessage(record.ErrorMessage)
	}
	if record.FinishedAt != nil {
		response.FinishedAt = record.FinishedAt.UTC().Format(time.RFC3339)
	}

	c.JSON(http.StatusOK, response)
}

// GetTaskContent GET /v1/videos/:task_id/content
// 302 重定向到实际视频 URL，或 404 如果任务未完成/无视频 URL。
func (h *VideoGatewayHandler) GetTaskContent(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		videoErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}

	taskID := videoTaskIDParam(c)
	if taskID == "" {
		videoErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "task_id is required")
		return
	}

	record, err := h.videoTaskService.GetTask(c.Request.Context(), taskID, subject.UserID)
	if err != nil {
		videoErrorResponse(c, http.StatusNotFound, "not_found_error", "Video task not found")
		return
	}

	if record.Status != "succeeded" || record.VideoURL == "" {
		videoErrorResponse(c, http.StatusNotFound, "not_found_error", "Video content not available")
		return
	}

	c.Redirect(http.StatusFound, record.VideoURL)
}

// --- 响应结构 ---

type videoTaskResponse struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Model        string `json:"model"`
	URL          string `json:"url,omitempty"`
	ThumbnailURL string `json:"thumbnail_url,omitempty"`
	Resolution   string `json:"resolution,omitempty"`
	DurationSec  int    `json:"duration_sec,omitempty"`
	Error        string `json:"error,omitempty"`
	CreatedAt    string `json:"created_at"`
	FinishedAt   string `json:"finished_at,omitempty"`
}

// --- 辅助函数 ---

// videoErrorResponse 返回 OpenAI 风格错误响应。
func videoErrorResponse(c *gin.Context, status int, errType, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"type":    errType,
			"message": message,
		},
	})
}

// readVideoRequestBody 读取请求体（最多 maxMediaBodySize = 32MB）。
// 与统一媒体入口同口径：32MB 以容纳内联 base64 参考视频（落盘成临时 URL 前）。
func readVideoRequestBody(c *gin.Context) ([]byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMediaBodySize)
	return io.ReadAll(c.Request.Body)
}

// videoTaskIDParam resolves a local task id from either the dedicated
// /video-tasks/:task_id route or the unified /videos/:request_id route.
func videoTaskIDParam(c *gin.Context) string {
	if taskID := strings.TrimSpace(c.Param("task_id")); taskID != "" {
		return taskID
	}
	return strings.TrimSpace(c.Param("request_id"))
}
