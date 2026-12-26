package service

// video_task_service.go — 视频任务业务逻辑。
// 负责：调度选 channel → model_mapping 翻译 → 调 adapter → 写表 → 返回。
// 复用现有 GatewayService 调度器和 RateLimitService 故障转移逻辑。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// videoInflightReleases 旧视频链路（/v1/video-tasks）的在途预留异步引用登记表。
// 与 MediaTaskService.inflightReleases 同构、同口径（键为 local_id）。
var videoInflightReleases sync.Map

// RegisterVideoInflightRelease 登记旧视频任务终态时需要归还的在途预留释放函数（幂等）。
func RegisterVideoInflightRelease(localID string, release func()) {
	if localID == "" || release == nil {
		return
	}
	if _, loaded := videoInflightReleases.LoadOrStore(localID, release); loaded {
		return
	}
}

// releaseVideoInflight 归还并移除旧视频任务的在途预留异步引用（幂等）。
func releaseVideoInflight(localID string) {
	if localID == "" {
		return
	}
	v, ok := videoInflightReleases.LoadAndDelete(localID)
	if !ok {
		return
	}
	if fn, ok := v.(func()); ok && fn != nil {
		fn()
	}
}

// VideoTaskRepo 视频任务仓储接口（service 层定义，repository 层实现）。
// 避免直接 import repository 包导致 import cycle。
type VideoTaskRepo interface {
	Create(ctx context.Context, task *VideoTaskRecord) (*VideoTaskRecord, error)
	GetByLocalID(ctx context.Context, localID string) (*VideoTaskRecord, error)
	GetByID(ctx context.Context, id int64) (*VideoTaskRecord, error)
	UpdateStatus(ctx context.Context, id int64, status, errorMsg string) error
	// UpdateStatusIfProcessing 条件更新（仅 processing → 终态），返回 claimed。
	// 结算路径必须用它，避免并发重复退预扣。
	UpdateStatusIfProcessing(ctx context.Context, id int64, status, errorMsg string) (bool, error)
	UpdateResult(ctx context.Context, id int64, status, videoURL, thumbnailURL string, durationSec int, costUSD float64) (bool, error)
	UpdateUpstreamTaskID(ctx context.Context, id int64, upstreamTaskID string) error
	ListByUserID(ctx context.Context, userID int64, limit, offset int) ([]*VideoTaskRecord, int, error)
	ListProcessingTasks(ctx context.Context, before time.Time, limit int) ([]*VideoTaskRecord, error)
	ListAdmin(ctx context.Context, userID int64, status string, limit, offset int) ([]*VideoTaskRecord, int, error)
}

// VideoTaskRecord 是 video_tasks 表的 Go 映射。
type VideoTaskRecord struct {
	ID             int64
	LocalID        string
	UserID         int64
	APIKeyID       int64
	PublicModel    string
	UpstreamModel  string
	AccountID      int64
	UpstreamTaskID string
	Status         string
	Resolution     string
	DurationSec    int
	VideoURL       string
	ThumbnailURL   string
	RequestBody    map[string]any
	ErrorMessage   string
	CostUSD        float64
	ReservedCost   *float64
	CreatedAt      time.Time
	UpdatedAt      time.Time
	FinishedAt     *time.Time
}

// VideoTaskService 视频任务业务服务。
// maxVideoTaskDurationBeforeFail 是视频任务轮询超时阈值：任务创建后超过该时长
// 仍处于 processing（上游一直不回结果），直接标记 failed，避免 Worker 无限轮询。
const maxVideoTaskDurationBeforeFail = 30 * time.Minute

type VideoTaskService struct {
	videoTaskRepo        VideoTaskRepo
	accountService       *AccountService
	gatewayService       *GatewayService
	rateLimitService     *RateLimitService
	billingService       *BillingService
	apiKeyService        *APIKeyService
	openAIGatewayService *OpenAIGatewayService
	adapter              *VideoAdapterRegistry
	logger               *zap.Logger
}

// NewVideoTaskService 创建视频任务服务实例。
func NewVideoTaskService(
	videoTaskRepo VideoTaskRepo,
	accountService *AccountService,
	gatewayService *GatewayService,
	rateLimitService *RateLimitService,
	billingService *BillingService,
	apiKeyService *APIKeyService,
	openAIGatewayService *OpenAIGatewayService,
	adapter *VideoAdapterRegistry,
) *VideoTaskService {
	return &VideoTaskService{
		videoTaskRepo:        videoTaskRepo,
		accountService:       accountService,
		gatewayService:       gatewayService,
		rateLimitService:     rateLimitService,
		billingService:       billingService,
		apiKeyService:        apiKeyService,
		openAIGatewayService: openAIGatewayService,
		adapter:              adapter,
		logger:               logger.L(),
	}
}

