package handler

// media_gateway_handler.go — 用户侧统一媒体生成网关（图片 / 视频 / 音频）。
// 端点：
//   POST /v1/media/generations   创建媒体生成任务
//   GET  /v1/media/:id           查询任务状态
//   GET  /v1/media/:id/content   获取产物内容（302）
//
// 低耦合：仅依赖 service.MediaTaskService，不直接访问 repository 或 adapter。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// DefaultVideoModel 是视频生成端点未传 model 时使用的默认模型。
// 与 DefaultImageModel（见 media_gateway_images.go）同口径：客户端只配
// base_url + api_key 就能生成视频，不必先查模型清单。
const DefaultVideoModel = "seedance-2.0-mini"

// MediaGatewayHandler 用户侧统一媒体生成网关 handler。
type MediaGatewayHandler struct {
	mediaTaskService    *service.MediaTaskService
	billingCacheService *service.BillingCacheService
	// videoWorstCaseEstimator 估算视频创建端在途预留的最坏情况费用（USD）；nil 时不预留（fail-open）。
	videoWorstCaseEstimator videoWorstCaseEstimator
	logger                  *zap.Logger
}

// SetVideoWorstCaseEstimator 注入视频「最坏情况费用」估算器（创建端余额在途预留用）。
// 用 setter 而非构造函数参数，避免改动 NewMediaGatewayHandler 的既有调用点与单测；
// 未注入时视频创建端不做在途预留（结算端 billing.max_balance_overdraft 硬下限仍生效）。
func (h *MediaGatewayHandler) SetVideoWorstCaseEstimator(est videoWorstCaseEstimator) {
	h.videoWorstCaseEstimator = est
}

// NewMediaGatewayHandler 创建 handler 实例。
func NewMediaGatewayHandler(mediaTaskService *service.MediaTaskService, billingCacheService *service.BillingCacheService) *MediaGatewayHandler {
	return &MediaGatewayHandler{
		mediaTaskService:    mediaTaskService,
		billingCacheService: billingCacheService,
		logger:              logger.L(),
	}
}

