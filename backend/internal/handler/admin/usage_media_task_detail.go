package admin

// usage_media_task_detail.go — 管理后台用量记录「查看」弹窗（提示词与生成物）。
//
// 端点：GET /api/v1/admin/usage/media-task-detail?request_id=video-task:<local_id>
// 数据来源与用户端 GET /api/v1/usage/media-task-detail 完全一致（同 service 折叠函数），
// 区别：管理端不做归属限制（任意用户的任务都能看），且额外带出上游模型/渠道等排障字段。

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// adminMediaTaskDetail 管理端弹窗数据：用户端基础结构 + 排障字段（上游模型 / 渠道 / 任务 ID）。
type adminMediaTaskDetail struct {
	*service.MediaTaskDetail
	UserID         int64  `json:"user_id,omitempty"`
	AccountID      int64  `json:"account_id,omitempty"`
	UpstreamModel  string `json:"upstream_model,omitempty"`
	UpstreamTaskID string `json:"upstream_task_id,omitempty"`
	// ErrorMessage 失败任务的原因（管理端排障用）：经 MediaTaskClientErrorMessage
	// 与终端用户同口径脱敏，绝不回传上游原文；仅失败/取消时有值。
	ErrorMessage string `json:"error_message,omitempty"`
}

// SetMediaTaskService 注入媒体任务服务（用量记录「查看」弹窗）。
// setter 注入，避免改动 NewUsageHandler 既有签名波及大量单测。
func (h *UsageHandler) SetMediaTaskService(svc *service.MediaTaskService) {
	h.mediaTaskService = svc
}

// SetVideoTaskService 注入旧视频任务服务（video_tasks 兜底）。
func (h *UsageHandler) SetVideoTaskService(svc *service.VideoTaskService) {
	h.videoTaskService = svc
}

// GetMediaTaskDetail GET /api/v1/admin/usage/media-task-detail?request_id=...
func (h *UsageHandler) GetMediaTaskDetail(c *gin.Context) {
	requestID := strings.TrimSpace(c.Query("request_id"))
	if requestID == "" {
		response.BadRequest(c, "request_id is required")
		return
	}
	localID, isMedia := service.MediaTaskLocalIDFromRequestID(requestID)
	if !isMedia {
		response.NotFound(c, "Media task detail not found")
		return
	}
	ctx := c.Request.Context()
	if h.mediaTaskService != nil {
		detail, notFound, err := h.mediaTaskService.GetTaskDetailByLocalID(ctx, localID, 0)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if !notFound && detail != nil {
			out := adminMediaTaskDetail{MediaTaskDetail: detail}
			if rec, recErr := h.mediaTaskService.GetTaskByLocalID(ctx, localID); recErr == nil && rec != nil {
				out.UserID = rec.UserID
				out.AccountID = rec.AccountID
				out.UpstreamModel = rec.UpstreamModel
				out.UpstreamTaskID = rec.UpstreamTaskID
				if msg := strings.TrimSpace(rec.ErrorMessage); msg != "" {
					out.ErrorMessage = service.MediaTaskClientErrorMessage(msg)
				}
				// 任务快照（request_body）按原始 JSON 键顺序重排参数，前端展示顺序稳定。
				if len(rec.RequestBody) > 0 {
					detail.Params = service.FormatMediaTaskParams(rec.RequestBody, nil)
				}
			}
			response.Success(c, out)
			return
		}
	}
	if h.videoTaskService != nil {
		detail, notFound, err := h.videoTaskService.GetTaskDetailByLocalID(ctx, localID, 0)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if !notFound && detail != nil {
			out := adminMediaTaskDetail{MediaTaskDetail: detail}
			if rec, recErr := h.videoTaskService.GetTaskByLocalID(ctx, localID); recErr == nil && rec != nil {
				out.UserID = rec.UserID
				out.AccountID = rec.AccountID
				out.UpstreamModel = rec.UpstreamModel
				out.UpstreamTaskID = rec.UpstreamTaskID
				if msg := strings.TrimSpace(rec.ErrorMessage); msg != "" {
					out.ErrorMessage = service.MediaTaskClientErrorMessage(msg)
				}
			}
			response.Success(c, out)
			return
		}
	}
	response.NotFound(c, "Media task detail not found")
}