// billingDeps 提取视频结算管线依赖（见 video_task_billing.go）。
func (s *VideoTaskService) billingDeps() *videoTaskBillingDeps {
	return &videoTaskBillingDeps{
		billingService:       s.billingService,
		apiKeyService:        s.apiKeyService,
		openAIGatewayService: s.openAIGatewayService,
	}
}

// CreateTask 处理用户视频生成请求。
// 流程：解析统一请求 → 选上游账号 → model_mapping 翻译 → 调 adapter → 写表。
// 当上游创建返回可重试错误（401/403/429/5xx 等）时，会排除该账号继续选下一个，
// 最多切换 3 次；耗尽后返回最后一个可识别的错误。
func (s *VideoTaskService) CreateTask(c *gin.Context, groupID *int64, userID int64, apiKeyID int64, publicModel string, requestBody map[string]any) (*VideoTaskRecord, error) {
	req, err := parseVideoCreateRequest(publicModel, requestBody)
	if err != nil {
		return nil, fmt.Errorf("video_task_service: parse request: %w", err)
	}

	ctx := c.Request.Context()
	excluded := make(map[int64]struct{})
	var lastUpstreamErr error
	const maxAttempts = 100
	refsMaterialized := false

	for attempt := 0; attempt < maxAttempts; attempt++ {
		account, selectErr := s.gatewayService.SelectAccountForModelWithExclusions(ctx, groupID, "", publicModel, excluded)
		if selectErr != nil || account == nil {
			if lastUpstreamErr != nil {
				return nil, lastUpstreamErr
			}
			if selectErr == nil {
				selectErr = fmt.Errorf("video_task_service: no available account for model %s", publicModel)
			}
			if errors.Is(selectErr, ErrNoAvailableAccounts) {
				return nil, fmt.Errorf("video_task_service: no available account for model %s", publicModel)
			}
			return nil, fmt.Errorf("video_task_service: select account: %w", selectErr)
		}

		mapping := account.GetModelMapping()
		upstreamModel := publicModel
		if mapped, ok := mapping[publicModel]; ok && mapped != "" {
			upstreamModel = mapped
		}
		req.PublicModel = publicModel
		req.UpstreamModel = upstreamModel

		adapter, resolveErr := s.adapter.Resolve(account.Platform, upstreamModel)
		if resolveErr != nil {
			return nil, fmt.Errorf("video_task_service: resolve adapter: %w", resolveErr)
		}
		// 与统一媒体链路同口径：仅 Seedance/ZeroCut（Ark 协议）把内联 base64 参考素材
		// 落盘为临时公网 URL；MiniMax / 万相(happywan、wan) / 千问 保持 data URI 原样提交。
		if !refsMaterialized && VideoAdapterNeedsPublicMediaURL(adapter) {
			refsMaterialized = true
			replacements, matErr := MaterializeVideoCreateRefs(ctx, req, MediaTempFallbackBaseURL(c))
			if matErr != nil {
				return nil, fmt.Errorf("video_task_service: materialize inline media: %w", matErr)
			}
			if len(replacements) > 0 {
				requestBody = ReplaceInlineMediaRefsInBody(requestBody, replacements)
			}
		}

		createResult, createErr := adapter.Create(ctx, account, *req)
		if createErr != nil {
			s.recordMediaTransportFailure(c, ctx, account, createErr)
			s.logger.Warn("video_task_service: upstream create failed",
				zap.Int64("account_id", account.ID),
				zap.String("model", upstreamModel),
				zap.Error(createErr),
			)
			excluded[account.ID] = struct{}{}
			lastUpstreamErr = fmt.Errorf("video_task_service: upstream create: %w", createErr)
			continue
		}
		if createResult == nil {
			lastUpstreamErr = fmt.Errorf("video_task_service: upstream create returned empty result")
			excluded[account.ID] = struct{}{}
			continue
		}

		// 视频同步返回的产物 URL 必须来自模型真实厂商官方域名（Seedance→volces、wan/happywan→aliyun）。
		// 中转/聚合站地址不交付：换号重试，全部耗尽则回英文原因。
		if strings.TrimSpace(createResult.InlineVideoURL) != "" &&
			!IsOfficialVendorVideoURL(publicModel, createResult.InlineVideoURL) {
			s.logger.Warn("video_task_service: rejecting non-official vendor video url",
				zap.Int64("account_id", account.ID),
				zap.String("model", publicModel),
				zap.String("vendor", VideoVendorForModel(publicModel)),
				zap.String("url_host", VideoURLHostForLog(createResult.InlineVideoURL)),
			)
			excluded[account.ID] = struct{}{}
			lastUpstreamErr = errors.New(NonOfficialVendorVideoURLMessage)
			continue
		}

		if createResult.Status == "failed" && createResult.Mode == VideoCompletionFailed {
			s.logger.Warn("video_task_service: upstream returned failure",
				zap.Int64("account_id", account.ID),
				zap.String("model", upstreamModel),
				zap.Int("upstream_status", createResult.UpstreamStatusCode),
				zap.String("error", createResult.ErrorMessage),
			)
			failureBody := createResult.UpstreamRaw
			decision := classifyMediaUpstreamFailure(createResult.UpstreamStatusCode, failureBody)
			s.recordMediaUpstreamFailure(c, ctx, account, createResult.UpstreamStatusCode, failureBody, publicModel)
			if decision.ShouldFailover {
				excluded[account.ID] = struct{}{}
				// 保留上游可读原因：账号切换全部失败时由 handler 整理后回给调用方。
				lastUpstreamErr = &MediaUpstreamRequestError{
					StatusCode: createResult.UpstreamStatusCode,
					Message:    createResult.ErrorMessage,
				}
				continue
			}
		}

		localID := generateVideoLocalID()
		record := &VideoTaskRecord{
			LocalID:        localID,
			UserID:         userID,
			APIKeyID:       apiKeyID,
			PublicModel:    publicModel,
			UpstreamModel:  upstreamModel,
			AccountID:      account.ID,
			UpstreamTaskID: createResult.TaskID,
			Status:         createResult.Status,
			Resolution:     req.Resolution,
			DurationSec:    req.DurationSec,
			RequestBody:    requestBody,
			ErrorMessage:   createResult.ErrorMessage,
		}
		if createResult.InlineVideoURL != "" {
			record.VideoURL = createResult.InlineVideoURL
		}
		if createResult.Status == "failed" {
			// 不触发 failover 的上游失败：无预扣可退，仍写 0 费用日志保持审计完整
			settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
				LocalID:       record.LocalID,
				UserID:        record.UserID,
				APIKeyID:      record.APIKeyID,
				AccountID:     record.AccountID,
				Account:       account,
				Model:         record.PublicModel,
				UpstreamModel: record.UpstreamModel,
				Resolution:    record.Resolution,
				DurationSec:   record.DurationSec,
			})
			// 创建时上游真实时长未知（0），用用户请求时长预估，避免一律按默认 8 秒预扣。
		} else if cost, costErr := estimateVideoTaskCost(ctx, s.billingDeps(), apiKeyID, publicModel, req.Resolution, 0, req.DurationSec, CountInputImagesFromMap(requestBody), videoTaskHasVideoReference(requestBody)); costErr == nil && cost > 0 {
			reserved, qErr := reserveAndTrackQuota(s.apiKeyService, ctx, apiKeyID, cost)
			if qErr != nil {
				s.logger.Warn("video_task_service: reserve quota used failed",
					zap.Int64("api_key_id", apiKeyID), zap.Float64("cost", cost), zap.Error(qErr))
			}
			// Only set when the deduction actually landed; a failed pre-deduction
			// must not become a refundable balance later.
			record.ReservedCost = reserved
		}

		saved, saveErr := s.videoTaskRepo.Create(ctx, record)
		if saveErr != nil {
			// 预扣在上一步已经落到 Key 配额上，而任务行没建成：必须原路退回，
			// 否则用户为一条不存在的任务付费，用量记录里也没有对应行可对账。
			// 退款必须另起 context：Create 失败最常见的成因就是 ctx 自身超时
			// （DB 慢），沿用它会让退款在同一条已过期的链上失败，预扣照样
			// 留在用户配额上，等于没修。与 media_task_service 同口径。
			if record.ReservedCost != nil {
				refundCtx, cancelRefund := context.WithTimeout(context.WithoutCancel(ctx), mediaPersistTimeout)
				defer cancelRefund()
				releaseMediaReservedQuota(s.apiKeyService, refundCtx, apiKeyID, *record.ReservedCost)
			}
			return nil, fmt.Errorf("video_task_service: save task: %w", saveErr)
		}
		return saved, nil
	}

	if lastUpstreamErr == nil {
		lastUpstreamErr = fmt.Errorf("video_task_service: upstream account switches exhausted")
	}
	return nil, lastUpstreamErr
}