// AudioSpeech POST /v1/audio/speech
// OpenAI 兼容同步端点。返回原始音频字节（Content-Type 由 adapter 声明实际格式，
// 未声明时为 audio/mpeg），或 302 到上游音频 URL。
func (h *MediaGatewayHandler) AudioSpeech(c *gin.Context) {
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		mediaErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		mediaErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}
	subscription, _ := middleware2.GetSubscriptionFromContext(c)

	bodyBytes, err := readMediaRequestBody(c)
	if err != nil {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", mediaBodyErrorMessage(err))
		return
	}
	if len(bodyBytes) == 0 {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return
	}
	var body map[string]any
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Invalid JSON body")
		return
	}
	publicModel, _ := body["model"].(string)
	if strings.TrimSpace(publicModel) == "" {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	// 调用前额度检查
	if h.billingCacheService != nil {
		if err := h.billingCacheService.CheckBillingEligibility(
			c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription,
			service.QuotaPlatform(c.Request.Context(), apiKey),
		); err != nil {
			status, code, message, retryAfter := billingErrorDetails(err, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			mediaErrorResponse(c, status, code, message)
			return
		}
		// 每小时 token 流量控制：未充值用户超出每小时上限直接 429。
		if _, err := h.billingCacheService.HourlyTokenGate(c.Request.Context(), apiKey.User.ID); err != nil {
			status, code, message, retryAfter := billingErrorDetails(err, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			mediaErrorResponse(c, status, code, message)
			return
		}
	}

	speech, err := h.mediaTaskService.ResolveAudioSpeechBytes(
		c, c.Request.Context(), apiKey.GroupID, apiKey.UserID, apiKey.ID, publicModel, body,
	)
	if err != nil {
		h.logger.Warn("media_gateway.audio_speech_failed",
			zap.Int64("user_id", subject.UserID),
			zap.String("model", publicModel),
			zap.Error(err),
		)
		// MiniMax 网关音色 ID 无效/过期属于客户端参数问题，不能笼统回 502。
		if errors.Is(err, service.ErrMiniMaxBadRequest) || errors.Is(err, service.ErrMiniMaxInvalidToken) {
			mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "Invalid or expired voice id")
			return
		}
		mediaErrorResponse(c, http.StatusBadGateway, "api_error", "Audio speech request failed")
		return
	}
	if speech != nil && len(speech.Bytes) > 0 {
		// Content-Type 由 adapter 按真实格式声明（DeepSeek 只有 wav/pcm、
		// 千问默认 wav），未声明时沿用历史 audio/mpeg，避免客户端把 wav 按 mp3 存。
		c.Data(http.StatusOK, speech.ContentType, speech.Bytes)
		return
	}
	if speech != nil && speech.URL != "" {
		c.Redirect(http.StatusFound, speech.URL)
		return
	}
	// 既无字节也无 URL（异步任务），回退到统一任务流程
	h.Create(c)
}

// audioFileEndpoint 处理 OpenAI 兼容 /audio/transcriptions 与 /audio/translations。
// 读取 multipart file，转发到上游同名端点，返回上游 JSON。
func (h *MediaGatewayHandler) audioFileEndpoint(c *gin.Context, endpoint string) {
	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		mediaErrorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		mediaErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}
	subscription, _ := middleware2.GetSubscriptionFromContext(c)
	// 读 multipart
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "file field is required")
		return
	}
	defer func() { _ = file.Close() }()
	fileBytes, err := io.ReadAll(io.LimitReader(file, 200<<20))
	if err != nil {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "read file failed")
		return
	}
	model := strings.TrimSpace(c.PostForm("model"))
	if model == "" {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}

	// 与 /v1/audio/speech、/v1/media/generations 同一口径：调用上游前先做额度/余额
	// 校验（含每小时 token 流量控制），避免零余额 Key 白嫖语音接口。
	if h.billingCacheService != nil {
		if err := h.billingCacheService.CheckBillingEligibility(
			c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription,
			service.QuotaPlatform(c.Request.Context(), apiKey),
		); err != nil {
			status, code, message, retryAfter := billingErrorDetails(err, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			mediaErrorResponse(c, status, code, message)
			return
		}
		if _, err := h.billingCacheService.HourlyTokenGate(c.Request.Context(), apiKey.User.ID); err != nil {
			status, code, message, retryAfter := billingErrorDetails(err, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			mediaErrorResponse(c, status, code, message)
			return
		}
	}

	extraForm := map[string]string{}
	for k := range c.Request.MultipartForm.Value {
		switch k {
		case "model", "file":
			continue
		default:
			extraForm[k] = c.PostForm(k)
		}
	}

	// 幂等：同一 Key 重放同一转写请求（网络抖动重试）只扣一次费。
	// 幂等键优先取 Idempotency-Key 头，其次 request_id / request-id 表单字段；
	// 都没有时使用 (用户+端点+模型+音频摘要) 派生的稳定键，自动去重。
	actorScope := "user:" + strconv.FormatInt(subject.UserID, 10)
	idemKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(extraForm["request_id"])
	}
	if idemKey == "" {
		idemKey = strings.TrimSpace(extraForm["request-id"])
	}

	var (
		respBody []byte
		// 幂等重放时不再调上游与不再扣费，直接回放首次响应。
		replayed = false
		execErr  error
	)
	coordinator := service.DefaultIdempotencyCoordinator()
	if coordinator != nil && idemKey != "" {
		result, err := coordinator.Execute(c.Request.Context(), service.IdempotencyExecuteOptions{
			Scope:          "audio_file",
			ActorScope:     actorScope,
			Method:         c.Request.Method,
			Route:          endpoint,
			IdempotencyKey: idemKey,
			Payload: map[string]any{
				"model":    model,
				"endpoint": endpoint,
				"file_sha": fmt.Sprintf("%x", sha256.Sum256(fileBytes)),
				"extra":    extraForm,
			},
			RequireKey: false,
		}, func(ctx context.Context) (any, error) {
			body, callErr := h.callAudioTranscription(c, ctx, apiKey, subject, model, endpoint, fileBytes, header, extraForm)
			if callErr != nil {
				return nil, callErr
			}
			return body, nil
		})
		if result != nil {
			replayed = result.Replayed
			if result.Data != nil {
				if raw, ok := decodeAudioFileIdempotentResponse(result.Data); ok {
					respBody = raw
				}
			}
		}
		execErr = err
	} else {
		respBody, execErr = h.callAudioTranscription(c, c.Request.Context(), apiKey, subject, model, endpoint, fileBytes, header, extraForm)
	}
	if execErr != nil {
		mediaErrorResponse(c, http.StatusBadGateway, "api_error", "Audio file request failed")
		return
	}
	if replayed {
		c.Header("X-Idempotency-Replayed", "true")
	}
	// 直接原样返回上游 JSON（OpenAI 格式 {"text":"..."}）。
	c.Data(http.StatusOK, "application/json", respBody)
}

