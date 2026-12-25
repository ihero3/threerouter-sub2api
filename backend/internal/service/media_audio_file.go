package service

// media_audio_file.go — OpenAI 兼容音频文件端点（/audio/transcriptions、/audio/translations）。
// 这些端点是 multipart 文件上传（语音转文本），与 /audio/speech（文本转音频）不同。
// 这里复用账号调度，直接用账号 base_url/api_key 转发到上游同名端点。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AudioTranscriptionResult 是 /audio/transcriptions、/audio/translations 的成功结果。
// 除上游响应体外还带回实际命中的上游账号与模型：handler 依赖它们完成计费结算
// （这是「语音也走同一个 Key」链路里唯一原先没有结算的一段）。
type AudioTranscriptionResult struct {
	Body          []byte
	Account       *Account
	UpstreamModel string
}

// ResolveAudioTranscription 转发 multipart 音频文件到上游 /audio/transcriptions。
// 返回上游响应体（OpenAI 兼容 JSON，通常为 {"text":"..."}）。
//
// 旧签名保留给既有调用点；新代码请使用 ResolveAudioTranscriptionResult。
func (s *MediaTaskService) ResolveAudioTranscription(c *gin.Context, ctx context.Context, groupID *int64, publicModel, endpoint string, fileBytes []byte, filename, contentType string, extraForm map[string]string) ([]byte, error) {
	res, err := s.ResolveAudioTranscriptionResult(c, ctx, groupID, publicModel, endpoint, fileBytes, filename, contentType, extraForm)
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// ResolveAudioTranscriptionResult 与 ResolveAudioTranscription 相同，但额外返回
// 实际命中的账号与上游模型（供 handler 计费）。
func (s *MediaTaskService) ResolveAudioTranscriptionResult(c *gin.Context, ctx context.Context, groupID *int64, publicModel, endpoint string, fileBytes []byte, filename, contentType string, extraForm map[string]string) (*AudioTranscriptionResult, error) {
	if len(fileBytes) == 0 {
		return nil, fmt.Errorf("media_audio_file: empty audio file")
	}
	excluded := make(map[int64]struct{})
	var lastUpstreamErr error
	const maxAttempts = 100

	for attempt := 0; attempt < maxAttempts; attempt++ {
		if s.gatewayService == nil {
			return nil, fmt.Errorf("media_audio_file: select account: %w", ErrNoAvailableAccounts)
		}
		account, selectErr := s.gatewayService.SelectAccountForModelWithExclusions(ctx, groupID, "", publicModel, excluded)
		if selectErr != nil || account == nil {
			if selectErr == nil {
				selectErr = fmt.Errorf("media_audio_file: no available account for model %s", publicModel)
			}
			return nil, fmt.Errorf("media_audio_file: select account: %w", selectErr)
		}
		upstreamModel := publicModel
		if mapped := account.GetMappedModel(publicModel); mapped != "" {
			upstreamModel = mapped
		}

		baseURL := strings.TrimRight(account.GetCredential("base_url"), "/")
		if baseURL == "" {
			return nil, fmt.Errorf("media_audio_file: account %d has no base_url", account.ID)
		}
		apiKey := account.GetCredential("api_key")
		if apiKey == "" {
			return nil, fmt.Errorf("media_audio_file: account %d has no api_key", account.ID)
		}
		if endpoint == "" {
			endpoint = "/v1/audio/transcriptions"
		}
		if !strings.HasPrefix(endpoint, "/") {
			endpoint = "/" + endpoint
		}
		url := baseURL + endpoint

		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, fmt.Errorf("media_audio_file: create form file: %w", err)
		}
		if _, err := part.Write(fileBytes); err != nil {
			return nil, fmt.Errorf("media_audio_file: write file part: %w", err)
		}
		_ = writer.WriteField("model", upstreamModel)
		for k, v := range extraForm {
			_ = writer.WriteField(k, v)
		}
		_ = writer.Close()

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
		if err != nil {
			return nil, fmt.Errorf("media_audio_file: new request: %w", err)
		}
		httpReq.Header.Set("Content-Type", writer.FormDataContentType())
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
		account.ApplyHeaderOverrides(httpReq.Header)

		resp, err := http.DefaultClient.Do(httpReq)
		if err != nil {
			s.recordMediaTransportFailure(c, ctx, account, err)
			excluded[account.ID] = struct{}{}
			continue
		}
		respBody, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			decision := classifyMediaUpstreamFailure(resp.StatusCode, respBody)
			s.recordMediaUpstreamFailure(c, ctx, account, resp.StatusCode, respBody, publicModel)
			if decision.ShouldFailover {
				excluded[account.ID] = struct{}{}
				lastUpstreamErr = fmt.Errorf("media_audio_file: upstream returned %d: %s", resp.StatusCode, string(respBody))
				continue
			}
			if lastUpstreamErr == nil {
				lastUpstreamErr = fmt.Errorf("media_audio_file: upstream returned %d: %s",
					resp.StatusCode, string(respBody))
			}
			return nil, lastUpstreamErr
		}
		return &AudioTranscriptionResult{
			Body:          respBody,
			Account:       account,
			UpstreamModel: upstreamModel,
		}, nil
	}
	if lastUpstreamErr == nil {
		lastUpstreamErr = fmt.Errorf("media_audio_file: upstream account switches exhausted")
	}
	return nil, lastUpstreamErr
}

