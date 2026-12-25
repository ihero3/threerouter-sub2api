package admin

// media_task_admin_handler.go — 管理后台媒体任务 handler（图片 / 视频 / 音频）。
// 端点：
//   GET  /admin/media-tasks          列表（分页 + 筛选）
//   GET  /admin/media-tasks/:id      详情
//   POST /admin/media-tasks/:id/cancel  取消任务
// 低耦合：仅依赖 service.MediaTaskService。

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// MediaTaskAdminHandler 管理后台媒体任务 handler。
type MediaTaskAdminHandler struct {
	mediaTaskService *service.MediaTaskService
}

// NewMediaTaskAdminHandler 创建 handler 实例。
func NewMediaTaskAdminHandler(mediaTaskService *service.MediaTaskService) *MediaTaskAdminHandler {
	return &MediaTaskAdminHandler{mediaTaskService: mediaTaskService}
}

// mediaTaskAdminResponse 管理后台响应 DTO。
type mediaTaskAdminResponse struct {
	ID             int64    `json:"id"`
	LocalID        string   `json:"local_id"`
	MediaKind      string   `json:"media_kind"`
	UserID         int64    `json:"user_id"`
	APIKeyID       int64    `json:"api_key_id"`
	PublicModel    string   `json:"public_model"`
	UpstreamModel  string   `json:"upstream_model"`
	AccountID      int64    `json:"account_id"`
	UpstreamTaskID string   `json:"upstream_task_id"`
	Status         string   `json:"status"`
	Resolution     string   `json:"resolution"`
	DurationSec    int      `json:"duration_sec"`
	MediaURL       string   `json:"media_url"`
	MediaURLs      []string `json:"media_urls,omitempty"`
	ThumbnailURL   string   `json:"thumbnail_url"`
	ErrorMessage   string   `json:"error_message"`
	CostUSD        float64  `json:"cost_usd"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
	FinishedAt     string   `json:"finished_at"`
}

func toMediaTaskAdminResponse(t *service.MediaTaskRecord) *mediaTaskAdminResponse {
	if t == nil {
		return nil
	}
	finishedAt := ""
	if t.FinishedAt != nil {
		finishedAt = t.FinishedAt.UTC().Format(time.RFC3339)
	}
	return &mediaTaskAdminResponse{
		ID:             t.ID,
		LocalID:        t.LocalID,
		MediaKind:      string(t.MediaKind),
		UserID:         t.UserID,
		APIKeyID:       t.APIKeyID,
		PublicModel:    t.PublicModel,
		UpstreamModel:  t.UpstreamModel,
		AccountID:      t.AccountID,
		UpstreamTaskID: t.UpstreamTaskID,
		Status:         t.Status,
		Resolution:     t.Resolution,
		DurationSec:    t.DurationSec,
		MediaURL:       t.MediaURL,
		MediaURLs:      t.MediaURLs,
		ThumbnailURL:   t.ThumbnailURL,
		ErrorMessage:   t.ErrorMessage,
		CostUSD:        t.CostUSD,
		CreatedAt:      t.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:      t.UpdatedAt.UTC().Format(time.RFC3339),
		FinishedAt:     finishedAt,
	}
}

// List GET /admin/media-tasks?page=1&page_size=20&status=processing&user_id=123
//
// 支持的筛选参数：status、media_kind（可逗号分隔多值，如 image,video）、user_id、
// api_key_id、account_id、model（public_model 精确匹配）、start_date / end_date（YYYY-MM-DD，
// 按 timezone 参数解析为半开区间 [start, end+1d)）、only_with_url=1（仅返回 media_url 非空的记录）。
func (h *MediaTaskAdminHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	filter := service.MediaTaskListFilter{
		Status:    strings.TrimSpace(c.Query("status")),
		UserID:    parseInt64Query(c, "user_id"),
		APIKeyID:  parseInt64Query(c, "api_key_id"),
		AccountID: parseInt64Query(c, "account_id"),
		Model:     strings.TrimSpace(c.Query("model")),
	}
	if rawKind := strings.TrimSpace(c.Query("media_kind")); rawKind != "" {
		kinds := parseCSVParam(rawKind)
		if len(kinds) == 1 {
			filter.MediaKind = kinds[0]
		} else if len(kinds) > 1 {
			filter.MediaKinds = kinds
		}
	}
	if rawOnly := strings.TrimSpace(c.Query("only_with_url")); rawOnly != "" {
		v, err := strconv.ParseBool(rawOnly)
		if err != nil {
			response.BadRequest(c, "Invalid only_with_url value, use true or false")
			return
		}
		filter.OnlyWithURL = v
	}
	if err := parseMediaTaskDateRange(c, &filter); err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	items, total, err := h.mediaTaskService.ListFiltered(
		c.Request.Context(), filter, pageSize, (page-1)*pageSize,
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	out := make([]*mediaTaskAdminResponse, 0, len(items))
	for _, t := range items {
		out = append(out, toMediaTaskAdminResponse(t))
	}

	totalInt64 := int64(total)
	pages := total / pageSize
	if total%pageSize > 0 {
		pages++
	}

	response.Success(c, response.PaginatedData{
		Items:    out,
		Total:    totalInt64,
		Page:     page,
		PageSize: pageSize,
		Pages:    pages,
	})
}

// parseInt64Query 解析可选 int64 查询参数，缺失或非法时返回 0（零值不参与过滤）。
func parseInt64Query(c *gin.Context, key string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(c.Query(key)), 10, 64)
	return v
}

// parseCSVParam 解析逗号分隔的多值参数（去空、去重保持顺序）。
func parseCSVParam(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// parseMediaTaskDateRange 解析 start_date / end_date（YYYY-MM-DD），
// 转为用户时区下的半开区间 [start, end+1d)。
func parseMediaTaskDateRange(c *gin.Context, filter *service.MediaTaskListFilter) error {
	userTZ := c.Query("timezone")
	if startDateStr := strings.TrimSpace(c.Query("start_date")); startDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", startDateStr, userTZ)
		if err != nil {
			return fmt.Errorf("Invalid start_date format, use YYYY-MM-DD")
		}
		filter.StartTime = &t
	}
	if endDateStr := strings.TrimSpace(c.Query("end_date")); endDateStr != "" {
		t, err := timezone.ParseInUserLocation("2006-01-02", endDateStr, userTZ)
		if err != nil {
			return fmt.Errorf("Invalid end_date format, use YYYY-MM-DD")
		}
		// 半开区间 [start, end)，end 取次日零点（DST 安全）。
		t = t.AddDate(0, 0, 1)
		filter.EndTime = &t
	}
	return nil
}

// Get GET /admin/media-tasks/:id
func (h *MediaTaskAdminHandler) Get(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		record, err := h.mediaTaskService.GetTaskByLocalID(c.Request.Context(), idStr)
		if err != nil {
			response.ErrorFrom(c, infraerrors.BadRequest("INVALID_TASK_ID", "invalid task id"))
			return
		}
		response.Success(c, toMediaTaskAdminResponse(record))
		return
	}

	record, err := h.mediaTaskService.GetTaskByID(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, toMediaTaskAdminResponse(record))
}

// Cancel POST /admin/media-tasks/:id/cancel
func (h *MediaTaskAdminHandler) Cancel(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		response.ErrorFrom(c, infraerrors.BadRequest("INVALID_TASK_ID", "invalid task id"))
		return
	}

	if err := h.mediaTaskService.CancelTask(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"id": id, "status": "cancelled"})
}
