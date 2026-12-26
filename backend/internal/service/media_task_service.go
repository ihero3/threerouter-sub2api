package service

// media_task_service.go — 媒体任务统一业务逻辑（图片 / 视频 / 音频）。
// 负责：解析统一请求 → 选上游账号（同类型多账号自动轮转）→ 调 adapter →
// 写表 → 异步轮询 → 幂等计费。复用现有 GatewayService 调度器 + BillingService。

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// mediaUpstreamCreateTimeout 上游 create 请求的独立超时。
//
// 为什么必须独立于客户端连接：create 用的是 gin 的 request context，客户端
// （或其反向代理，常见 60 秒）一断开，gin 立刻取消该 context，已发出的上游
// 请求被连带掐断，表现为 502 + "context canceled"。更糟的是上游可能已经建好
// 任务，我们却记为失败——任务成为孤儿，预扣费用也无处结算。
//
// 因此上游 create 走脱离取消链的 context，只受本超时约束：客户端断开后仍要
// 把这次创建跑完并落库，用户后续轮询即可拿到结果。
const mediaUpstreamCreateTimeout = 300 * time.Second

// mediaPersistTimeout 落库与结算的超时。
//
// 上游任务一旦建好，落库和结算就是"必须完成"的动作：若跟着客户端取消链一起
// 失败，上游任务就成了无人认领的孤儿，预扣费用也永远无法结算（用户会白扣额度
// 却查不到使用记录）。因此这些写操作同样脱离客户端取消链，只受本超时约束。
const mediaPersistTimeout = 30 * time.Second

// MediaTaskRepo 媒体任务仓储接口（service 层定义，repository 层实现）。
type MediaTaskRepo interface {
	Create(ctx context.Context, task *MediaTaskRecord) (*MediaTaskRecord, error)
	GetByLocalID(ctx context.Context, localID string) (*MediaTaskRecord, error)
	GetByID(ctx context.Context, id int64) (*MediaTaskRecord, error)
	UpdateStatusIfProcessing(ctx context.Context, id int64, status, errorMsg string) (bool, error)
	UpdateResult(ctx context.Context, id int64, status, mediaURL, thumbnailURL string, durationSec int, costUSD float64) (bool, error)
	// UpdateCostUSD 只回写费用，不动状态。同步出图/音频在创建时就已落成终态，
	// 结算发生在 Create 之后，UpdateResult 的 processing 状态守卫对它们永远匹配
	// 不上，必须走这个无守卫的窄更新把实际费用写回 media_tasks.cost_usd。
	UpdateCostUSD(ctx context.Context, id int64, costUSD float64) error
	UpdateUpstreamTaskID(ctx context.Context, id int64, upstreamTaskID string) error
	ListByUserID(ctx context.Context, userID int64, limit, offset int) ([]*MediaTaskRecord, int, error)
	ListProcessingTasks(ctx context.Context, before time.Time, limit int) ([]*MediaTaskRecord, error)
	// ListFiltered 按筛选条件分页查询（管理后台媒体任务页与用量页 URL tab 共用）。
	ListFiltered(ctx context.Context, filter MediaTaskListFilter, limit, offset int) ([]*MediaTaskRecord, int, error)
}

// MediaTaskListFilter 媒体任务列表筛选条件。
// 零值字段不参与过滤；UserID 在用户端由鉴权上下文强制填充，管理端由查询参数填充。
type MediaTaskListFilter struct {
	UserID      int64
	APIKeyID    int64
	AccountID   int64
	Status      string
	MediaKind   string
	MediaKinds  []string
	Model       string
	StartTime   *time.Time
	EndTime     *time.Time
	OnlyWithURL bool
}

// MediaTaskRecord 是 media_tasks 表的 Go 映射。
type MediaTaskRecord struct {
	ID             int64
	LocalID        string
	MediaKind      MediaKind
	UserID         int64
	APIKeyID       int64
	PublicModel    string
	UpstreamModel  string
	AccountID      int64
	UpstreamTaskID string
	Status         string
	Resolution     string
	DurationSec    int
	MediaURL       string
	// MediaURLs 是 n>1 时的全部产物 URL，随 media_tasks.media_urls（JSONB）落库：
	// 创建同步响应与轮询 GET /v1/media/:id 都能返回完整列表。
	MediaURLs    []string
	ThumbnailURL string
	RequestBody  map[string]any
	ErrorMessage string
	CostUSD      float64
	ReservedCost *float64
	CreatedAt    time.Time
	UpdatedAt    time.Time
	FinishedAt   *time.Time
}

// MediaTaskService 媒体任务统一业务服务。
// maxMediaTaskDurationBeforeFail 是媒体任务轮询超时阈值：任务创建后超过该时长
// 仍处于 processing（上游一直不回结果），直接标记 failed，避免 Worker 无限轮询。
const maxMediaTaskDurationBeforeFail = 30 * time.Minute

type MediaTaskService struct {
	mediaTaskRepo        MediaTaskRepo
	accountService       *AccountService
	gatewayService       *GatewayService
	rateLimitService     *RateLimitService
	billingService       *BillingService
	apiKeyService        *APIKeyService
	openAIGatewayService *OpenAIGatewayService
	adapter              *MediaAdapterRegistry
	imageStorageSetting  *ImageStorageSettingService
	miniMaxBindingStore  MiniMaxBindingStore
	logger               *zap.Logger
	// inflightReleases 记录本地任务 local_id → 在途预留的异步引用释放函数。
	// 创建端（handler.createMediaTask）为异步视频登记在途预留并拿到一个异步引用；
	// 任务写库成功后由调用方 RegisterInflightRelease 把释放函数挂到这里，之后
	// 任务命中终态（succeeded/failed/cancelled）或创建落库失败时归还引用、释放预留。
	inflightReleases sync.Map
}

// RegisterInflightRelease 登记某个本地任务终态时需要调用的在途预留释放函数。
// 释放函数必须幂等（sync.Once），多次调用只归还一次引用。localID 为空或 release 为 nil 时忽略。
// 创建端（handler.createMediaTask）在拿到任务记录后立即登记：同步即终态的任务
// 必须立刻归还异步引用，未终结的等终态写点调用 ReleaseInflightFor。幂等：重复登记保留
// 先登记的释放函数，且若释放函数此前已归还（幂等 no-op）也不会多归还一次引用。
func (s *MediaTaskService) RegisterInflightRelease(localID string, release func()) {
	if s == nil || localID == "" || release == nil {
		return
	}
	if _, loaded := s.inflightReleases.LoadOrStore(localID, release); loaded {
		return
	}
}

// ReleaseInflightFor 归还并移除某本地任务登记的在途预留异步引用（幂等；未登记时 no-op）。
// 终态写点（refreshTaskStatus / PollTask / settleMediaTaskFailure / CancelTask）与
// 创建落库失败分支都必须调用它：终态之后不应继续续期、也不应让用户余额被无谓占用。
func (s *MediaTaskService) ReleaseInflightFor(localID string) {
	if s == nil || localID == "" {
		return
	}
	v, ok := s.inflightReleases.LoadAndDelete(localID)
	if !ok {
		return
	}
	if fn, ok := v.(func()); ok && fn != nil {
		fn()
	}
}

// NewMediaTaskService 创建媒体任务服务实例。
func NewMediaTaskService(
	mediaTaskRepo MediaTaskRepo,
	accountService *AccountService,
	gatewayService *GatewayService,
	rateLimitService *RateLimitService,
	billingService *BillingService,
	apiKeyService *APIKeyService,
	openAIGatewayService *OpenAIGatewayService,
	adapter *MediaAdapterRegistry,
	imageStorageSetting *ImageStorageSettingService,
	miniMaxBindingStore MiniMaxBindingStore,
) *MediaTaskService {
	return &MediaTaskService{
		mediaTaskRepo:        mediaTaskRepo,
		accountService:       accountService,
		gatewayService:       gatewayService,
		rateLimitService:     rateLimitService,
		billingService:       billingService,
		apiKeyService:        apiKeyService,
		openAIGatewayService: openAIGatewayService,
		adapter:              adapter,
		imageStorageSetting:  imageStorageSetting,
		miniMaxBindingStore:  miniMaxBindingStore,
		logger:               logger.L(),
	}
}

// billingDeps 提取视频结算管线依赖（见 video_task_billing.go）。
func (s *MediaTaskService) billingDeps() *videoTaskBillingDeps {
	deps := &videoTaskBillingDeps{
		billingService:       s.billingService,
		apiKeyService:        s.apiKeyService,
		openAIGatewayService: s.openAIGatewayService,
	}
	if gw := s.openAIGatewayService; gw != nil && gw.cfg != nil {
		cfg := gw.cfg
		deps.worstCaseMultiplier = cfg.GetBillingMediaVideoWorstCaseMultiplier
	}
	return deps
}