// callAudioTranscription 调用上游音频文件端点并完成结算。
// 成功 → 按音频时长计费；整单失败 → 写 0 费用 usage_logs（调用过就有记录）。
func (h *MediaGatewayHandler) callAudioTranscription(
	c *gin.Context,
	ctx context.Context,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	model, endpoint string,
	fileBytes []byte,
	header *multipart.FileHeader,
	extraForm map[string]string,
) ([]byte, error) {
	if h.mediaTaskService == nil {
		return nil, errors.New("media gateway: media task service not configured")
	}
	res, err := h.mediaTaskService.ResolveAudioTranscriptionResult(
		c, ctx, apiKey.GroupID, model, endpoint, fileBytes, header.Filename, header.Header.Get("Content-Type"), extraForm,
	)
	if err != nil {
		// 结算必须脱离客户端取消链：上游已经成功/失败，记录不能因客户端断开丢失。
		settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		h.mediaTaskService.WriteAudioTranscriptionFailureLog(settleCtx, subject.UserID, apiKey.ID, model, endpoint, fileBytes, extraForm)
		cancel()
		return nil, err
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	h.mediaTaskService.SettleAudioTranscription(settleCtx, subject.UserID, apiKey.ID, model, res.UpstreamModel, endpoint, res.Account, fileBytes, extraForm)
	cancel()
	return res.Body, nil
}

// decodeAudioFileIdempotentResponse 把幂等协调器回放的 Data 还原成响应体字节。
//
// 协调器把响应存成 JSON 文本，重放时 json.Unmarshal 成通用 any：
//   - 上游 JSON 对象（{"text":...}）→ map[string]any
//   - 上游 JSON 数组或首轮存成 []byte → []any
//   - 纯字符串 → string（极端情况）
//
// 三种形态都要还原成可写的字节。
func decodeAudioFileIdempotentResponse(data any) ([]byte, bool) {
	switch v := data.(type) {
	case nil:
		return nil, false
	case []byte:
		return v, true
	case string:
		return []byte(v), true
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, false
		}
		return raw, true
	}
}

// AudioTranscription POST /v1/audio/transcriptions
func (h *MediaGatewayHandler) AudioTranscription(c *gin.Context) {
	h.audioFileEndpoint(c, "/v1/audio/transcriptions")
}

// AudioTranslation POST /v1/audio/translations
func (h *MediaGatewayHandler) AudioTranslation(c *gin.Context) {
	h.audioFileEndpoint(c, "/v1/audio/translations")
}

// mediaCreateIdempotent 创建媒体任务；当请求带 Idempotency-Key 头时用幂等协调器包住，
// 防止客户端重试重复创建付费任务。坐标器不可用时退化为直接执行。
func (h *MediaGatewayHandler) mediaCreateIdempotent(
	c *gin.Context,
	kind service.MediaKind,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	publicModel string,
	body map[string]any,
) (*service.MediaTaskRecord, bool, error) {
	coordinator := service.DefaultIdempotencyCoordinator()
	if coordinator == nil {
		// 协调器不可用（退化路径）同样走结果收敛：任务已落库就按成功返回，
		// 保证"有 local_id 就有产物"这条不变量在两条路径上完全一致。
		record, err := h.mediaTaskService.CreateTask(c, kind, apiKey.GroupID, subject.UserID, apiKey.ID, publicModel, body)
		return resolveMediaCreateOutcome(record, false, err)
	}

	actorScope := "user:" + strconv.FormatInt(subject.UserID, 10)
	key := resolveMediaIdempotencyKey(c.GetHeader("Idempotency-Key"), body)
	if key == "" {
		// #2 无幂等键重复扣费：调用方未显式提供键时，按 (用户+端点+请求体) 派生稳定
		// 兜底键，自动套上幂等保护，防网络超时重试造成的双创建/双扣费。带显式键的
		// 客户端走原路径，行为完全不变；派生键含 actorScope（用户维度）故不同用户不串键。
		key = deriveMediaAutoIdempotencyKey(actorScope, c.Request.Method, c.FullPath(), body)
	}
	var record *service.MediaTaskRecord
	result, err := coordinator.Execute(c.Request.Context(), service.IdempotencyExecuteOptions{
		Scope:          "media_create",
		ActorScope:     actorScope,
		Method:         c.Request.Method,
		Route:          c.FullPath(),
		IdempotencyKey: key,
		Payload:        body,
		RequireKey:     false,
	}, func(ctx context.Context) (any, error) {
		rec, err := h.mediaTaskService.CreateTask(c, kind, apiKey.GroupID, subject.UserID, apiKey.ID, publicModel, body)
		if err != nil {
			return nil, err
		}
		record = rec
		return rec, nil
	})
	replayed := result != nil && result.Replayed
	if result != nil {
		if rec, ok := result.Data.(*service.MediaTaskRecord); ok {
			record = rec
		} else if rec := decodeMediaTaskRecord(result.Data); rec != nil {
			record = rec
		}
	}
	if err != nil && record != nil {
		// 任务已经落库（同步图片甚至已经扣费），之后的幂等落库/回读失败只降级：
		// 本次调用失去重放保护，但 local_id 必须交给客户端 —— 否则用户为一条
		// succeeded 的任务付费，却永远拿不到产物（历史事故：客户端收到 502）。
		h.logger.Warn("media_gateway.idempotency_degraded_after_create",
			zap.String("local_id", record.LocalID),
			zap.String("status", record.Status),
			zap.String("model", record.PublicModel),
			zap.Error(err),
		)
	}
	return resolveMediaCreateOutcome(record, replayed, err)
}