// SettleAudioTranscription 成功后为 /audio/transcriptions、/audio/translations 结算。
//
// 这两条端点此前完全不扣费（只转发上游），等价于「语音接口免费」；把它纳入
// 音频计费口径，保证同一个 Key 调用语音能力时有据可查、按量扣费。
//
// 计费口径：分组配了 audio_stt_price_per_hour（STT 每小时价）时按小时计费
// （与 Grok Voice /v1/stt 一致）；未配时回退既有口径：每秒价优先，否则按分钟。
// 见 calculateAudioTranscriptionCostBreakdown。
//
// 幂等键按 (用户 + 端点 + 模型 + 音频内容摘要 + 关键参数) 派生：
// 客户端因网络抖动重放同一请求时，usage_logs 的 request_id 相同，
// ON CONFLICT (request_id, api_key_id) 保证只扣一次费；不同请求不会误合并。
func (s *MediaTaskService) SettleAudioTranscription(
	ctx context.Context,
	userID, apiKeyID int64,
	publicModel, upstreamModel, endpoint string,
	account *Account,
	fileBytes []byte,
	extraForm map[string]string,
) float64 {
	if s == nil || account == nil || len(fileBytes) == 0 {
		return 0
	}
	localID := deriveAudioTranscriptionBillingLocalID(userID, publicModel, endpoint, fileBytes, extraForm)
	durationSec := estimateAudioDurationSeconds(fileBytes, extraForm)
	in := &mediaAudioBillingInput{
		LocalID:              localID,
		UserID:               userID,
		APIKeyID:             apiKeyID,
		AccountID:            account.ID,
		Account:              account,
		Model:                publicModel,
		UpstreamModel:        upstreamModel,
		DurationSec:          durationSec,
		RequestedDurationSec: durationSec,
		// 这是 token 的转写端点（语音转文本）：配了分组 STT 每小时价时按小时计费。
		IsTranscription: true,
	}
	return settleMediaAudioTaskSuccess(ctx, s.billingDeps(), in)
}

// WriteAudioTranscriptionFailureLog 在整单失败（选号耗尽/上游全失败）时写一条
// 0 费用 usage_logs，保持「调用过就有一行」的口径，便于排查。
func (s *MediaTaskService) WriteAudioTranscriptionFailureLog(
	ctx context.Context,
	userID, apiKeyID int64,
	publicModel, endpoint string,
	fileBytes []byte,
	extraForm map[string]string,
) {
	if s == nil || len(fileBytes) == 0 {
		return
	}
	localID := deriveAudioTranscriptionBillingLocalID(userID, publicModel, endpoint, fileBytes, extraForm)
	durationSec := estimateAudioDurationSeconds(fileBytes, extraForm)
	in := &mediaAudioBillingInput{
		LocalID:              localID,
		UserID:               userID,
		APIKeyID:             apiKeyID,
		Model:                publicModel,
		UpstreamModel:        publicModel,
		DurationSec:          durationSec,
		RequestedDurationSec: durationSec,
		IsTranscription:      true,
	}
	writeMediaAudioZeroCostUsageLog(ctx, s.billingDeps(), in, nil, time.Now())
}

// deriveAudioTranscriptionBillingLocalID 派生音频文件转写的计费幂等键。
func deriveAudioTranscriptionBillingLocalID(
	userID int64,
	publicModel, endpoint string,
	fileBytes []byte,
	extraForm map[string]string,
) string {
	actorScope := "user:" + strconv.FormatInt(userID, 10)
	payload := map[string]any{
		"model":       publicModel,
		"endpoint":    endpoint,
		"file_sha256": sha256Hex(fileBytes),
	}
	// 关键参数也纳入指纹：同一段音频换语言/换 prompt 是不同请求。
	for _, k := range []string{"language", "prompt", "response_format", "temperature"} {
		if v := strings.TrimSpace(extraForm[k]); v != "" {
			payload[k] = v
		}
	}
	fp, err := BuildIdempotencyFingerprint("POST", endpoint, actorScope, payload)
	if err != nil || fp == "" {
		return generateMediaLocalID(MediaKindAudio)
	}
	return "audf_" + fp
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// estimateAudioDurationSeconds 粗略估算音频时长（秒）：优先用请求显式传入的值，
// 否则按常见编码的码率从文件体积估算——仅用于没有时长回传的上游做计费兜底，
// 真实时长由调用方通过 extraForm["duration"] 覆盖。
func estimateAudioDurationSeconds(fileBytes []byte, extraForm map[string]string) int {
	if raw := strings.TrimSpace(extraForm["duration"]); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 {
			return int(math.Round(v))
		}
	}
	if len(fileBytes) == 0 {
		return 0
	}
	// 常见语音文件码率按 16 kbps（约 2 KB/s）保守估算；小于 1 秒视为 1 秒。
	const bytesPerSecond = 2000
	sec := (len(fileBytes) + bytesPerSecond - 1) / bytesPerSecond
	if sec < 1 {
		sec = 1
	}
	return sec
}