// CreateTask 处理用户媒体生成请求。
// 流程：解析统一请求 → 选上游账号（同类型自动轮转）→ 调 adapter → 写 media_tasks。
func (s *MediaTaskService) CreateTask(c *gin.Context, kind MediaKind, groupID *int64, userID int64, apiKeyID int64, publicModel string, requestBody map[string]any) (*MediaTaskRecord, error) {
	req, err := parseMediaCreateRequest(kind, publicModel, requestBody)
	if err != nil {
		return nil, fmt.Errorf("media_task_service: parse request: %w", err)
	}
	// prompt 必填校验：在选号与打上游之前拦截。用户的失败截图里全是空 prompt 打到上游
	// 又落一条 $0 失败记录，这类请求必然 400，没必要消耗上游配额。
	if vErr := validateMediaPromptRequired(kind, req); vErr != nil {
		return nil, fmt.Errorf("media_task_service: validate prompt: %w", vErr)
	}
	// 视频模型 resolution 档位校验：在选号与调上游之前拦截，直接 400。
	if kind == MediaKindVideo {
		if vErr := validateVideoResolution(publicModel, req.Resolution); vErr != nil {
			return nil, fmt.Errorf("media_task_service: validate resolution: %w", vErr)
		}
	}

	ctx := c.Request.Context()
	// 网关音色 ID 携带签发它的上游账号：固定打回同一账号，避免复刻音色在多账号
	// 轮转时随机落到没有该音色的账号上。
	var pinnedAccount *Account
	if kind == MediaKindAudio {
		pinnedAccount, err = s.resolveMiniMaxVoicePin(ctx, userID, publicModel, req)
		if err != nil {
			return nil, err
		}
	}
	// 上游 create 脱离客户端取消链（见 mediaUpstreamCreateTimeout 注释）。
	// 只有"选号"这类前置查询仍用原 ctx —— 客户端都走了，没必要再挑账号。
	upstreamBase := context.WithoutCancel(ctx)
	excluded := make(map[int64]struct{})
	var lastUpstreamErr error
	const maxAttempts = 100
	refsMaterialized := false

	for attempt := 0; attempt < maxAttempts; attempt++ {
		var account *Account
		if pinnedAccount != nil {
			account = pinnedAccount
		} else {
			selected, selectErr := s.gatewayService.SelectAccountForModelWithExclusions(ctx, groupID, "", publicModel, excluded)
			if selectErr != nil || selected == nil {
				// 整单失败（选号耗尽 / 上游全部失败）也要在使用记录里留一条 0 费用行，
				// 否则用户与运营在「用量明细」里完全看不到这次调用。
				if lastUpstreamErr != nil {
					s.writeMediaTaskFailureUsageLog(ctx, kind, userID, apiKeyID, publicModel, req)
					return nil, lastUpstreamErr
				}
				if selectErr == nil {
					selectErr = fmt.Errorf("%w for model %s", ErrNoAvailableMediaAccount, publicModel)
				}
				if errors.Is(selectErr, ErrNoAvailableAccounts) {
					s.writeMediaTaskFailureUsageLog(ctx, kind, userID, apiKeyID, publicModel, req)
					return nil, fmt.Errorf("%w for model %s", ErrNoAvailableMediaAccount, publicModel)
				}
				return nil, fmt.Errorf("media_task_service: select account: %w", selectErr)
			}
			account = selected
		}

		mapping := account.GetModelMapping()
		upstreamModel := publicModel
		if mapped, ok := mapping[publicModel]; ok && mapped != "" {
			upstreamModel = mapped
		}
		req.PublicModel = publicModel
		req.UpstreamModel = upstreamModel

		adapter, resolveErr := s.adapter.Resolve(kind, account.Platform, upstreamModel)
		if resolveErr != nil {
			return nil, fmt.Errorf("media_task_service: resolve adapter: %w", resolveErr)
		}
		// 只有 Ark/Seedance 形式的适配器（火山 Seedance、ZeroCut 等 seedance 协议中转）
		// 要求参考素材是公网可访问的 http(s) URL：提交前把内联 data: base64 的
		// 参考图/参考视频/参考音频落盘成 24h 临时 URL。MiniMax / 万相(happywan、wan) /
		// 千问(qwen) 原生接受 data URI，保持原样提交，不做转换。http(s) URL 始终原样透传。
		if !refsMaterialized && MediaAdapterNeedsPublicMediaURL(adapter) {
			refsMaterialized = true
			replacements, matErr := MaterializeMediaCreateRefs(ctx, req, MediaTempFallbackBaseURL(c))
			if matErr != nil {
				return nil, fmt.Errorf("media_task_service: materialize inline media: %w", matErr)
			}
			if len(replacements) > 0 {
				// 落库请求体同样替换为短 URL，避免数 MB base64 进 JSONB 与用量明细。
				requestBody = ReplaceInlineMediaRefsInBody(requestBody, replacements)
			}
		}

		createCtx, cancelCreate := context.WithTimeout(upstreamBase, mediaUpstreamCreateTimeout)
		createResult, createErr := adapter.Create(createCtx, account, *req)
		cancelCreate()
		if createErr != nil {
			s.recordMediaTransportFailure(c, ctx, account, createErr)
			s.logger.Warn("media_task_service: upstream create failed",
				zap.Int64("account_id", account.ID),
				zap.String("kind", string(kind)),
				zap.String("model", upstreamModel),
				zap.Error(createErr),
			)
			excluded[account.ID] = struct{}{}
			lastUpstreamErr = fmt.Errorf("media_task_service: upstream create: %w", createErr)
			if pinnedAccount != nil {
				s.writeMediaTaskFailureUsageLog(ctx, kind, userID, apiKeyID, publicModel, req)
				return nil, lastUpstreamErr
			}
			continue
		}
		if createResult == nil {
			lastUpstreamErr = fmt.Errorf("media_task_service: upstream create returned empty result")
			excluded[account.ID] = struct{}{}
			if pinnedAccount != nil {
				s.writeMediaTaskFailureUsageLog(ctx, kind, userID, apiKeyID, publicModel, req)
				return nil, lastUpstreamErr
			}
			continue
		}

		// 视频同步返回的产物 URL 必须来自模型真实厂商官方域名（Seedance→volces、wan/happywan→aliyun）。
		// 中转/聚合站地址不交付：换号重试，全部耗尽则回英文原因。
		if kind == MediaKindVideo && strings.TrimSpace(createResult.InlineURL) != "" &&
			!IsOfficialVendorVideoURL(publicModel, createResult.InlineURL) {
			s.logger.Warn("media_task_service: rejecting non-official vendor video url",
				zap.Int64("account_id", account.ID),
				zap.String("model", publicModel),
				zap.String("vendor", VideoVendorForModel(publicModel)),
				zap.String("url_host", VideoURLHostForLog(createResult.InlineURL)),
			)
			excluded[account.ID] = struct{}{}
			lastUpstreamErr = &MediaUpstreamRequestError{
				StatusCode: http.StatusBadGateway,
				Message:    NonOfficialVendorVideoURLMessage,
			}
			if pinnedAccount != nil {
				s.writeMediaTaskFailureUsageLog(ctx, kind, userID, apiKeyID, publicModel, req)
				return nil, lastUpstreamErr
			}
			continue
		}

		if createResult.Status == "failed" && createResult.Mode == MediaCompletionFailed {
			s.logger.Warn("media_task_service: upstream returned failure",
				zap.Int64("account_id", account.ID),
				zap.String("kind", string(kind)),
				zap.String("model", upstreamModel),
				zap.Int("upstream_status", createResult.UpstreamStatusCode),
				zap.String("error", createResult.ErrorMessage),
			)
			failureBody := createResult.UpstreamRaw
			decision := classifyMediaUpstreamFailure(createResult.UpstreamStatusCode, failureBody)
			s.recordMediaUpstreamFailure(c, ctx, account, createResult.UpstreamStatusCode, failureBody, publicModel)
			if decision.ShouldFailover && pinnedAccount == nil {
				excluded[account.ID] = struct{}{}
				// 保留上游可读原因：账号切换全部失败时由 handler 回给调用方，
				// 不再只回笼统的 "Media generation request failed"。
				lastUpstreamErr = &MediaUpstreamRequestError{
					StatusCode: createResult.UpstreamStatusCode,
					Message:    createResult.ErrorMessage,
				}
				continue
			}
		}

		// 上游任务已建好，从此刻起落库与结算必须跑完：脱离客户端取消链，
		// 且必须在这里才起算超时 —— 若在函数入口创建，上游 create 耗时长时
		// persistCtx 会先过期，反而把落库全部拖垮。
		persistCtx, cancelPersist := context.WithTimeout(upstreamBase, mediaPersistTimeout)
		defer cancelPersist()

		localID := generateMediaLocalID(kind)
		// 明细元数据（入站/上游端点、UA、IP、起算时间、请求与真实输出尺寸）：
		// 同步终态（创建即成功/失败）直接用；异步终态由结算器按 localID 回源缓存，
		// 否则轮询时拿不到 gin 上下文与 adapter 响应，明细会缺一半。
		usageMeta := newMediaUsageMeta(c, createResult.UpstreamEndpoint, req.Resolution, createResult.UpstreamSize)
		storeMediaEndpointMeta(localID, usageMeta)
		record := &MediaTaskRecord{
			LocalID:        localID,
			MediaKind:      kind,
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
		// 上游真实输出尺寸优先于请求值：不传 size 时模型会自行推荐分辨率，
		// 按请求值计费会错档（千问默认 1024x1024 属 1K，请求值缺失时会被按 2K 收）。
		if upstreamSize := strings.TrimSpace(createResult.UpstreamSize); upstreamSize != "" {
			record.Resolution = upstreamSize
		}
		// 状态兜底：adapter 万一没回 status，空串会让任务永远卡在非终态——
		// UpdateStatusIfProcessing 只认 "processing"，超时与取消都改不动它，
		// 客户端只能一直轮询到一个永不结束的任务。
		if strings.TrimSpace(record.Status) == "" {
			record.Status = "processing"
		}
		if createResult.InlineURL != "" {
			record.MediaURL = createResult.InlineURL
			if stored, ok := s.maybeStoreMedia(persistCtx, record, createResult.InlineURL); ok {
				record.MediaURL = stored
			}
		}
		// 多张结果（n>1）落库到 media_urls：创建响应直接带全量，
		// 轮询接口从库读取后同样返回完整 urls。
		if len(createResult.InlineURLs) > 1 {
			urls := make([]string, 0, len(createResult.InlineURLs))
			for i, u := range createResult.InlineURLs {
				if u == createResult.InlineURL {
					urls = append(urls, record.MediaURL)
					continue
				}
				// 多图时按序号加 salt：同一任务的每张图落在不同存储 key，
				// 否则 mediaStorageKey 只由 localID 决定，后写会覆盖先写，
				// n 张图最后全指向同一张（最后一张）。
				if stored, ok := s.maybeStoreMediaIndexed(persistCtx, record, u, i); ok {
					urls = append(urls, stored)
					continue
				}
				urls = append(urls, u)
			}
			record.MediaURLs = urls
		}
		// 硬不变量：succeeded 必须有可交付产物。
		// 音频 adapter 走 OpenAI 兼容 /audio/speech 时返回的是原始字节
		// （InlineBytes），若在这里丢掉，任务会被记成 succeeded 且 MediaURL
		// 为空 —— 用户被扣费却在轮询接口查不到任何产物（扣钱不给货）。
		// 有对象存储就落存储换成稳定 URL；没有存储则无法按 URL 交付。
		if kind == MediaKindAudio && record.Status == "succeeded" &&
			record.MediaURL == "" && len(createResult.InlineBytes) > 0 {
			if stored, ok := s.StoreMediaBytes(persistCtx, MediaKindAudio, mediaAudioContentTypeOrDefault(createResult.InlineContentType), createResult.InlineBytes); ok {
				record.MediaURL = stored
			}
		}
		// 兜底：任何模态报 succeeded 却无产物 = 上游给了空壳（扣钱不给货）。
		// 视频有上游任务号但 URL 未到时，改为 processing 交给轮询取 URL，取不到由
		// 超时兜底退预扣；其余（图片/音频无产物、视频连任务号都没有）降级为 failed，
		// 让下面的失败分支退预扣 + 写 0 费用日志，绝不按 succeeded 无产物落终态。
		if record.Status == "succeeded" && record.MediaURL == "" && len(record.MediaURLs) == 0 {
			if kind == MediaKindVideo && strings.TrimSpace(record.UpstreamTaskID) != "" {
				record.Status = "processing"
			} else {
				record.Status = "failed"
				if strings.TrimSpace(record.ErrorMessage) == "" {
					record.ErrorMessage = "upstream reported success but returned no artifact"
				}
			}
		}
		if record.Status == "failed" && kind == MediaKindImage {
			// 图片失败同样退还预扣并写 0 费用日志：此前图片失败既不退预扣也不可见。
			imgInput := mediaImageBillingInputFromRecord(record, settledImageCount(req, createResult))
			imgInput.Account = account
			imgInput.RequestedSize = req.Resolution
			settleMediaImageTaskFailure(persistCtx, s.billingDeps(), imgInput)
		} else if record.Status == "failed" && kind == MediaKindAudio {
			audioInput := mediaAudioBillingInputFromRecord(record)
			audioInput.Account = account
			settleMediaAudioTaskFailure(persistCtx, s.billingDeps(), audioInput)
		} else if record.Status == "failed" && kind == MediaKindVideo {
			// 不触发 failover 的上游失败：无预扣可退，仍写 0 费用日志保持审计完整
			settleVideoTaskFailure(persistCtx, s.billingDeps(), &videoTaskBillingInput{
				LocalID:              record.LocalID,
				UserID:               record.UserID,
				APIKeyID:             record.APIKeyID,
				AccountID:            record.AccountID,
				Account:              account,
				Model:                record.PublicModel,
				UpstreamModel:        record.UpstreamModel,
				Resolution:           record.Resolution,
				DurationSec:          record.DurationSec,
				RequestedDurationSec: record.DurationSec,
			})
		} else if record.Status == "processing" || record.Status == "succeeded" {
			if kind == MediaKindVideo {
				// 创建时上游真实时长未知（0），用用户请求时长预估。
				if cost, costErr := estimateVideoTaskCost(persistCtx, s.billingDeps(), apiKeyID, publicModel, req.Resolution, 0, req.DurationSec, req.InputImageCount, videoTaskHasVideoReference(requestBody)); costErr == nil && cost > 0 {
					reserved, qErr := reserveAndTrackQuota(s.apiKeyService, persistCtx, apiKeyID, cost)
					if qErr != nil {
						s.logger.Warn("media_task_service: reserve quota used failed",
							zap.Int64("api_key_id", apiKeyID), zap.Float64("cost", cost), zap.Error(qErr))
					}
					record.ReservedCost = reserved
				}
			} else if cost, costErr := s.calculateMediaCost(persistCtx, kind, apiKeyID, publicModel, record.Resolution, 0, req.DurationSec, settledImageCount(req, createResult), createResult.BilledChars, 0, false); costErr == nil && cost > 0 {
				reserved, qErr := reserveAndTrackQuota(s.apiKeyService, persistCtx, apiKeyID, cost)
				if qErr != nil {
					s.logger.Warn("media_task_service: reserve quota used failed",
						zap.Int64("api_key_id", apiKeyID), zap.Float64("cost", cost), zap.Error(qErr))
				}
				record.ReservedCost = reserved
			}
		}

		saved, saveErr := s.mediaTaskRepo.Create(persistCtx, record)
		if saveErr != nil {
			// 任务行没建成，终态不会到来：创建端会在 handler 层兜底归还在途预留
			// 异步引用（media_gateway_handler.go 的 defer inflightRelease()）。
			// 预扣在上一步已经落到 Key 配额上，而任务行没建成：必须原路退回，
			// 否则用户为一条不存在的任务付费，用量记录里也没有对应行可对账。
			// 这里只走错误分支，不动任何成功路径的计费结果。
			if record.ReservedCost != nil {
				// 退款必须另起 context：Create 失败最常见的成因就是 persistCtx
				// 自身超时（DB 慢），沿用它会让退款在同一条已过期的链上失败，
				// 预扣照样留在用户配额上，等于没修。
				refundCtx, cancelRefund := context.WithTimeout(upstreamBase, mediaPersistTimeout)
				defer cancelRefund()
				releaseMediaReservedQuota(s.apiKeyService, refundCtx, apiKeyID, *record.ReservedCost)
			}
			return nil, fmt.Errorf("media_task_service: save task: %w", saveErr)
		}

		// 同步出图：创建即终态，立刻结算（写 usage_logs + 扣余额/订阅 + 预扣转实扣）。
		// 异步出图（status=processing）留到 refreshTaskStatus 命中 succeeded 时结算，
		// 两处由任务状态互斥，不会重复扣费。
		if kind == MediaKindImage && saved.Status == "succeeded" {
			imgInput := mediaImageBillingInputFromRecord(saved, settledImageCount(req, createResult))
			imgInput.Account = account
			// 请求尺寸与上游真实输出尺寸分开带：计费档位与 usage_logs 明细
			// 由 resolveMediaImageBillingSize 统一推导，跨厂商口径一致。
			imgInput.RequestedSize = req.Resolution
			imgInput.OutputSize = createResult.UpstreamSize
			imgInput.Meta = usageMeta
			// 实际费用必须回写 media_tasks.cost_usd：管理端 Media Tasks 的 COST 列
			// 读的是任务行本身，异步路径经 UpdateResult 回写，同步路径只能在这里补。
			// 回写失败只记日志——扣费已生效，不能因展示字段失败回滚整个创建。
			actual := settleMediaImageTaskSuccess(persistCtx, s.billingDeps(), imgInput)
			if err := s.mediaTaskRepo.UpdateCostUSD(persistCtx, saved.ID, actual); err != nil {
				s.logger.Warn("media_task_service: sync image cost writeback failed",
					zap.String("local_id", saved.LocalID),
					zap.Float64("actual_cost", actual),
					zap.Error(err),
				)
			}
		}
		// 音频 adapter 目前均同步返回，创建成功即终态，同样立刻结算。
		if kind == MediaKindAudio && saved.Status == "succeeded" {
			audioInput := mediaAudioBillingInputFromRecord(saved)
			audioInput.Account = account
			audioInput.Meta = usageMeta
			// 按字符计费的 adapter（DeepSeek TTS）在 create 结果里回传计费字符数，
			// 优先采用；(record 侧的回读只作异步兜底，两者同口径)。
			if createResult.BilledChars > 0 {
				audioInput.BilledChars = createResult.BilledChars
			}
			// 与同步出图同因：结算返回的实际费用要回写任务行，否则管理端 COST 恒为 0。
			actual := settleMediaAudioTaskSuccess(persistCtx, s.billingDeps(), audioInput)
			if err := s.mediaTaskRepo.UpdateCostUSD(persistCtx, saved.ID, actual); err != nil {
				s.logger.Warn("media_task_service: sync audio cost writeback failed",
					zap.String("local_id", saved.LocalID),
					zap.Float64("actual_cost", actual),
					zap.Error(err),
				)
			}
		}
		// 视频创建即终态（同步返回 URL 的厂商/通用视频适配器）：与图片/音频对称，立刻结算。
		// 否则预扣的配额永不转实扣/退还，也无 usage_logs（用户与运营都看不到）。
		if kind == MediaKindVideo && saved.Status == "succeeded" {
			videoInput := &videoTaskBillingInput{
				LocalID:              saved.LocalID,
				UserID:               saved.UserID,
				APIKeyID:             saved.APIKeyID,
				AccountID:            saved.AccountID,
				Account:              account,
				Model:                saved.PublicModel,
				UpstreamModel:        saved.UpstreamModel,
				Resolution:           saved.Resolution,
				DurationSec:          saved.DurationSec,
				RequestedDurationSec: saved.DurationSec,
				ReservedCost:         saved.ReservedCost,
				// 与创建时预扣（req.InputImageCount）同口径：拆分列启用后按输入图张数收费。
				InputImageCount:   CountInputImagesFromMap(saved.RequestBody),
				HasVideoReference: videoTaskHasVideoReference(saved.RequestBody),
				Meta:              usageMeta,
			}
			actual := settleVideoTaskSuccess(persistCtx, s.billingDeps(), videoInput)
			if err := s.mediaTaskRepo.UpdateCostUSD(persistCtx, saved.ID, actual); err != nil {
				s.logger.Warn("media_task_service: sync video cost writeback failed",
					zap.String("local_id", saved.LocalID),
					zap.Float64("actual_cost", actual),
					zap.Error(err),
				)
			}
		}
		return saved, nil
	}

	if lastUpstreamErr == nil {
		lastUpstreamErr = fmt.Errorf("media_task_service: upstream account switches exhausted")
	}
	// 轮换上限用尽：同样补 0 费用使用记录，保持「调用过就有一行」的口径。
	s.writeMediaTaskFailureUsageLog(ctx, kind, userID, apiKeyID, publicModel, req)
	return nil, lastUpstreamErr
}

// GetTask 查询任务状态。仍在 processing 则尝试向上游刷新。
func (s *MediaTaskService) GetTask(ctx context.Context, localID string, userID int64) (*MediaTaskRecord, error) {
	record, err := s.mediaTaskRepo.GetByLocalID(ctx, localID)
	if err != nil {
		return nil, fmt.Errorf("media_task_service: get task: %w", err)
	}
	if record.UserID != userID {
		return nil, fmt.Errorf("media_task_service: task not found for user")
	}
	if record.Status == "processing" && record.UpstreamTaskID != "" {
		if refreshErr := s.refreshTaskStatus(ctx, record); refreshErr == nil {
			// refreshTaskStatus 只写库、不回写 record 内存态，直接返回会让调用方
			// 看到一个「已经 succeeded 并真实扣费、却仍显示 processing」的陈旧状态：
			// 等待循环会因此多绕一轮轮询，客户端拿到 processing 后下一轮才看到结果。
			// 写库成功必须重新读一次，保证状态与库内一致。
			if fresh, getErr := s.mediaTaskRepo.GetByLocalID(ctx, localID); getErr == nil && fresh != nil {
				return fresh, nil
			}
		}
	}
	return record, nil
}

// PollTask 供 Worker 调用：轮询单个 processing 任务的上游状态。
func (s *MediaTaskService) PollTask(ctx context.Context, record *MediaTaskRecord) error {
	if record.Status != "processing" {
		return nil
	}
	// 超时兜底必须排在 UpstreamTaskID 判空之前：没有上游任务号的任务
	// （老数据、或适配器创建响应既无 task_id 又无 URL 的历史行）永远拿不到结果，
	// 若在这里先 return，它就永久停在 processing——既不交付也不退预扣，
	// 而 PollTask 的超时分支（下面）才是唯一能让它落终态、补 usage_logs 的路径。
	if !record.CreatedAt.IsZero() && time.Since(record.CreatedAt) > maxMediaTaskDurationBeforeFail {
		s.logger.Warn("media_task_service: task timed out, marking failed",
			zap.Int64("task_id", record.ID),
			zap.String("local_id", record.LocalID),
			zap.Time("created_at", record.CreatedAt),
		)
		claimed, err := s.mediaTaskRepo.UpdateStatusIfProcessing(ctx, record.ID, "failed", "upstream task timed out")
		if err != nil {
			return fmt.Errorf("media_task_service: timeout update status: %w", err)
		}
		if !claimed {
			return nil
		}
		s.ReleaseInflightFor(record.LocalID)
		// 超时兜底也要带上账号：usage_logs 的 account_rate_multiplier 由它推导，
		// 缺了会让超时失败的行与成功/失败行口径不一致（对账时看不出倍率）。
		// 取不到账号不能中断结算——预扣仍要退，0 费用日志仍要写。
		var timeoutAccount *Account
		if s.accountService != nil {
			if acc, accErr := s.accountService.GetByID(ctx, record.AccountID); accErr == nil {
				timeoutAccount = acc
			}
		}
		if record.MediaKind == MediaKindVideo {
			settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
				LocalID:              record.LocalID,
				UserID:               record.UserID,
				APIKeyID:             record.APIKeyID,
				AccountID:            record.AccountID,
				Account:              timeoutAccount,
				Model:                record.PublicModel,
				UpstreamModel:        record.UpstreamModel,
				Resolution:           record.Resolution,
				DurationSec:          record.DurationSec,
				RequestedDurationSec: record.DurationSec,
				ReservedCost:         record.ReservedCost,
			})
		} else if record.MediaKind == MediaKindImage {
			// 异步出图超时：退预扣 + 0 费用日志，让超时调用在用量记录里可见。
			imgInput := mediaImageBillingInputFromRecord(record, parseMediaImageCount(record.RequestBody))
			imgInput.Account = timeoutAccount
			settleMediaImageTaskFailure(ctx, s.billingDeps(), imgInput)
		} else if record.MediaKind == MediaKindAudio {
			audioInput := mediaAudioBillingInputFromRecord(record)
			audioInput.Account = timeoutAccount
			settleMediaAudioTaskFailure(ctx, s.billingDeps(), audioInput)
		}
		return nil
	}
	// 有任务号才值得问上游；无任务号的任务只能靠上面的超时兜底落终态。
	if record.UpstreamTaskID == "" {
		return nil
	}
	return s.refreshTaskStatus(ctx, record)
}

