package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// mediaVideoWorstCaseEstimator 用 MediaTaskService 的视频计费依赖估算创建端
// 「最坏情况费用」（USD，供余额在途预留使用）。
//
// 复用 MediaTaskService.EstimateVideoWorstCaseCost（与结算同一套 videoTaskCostBreakdown
// 与渠道/分组定价卡口径），handler 只需注入本适配器即可，不直接依赖 service 内部
// deps 结构。未注入 / 估算失败 / 金额非法时返回 0（调用方 fail-open）。
type mediaVideoWorstCaseEstimator struct {
	svc *service.MediaTaskService
}

// NewMediaVideoWorstCaseEstimator 创建估算适配器；svc 为 nil 时返回 nil（调用方按 fail-open 处理）。
func NewMediaVideoWorstCaseEstimator(svc *service.MediaTaskService) videoWorstCaseEstimator {
	if svc == nil {
		return nil
	}
	return &mediaVideoWorstCaseEstimator{svc: svc}
}

// EstimateVideoWorstCaseCost 实现 videoWorstCaseEstimator。
func (e *mediaVideoWorstCaseEstimator) EstimateVideoWorstCaseCost(
	ctx context.Context,
	apiKeyID int64,
	model, resolution string,
	requestedSec int,
	inputImageCount int,
	hasVideoReference bool,
) float64 {
	if e == nil || e.svc == nil {
		return 0
	}
	return e.svc.EstimateVideoWorstCaseCost(ctx, apiKeyID, model, resolution, requestedSec, inputImageCount, hasVideoReference)
}