// recordMediaUpstreamFailure 复用媒体错误分类，让视频旧链路同样冷却坏账号。
func (s *VideoTaskService) recordMediaUpstreamFailure(c *gin.Context, ctx context.Context, account *Account, statusCode int, responseBody []byte, requestedModel string) {
	decision := classifyMediaUpstreamFailure(statusCode, responseBody)
	if account != nil {
		message := strings.TrimSpace(sanitizeUpstreamErrorMessage(string(responseBody)))
		if message == "" && statusCode != 0 {
			message = strings.TrimSpace(sanitizeUpstreamErrorMessage(string(decision.Class)))
		}
		safeBody := string(truncateForLog([]byte(message), 1024))
		appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
			Platform:             account.Platform,
			AccountID:            account.ID,
			AccountName:          account.Name,
			UpstreamStatusCode:   statusCode,
			UpstreamResponseBody: safeBody,
			Kind:                 "http_error",
			Stage:                "media_upstream",
			Reason:               string(decision.Class),
			Message:              message,
		})
	}
	if !decision.ShouldCooldown || account == nil {
		return
	}
	if s.rateLimitService != nil && (decision.Class == MediaFailureAuth || decision.Class == MediaFailureBillingQuota) {
		_ = s.rateLimitService.HandleUpstreamError(ctx, account, statusCode, nil, responseBody, requestedModel)
		return
	}
	if s.rateLimitService != nil {
		until := time.Now().Add(decision.Cooldown)
		if s.rateLimitService.SetMediaTempUnschedulable(ctx, account.ID, until, "media upstream failure: "+string(decision.Class)) {
			return
		}
	}
	if s.accountService == nil {
		return
	}
	until := time.Now().Add(decision.Cooldown)
	_ = s.accountService.SetTempUnschedulable(ctx, account.ID, until, "media upstream failure: "+string(decision.Class))
}