func (s *MediaTaskService) refreshTaskStatus(ctx context.Context, record *MediaTaskRecord) error {
	account, err := s.accountService.GetByID(ctx, record.AccountID)
	if err != nil || account == nil {
		return fmt.Errorf("media_task_service: get account %d: %w", record.AccountID, err)
	}

	adapter, err := s.adapter.Resolve(record.MediaKind, account.Platform, record.UpstreamModel)
	if err != nil {
		return fmt.Errorf("media_task_service: resolve adapter: %w", err)
	}
	result, err := adapter.GetResult(ctx, account, record.UpstreamTaskID)
	if err != nil {
		return fmt.Errorf("media_task_service: get upstream result: %w", err)
	}

	switch result.Status {
	case "succeeded":
		// 先解析产物 URL：没有产物就绝不能结算。
		// 上游报 succeeded 却不给 URL 时若照常扣费，调用方随后只能回 502
		// （media_gateway_images.go / video_gateway_handler.go 都要求
		// status==succeeded 且 URL 非空），形成"扣了钱、不给货、也不退"。
		// 对照 grok_media.go:IsGrokVideoStatusBillable 的既有正确范式：
		// 成功判定必须同时满足「状态成功」+「产物非空」。
		mediaURL := result.URL
		// 已登记厂商规则的视频模型：上游产物 URL 必须是官方厂商域名，聚合/中转站地址
		// 不算成功产物，直接按失败退款（避免把非官方 URL 落库并展示给用户）。
		if record.MediaKind == MediaKindVideo && strings.TrimSpace(mediaURL) != "" {
			vendorModel := VideoVendorModelForURL(record.PublicModel, record.UpstreamModel)
			if !IsOfficialVendorVideoURL(vendorModel, mediaURL) {
				s.logger.Warn("media_task_service: rejecting non-official vendor video url, refusing to settle",
					zap.Int64("task_id", record.ID),
					zap.String("local_id", record.LocalID),
					zap.String("model", vendorModel),
					zap.String("vendor", VideoVendorForModel(vendorModel)),
					zap.String("url_host", VideoURLHostForLog(mediaURL)),
					zap.String("platform", account.Platform),
				)
				return s.settleMediaTaskFailure(ctx, record, account, "failed", NonOfficialVendorVideoURLMessage, result.DurationSec)
			}
		}
		if storedURL, ok := s.maybeStoreMedia(ctx, record, mediaURL); ok {
			mediaURL = storedURL
		}
		if strings.TrimSpace(mediaURL) == "" {
			s.logger.Warn("media_task_service: upstream reported succeeded without media url, refusing to settle",
				zap.Int64("task_id", record.ID),
				zap.String("local_id", record.LocalID),
				zap.String("media_kind", string(record.MediaKind)),
				zap.String("upstream_task_id", record.UpstreamTaskID),
				zap.String("platform", account.Platform),
			)
			if record.MediaKind == MediaKindVideo {
				// 视频：上游 URL 可能延迟就绪，保留 processing，由 30min
				// 超时（maxMediaTaskDurationBeforeFail）兜底判 failed 并退预扣。
				return nil
			}
			// 图片/音频：产物不会"迟到"，立即判 failed 并退预扣，让用户能马上重试。
			return s.settleMediaTaskFailure(ctx, record, account, "failed",
				"upstream reported succeeded without media url", result.DurationSec)
		}

		actual := 0.0
		if record.MediaKind == MediaKindVideo {
			if est, estErr := estimateVideoTaskCost(ctx, s.billingDeps(), record.APIKeyID, record.PublicModel, record.Resolution, result.DurationSec, record.DurationSec, CountInputImagesFromMap(record.RequestBody), videoTaskHasVideoReference(record.RequestBody)); estErr == nil {
				actual = est
			} else {
				s.logger.Warn("media_task_service: estimate video cost failed",
					zap.Int64("task_id", record.ID),
					zap.Error(estErr),
				)
			}
		} else if cost, costErr := s.calculateMediaCost(ctx, record.MediaKind, record.APIKeyID, record.PublicModel, record.Resolution, result.DurationSec, record.DurationSec, parseMediaImageCount(record.RequestBody), mediaAudioBilledCharsFromRecord(record), CountInputImagesFromMap(record.RequestBody), videoTaskHasVideoReference(record.RequestBody)); costErr == nil {
			actual = cost
		} else {
			s.logger.Warn("media_task_service: calculate cost failed",
				zap.Int64("task_id", record.ID),
				zap.Error(costErr),
			)
		}
		claimed, err := s.mediaTaskRepo.UpdateResult(ctx, record.ID, "succeeded", mediaURL, result.ThumbnailURL, result.DurationSec, actual)
		if err != nil {
			return fmt.Errorf("media_task_service: update result: %w", err)
		}
		if claimed {
			s.ReleaseInflightFor(record.LocalID)
			if record.MediaKind == MediaKindVideo {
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
					// 与上面的实际算价（estimateVideoTaskCost）及创建时预扣同口径。
					InputImageCount:   CountInputImagesFromMap(record.RequestBody),
					HasVideoReference: videoTaskHasVideoReference(record.RequestBody),
				})
			} else if record.MediaKind == MediaKindImage {
				// 异步出图：claimed 守卫保证同一任务只结算一次。
				imgInput := mediaImageBillingInputFromRecord(record, parseMediaImageCount(record.RequestBody))
				imgInput.Account = account
				settleMediaImageTaskSuccess(ctx, s.billingDeps(), imgInput)
			} else if record.MediaKind == MediaKindAudio {
				// 异步音频（若将来出现）：claimed 守卫保证同一任务只结算一次。
				audioInput := mediaAudioBillingInputFromRecord(record)
				audioInput.Account = account
				// 上游真实时长优先；为 0 时算价内部回退到请求时长（RequestedDurationSec）。
				audioInput.DurationSec = result.DurationSec
				settleMediaAudioTaskSuccess(ctx, s.billingDeps(), audioInput)
			} else {
				// 其他未接入结算的类型：仅按预扣差额找平。
				var reserved float64
				if record.ReservedCost != nil {
					reserved = *record.ReservedCost
				}
				settleMediaReservedQuota(s.apiKeyService, ctx, record.APIKeyID, reserved, actual)
			}
		}
	case "failed", "cancelled":
		return s.settleMediaTaskFailure(ctx, record, account, result.Status, result.ErrorMessage, result.DurationSec)
	default:
		// still processing
	}
	return nil
}