// errMediaCreateRecordMissing 表示幂等协调器报告成功，却没能给出任务记录。
//
// 这是内部不一致（存储里的响应体无法还原为任务记录）。必须显式报错：调用方
// 依赖非 nil 的 *MediaTaskRecord 渲染响应，静默返回 nil 会在下一行解引用时 panic。
var errMediaCreateRecordMissing = errors.New("media gateway: media create result missing task record")

// resolveMediaCreateOutcome 收敛"幂等协调器 + 任务创建"的结果。
//
// 不变量：任务一旦落库就不再被后续步骤的失败推翻 —— record 非空时一律按成功
// 返回（无论幂等协调器是否报错），因为任务可能已经计费，客户端只有拿到
// local_id 才能查询/下载产物。record 为空时才把错误向上冒泡。
func resolveMediaCreateOutcome(record *service.MediaTaskRecord, replayed bool, err error) (*service.MediaTaskRecord, bool, error) {
	if record != nil {
		return record, replayed, nil
	}
	if err != nil {
		return nil, false, err
	}
	return nil, false, errMediaCreateRecordMissing
}

// resolveMediaIdempotencyKey 决定本次创建用哪个幂等键。
//
// 与 /v1/images/generations/async 保持同一口径：Idempotency-Key 头优先（跨语言
// 通用做法），其次回落到请求体 request_id。视频创建与同步生图共用
// mediaCreateIdempotent，因此两条链路一起获益。request_id 只是本网关的标识，
// adapter 侧已把它从上游请求体中剔除。
//
// 两者都为空时返回空串：由调用方决定是否派生兜底键（见 deriveMediaAutoIdempotencyKey），
// 保持"未提供键"语义不变。
func resolveMediaIdempotencyKey(headerKey string, body map[string]any) string {
	if key := strings.TrimSpace(headerKey); key != "" {
		return key
	}
	if body == nil {
		return ""
	}
	value, ok := body["request_id"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// deriveMediaAutoIdempotencyKey 在调用方未显式提供幂等键时，按 (用户+端点+请求体)
// 派生一个稳定键，自动套上幂等保护，防网络超时重试造成的双创建/双扣费（#2）。
//
// 关键点：派生键 = "auto:" + BuildIdempotencyFingerprint(method, route, actorScope, body)，
// 与 IdempotencyCoordinator.Execute 内部计算指纹所用的 method/route/actorScope/payload
// 完全一致——因此同一次请求（内容相同）重试时，Execute 会算出同一个指纹、同一个键，
// 命中既有 processing/succeeded 记录完成去重；而内容不同的两次请求指纹不同、键不同，
// 不会误合并。actorScope 含用户维度，跨用户不串键。
func deriveMediaAutoIdempotencyKey(actorScope, method, route string, body map[string]any) string {
	if strings.TrimSpace(actorScope) == "" {
		actorScope = "anonymous"
	}
	fp, err := service.BuildIdempotencyFingerprint(method, route, actorScope, body)
	if err != nil {
		// 派生失败极少见（仅请求体无法 JSON 化）；返回空串退化为无幂等保护的
		// legacy 行为，不中断调用方，也不改变"未提供键"的语义。
		return ""
	}
	return "auto:" + fp
}

// decodeMediaTaskRecord 在幂等重放时把存储的 JSON 数据（map)还原为 MediaTaskRecord。
func decodeMediaTaskRecord(data any) *service.MediaTaskRecord {
	if data == nil {
		return nil
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	var rec service.MediaTaskRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil
	}
	return &rec
}

// mediaCreateOutcome 是创建媒体任务的公共结果：成功时带任务记录，
// 失败时带已经映射好的 HTTP 状态码 + OpenAI 风格错误字段。
// 抽出它的原因是 /v1/media/generations 与 OpenAI 兼容的 /v1/images/* 必须
// 共享同一套鉴权、权限与额度校验，只有最后一步响应结构不同。
type mediaCreateOutcome struct {
	record   *service.MediaTaskRecord
	replayed bool
	status   int
	errType  string
	message  string
}

// resolveMediaCreateModel 返回本次媒体创建使用的模型名；缺省时用 defaultModel 补齐并写回 body，
// 确保幂等载荷、在途预留、计费与任务落库都看到同一个模型名。
// defaultModel 为空表示该入口不允许省略 model（生图端点已在归一化阶段补 DefaultImageModel）。
func resolveMediaCreateModel(body map[string]any, defaultModel string) string {
	model, _ := body["model"].(string)
	if strings.TrimSpace(model) != "" {
		return model
	}
	if strings.TrimSpace(defaultModel) == "" {
		return ""
	}
	body["model"] = defaultModel
	return defaultModel
}

// createMediaTask 执行创建媒体任务的公共流程：鉴权 → 读参 → 图片权限 → 额度 → 落库。
// defaultModel 仅对缺省 model 的调用生效：视频入口传 DefaultVideoModel，
// 生图入口（已在 normalizeOpenAIImageBody 补 DefaultImageModel）传空串。
// 调用方负责按自己的响应契约渲染 record。
func (h *MediaGatewayHandler) createMediaTask(c *gin.Context, defaultModel string) mediaCreateOutcome {
	fail := func(status int, errType, message string) mediaCreateOutcome {
		return mediaCreateOutcome{status: status, errType: errType, message: message}
	}

	apiKey, ok := middleware2.GetAPIKeyFromContext(c)
	if !ok {
		return fail(http.StatusUnauthorized, "authentication_error", "Invalid API key")
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		return fail(http.StatusUnauthorized, "authentication_error", "User context not found")
	}
	subscription, _ := middleware2.GetSubscriptionFromContext(c)

	bodyBytes, err := readMediaRequestBody(c)
	if err != nil {
		return fail(http.StatusBadRequest, "invalid_request_error", mediaBodyErrorMessage(err))
	}
	if len(bodyBytes) == 0 {
		return fail(http.StatusBadRequest, "invalid_request_error", "Request body is empty")
	}

	var body map[string]any
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		return fail(http.StatusBadRequest, "invalid_request_error", "Invalid JSON body")
	}

	publicModel := resolveMediaCreateModel(body, defaultModel)
	if publicModel == "" {
		return fail(http.StatusBadRequest, "invalid_request_error", "model is required")
	}
	kind := service.MediaKindFromModel(publicModel, body)

	// 生图权限：与 /v1/images/* 保持同一口径。统一媒体链路是本平台的推荐入口，
	// 若这里不校验，后台的「允许生成图片」开关形同虚设——客户端绕道
	// /v1/media/generations 就能出图。只拦图片类任务，视频 / 音频不受影响，
	// 避免把既有视频调用一并挡在门外。
	if kind == service.MediaKindImage && !service.GroupAllowsImageGeneration(apiKey.Group) {
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		return fail(http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
	}

	// 调用前额度/余额检查：余额或平台配额不足时直接拒绝，避免白白调用上游。
	if h.billingCacheService != nil {
		if err := h.billingCacheService.CheckBillingEligibility(
			c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription,
			service.QuotaPlatform(c.Request.Context(), apiKey),
		); err != nil {
			reqLog := h.logger.With(
				zap.Int64("user_id", subject.UserID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.String("model", publicModel),
				zap.String("kind", string(kind)),
			)
			reqLog.Info("media_gateway.billing_eligibility_check_failed", zap.Error(err))
			status, code, message, retryAfter := billingErrorDetails(err, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			return fail(status, code, message)
		}
		// 每小时 token 流量控制：未充值用户超出每小时上限直接 429。
		if _, err := h.billingCacheService.HourlyTokenGate(c.Request.Context(), apiKey.User.ID); err != nil {
			h.logger.Info("media_gateway.hourly_token_limit_exceeded",
				zap.Int64("user_id", subject.UserID),
				zap.Int64("api_key_id", apiKey.ID),
				zap.String("model", publicModel),
				zap.Error(err),
			)
			status, code, message, retryAfter := billingErrorDetails(err, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			return fail(status, code, message)
		}
	}

	reqLog := h.logger.With(
		zap.String("component", "handler.media_gateway"),
		zap.Int64("user_id", subject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
		zap.String("model", publicModel),
		zap.String("kind", string(kind)),
	)

	// 异步视频创建端余额在途预留（只对视频生效；图片/音频原有链路不变）。
	// 按「最坏情况费用」预估并登记预留，避免多个并发视频请求在余额缓存里看到同一份
	// 余额而集体透支；余额不足直接 402，不调用上游、不建任务。
	// 预留句柄的异步引用交给 MediaTaskService 在任务终态时归还（见 RegisterInflightRelease），
	// handler 结束时只归还 handler 引用；引擎开关关闭 / 订阅模式 / 估算失败时 fail-open。
	inflightDone := inflightNoop
	inflightRelease := inflightNoop
	hasInflightRelease := false
	if kind == service.MediaKindVideo {
		done, release, inflightErr := h.reserveVideoInflight(c, apiKey, subscription, publicModel, body)
		if inflightErr != nil {
			reqLog.Info("media_gateway.inflight_reservation_rejected", zap.Error(inflightErr))
			status, code, message, retryAfter := billingErrorDetails(inflightErr, c.GetHeader("Accept-Language"))
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(retryAfter))
			}
			return fail(status, code, message)
		}
		inflightDone = done
		inflightRelease = release
		hasInflightRelease = true
		// 兜底：创建失败（上游创建失败 / 参数校验失败 / 选号失败 / 写库失败）时没有任何任务
		// 需要跟踪，此刻归还异步引用。成功时下面已把同一个 release 登记到 MediaTaskService
		// （幂等 sync.Once），这里再调一次是 no-op；没有出现新任务 → 不会重复释放。
		defer inflightRelease()
	}
	defer inflightDone()

	record, replayed, err := h.mediaCreateIdempotent(c, kind, apiKey, subject, publicModel, body)
	if err != nil {
		reqLog.Error("media_gateway.create_task_failed", zap.Error(err))
		if errors.Is(err, service.ErrNoAvailableMediaAccount) || strings.Contains(err.Error(), "no available account") {
			// 选号失败发生在计费之前：任务表与用量明细都不会有记录，
			// 这条日志是运营侧唯一的排障线索（哪个分组缺哪个模型）。
			reqLog.Warn("media_gateway.no_available_account",
				zap.Any("group_id", apiKey.GroupID),
				zap.String("group_platform", mediaGroupPlatform(apiKey)),
				zap.String("model", publicModel),
				zap.String("kind", string(kind)),
			)
		}
		status, errType, message, retryAfter := mediaCreateErrorDetail(err, publicModel)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		return fail(status, errType, message)
	}

	// 任务已落库：把异步引用登记到媒体任务服务，由终态写点（或创建即终态时立刻）归还。
	// 同步即终态（视频同步返回 URL）必须在登记后立即释放，避免无谓占用余额直到 TTL。
	if record != nil && hasInflightRelease && h.mediaTaskService != nil {
		h.mediaTaskService.RegisterInflightRelease(record.LocalID, inflightRelease)
		if service.IsMediaTaskTerminal(record.Status) {
			inflightRelease()
		}
	}

	reqLog.Info("media_gateway.create_task_succeeded",
		zap.String("local_id", record.LocalID),
		zap.String("status", record.Status),
	)

	return mediaCreateOutcome{record: record, replayed: replayed, status: http.StatusAccepted}
}

// mediaNoAvailableAccountMessage 生成"选不到号"的可读错误。
//
// 此前这里是一句无上下文的 "No available media generation channels"，用户看不出
// 是模型没挂、分组没账号，还是账号被限流。选号阶段在计费之前就失败，任务表与
// 用量明细都不会有记录，所以错误信息是唯一的排障线索，必须说清该做什么。
func mediaNoAvailableAccountMessage(model string) string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return "No available media generation channel for the requested model"
	}
	return fmt.Sprintf(
		"当前分组没有可服务模型 %s 的可用账号：请在该分组内添加支持此模型的账号并挂上该模型，或改用 composite 分组由平台按模型自动选择通道",
		trimmed,
	)
}

// mediaCreateErrorDetail 把"创建媒体任务失败"的错误映射为 HTTP 状态、错误类型、
// 用户可读消息与 Retry-After 秒数。
//
// 分级原则（避免历史上"一切创建失败都 502"的误导）：
//   - 参数契约错误（如 resolution 档位非法）→ 400，客户端改参数才有意义；
//   - 选号失败（分组里没有账号挂该模型）→ 503 + 容量提示，运营据此挂账号；
//   - 带 HTTP 语义的基础设施错误（幂等键冲突 409、幂等存储不可用 503 等）原样
//     透出并附带 Retry-After，客户端才不会把"该重试/该换键"误判为上游故障；
//   - 其余才是真正的上游/未知故障 → 502。
//
// 注意：任务已落库的情形不会走到这里（见 resolveMediaCreateOutcome），
// 因此本函数只负责"确实没创建出任务"的错误。
func mediaCreateErrorDetail(err error, publicModel string) (status int, errType, message string, retryAfter int) {
	var invalidReq *service.MediaInvalidRequestError
	if errors.As(err, &invalidReq) {
		return http.StatusBadRequest, "invalid_request_error", invalidReq.Reason, 0
	}
	// MiniMax 网关音色 ID 无效/过期 / 归属映射不存在：改参数才能成功，不是上游故障。
	if errors.Is(err, service.ErrMiniMaxBadRequest) || errors.Is(err, service.ErrMiniMaxInvalidToken) {
		return http.StatusBadRequest, "invalid_request_error", "Invalid or expired voice id", 0
	}
	if errors.Is(err, service.ErrMiniMaxStoreUnavailable) {
		return http.StatusServiceUnavailable, "api_error", "MiniMax gateway storage is temporarily unavailable", 0
	}
	// errors.Is 判定哨兵错误；文案兜底保留，兼容旧版 service 返回的裸字符串错误。
	if errors.Is(err, service.ErrNoAvailableMediaAccount) || strings.Contains(err.Error(), "no available account") {
		return http.StatusServiceUnavailable, "capacity_error", mediaNoAvailableAccountMessage(publicModel), 0
	}
	// 幂等"进行中 / 退避中"属于"稍后重试"语义，必须映射成可重试类型并保留
	// Retry-After；原样透出 409 + invalid_request_error 会让标准 SDK 当成请求格式
	// 错误、永不自动重试，造成"参数明明对却一直失败"的稳定性质疑。429 + rate_limit_error
	// 是这类退避的标准映射，客户端按 Retry-After 退避后重试即可成功（不会重复计费）。
	if errors.Is(err, service.ErrIdempotencyRetryBackoff) || errors.Is(err, service.ErrIdempotencyInProgress) {
		var appErr *infraerrors.ApplicationError
		msg := "Request is throttled by the idempotency backoff window, retry after the Retry-After duration"
		if errors.As(err, &appErr) {
			msg = appErr.Message
		}
		return http.StatusTooManyRequests, "rate_limit_error", msg, service.RetryAfterSecondsFromError(err)
	}
	// 上游明确失败且账号切换已耗尽：把上游可读原因整理后回给调用方，避免笼统 502。
	var upstreamErr *service.MediaUpstreamRequestError
	if errors.As(err, &upstreamErr) && strings.TrimSpace(upstreamErr.Message) != "" {
		return http.StatusBadGateway, "api_error", service.MediaTaskClientErrorMessage(upstreamErr.Message), 0
	}
	var appErr *infraerrors.ApplicationError
	if errors.As(err, &appErr) && appErr.Code >= 400 && appErr.Code <= 599 {
		errType = "api_error"
		if appErr.Code < 500 {
			errType = "invalid_request_error"
		}
		return int(appErr.Code), errType, appErr.Message, service.RetryAfterSecondsFromError(err)
	}
	return http.StatusBadGateway, "api_error", "Media generation request failed", 0
}

// mediaGroupPlatform 取分组平台名，仅用于日志字段（分组可能未预加载）。
func mediaGroupPlatform(apiKey *service.APIKey) string {
	if apiKey == nil || apiKey.Group == nil {
		return ""
	}
	return apiKey.Group.Platform
}

// awaitMediaTask 按 ?wait=N 等待任务到达终态，返回最终记录（失败时回退原记录）。
// 不传 wait 时返回原记录且不额外等待 —— 现有异步客户端行为完全不变。
func (h *MediaGatewayHandler) awaitMediaTask(c *gin.Context, record *service.MediaTaskRecord, defaultWait time.Duration) *service.MediaTaskRecord {
	if record == nil || service.IsMediaTaskTerminal(record.Status) {
		return record
	}
	wait := parseMediaWaitParam(c.Query("wait"), defaultWait)
	if wait <= 0 {
		return record
	}
	userID := record.UserID
	refreshed, err := h.mediaTaskService.AwaitTerminal(c.Request.Context(), record.LocalID, userID, wait)
	if err != nil || refreshed == nil {
		return record
	}
	return refreshed
}

// parseMediaWaitParam 解析 ?wait=N（秒）。非法值回落默认值，上限 180 秒。
func parseMediaWaitParam(raw string, defaultWait time.Duration) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultWait
	}
	seconds, err := strconv.Atoi(trimmed)
	if err != nil || seconds < 0 {
		return defaultWait
	}
	// wait=0 是显式的"不要等待"，不能被默认值覆盖。
	if seconds == 0 {
		return 0
	}
	wait := time.Duration(seconds) * time.Second
	if wait > service.MaxMediaTaskWait {
		wait = service.MaxMediaTaskWait
	}
	return wait
}

