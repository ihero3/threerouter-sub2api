package handler

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// SeedanceTasks exposes Ark's native asynchronous video task protocol.
func (h *OpenAIGatewayHandler) SeedanceTasks(c *gin.Context) {
	if c.Request.Method == http.MethodPost && c.GetHeader("Content-Type") != "" {
		mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if err != nil || mediaType != "application/json" {
			h.errorResponse(c, http.StatusUnsupportedMediaType, "invalid_request_error", "Seedance requires application/json")
			return
		}
	}
	key, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || key.Group == nil || (key.Group.Platform != service.PlatformOpenAI && key.Group.Platform != service.PlatformComposite) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Seedance requires an OpenAI or composite group")
		return
	}
	endpoint := service.SeedanceEndpointCreate
	setActualUpstreamEndpoint(c, EndpointSeedanceTasks)
	taskID := ""
	if c.Request.Method != http.MethodPost {
		taskID = service.SeedanceTaskKey(c.Param("task_id"))
		endpoint = service.SeedanceEndpointStatus
		if c.Request.Method == http.MethodDelete {
			endpoint = service.SeedanceEndpointDelete
		}
	}
	// 原生创建入口只服务 Ark/Seedance 形式账号（含 ZeroCut）：缺省 model 补默认
	// 视频模型，并把内联 base64 参考素材（content[].image_url / video_url /
	// audio_url 的 data: URL）落盘成 24h 临时公网 URL —— 火山 Seedance 只接受
	// 公网可访问的 URL。非法 data URI / 不支持类型 / 过大直接 400，不转发上游。
	if endpoint == service.SeedanceEndpointCreate && c.Request.Body != nil {
		if !h.rewriteSeedanceCreateBody(c) {
			return
		}
	}
	h.handleGrokMedia(c, endpoint, taskID)
}

// rewriteSeedanceCreateBody 读取并重写 Seedance 原生创建请求体（默认模型 +
// 内联参考素材转临时 URL），再放回 c.Request.Body 供 handleGrokMedia 读取。
// 返回 false 表示已写出错误响应，调用方必须直接返回。
func (h *OpenAIGatewayHandler) rewriteSeedanceCreateBody(c *gin.Context) bool {
	body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if handleRequestBodyReadError(c, err) {
			return false
		}
		if maxErr, ok := extractMaxBytesError(err); ok {
			h.errorResponse(c, http.StatusRequestEntityTooLarge, "invalid_request_error", buildBodyTooLargeMessage(maxErr.Limit))
			return false
		}
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Failed to read request body")
		return false
	}
	if len(body) == 0 {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Request body is empty")
		return false
	}
	patched := applyDefaultVideoModelToJSONBody(body, DefaultVideoModel)
	rewritten, changed, matErr := service.MaterializeInlineMediaRefsInJSONBody(patched, service.MediaTempFallbackBaseURL(c))
	if matErr != nil {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", matErr.Error())
		return false
	}
	if changed {
		patched = rewritten
	}
	resetMediaRequestBody(c, patched)
	return true
}

// applyDefaultVideoModelToJSONBody 在 model 缺失或为空白字符串时补默认视频模型
// （与 resolveMediaCreateModel 同口径：非字符串 / 非 JSON 对象保持原样交下游拒绝，
// 不静默把畸形请求改合法）。
func applyDefaultVideoModelToJSONBody(body []byte, defaultModel string) []byte {
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return body
	}
	model := gjson.GetBytes(body, "model")
	if model.Exists() {
		if model.Type != gjson.String || strings.TrimSpace(model.String()) != "" {
			return body
		}
	}
	patched, err := sjson.SetBytes(body, "model", defaultModel)
	if err != nil {
		return body
	}
	return patched
}

// Ark reports actual completion tokens. Never infer tokens from duration or use
// Grok's per-second video tariff. Repeated polls share the durable task dedup key.
func prepareSeedanceCompletionBilling(ctx context.Context, h *OpenAIGatewayHandler, key *service.APIKey, subject middleware.AuthSubject, taskID string, result *service.OpenAIForwardResult) *service.OpenAIForwardResult {
	if result == nil || result.Usage.OutputTokens <= 0 {
		return nil
	}
	pending, err := h.gatewayService.LoadGrokVideoPendingBilling(ctx, taskID, subject.UserID, key.ID)
	if err != nil || pending == nil {
		return nil
	}
	claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, taskID, subject.UserID, key.ID)
	if err != nil || !claimed {
		return nil
	}
	merged := *result
	merged.Model = pending.Model
	merged.BillingModel = firstNonEmptyString(pending.BillingModel, pending.Model)
	merged.UpstreamModel = firstNonEmptyString(pending.UpstreamModel, result.UpstreamModel)
	merged.RequestID = service.StableGrokVideoBillingRequestID(taskID)
	merged.ResponseID = taskID
	merged.Duration = service.GrokVideoE2EDuration(pending.CreatedAt, time.Now())
	return &merged
}