// settleMediaTaskFailure 把任务置为失败终态并退预扣/记失败账。
// UpdateStatusIfProcessing 的 claimed 守卫保证同一任务只结算一次——旧视频链路
// （video_task_service）曾因缺少该守卫出现重复退款，新链路一律走这里。
func (s *MediaTaskService) settleMediaTaskFailure(
	ctx context.Context,
	record *MediaTaskRecord,
	account *Account,
	status string,
	errMsg string,
	durationSec int,
) error {
	claimed, err := s.mediaTaskRepo.UpdateStatusIfProcessing(ctx, record.ID, status, errMsg)
	if err != nil {
		return fmt.Errorf("media_task_service: update status: %w", err)
	}
	if !claimed {
		return nil
	}
	s.ReleaseInflightFor(record.LocalID)
	if record.MediaKind == MediaKindVideo {
		settleVideoTaskFailure(ctx, s.billingDeps(), &videoTaskBillingInput{
			LocalID:              record.LocalID,
			UserID:               record.UserID,
			APIKeyID:             record.APIKeyID,
			AccountID:            record.AccountID,
			Account:              account,
			Model:                record.PublicModel,
			UpstreamModel:        record.UpstreamModel,
			Resolution:           record.Resolution,
			DurationSec:          durationSec,
			RequestedDurationSec: record.DurationSec,
			ReservedCost:         record.ReservedCost,
		})
	} else if record.MediaKind == MediaKindImage {
		imgInput := mediaImageBillingInputFromRecord(record, parseMediaImageCount(record.RequestBody))
		imgInput.Account = account
		settleMediaImageTaskFailure(ctx, s.billingDeps(), imgInput)
	} else if record.MediaKind == MediaKindAudio {
		audioInput := mediaAudioBillingInputFromRecord(record)
		audioInput.Account = account
		settleMediaAudioTaskFailure(ctx, s.billingDeps(), audioInput)
	} else {
		var reserved float64
		if record.ReservedCost != nil {
			reserved = *record.ReservedCost
		}
		releaseMediaReservedQuota(s.apiKeyService, ctx, record.APIKeyID, reserved)
	}
	return nil
}