// Create POST /v1/media/generations
// 请求体：{ "model": "seedance-2.0-mini", "prompt": "...", ... }（model 可省略，缺省 seedance-2.0-mini）
// 响应体：{ "id": "vid_xxx", "status": "processing", "model": "seedance-2.0-mini" }
//
// 兼容说明：状态码恒为 202（与历史行为一致），但带 ?wait=N 时响应里的
// status / url 会反映等待后的最新状态，客户端可省去轮询。
func (h *MediaGatewayHandler) Create(c *gin.Context) {
	outcome := h.createMediaTask(c, DefaultVideoModel)
	if outcome.record == nil {
		mediaErrorResponse(c, outcome.status, outcome.errType, outcome.message)
		return
	}
	if outcome.replayed {
		c.Header("X-Idempotency-Replayed", "true")
	}
	record := h.awaitMediaTask(c, outcome.record, 0)

	response := mediaTaskResponse{
		ID:        record.LocalID,
		Status:    record.Status,
		Model:     record.PublicModel,
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339),
	}
	if record.MediaURL != "" {
		response.URL = record.MediaURL
	}
	if len(record.MediaURLs) > 1 {
		response.URLs = record.MediaURLs
	}
	if record.ErrorMessage != "" {
		// 落库 ErrorMessage 保留上游原文供运营排障；客户端返回整理后的真实原因，
		// 提取不到可读原因时才回退平台统一话术（"Upstream request failed"）。
		response.Error = service.MediaTaskClientErrorMessage(record.ErrorMessage)
	}

	c.JSON(http.StatusAccepted, response)
}

