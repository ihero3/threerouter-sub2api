package handler

import (
	"context"
	"math"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// inflightReservationEstimator 估算单请求在途预留金额（USD）；false 表示无法定价。
type inflightReservationEstimator interface {
	EstimateInflightReservation(ctx context.Context, apiKey *service.APIKey, req service.InflightEstimateRequest) (float64, bool)
}

// requestMaxOutputTokens 从请求体中提取输出 token 上限（兼容 Anthropic / OpenAI Chat / Responses / Gemini）。
func requestMaxOutputTokens(body []byte) int {
	for _, path := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens", "generationConfig.maxOutputTokens", "generation_config.max_output_tokens"} {
		if v := gjson.GetBytes(body, path); v.Exists() && v.Type == gjson.Number && v.Int() > 0 {
			return int(v.Int())
		}
	}
	return 0
}

// tokenInflightEstimate 文本类请求的估算输入。
func tokenInflightEstimate(model string, body []byte) service.InflightEstimateRequest {
	return service.InflightEstimateRequest{
		Model:     model,
		BodyBytes: len(body),
		MaxTokens: requestMaxOutputTokens(body),
		Kind:      service.InflightEstimateToken,
	}
}

func inflightNoop() {}

// videoWorstCaseEstimator 估算异步视频「最坏情况费用」（USD）；0 表示无法定价（fail-open）。
type videoWorstCaseEstimator interface {
	EstimateVideoWorstCaseCost(ctx context.Context, apiKeyID int64, model, resolution string, requestedSec int, inputImageCount int, hasVideoReference bool) float64
}

// videoInflightEstimate 从媒体创建请求体抽取视频在途预留需要的输入：
// 分辨率（响应解析与计费同口径 normalizeMediaResolution）、请求时长（parseVideoDurationSecondsParam）、
// 输入参考图张数（CountInputImagesFromMap）、是否带参考视频（video_url / video_urls）。
// 字段名保持与 media_task_service.parseMediaCreateRequest 完全一致。
func videoInflightEstimate(body map[string]any) (resolution string, requestedSec int, inputImageCount int, hasVideoReference bool) {
	if body == nil {
		return "", 0, 0, false
	}
	resolution = service.NormalizeMediaResolution(firstMediaStringValue(body, "resolution", "size"))
	requestedSec = service.ParseVideoDurationSecondsParam(body)
	inputImageCount = service.CountInputImagesFromMap(body)
	if v, ok := body["video_url"].(string); ok && strings.TrimSpace(v) != "" {
		hasVideoReference = true
	}
	if urls, ok := body["video_urls"].([]any); ok {
		for _, u := range urls {
			if s, ok := u.(string); ok && strings.TrimSpace(s) != "" {
				hasVideoReference = true
				break
			}
		}
	}
	return
}