// ListFiltered 媒体任务筛选查询（管理后台列表 / 用量页 URL tab）。
func (s *MediaTaskService) ListFiltered(ctx context.Context, filter MediaTaskListFilter, limit, offset int) ([]*MediaTaskRecord, int, error) {
	return s.mediaTaskRepo.ListFiltered(ctx, filter, limit, offset)
}

// maybeStoreMedia 在对象存储可用时把上游媒体 URL 下载并转存为稳定 URL。
// 返回 (稳定URL, true) 表示转存成功；否则返回 (原URL, false)。
func (s *MediaTaskService) maybeStoreMedia(ctx context.Context, record *MediaTaskRecord, rawURL string) (string, bool) {
	return s.maybeStoreMediaIndexed(ctx, record, rawURL, -1)
}

// maybeStoreMediaIndexed 与 maybeStoreMedia 相同，但可带序号 salt：
// idx >= 0 时会把序号计入存储 key，用于同一任务的多张产物落到不同 key。
func (s *MediaTaskService) maybeStoreMediaIndexed(ctx context.Context, record *MediaTaskRecord, rawURL string, idx int) (string, bool) {
	if s == nil || s.imageStorageSetting == nil {
		return rawURL, false
	}
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || !strings.HasPrefix(rawURL, "http") {
		return rawURL, false
	}
	// 已登记厂商规则的视频（Seedance/wan/happywan）必须原样保留模型厂商官方 URL，
	// 不能转存成平台自己的存储地址，否则用量记录弹框展示的就不是官方链接。
	if record != nil && record.MediaKind == MediaKindVideo {
		if model := VideoVendorModelForURL(record.PublicModel, record.UpstreamModel); VideoVendorForModel(model) != "" {
			return rawURL, false
		}
	}
	storage, ok := s.imageStorageSetting.Storage()
	if !ok || storage == nil {
		return rawURL, false
	}
	data, contentType, err := downloadMediaBytes(ctx, rawURL)
	if err != nil {
		s.logger.Warn("media_task_service: download for storage failed, keep original URL",
			zap.Int64("task_id", record.ID),
			zap.String("kind", string(record.MediaKind)),
			zap.Error(err),
		)
		return rawURL, false
	}
	var key string
	if idx >= 0 {
		key = mediaStorageKey(record, contentType, strconv.Itoa(idx))
	} else {
		key = mediaStorageKey(record, contentType)
	}
	storedURL, err := storage.Save(ctx, key, contentType, data)
	if err != nil {
		s.logger.Warn("media_task_service: storage save failed, keep original URL",
			zap.Int64("task_id", record.ID),
			zap.String("kind", string(record.MediaKind)),
			zap.Error(err),
		)
		return rawURL, false
	}
	return storedURL, true
}

// MediaStorageEnabled 报告对象存储是否已配置可用。
// /v1/images/edits 的上传图需要它才能转成稳定 URL；没有存储时只能内联 base64，
// 因此必须让调用方提前知道能不能走"存起来再引用"这条路。
func (s *MediaTaskService) MediaStorageEnabled() bool {
	if s == nil || s.imageStorageSetting == nil {
		return false
	}
	storage, ok := s.imageStorageSetting.Storage()
	return ok && storage != nil
}

// StoreMediaBytes 把任意字节写入对象存储并返回可访问 URL。
// 未配置存储或写入失败时返回 ("", false)，由调用方决定是否回退到内联 base64。
func (s *MediaTaskService) StoreMediaBytes(ctx context.Context, kind MediaKind, contentType string, data []byte) (string, bool) {
	if s == nil || s.imageStorageSetting == nil {
		return "", false
	}
	storage, ok := s.imageStorageSetting.Storage()
	if !ok || storage == nil || len(data) == 0 {
		return "", false
	}
	record := &MediaTaskRecord{LocalID: generateMediaLocalID(kind), MediaKind: kind}
	storedURL, err := storage.Save(ctx, mediaStorageKey(record, contentType), contentType, data)
	if err != nil {
		s.logger.Warn("media_task_service: store uploaded bytes failed",
			zap.String("kind", string(kind)),
			zap.Error(err),
		)
		return "", false
	}
	return storedURL, true
}