// recordMediaTransportFailure 持久网络故障停调账号；瞬时网络故障只切换账号。
func (s *VideoTaskService) recordMediaTransportFailure(c *gin.Context, ctx context.Context, account *Account, createErr error) {
	if account == nil || createErr == nil {
		return
	}
	safeErr := strings.TrimSpace(sanitizeUpstreamErrorMessage(createErr.Error()))
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: 0,
		Kind:               "request_error",
		Stage:              "media_upstream",
		Reason:             "transport_error",
		Message:            safeErr,
	})
	if !classifyUpstreamTransportError(createErr).Persistent {
		return
	}
	until := time.Now().Add(10 * time.Minute)
	if s.rateLimitService == nil || !s.rateLimitService.SetMediaTempUnschedulable(ctx, account.ID, until, "media upstream transport error: "+createErr.Error()) {
		if s.accountService != nil {
			_ = s.accountService.SetTempUnschedulable(ctx, account.ID, until, "media upstream transport error: "+createErr.Error())
		}
	}
}

// GetTask 查询任务状态。如果任务仍在 processing，尝试向上游刷新状态。
func (s *VideoTaskService) GetTask(ctx context.Context, localID string, userID int64) (*VideoTaskRecord, error) {
	record, err := s.videoTaskRepo.GetByLocalID(ctx, localID)
	if err != nil {
		return nil, fmt.Errorf("video_task_service: get task: %w", err)
	}
	if record.UserID != userID {
		return nil, fmt.Errorf("video_task_service: task not found for user")
	}

	// 如果任务还在 processing，尝试刷新
	if record.Status == "processing" && record.UpstreamTaskID != "" {
		if refreshErr := s.refreshTaskStatus(ctx, record); refreshErr == nil {
			// refreshTaskStatus 只写库、不回写 record 内存态，直接返回会让调用方
			// 看到「已 succeeded 并真实扣费、却仍显示 processing」的陈旧状态。
			// 写库成功必须重读一次，保证状态与库内一致。
			if fresh, getErr := s.videoTaskRepo.GetByLocalID(ctx, localID); getErr == nil && fresh != nil {
				return fresh, nil
			}
		}
	}

	return record, nil
}