// firstMediaStringValue 返回第一个非空字符串字段值（与 service 包同名实现同口径：
// 空串 / 仅空白视为未指定，供解析 resolution / size 使用）。
func firstMediaStringValue(body map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := body[key].(string); ok {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// reserveVideoInflight 为异步视频创建登记余额在途预留。返回 (done, release, err)：
//   - done：handler 结束时 defer（HandlerDone）；
//   - release：异步引用释放（任务写库成功 → 终态写点 / 创建失败兜底，幂等）；
//   - err：仅当余额缓存明确判定「余额 - 在途 < 预留金额」时为 service.ErrInsufficientBalance；
//     开关关闭 / 订阅模式 / 估算器未注入或估算为 0 / Redis 故障均 fail-open 返回 no-op。
//
// 只对视频生效：图片/音频链路保持原状不变。
func (h *MediaGatewayHandler) reserveVideoInflight(
	c *gin.Context,
	apiKey *service.APIKey,
	subscription *service.UserSubscription,
	publicModel string,
	body map[string]any,
) (func(), func(), error) {
	if h == nil || h.billingCacheService == nil || h.videoWorstCaseEstimator == nil {
		return inflightNoop, inflightNoop, nil
	}
	resolution, requestedSec, inputImageCount, hasVideoReference := videoInflightEstimate(body)
	estimate := h.videoWorstCaseEstimator.EstimateVideoWorstCaseCost(
		c.Request.Context(), apiKey.ID, publicModel, resolution, requestedSec, inputImageCount, hasVideoReference,
	)
	if estimate <= 0 {
		return inflightNoop, inflightNoop, nil
	}
	return reserveInflightAmount(c, h.billingCacheService, apiKey, subscription, estimate)
}

// reserveInflightAmount 按调用方给出的「精确估算金额」登记在途预留（用于
// 异步媒体 / 视频创建：估算金额由 service 侧按渠道/分组定价卡与请求时长算出，
// 不走 inflightReservationEstimator 的粗估口径）。
//
// 与 reserveInflightBalance 同一套开关与 fail-open 语义：
//   - 开关关闭 / 简易模式 / 订阅模式（apiKey.Group.IsSubscriptionType() && subscription != nil）/
//     amount <= 0 / 余额缓存不支持 / 读余额失败 / Redis 执行失败 → 返回 no-op（不预留）；
//   - 余额缓存明确判定「缓存余额 - 在途合计 < amount」→ 返回 service.ErrInsufficientBalance；
//   - 成功 → 把预留句柄挂到 c.Request context，并返回 res.HandlerDone（handler 结束时 defer）。
//
// 返回值第二项是「异步引用」释放函数（Acquire 得到的幂等函数）：调用方把它登记到
// 任务服务（MediaTaskService.RegisterInflightRelease），任务写库成功后由终态写点调用；
// 写库失败或上游创建失败（没有任何任务需要跟踪）时调用方应立即调用它归还引用。
// 返回的 release 在未预留时为 no-op。
func reserveInflightAmount(
	c *gin.Context,
	billing *service.BillingCacheService,
	apiKey *service.APIKey,
	subscription *service.UserSubscription,
	amount float64,
) (done func(), release func(), err error) {
	if c == nil || c.Request == nil {
		return inflightNoop, inflightNoop, nil
	}
	ctx := c.Request.Context()
	if billing == nil || apiKey == nil || apiKey.User == nil || !billing.InflightReservationEnabled() {
		return inflightNoop, inflightNoop, nil
	}
	if apiKey.Group != nil && apiKey.Group.IsSubscriptionType() && subscription != nil {
		return inflightNoop, inflightNoop, nil
	}
	if !validInflightAmount(amount) {
		return inflightNoop, inflightNoop, nil
	}
	res, err := billing.ReserveInflight(ctx, apiKey.User, apiKey.Group, subscription, amount)
	if err != nil {
		return inflightNoop, inflightNoop, err
	}
	if res == nil {
		return inflightNoop, inflightNoop, nil
	}
	c.Request = c.Request.WithContext(service.WithInflightReservation(ctx, res))
	return res.HandlerDone, res.Acquire(), nil
}

// validInflightAmount 判断金额是否为正的有限数（NaN / Inf / <=0 视为无效，不预留）。
func validInflightAmount(amount float64) bool {
	return amount > 0 && !math.IsNaN(amount) && !math.IsInf(amount, 0)
}

// reserveInflightBalance 在 CheckBillingEligibility 之后为余额模式请求登记在途预留。
//
// 成功时把预留句柄挂到 c.Request 的 context 上：之后通过 submit*UsageRecordTask 提交的
// 计费任务会接管一个引用，直到余额缓存实际扣减后才释放。返回的 done 必须 defer 调用
// （停止续期并归还 handler 引用；没有提交计费任务时即刻释放）。
// 开关关闭、订阅模式、Redis 故障时返回 no-op（fail-open）；无法定价时默认 fail-open，
// 配置 fail_closed_on_unpriced=true 时返回 ErrInsufficientBalance。
func reserveInflightBalance(
	c *gin.Context,
	billing *service.BillingCacheService,
	estimator inflightReservationEstimator,
	apiKey *service.APIKey,
	subscription *service.UserSubscription,
	req service.InflightEstimateRequest,
) (func(), error) {
	if c == nil || c.Request == nil {
		return inflightNoop, nil
	}
	ctx, done, err := reserveInflightBalanceCtx(c.Request.Context(), billing, estimator, apiKey, subscription, req)
	if err != nil {
		return inflightNoop, err
	}
	c.Request = c.Request.WithContext(ctx)
	return done, nil
}

// reserveInflightBalanceCtx 同 reserveInflightBalance，但返回携带预留句柄的新 context
// （供 WebSocket 等自管 context 的路径）。
func reserveInflightBalanceCtx(
	ctx context.Context,
	billing *service.BillingCacheService,
	estimator inflightReservationEstimator,
	apiKey *service.APIKey,
	subscription *service.UserSubscription,
	req service.InflightEstimateRequest,
) (context.Context, func(), error) {
	if billing == nil || estimator == nil || apiKey == nil || apiKey.User == nil || !billing.InflightReservationEnabled() {
		return ctx, inflightNoop, nil
	}
	if apiKey.Group != nil && apiKey.Group.IsSubscriptionType() && subscription != nil {
		return ctx, inflightNoop, nil
	}
	estimate, priced := estimator.EstimateInflightReservation(ctx, apiKey, req)
	if !priced && billing.InflightReservationFailClosedOnUnpriced() {
		return ctx, inflightNoop, service.ErrInsufficientBalance
	}
	if estimate <= 0 {
		return ctx, inflightNoop, nil
	}
	res, err := billing.ReserveInflight(ctx, apiKey.User, apiKey.Group, subscription, estimate)
	if err != nil {
		return ctx, inflightNoop, err
	}
	if res == nil {
		return ctx, inflightNoop, nil
	}
	return service.WithInflightReservation(ctx, res), res.HandlerDone, nil
}

// grokMediaInflightEstimate 媒体生成请求的估算输入；状态/内容查询返回空模型（不预留：
// 查询会为已生成的媒体计费，不能因余额预留而拦截用户取回已付费结果）。
func grokMediaInflightEstimate(endpoint service.GrokMediaEndpoint, model string, info service.GrokMediaRequestInfo, body []byte) service.InflightEstimateRequest {
	if !endpoint.IsGenerationRequest() {
		return service.InflightEstimateRequest{}
	}
	switch endpoint {
	case service.GrokMediaEndpointImagesGenerations, service.GrokMediaEndpointImagesEdits:
		return service.InflightEstimateRequest{Model: model, BodyBytes: len(body), Kind: service.InflightEstimateImage, Units: info.N}
	default:
		return service.InflightEstimateRequest{
			Model:                model,
			BodyBytes:            len(body),
			Kind:                 service.InflightEstimateVideo,
			Units:                1,
			VideoResolution:      info.Resolution,
			VideoDurationSeconds: info.DurationSeconds,
		}
	}
}

// grokVoiceSTTBytesPerSecond STT 时长粗估（~128kbps 压缩音频）。
const grokVoiceSTTBytesPerSecond = 16000

// grokVoiceInflightEstimate 语音 HTTP 接口估算：TTS 按输入字符数（百万字符），STT 按音频字节粗估时长（小时）。
// 其他接口（custom-voices）无音频计量，返回的估算为 0（不预留）。
func grokVoiceInflightEstimate(endpoint string, body []byte) service.InflightEstimateRequest {
	req := service.InflightEstimateRequest{Model: endpoint, Kind: service.InflightEstimateAudio, AudioMode: endpoint}
	switch endpoint {
	case "tts":
		req.AudioUnits = float64(len([]rune(extractGrokTTSInputText(body)))) / 1e6
	case "stt":
		req.AudioUnits = float64(len(body)) / grokVoiceSTTBytesPerSecond / 3600
	}
	return req
}