// mediaStorageKey 生成对象存储 key。salt 用于区分同一任务的多张产物：
// 不传 salt（空串）时 key 只由 localID 决定，重复轮询同 URL 不会重复覆盖；
// 传 salt（如多图序号）时同一任务的不同产物落在不同 key，避免后写覆盖先写。
func mediaStorageKey(record *MediaTaskRecord, contentType string, salt ...string) string {
	raw := record.LocalID
	if record.UpstreamTaskID != "" {
		raw = record.LocalID + "-" + record.UpstreamTaskID
	}
	if len(salt) > 0 && salt[0] != "" {
		raw = raw + "-" + salt[0]
	}
	h := sha1.Sum([]byte(raw))
	sum := hex.EncodeToString(h[:6])
	ext := mediaExtensionForContentType(contentType)
	return "media/" + string(record.MediaKind) + "/" + sum + ext
}

func mediaExtensionForContentType(contentType string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch {
	case strings.Contains(ct, "mp4"):
		return ".mp4"
	case strings.Contains(ct, "webm"):
		return ".webm"
	case strings.Contains(ct, "quicktime"), strings.Contains(ct, "mov"):
		return ".mov"
	case strings.Contains(ct, "mpeg"), strings.Contains(ct, "mp3"):
		return ".mp3"
	case strings.Contains(ct, "wav"):
		return ".wav"
	case strings.Contains(ct, "ogg"):
		return ".ogg"
	case strings.Contains(ct, "png"):
		return ".png"
	case strings.Contains(ct, "jpeg"):
		return ".jpg"
	case strings.Contains(ct, "webp"):
		return ".webp"
	case strings.Contains(ct, "gif"):
		return ".gif"
	default:
		// 根据 media kind 兜底
		return ".bin"
	}
}

// DownloadMediaBytes 下载媒体产物字节（供 b64_json 转码等场景复用）。
// 返回 (字节, content-type, error)。只接受 http/https，限制 200MB。
func DownloadMediaBytes(ctx context.Context, rawURL string) ([]byte, string, error) {
	return downloadMediaBytes(ctx, rawURL)
}

// DownloadMediaBytesLimit 与 DownloadMediaBytes 相同，但把体积上限收紧到
// maxBytes：先用 Content-Length 预判，再在读取时硬性截断并校验。
func DownloadMediaBytesLimit(ctx context.Context, rawURL string, maxBytes int64) ([]byte, string, error) {
	if maxBytes <= 0 {
		return nil, "", fmt.Errorf("download media: invalid size limit")
	}
	return downloadMediaBytes(ctx, rawURL, maxBytes)
}

func downloadMediaBytes(ctx context.Context, rawURL string, maxBytes ...int64) ([]byte, string, error) {
	limit := int64(200 << 20)
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = maxBytes[0]
	}
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		return nil, "", fmt.Errorf("unsupported url scheme")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "sub2api-media-store")
	// 部分签名 URL 需保留 Range；此处仅 GET 全量。
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, "", fmt.Errorf("download media: unexpected status %d", resp.StatusCode)
	}
	// 先按声明长度拦一次，能省掉一次注定要失败的大流量下载。
	if resp.ContentLength > limit {
		return nil, "", fmt.Errorf("download media: content length %d exceeds limit %d", resp.ContentLength, limit)
	}
	// 多读 1 字节：读满 limit 并不代表刚好等于 limit，只有多读一字节才能区分
	// "正好到上限" 与 "超过上限"，否则超限文件会被静默截断。
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, "", fmt.Errorf("download media: content exceeds limit %d", limit)
	}
	contentType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	return data, contentType, nil
}

// ListTasksByUserID 查询指定用户媒体任务列表（分页）。
func (s *MediaTaskService) ListTasksByUserID(ctx context.Context, userID int64, limit, offset int) ([]*MediaTaskRecord, int, error) {
	return s.mediaTaskRepo.ListByUserID(ctx, userID, limit, offset)
}

// GetTaskByLocalID 按 local_id 查询（管理后台用，不校验 user_id）。
func (s *MediaTaskService) GetTaskByLocalID(ctx context.Context, localID string) (*MediaTaskRecord, error) {
	record, err := s.mediaTaskRepo.GetByLocalID(ctx, localID)
	if err != nil {
		return nil, fmt.Errorf("media_task_service: get task by local_id: %w", err)
	}
	return record, nil
}

// GetTaskByID 按主键 ID 查询（管理后台用）。
func (s *MediaTaskService) GetTaskByID(ctx context.Context, id int64) (*MediaTaskRecord, error) {
	record, err := s.mediaTaskRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("media_task_service: get task by id: %w", err)
	}
	return record, nil
}

// GetTaskDetailByLocalID 按 local_id 查任务并折叠成「查看」弹窗展示数据（见 media_task_detail.go）。
// 返回 (detail, notFound, err)：
//   - notFound=true：任务不存在（已清理 / 整单失败没落任务记录）；
//   - userID > 0 时强制归属校验：任务不属于该用户一律按 notFound 处理（不泄露他人任务内容）；
//     userID <= 0 为管理端口径，不做归属限制。
func (s *MediaTaskService) GetTaskDetailByLocalID(ctx context.Context, localID string, userID int64) (detail *MediaTaskDetail, notFound bool, err error) {
	if s == nil || s.mediaTaskRepo == nil {
		return nil, true, nil
	}
	rec, getErr := s.mediaTaskRepo.GetByLocalID(ctx, localID)
	if getErr != nil {
		if isMediaTaskNotFoundErr(getErr) {
			return nil, true, nil
		}
		return nil, false, getErr
	}
	if userID > 0 && rec.UserID != userID {
		return nil, true, nil
	}
	return MediaTaskDetailFromRecord(rec, nil), false, nil
}

// CancelTask 管理员手动取消任务：仅更新本地状态。
func (s *MediaTaskService) CancelTask(ctx context.Context, id int64) error {
	record, err := s.mediaTaskRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("media_task_service: get task before cancel: %w", err)
	}
	// 尽力同步上游取消：若 adapter 支持 Cancel 则调用，忽略不支持/失败的厂商。
	if record.UpstreamTaskID != "" {
		account, accErr := s.accountService.GetByID(ctx, record.AccountID)
		if accErr == nil && account != nil {
			if adapter, rErr := s.adapter.Resolve(record.MediaKind, account.Platform, record.UpstreamModel); rErr == nil {
				if canceller, ok := adapter.(interface {
					Cancel(ctx context.Context, account *Account, upstreamTaskID string) error
				}); ok {
					if cErr := canceller.Cancel(ctx, account, record.UpstreamTaskID); cErr != nil {
						s.logger.Warn("media_task_service: upstream cancel failed (ignored)",
							zap.Int64("task_id", record.ID),
							zap.Int64("account_id", record.AccountID),
							zap.Error(cErr),
						)
					}
				}
			}
		}
	}
	claimed, err := s.mediaTaskRepo.UpdateStatusIfProcessing(ctx, id, "cancelled", "cancelled by admin")
	if err != nil {
		return fmt.Errorf("media_task_service: cancel task: %w", err)
	}
	if !claimed {
		return nil
	}
	s.ReleaseInflightFor(record.LocalID)
	if record.MediaKind == MediaKindVideo {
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
	// 图片/音频取消：与视频同口径走失败结算（退预扣 + 写 0 费用 usage_logs）。
	// 此前只退预扣不写日志，被管理员取消的调用在用量明细里完全消失，对账看不见。
	switch record.MediaKind {
	case MediaKindImage:
		settleMediaImageTaskFailure(ctx, s.billingDeps(), mediaImageBillingInputFromRecord(record, 0))
	case MediaKindAudio:
		settleMediaAudioTaskFailure(ctx, s.billingDeps(), mediaAudioBillingInputFromRecord(record))
	default:
		var reserved float64
		if record.ReservedCost != nil {
			reserved = *record.ReservedCost
		}
		releaseMediaReservedQuota(s.apiKeyService, ctx, record.APIKeyID, reserved)
	}
	return nil
}

// settledImageCount 决定图片按多少张计费：上游实际返回张数优先于请求值。
// 上游可能因安全策略少出图，一律按请求值收会多收。
func settledImageCount(req *MediaCreateRequest, result *MediaCreateResult) int {
	if result != nil {
		if n := len(result.InlineURLs); n > 0 {
			return n
		}
	}
	return req.ImageCount
}

// calculateMediaCost 按媒体类型计算费用。视频/图片/音频分别走对应计费器。
// imageCount 只对图片生效：上游按张出图也按张收费，计费张数必须与实际出图数一致。
// inputImageCount 只对视频生效：拆分列启用后按输入参考图片张数 × 输入价计费。
// hasVideoReference 只对视频生效：带参考视频时按输入秒 × 输入价拆分计费。
func (s *MediaTaskService) calculateMediaCost(ctx context.Context, kind MediaKind, apiKeyID int64, model, resolution string, actualSec, requestedSec, imageCount, billedChars, inputImageCount int, hasVideoReference bool) (float64, error) {
	if s == nil || s.billingService == nil || s.apiKeyService == nil {
		return 0, fmt.Errorf("media_task_service: billing dependencies are not wired")
	}
	apiKey, err := s.apiKeyService.GetByID(ctx, apiKeyID)
	if err != nil || apiKey == nil {
		return 0, fmt.Errorf("media_task_service: load api key %d: %w", apiKeyID, err)
	}
	if apiKey.GroupID == nil || apiKey.Group == nil {
		return 0, fmt.Errorf("media_task_service: api key %d has no group", apiKeyID)
	}

	switch kind {
	case MediaKindVideo:
		cost, _ := videoTaskCostBreakdown(ctx, s.billingDeps(), apiKey, model, resolution, actualSec, requestedSec, inputImageCount, hasVideoReference)
		return cost.ActualCost, nil
	case MediaKindImage:
		// 与图片结算（media_image_billing.go）共用同一算价实现：预扣与实际必须同口径。
		cost, _ := calculateImageTaskCostBreakdown(ctx, s.billingService, s.openAIGatewayService, apiKey, model, resolution, imageCount)
		if cost == nil {
			return 0, fmt.Errorf("media_task_service: image cost calculation failed")
		}
		return cost.ActualCost, nil
	case MediaKindAudio:
		// 与音频结算（media_audio_billing.go）共用同一算价实现：预扣与实际必须同口径。
		cost, _ := calculateAudioTaskCostBreakdown(ctx, s.billingService, s.openAIGatewayService, apiKey, model, actualSec, requestedSec, billedChars)
		if cost == nil {
			return 0, fmt.Errorf("media_task_service: audio cost calculation failed")
		}
		return cost.ActualCost, nil
	default:
		return 0, fmt.Errorf("media_task_service: unsupported media kind %q", kind)
	}
}