// PollTask 供 Worker 调用：轮询单个 processing 任务的上游状态。
func (s *VideoTaskService) PollTask(ctx context.Context, record *VideoTaskRecord) error {
	if record.Status != "processing" {
		return nil
	}
	// 超时兜底必须排在 UpstreamTaskID 判空之前：没有上游任务号的任务永远拿不到
	// 结果，若先 return 就永久停在 processing——既不交付也不退预扣
	// （video_task_service 的预扣挂账是已知老问题），超时分支是它唯一的出口。
	if !record.CreatedAt.IsZero() && time.Since(record.CreatedAt) > maxVideoTaskDurationBeforeFail {
		s.logger.Warn("video_task_service: task timed out, marking failed",
			zap.Int64("task_id", record.ID),
			zap.String("local_id", record.LocalID),
			zap.Time("created_at", record.CreatedAt),
		)
		// claimed 守卫：超时路径与 refreshTaskStatus 的 failed 分支可能并发命中
		// 同一任务，无条件 UpdateStatus 会让两者各退一次预扣（重复退款）。
		claimed, err := s.videoTaskRepo.UpdateStatusIfProcessing(ctx, record.ID, "failed", "upstream task timed out")
		if err != nil {
			return fmt.Errorf("video_task_service: timeout update status: %w", err)
		}
		if !claimed {
			return nil
		}
		releaseVideoInflight(record.LocalID)
		settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
			LocalID:              record.LocalID,
			UserID:               record.UserID,
			APIKeyID:             record.APIKeyID,
			AccountID:            record.AccountID,
			Model:                record.PublicModel,
			UpstreamModel:        record.UpstreamModel,
			Resolution:           record.Resolution,
			DurationSec:          record.DurationSec,
			RequestedDurationSec: record.DurationSec,
			ReservedCost:         record.ReservedCost,
		})
		return nil
	}
	// 有任务号才值得问上游；无任务号的任务只能靠上面的超时兜底落终态。
	if record.UpstreamTaskID == "" {
		return nil
	}
	return s.refreshTaskStatus(ctx, record)
}

// refreshTaskStatus 向上游查询并更新本地任务状态。
func (s *VideoTaskService) refreshTaskStatus(ctx context.Context, record *VideoTaskRecord) error {
	// 获取 account
	account, err := s.accountService.GetByID(ctx, record.AccountID)
	if err != nil || account == nil {
		return fmt.Errorf("video_task_service: get account %d: %w", record.AccountID, err)
	}

	adapter, err := s.adapter.Resolve(account.Platform, record.UpstreamModel)
	if err != nil {
		return fmt.Errorf("video_task_service: resolve adapter: %w", err)
	}
	result, err := adapter.GetResult(ctx, account, record.UpstreamTaskID)
	if err != nil {
		return fmt.Errorf("video_task_service: get upstream result: %w", err)
	}

	switch result.Status {
	case "succeeded":
		// 上游报 succeeded 却没给 URL 时绝不能结算：调用方
		// （video_gateway_handler.go 要求 status==succeeded 且 VideoURL 非空）
		// 随后只能报错，钱扣了、货没有、也不退。保留 processing，由
		// maxVideoTaskDurationBeforeFail 超时兜底判 failed 并退预扣。
		// 对照 grok_media.go:IsGrokVideoStatusBillable 的既有正确范式。
		if strings.TrimSpace(result.VideoURL) == "" {
			s.logger.Warn("video_task_service: upstream reported succeeded without video url, refusing to settle",
				zap.Int64("task_id", record.ID),
				zap.String("local_id", record.LocalID),
				zap.String("upstream_task_id", record.UpstreamTaskID),
				zap.String("platform", account.Platform),
			)
			return nil
		}
		// 已登记厂商规则的视频模型：上游产物 URL 必须是官方厂商域名，聚合/中转站地址
		// 不算成功产物，直接按失败退款（避免把非官方 URL 落库并展示给用户）。
		vendorModel := VideoVendorModelForURL(record.PublicModel, record.UpstreamModel)
		if !IsOfficialVendorVideoURL(vendorModel, result.VideoURL) {
			s.logger.Warn("video_task_service: rejecting non-official vendor video url, refusing to settle",
				zap.Int64("task_id", record.ID),
				zap.String("local_id", record.LocalID),
				zap.String("model", vendorModel),
				zap.String("vendor", VideoVendorForModel(vendorModel)),
				zap.String("url_host", VideoURLHostForLog(result.VideoURL)),
				zap.String("platform", account.Platform),
			)
			// claimed 守卫与 failed/cancelled 分支同构：并发命中只结算一次。
			claimed, err := s.videoTaskRepo.UpdateStatusIfProcessing(ctx, record.ID, "failed", NonOfficialVendorVideoURLMessage)
			if err != nil {
				return fmt.Errorf("video_task_service: update status: %w", err)
			}
			if claimed {
				releaseVideoInflight(record.LocalID)
				settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
					LocalID:              record.LocalID,
					UserID:               record.UserID,
					APIKeyID:             record.APIKeyID,
					AccountID:            record.AccountID,
					Account:              account,
					Model:                record.PublicModel,
					UpstreamModel:        record.UpstreamModel,
					Resolution:           record.Resolution,
					DurationSec:          result.DurationSec,
					RequestedDurationSec: record.DurationSec,
					ReservedCost:         record.ReservedCost,
				})
			}
			return nil
		}
		actual := 0.0
		if est, estErr := estimateVideoTaskCost(ctx, s.billingDeps(), record.APIKeyID, record.PublicModel, record.Resolution, result.DurationSec, record.DurationSec, CountInputImagesFromMap(record.RequestBody), videoTaskHasVideoReference(record.RequestBody)); estErr == nil {
			actual = est
		} else {
			s.logger.Warn("video_task_service: estimate cost failed",
				zap.Int64("task_id", record.ID),
				zap.Error(estErr),
			)
		}
		claimed, err := s.videoTaskRepo.UpdateResult(ctx, record.ID, "succeeded", result.VideoURL, result.ThumbnailURL, result.DurationSec, actual)
		if err != nil {
			return fmt.Errorf("video_task_service: update result: %w", err)
		}
		if claimed {
			releaseVideoInflight(record.LocalID)
			// claimed 守卫保证同一任务只结算一次：实际按秒计费（余额/订阅/Key配额）
			// + usage_logs 幂等落库 + 退还预扣，见 video_task_billing.go。
			settleVideoTaskSuccess(ctx, s.billingDeps(), &videoTaskBillingInput{
				LocalID:              record.LocalID,
				UserID:               record.UserID,
				APIKeyID:             record.APIKeyID,
				AccountID:            record.AccountID,
				Account:              account,
				Model:                record.PublicModel,
				UpstreamModel:        record.UpstreamModel,
				Resolution:           record.Resolution,
				DurationSec:          result.DurationSec,
				RequestedDurationSec: record.DurationSec,
				ReservedCost:         record.ReservedCost,
				InputImageCount:      CountInputImagesFromMap(record.RequestBody),
				HasVideoReference:    videoTaskHasVideoReference(record.RequestBody),
			})
		}
	case "failed", "cancelled":
		// claimed 守卫：GetTask 轮询与 Worker PollTask 可能并发命中同一任务，
		// 无条件 UpdateStatus 会让两者各退一次预扣（重复退款）。
		claimed, err := s.videoTaskRepo.UpdateStatusIfProcessing(ctx, record.ID, result.Status, result.ErrorMessage)
		if err != nil {
			return fmt.Errorf("video_task_service: update status: %w", err)
		}
		if !claimed {
			return nil
		}
		releaseVideoInflight(record.LocalID)
		settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
			LocalID:              record.LocalID,
			UserID:               record.UserID,
			APIKeyID:             record.APIKeyID,
			AccountID:            record.AccountID,
			Account:              account,
			Model:                record.PublicModel,
			UpstreamModel:        record.UpstreamModel,
			Resolution:           record.Resolution,
			DurationSec:          result.DurationSec,
			RequestedDurationSec: record.DurationSec,
			ReservedCost:         record.ReservedCost,
		})
	default:
		// still processing, no update needed
	}

	return nil
}