// HasLocalTask 判断任务是否存在于统一媒体表且属于该用户。
//
// 用途：视频链路收敛后，/v1/videos/generations 产出的任务写进 media_tasks，
// 但历史上 /video-tasks 的任务仍在 video_tasks，两条链路的 local_id 都是
// "vid_ + 32 位十六进制"，无法从字面区分。status/content 查询必须先问媒体表，
// 查不到再回退到旧视频表，否则老任务会被判成 404。
func (h *MediaGatewayHandler) HasLocalTask(ctx context.Context, localID string, userID int64) bool {
	if h.mediaTaskService == nil || strings.TrimSpace(localID) == "" {
		return false
	}
	// 用不带刷新的查询：这里只是判归属，真正的状态刷新交给随后的 Get 做一次，
	// 否则每次轮询都会打两遍上游。
	record, err := h.mediaTaskService.GetTaskByLocalID(ctx, localID)
	if err != nil || record == nil {
		return false
	}
	return record.UserID == userID
}

// Get GET /v1/media/:id
func (h *MediaGatewayHandler) Get(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		mediaErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}

	taskID := mediaTaskIDParam(c)
	if taskID == "" {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "task_id is required")
		return
	}

	record, err := h.mediaTaskService.GetTask(c.Request.Context(), taskID, subject.UserID)
	if err != nil {
		h.logger.Warn("media_gateway.get_task_failed",
			zap.String("task_id", taskID),
			zap.Int64("user_id", subject.UserID),
			zap.Error(err),
		)
		mediaErrorResponse(c, http.StatusNotFound, "not_found_error", "Media task not found")
		return
	}

	response := mediaTaskResponse{
		ID:        record.LocalID,
		Status:    record.Status,
		Model:     record.PublicModel,
		CreatedAt: record.CreatedAt.UTC().Format(time.RFC3339),
	}
	if record.MediaURL != "" {
		response.URL = record.MediaURL
	}
	if len(record.MediaURLs) > 0 {
		response.URLs = record.MediaURLs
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

// GetContent GET /v1/media/:id/content
func (h *MediaGatewayHandler) GetContent(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		mediaErrorResponse(c, http.StatusUnauthorized, "authentication_error", "User context not found")
		return
	}

	taskID := mediaTaskIDParam(c)
	if taskID == "" {
		mediaErrorResponse(c, http.StatusBadRequest, "invalid_request_error", "task_id is required")
		return
	}

	record, err := h.mediaTaskService.GetTask(c.Request.Context(), taskID, subject.UserID)
	if err != nil {
		mediaErrorResponse(c, http.StatusNotFound, "not_found_error", "Media task not found")
		return
	}

	if record.Status != "succeeded" || record.MediaURL == "" {
		mediaErrorResponse(c, http.StatusNotFound, "not_found_error", "Media content not available")
		return
	}

	c.Redirect(http.StatusFound, record.MediaURL)
}