// parseMediaCreateRequest 从请求 body 解析统一参数。
func parseMediaCreateRequest(kind MediaKind, model string, body map[string]any) (*MediaCreateRequest, error) {
	req := &MediaCreateRequest{
		PublicModel:     model,
		InputImageCount: CountInputImagesFromMap(body),
	}

	if v, ok := body["prompt"].(string); ok {
		req.Prompt = v
	} else if input, ok := body["input"].(map[string]any); ok {
		// 阿里 DashScope 原生异步协议把 prompt 放在 input.prompt。
		// 顶层无 prompt 时回落到这里，避免"Field required: input.prompt"被我们漏掉。
		if p, ok := input["prompt"].(string); ok {
			req.Prompt = p
		}
	} else if kind == MediaKindAudio {
		// OpenAI /v1/audio/speech 用字符串 input 传待合成文本；
		// 只影响音频，避免改变图片/视频既有协议的取值口径。
		if v, ok := body["input"].(string); ok {
			req.Prompt = v
		}
		// DeepSeek 官方 TTS 的原生字段名是 text（无 input/model），一并接受，
		// 否则按官方文档写的请求会在必填校验处被我们拦成 400。
		if strings.TrimSpace(req.Prompt) == "" {
			if v, ok := body["text"].(string); ok {
				req.Prompt = v
			}
		}
	}
	// 音频还接受千问原生的 input.text / input.text_prompt（非实时 TTS 与
	// qwen-audio-3.1-tts-next 的字段名）。input 为对象时上面的 else-if
	// 会吃掉分支，这里单独兜底，否则按千问文档写的请求会被误判成空 prompt。
	if kind == MediaKindAudio && strings.TrimSpace(req.Prompt) == "" {
		if input, ok := body["input"].(map[string]any); ok {
			for _, key := range []string{"text", "text_prompt"} {
				if v, ok := input[key].(string); ok && strings.TrimSpace(v) != "" {
					req.Prompt = v
					break
				}
			}
		}
		if strings.TrimSpace(req.Prompt) == "" {
			if v, ok := body["text"].(string); ok {
				req.Prompt = v
			}
		}
	}
	if v, ok := body["negative_prompt"].(string); ok {
		req.NegativePrompt = v
	}
	// resolution 与 OpenAI 风格的 size 等价：客户端照搬 /v1/images/generations 的写法
	// 传 size 时不能静默丢弃，否则上游按默认比例出图、计费也落到默认档。
	req.Resolution = normalizeMediaResolution(firstMediaStringValue(body, "resolution", "size"))
	if v, ok := body["ratio"].(string); ok {
		req.Ratio = v
	}
	req.DurationSec = parseVideoDurationSecondsParam(body)
	// n：图片按张计费。上游按 n 张出图也按 n 张收费，漏掉会系统性少收。
	req.ImageCount = parseMediaImageCount(body)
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
	if v, ok := body["seed"]; ok {
		switch seed := v.(type) {
		case float64:
			s := int64(seed)
			req.Seed = &s
		case int64:
			req.Seed = &seed
		}
	}
	if len(body) > 0 {
		req.Extra = make(map[string]any, len(body))
		for k, v := range body {
			req.Extra[k] = v
		}
	}
	// 音频原生协议常把参数放在 input 对象里（千问 input.voice / format /
	// instruction / references 等）。统一平铺进 Extra 供 adapter 读取，
	// 顶层同名字段优先，避免原生请求只带 input 时参数被整包丢弃。
	if kind == MediaKindAudio {
		if input, ok := body["input"].(map[string]any); ok {
			for k, v := range input {
				switch k {
				case "prompt", "text", "text_prompt":
					// 文本已解析到 req.Prompt，不作为上游参数重复下发。
					continue
				}
				if _, exists := req.Extra[k]; !exists {
					req.Extra[k] = v
				}
			}
		}
	}
	// 图生视频契约：存在参考图（image/image_urls/media 素材中的图片项）时按图生视频
	// 路由并忽略 ratio —— 各上游对 i2v 的 ratio 支持不一致，插件侧约定不下发。
	// Extra 里也一并删除，MiniMax 官方协议的 ratio 取自 Extra。
	if len(req.ImageRefURLs) > 0 || mediaHasImageReference(req.Media) {
		req.Ratio = ""
		delete(req.Extra, "ratio")
	}
	return req, nil
}

// validateMediaPromptRequired 校验 prompt 必填。图片 / 视频生成 prompt 恒为必填；
// 音频默认是 TTS 文本必填，但带参考音频（声音克隆 / 语音转换）时可省略。
// 返回 *MediaInvalidRequestError 以便 handler 映射为 400 invalid_request_error。
func validateMediaPromptRequired(kind MediaKind, req *MediaCreateRequest) error {
	switch kind {
	case MediaKindImage, MediaKindVideo:
		if strings.TrimSpace(req.Prompt) == "" {
			return &MediaInvalidRequestError{Reason: "prompt is required for " + string(kind) + " generation"}
		}
	case MediaKindAudio:
		hasRef := len(req.Media) > 0 || len(req.AudioRefURLs) > 0
		if strings.TrimSpace(req.Prompt) == "" && !hasRef {
			return &MediaInvalidRequestError{Reason: "prompt is required for audio generation"}
		}
	}
	return nil
}

// NormalizeMediaResolution 是 normalizeMediaResolution 的导出形态：供 handler 层在
// 视频创建端在途预留估算时与计费侧保持同一分辨率归一化口径（空 / "auto" 视为未指定）。
func NormalizeMediaResolution(resolution string) string {
	return normalizeMediaResolution(resolution)
}

// ParseVideoDurationSecondsParam 是 parseVideoDurationSecondsParam 的导出形态：供 handler 层
// 在视频创建端在途预留估算时与计费侧保持同一「请求时长」解析口径。
func ParseVideoDurationSecondsParam(body map[string]any) int {
	return parseVideoDurationSecondsParam(body)
}

// firstMediaStringValue 返回第一个非空字符串字段值。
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

// normalizeMediaResolution 归一化图片尺寸参数。
// OpenAI 的 size 允许 "auto"（由模型自选），媒体链路没有等价语义，
// 直接透传会被当成 aspect_ratio 下发给上游导致报错，这里统一视为未指定。
func normalizeMediaResolution(resolution string) string {
	trimmed := strings.TrimSpace(resolution)
	if trimmed == "" || strings.EqualFold(trimmed, "auto") {
		return ""
	}
	return trimmed
}

// parseMediaImageCount 解析单次生成的图片张数 n。
// 图片按张计费，n 缺失或非法时按 1 张（与上游默认一致），不做静默放大。
func parseMediaImageCount(body map[string]any) int {
	if body == nil {
		return 1
	}
	var n int
	switch v := body["n"].(type) {
	case float64:
		n = int(v)
	case int:
		n = v
	case int64:
		n = int(v)
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			return 1
		}
		n = int(parsed)
	default:
		return 1
	}
	return clampImageCount(n)
}

// ErrNoAvailableMediaAccount 标记"选号失败"：调用方所在分组没有任何账号挂载该模型。
//
// 与"上游故障"区分开，handler 才能返回 503 容量提示（提示运营挂账号/换分组）
// 而不是笼统的 502 上游错误。判定必须走 errors.Is：不要依赖错误文案，否则
// 调整消息时会静默失效（历史上 handler 用 strings.Contains 兜底）。
var ErrNoAvailableMediaAccount = errors.New("media_task_service: no available account")

// MediaInvalidRequestError 表示请求参数不满足媒体生成契约（如 resolution 档位
// 非法）。handler 应将其映射为 400 invalid_request_error，而非上游故障。
type MediaInvalidRequestError struct {
	Reason string
}

func (e *MediaInvalidRequestError) Error() string { return e.Reason }

// videoModelResolutionAllowlist 按模型前缀列出 resolution 白名单。
// MiniMax-H3 系列（含 UCloud ModelVerse 转售）仅支持 480P / 768P / 2K 三档；
// 未列出的模型不校验，档位透传上游。
var videoModelResolutionAllowlist = []struct {
	prefix  string
	allowed []string
}{
	// H3 Max 与 fal.ai 联合出品，最高只到 768P；必须排在 minimax-h3 之前，
	// 否则会被前缀规则放过 2K（上游会拒绝）。
	{prefix: "minimax-h3-max", allowed: []string{"480p", "768p"}},
	{prefix: "minimax-h3", allowed: []string{"480p", "768p", "2k"}},
}