// ListAdmin 管理后台全量列表（status 在 SQL 层过滤）。
func (s *VideoTaskService) ListAdmin(ctx context.Context, userID int64, status string, limit, offset int) ([]*VideoTaskRecord, int, error) {
	return s.videoTaskRepo.ListAdmin(ctx, userID, status, limit, offset)
}

// ListTasksByUserID 查询指定用户的视频任务列表（分页）。
func (s *VideoTaskService) ListTasksByUserID(ctx context.Context, userID int64, limit, offset int) ([]*VideoTaskRecord, int, error) {
	return s.videoTaskRepo.ListByUserID(ctx, userID, limit, offset)
}

// GetTaskByLocalID 按 local_id 查询任务（管理后台用，不校验 user_id）。
func (s *VideoTaskService) GetTaskByLocalID(ctx context.Context, localID string) (*VideoTaskRecord, error) {
	record, err := s.videoTaskRepo.GetByLocalID(ctx, localID)
	if err != nil {
		return nil, fmt.Errorf("video_task_service: get task by local_id: %w", err)
	}
	return record, nil
}

// GetTaskDetailByLocalID 按 local_id 查旧视频任务并折叠成「查看」弹窗展示数据。
// 语义与 MediaTaskService.GetTaskDetailByLocalID 相同：notFound=true 表示不存在或不属于该用户
// （userID>0 时强制归属校验；userID<=0 为管理端口径）。
func (s *VideoTaskService) GetTaskDetailByLocalID(ctx context.Context, localID string, userID int64) (detail *MediaTaskDetail, notFound bool, err error) {
	if s == nil || s.videoTaskRepo == nil {
		return nil, true, nil
	}
	rec, getErr := s.videoTaskRepo.GetByLocalID(ctx, localID)
	if getErr != nil {
		if isMediaTaskNotFoundErr(getErr) {
			return nil, true, nil
		}
		return nil, false, getErr
	}
	if userID > 0 && rec.UserID != userID {
		return nil, true, nil
	}
	return MediaTaskDetailFromVideoTaskRecord(rec, nil), false, nil
}