// --- 响应结构 ---

type mediaTaskResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Model  string `json:"model"`
	URL    string `json:"url,omitempty"`
	// URLs 是 n>1 时的全部产物 URL（media_urls 列全量落库）。
	// 图片为同步返回，创建响应里直接带全量；轮询路径同样返回全量。
	URLs         []string `json:"urls,omitempty"`
	ThumbnailURL string   `json:"thumbnail_url,omitempty"`
	Resolution   string   `json:"resolution,omitempty"`
	DurationSec  int      `json:"duration_sec,omitempty"`
	Error        string   `json:"error,omitempty"`
	CreatedAt    string   `json:"created_at"`
	FinishedAt   string   `json:"finished_at,omitempty"`
}

// --- 辅助函数 ---

func mediaErrorResponse(c *gin.Context, status int, errType, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"type":    errType,
			"message": message,
		},
	})
}

// maxMediaBodySize 是媒体创建请求体上限。内联 base64 参考素材会先走临时 URL
// 落盘（service.MediaTempURLStore），但请求体仍需能装下原始 base64 载荷：
// 参考视频按 6MB 原始字节编码后约 8MB，叠加多图与提示词后留足余量。
const maxMediaBodySize = 32 * 1024 * 1024

// mediaBodyErrorMessage 把读体失败转成对调用方可操作的错误文案。
func mediaBodyErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return fmt.Sprintf("Request body is too large (limit %d MB); use a smaller reference file or pass a public http(s) URL instead", maxMediaBodySize>>20)
	}
	return "Failed to read request body"
}

func readMediaRequestBody(c *gin.Context) ([]byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMediaBodySize)
	return io.ReadAll(c.Request.Body)
}

// mediaTaskIDParam 取路径里的任务 ID。
//
// 必须同时认 `request_id`：视频端点收敛后 GET /v1/videos/:request_id 会路由到
// 媒体 handler，而那条路由的参数名是 request_id（不是 task_id / id），
// 只认后两者会让所有视频状态查询都变成 "task_id is required"。
func mediaTaskIDParam(c *gin.Context) string {
	for _, key := range []string{"task_id", "id", "request_id"} {
		if taskID := strings.TrimSpace(c.Param(key)); taskID != "" {
			return taskID
		}
	}
	return ""
}