// validateVideoResolution 按模型校验视频 resolution 档位。大小写不敏感，兼容
// 480/480p/sd、768/768p、2k/1440p 等常见写法（复用计费侧归一化）。resolution
// 为空表示使用上游默认档位，不校验。
func validateVideoResolution(model, resolution string) error {
	trimmed := strings.TrimSpace(resolution)
	if trimmed == "" {
		return nil
	}
	m := strings.ToLower(strings.TrimSpace(model))
	for _, rule := range videoModelResolutionAllowlist {
		if !strings.HasPrefix(m, rule.prefix) {
			continue
		}
		normalized, _ := LookupVideoBillingResolutionAny(trimmed)
		for _, allowed := range rule.allowed {
			if normalized == allowed {
				return nil
			}
		}
		return &MediaInvalidRequestError{
			Reason: fmt.Sprintf("resolution %q is not supported by model %s: allowed values are 480P, 768P, 2K", trimmed, model),
		}
	}
	return nil
}

// mediaHasImageReference 判断官方 media 素材列表里是否包含图片类素材
// （首帧 / 尾帧 / 参考图），用于识别图生视频请求。
func mediaHasImageReference(media []VideoMediaInput) bool {
	for _, m := range media {
		switch m.Type {
		case "first_frame", "last_frame", "reference_image":
			return true
		}
	}
	return false
}

// generateMediaLocalID 生成唯一本地任务 ID，按媒体类型区分前缀。
func generateMediaLocalID(kind MediaKind) string {
	prefix := "med"
	switch kind {
	case MediaKindImage:
		prefix = "img"
	case MediaKindVideo:
		prefix = "vid"
	case MediaKindAudio:
		prefix = "aud"
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// deriveAudioSpeechBillingLocalID 派生同步音频合成的计费幂等键。
//
// 同步 /v1/audio/speech 不写 media_tasks，仅靠一次性 localID 作 usage_logs 的
// 去重键（ON CONFLICT (request_id, api_key_id)）。原先每次调用 generateMediaLocalID
// 生成随机 localID，客户端网络超时重试会生成新键 → 同一次请求被扣两次（真实资损）。
//
// 改为按 (用户 + 端点 + 请求体) 派生稳定指纹：相同请求重试得到相同 localID → 命中
// 既有 usage_log 行完成去重，单次合成只计一次费。派生失败极少见，退化为随机键
// （仅失去重试幂等保护，不中断调用）。与 /v1/media 的派生兜底键同口径（含用户维度，
// 跨用户不串键）。
func deriveAudioSpeechBillingLocalID(userID int64, requestBody map[string]any) string {
	actorScope := "user:" + strconv.FormatInt(userID, 10)
	fp, err := BuildIdempotencyFingerprint("POST", "/v1/audio/speech", actorScope, requestBody)
	if err != nil || fp == "" {
		return generateMediaLocalID(MediaKindAudio)
	}
	return "aud_" + fp
}

// AudioSpeechResult 是同步 /v1/audio/speech 的产物。
// Bytes 与 URL 二选一：前者是上游直返的音频字节（含真实 MIME），后者是让
// handler 302 的临时链接；两者皆空表示上游转成了异步任务，由 handler 走任务流程。
type AudioSpeechResult struct {
	Bytes       []byte
	URL         string
	ContentType string
}

// ResolveAudioSpeechBytes 同步处理 OpenAI 兼容 /v1/audio/speech。
// 它选号 + 调 adapter，若上游返回原始音频字节则直接返回字节；
// 若返回 URL 则返回 URL 让 handler 302。不写 media_tasks（同步端点）。
func (s *MediaTaskService) ResolveAudioSpeechBytes(c *gin.Context, ctx context.Context, groupID *int64, userID, apiKeyID int64, publicModel string, requestBody map[string]any) (*AudioSpeechResult, error) {
	req, err := parseMediaCreateRequest(MediaKindAudio, publicModel, requestBody)
	if err != nil {
		return nil, fmt.Errorf("media_task_service: parse request: %w", err)
	}
	// 网关音色 ID 携带签发它的上游账号：必须固定打回同一账号，否则复刻音色
	// 在其它账号上不存在（多账号轮转时会随机失败）。
	pinnedAccount, pinErr := s.resolveMiniMaxVoicePin(ctx, userID, publicModel, req)
	if pinErr != nil {
		return nil, pinErr
	}
	excluded := make(map[int64]struct{})
	const maxAttempts = 100
	// 与 CreateTask 同口径：上游 create 不跟随客户端断连（见该常量注释）。
	upstreamBase := context.WithoutCancel(ctx)

	for attempt := 0; attempt < maxAttempts; attempt++ {
		var account *Account
		if pinnedAccount != nil {
			account = pinnedAccount
		} else {
			selected, selectErr := s.gatewayService.SelectAccountForModelWithExclusions(ctx, groupID, "", publicModel, excluded)
			if selectErr != nil || selected == nil {
				if selectErr == nil {
					selectErr = fmt.Errorf("media_task_service: no available account for model %s", publicModel)
				}
				return nil, fmt.Errorf("media_task_service: select account: %w", selectErr)
			}
			account = selected
		}
		upstreamModel := publicModel
		if mapped := account.GetMappedModel(publicModel); mapped != "" {
			upstreamModel = mapped
		}
		req.PublicModel = publicModel
		req.UpstreamModel = upstreamModel
		adapter, resolveErr := s.adapter.Resolve(MediaKindAudio, account.Platform, upstreamModel)
		if resolveErr != nil {
			return nil, fmt.Errorf("media_task_service: resolve adapter: %w", resolveErr)
		}
		createCtx, cancelCreate := context.WithTimeout(upstreamBase, mediaUpstreamCreateTimeout)
		createResult, createErr := adapter.Create(createCtx, account, *req)
		cancelCreate()
		if createErr != nil {
			s.recordMediaTransportFailure(c, ctx, account, createErr)
			if pinnedAccount != nil {
				// 固定账号失败时不能换号：换了音色就不存在了。
				return nil, fmt.Errorf("media_task_service: upstream create: %w", createErr)
			}
			excluded[account.ID] = struct{}{}
			continue
		}
		if createResult.Status == "failed" && createResult.Mode == MediaCompletionFailed {
			failureBody := createResult.UpstreamRaw
			decision := classifyMediaUpstreamFailure(createResult.UpstreamStatusCode, failureBody)
			s.recordMediaUpstreamFailure(c, ctx, account, createResult.UpstreamStatusCode, failureBody, publicModel)
			if decision.ShouldFailover && pinnedAccount == nil {
				excluded[account.ID] = struct{}{}
				continue
			}
			return nil, fmt.Errorf("media_task_service: upstream failed with status %d: %s", createResult.UpstreamStatusCode, createResult.ErrorMessage)
		}
		// 同步音频此前完全不计费（不写 media_tasks，也就没有预扣/结算）。
		// 这里在返回前补一次结算：写 usage_logs + 扣余额/订阅，与异步音频任务同口径。
		// 无 media_tasks 记录，用一次性 localID 作幂等键（本函数内只在成功后结算一次）。
		hasAudioOutput := len(createResult.InlineBytes) > 0 || createResult.InlineURL != ""
		if hasAudioOutput {
			// 音频已生成，结算必须跑完（客户端断开就漏计费 = 白送）。
			// 同样在此刻才起算超时，避免上游 create 耗时把结算窗口耗光。
			persistCtx, cancelPersist := context.WithTimeout(upstreamBase, mediaPersistTimeout)
			defer cancelPersist()
			audioInput := &mediaAudioBillingInput{
				LocalID:       deriveAudioSpeechBillingLocalID(userID, requestBody),
				UserID:        userID,
				APIKeyID:      apiKeyID,
				AccountID:     account.ID,
				Account:       account,
				Model:         publicModel,
				UpstreamModel: upstreamModel,
				// MediaCreateResult 不回传时长，只能取请求时长；
				// 缺失时由音频算价内部兜底（与异步音频任务同默认时长口径）。
				DurationSec:          req.DurationSec,
				RequestedDurationSec: req.DurationSec,
				// 按字符计费的厂商（DeepSeek TTS）由 adapter 回传计费字符数，
				// >0 时算价改用「每百万字符」价，与官方计价单位一致。
				BilledChars: createResult.BilledChars,
			}
			settleMediaAudioTaskSuccess(persistCtx, s.billingDeps(), audioInput)
		}

		// 同步字节直接返回；有 URL 返回 URL。
		if len(createResult.InlineBytes) > 0 {
			return &AudioSpeechResult{
				Bytes:       createResult.InlineBytes,
				ContentType: mediaAudioContentTypeOrDefault(createResult.InlineContentType),
			}, nil
		}
		if createResult.InlineURL != "" {
			return &AudioSpeechResult{URL: createResult.InlineURL}, nil
		}
		// 既无字节也无 URL：视为异步任务，返回空让 handler 走任务 JSON。
		return nil, nil
	}
	return nil, fmt.Errorf("media_task_service: upstream audio speech exhausted")
}

// mediaAudioContentTypeOrDefault 归一化音频 MIME：adapter 未声明时沿用历史
// 口径 audio/mpeg，避免改变既有厂商（MiniMax 等）的响应头。
func mediaAudioContentTypeOrDefault(contentType string) string {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if ct == "" {
		return "audio/mpeg"
	}
	if !strings.HasPrefix(ct, "audio/") {
		return "audio/mpeg"
	}
	return ct
}