// GetTaskByID 按主键 ID 查询任务（管理后台用，不校验 user_id）。
func (s *VideoTaskService) GetTaskByID(ctx context.Context, id int64) (*VideoTaskRecord, error) {
	record, err := s.videoTaskRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("video_task_service: get task by id: %w", err)
	}
	return record, nil
}

// CancelTask 管理员手动取消任务：仅更新本地状态为 cancelled。
// 不调上游 cancel API（上游 cancel 支持不一致），上游任务自然超时或被忽略。
func (s *VideoTaskService) CancelTask(ctx context.Context, id int64) error {
	record, err := s.videoTaskRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("video_task_service: get task before cancel: %w", err)
	}
	// 尽力同步上游取消（视频厂商若支持 Cancel 接口则调用，失败忽略）。
	if record.UpstreamTaskID != "" {
		account, accErr := s.accountService.GetByID(ctx, record.AccountID)
		if accErr == nil && account != nil {
			if adapter, rErr := s.adapter.Resolve(account.Platform, record.UpstreamModel); rErr == nil {
				if canceller, ok := adapter.(interface {
					Cancel(ctx context.Context, account *Account, upstreamTaskID string) error
				}); ok {
					if cErr := canceller.Cancel(ctx, account, record.UpstreamTaskID); cErr != nil {
						s.logger.Warn("video_task_service: upstream cancel failed (ignored)",
							zap.Int64("task_id", record.ID),
							zap.Int64("account_id", record.AccountID),
							zap.Error(cErr),
						)
					}
				}
			}
		}
	}
	// 必须用 Claimed 守卫的条件更新：任务可能已被 Worker 轮询到终态并结算，
	// 无条件改状态再退一次预扣会重复退款（用户白拿回一份配额）。与
	// media_task_service.CancelTask 同口径：没抢到就是别人已处理，直接返回。
	claimed, err := s.videoTaskRepo.UpdateStatusIfProcessing(ctx, id, "cancelled", "cancelled by admin")
	if err != nil {
		return fmt.Errorf("video_task_service: cancel task: %w", err)
	}
	if !claimed {
		return nil
	}
	releaseVideoInflight(record.LocalID)
	settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
		LocalID:       record.LocalID,
		UserID:        record.UserID,
		APIKeyID:      record.APIKeyID,
		AccountID:     record.AccountID,
		Model:         record.PublicModel,
		UpstreamModel: record.UpstreamModel,
		Resolution:    record.Resolution,
		DurationSec:   record.DurationSec,
		ReservedCost:  record.ReservedCost,
	})
	return nil
}

// videoDurationParamKeys 是客户端声明视频时长时常用的 API 参数名。
// 时长一定来自 API 参数，**不从 prompt 解析**：prompt 里写"生成 10 秒视频"不代表
// 实际产出，只有参数值才是客户端的真实意图。
var videoDurationParamKeys = []string{"duration", "duration_sec", "duration_seconds", "seconds"}

// videoDurationStringPattern 从 "10s" / "10 秒" / "10.0" 里取出前缀数字。
var videoDurationStringPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)`)

// parseVideoDurationSecondsParam 从请求 body 提取客户端声明的视频时长（秒）。
// 返回 0 表示"未指定 / 自动"——此时计费以上游回传的真实时长为准，两者都没有才用默认时长。
// 支持数字（float64 / float32 / int / int64 / json.Number）与字符串（"10"、"10s"、"10 秒"）。
func parseVideoDurationSecondsParam(body map[string]any) int {
	for _, key := range videoDurationParamKeys {
		if seconds, ok := videoDurationSecondsFromAny(body[key]); ok {
			return seconds
		}
	}
	return 0
}

// videoDurationSecondsFromAny 把单个参数值转成秒；ok=false 表示无法识别或代表"自动"。
func videoDurationSecondsFromAny(raw any) (int, bool) {
	switch value := raw.(type) {
	case float64:
		return videoDurationSecondsFromNumber(value)
	case float32:
		return videoDurationSecondsFromNumber(float64(value))
	case int:
		return videoDurationSecondsFromNumber(float64(value))
	case int64:
		return videoDurationSecondsFromNumber(float64(value))
	case json.Number:
		if parsed, err := value.Float64(); err == nil {
			return videoDurationSecondsFromNumber(parsed)
		}
	case string:
		return videoDurationSecondsFromString(value)
	}
	return 0, false
}

// videoDurationSecondsFromNumber 非正数（0 / -1 / 负值）等价于"自动"：某些厂商用
// -1 表示由模型自行决定时长，此时不能按 0 或负值计费，交给上游回传的真实时长。
func videoDurationSecondsFromNumber(value float64) (int, bool) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0, false
	}
	return int(value), true
}

// videoDurationSecondsFromString "auto" / "自动" / "-1" 这类取不到前缀数字的值一律视为"自动"。
func videoDurationSecondsFromString(raw string) (int, bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, false
	}
	match := videoDurationStringPattern.FindString(text)
	if match == "" {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(match, 64)
	if err != nil {
		return 0, false
	}
	return videoDurationSecondsFromNumber(parsed)
}

// parseVideoCreateRequest 从请求 body 解析统一参数。
func parseVideoCreateRequest(model string, body map[string]any) (*VideoCreateRequest, error) {
	req := &VideoCreateRequest{
		PublicModel: model,
	}

	if v, ok := body["prompt"].(string); ok {
		req.Prompt = v
	}
	if v, ok := body["negative_prompt"].(string); ok {
		req.NegativePrompt = v
	}
	if v, ok := body["resolution"].(string); ok {
		req.Resolution = v
	}
	if v, ok := body["ratio"].(string); ok {
		req.Ratio = v
	}
	req.DurationSec = parseVideoDurationSecondsParam(body)
	// 图片参考。除 OpenAI 风格的 image_url / image_urls 外，还要接受
	// 各家文档常用的 image 字段：字符串、字符串数组，以及 {"url": "..."} 对象。
	if items, ok := body["image"].([]any); ok {
		for _, raw := range items {
			if u := videoRefURLFromAny(raw); u != "" {
				req.ImageRefURLs = append(req.ImageRefURLs, u)
			}
		}
	} else if u := videoRefURLFromAny(body["image"]); u != "" {
		req.ImageRefURLs = append(req.ImageRefURLs, u)
	}
	if v, ok := body["image_url"].(string); ok && v != "" {
		req.ImageRefURLs = append(req.ImageRefURLs, v)
	}
	if urls, ok := body["image_urls"].([]any); ok {
		for _, u := range urls {
			if s, ok := u.(string); ok && s != "" {
				req.ImageRefURLs = append(req.ImageRefURLs, s)
			}
		}
	}
	// 视频参考
	if v, ok := body["video_url"].(string); ok && v != "" {
		req.VideoRefURLs = []string{v}
	}
	if urls, ok := body["video_urls"].([]any); ok {
		for _, u := range urls {
			if s, ok := u.(string); ok && s != "" {
				req.VideoRefURLs = append(req.VideoRefURLs, s)
			}
		}
	}
	// 音频参考
	if v, ok := body["audio_url"].(string); ok && v != "" {
		req.AudioRefURLs = []string{v}
	}
	if urls, ok := body["audio_urls"].([]any); ok {
		for _, u := range urls {
			if s, ok := u.(string); ok && s != "" {
				req.AudioRefURLs = append(req.AudioRefURLs, s)
			}
		}
	}
	if media, ok := body["media"].([]any); ok {
		for _, raw := range media {
			obj, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			mediaType, _ := obj["type"].(string)
			mediaURL, _ := obj["url"].(string)
			mediaType = strings.TrimSpace(mediaType)
			mediaURL = strings.TrimSpace(mediaURL)
			if mediaType == "" || mediaURL == "" {
				continue
			}
			req.Media = append(req.Media, VideoMediaInput{Type: mediaType, URL: mediaURL})
		}
	}
	// 种子
	if v, ok := body["seed"]; ok {
		switch seed := v.(type) {
		case float64:
			s := int64(seed)
			req.Seed = &s
		case int64:
			req.Seed = &seed
		}
	}

	// 保留未被上述统一字段消费的请求参数，交给具体 adapter 透传。
	// adapter 的 mergeVideoExtra 会再次过滤统一字段，避免原始值覆盖规范化结果。
	if len(body) > 0 {
		req.Extra = make(map[string]any, len(body))
		for k, v := range body {
			req.Extra[k] = v
		}
	}

	return req, nil
}

// generateVideoLocalID 生成唯一的本地任务 ID，格式：vid_<16hex>。
func generateVideoLocalID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "vid_" + hex.EncodeToString(b)
}
