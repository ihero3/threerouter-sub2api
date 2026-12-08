package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ReviewHandler 提供审片端点。路径沿用本地插件已有的 /v1/reviews/*，
// 网关的 /v1 是精确路由组（无 catch-all），不会冲突，插件只改 base URL 即可。
//
// 响应刻意用裸 JSON，不走 response.Success 包装——本地 review-upload.ts
// 直接读 created.reviewId / finalized.reviewUrl，套 envelope 会整条链路失效。
type ReviewHandler struct {
	reviewService *service.ReviewService
	teamService   service.TeamService
}

func NewReviewHandler(reviewService *service.ReviewService, teamService service.TeamService) *ReviewHandler {
	return &ReviewHandler{reviewService: reviewService, teamService: teamService}
}

func writeReviewError(c *gin.Context, err error) {
	var reviewErr *service.ReviewError
	if errors.As(err, &reviewErr) {
		c.JSON(reviewErr.Status, gin.H{"error": gin.H{
			"code":    reviewErr.Code,
			"message": reviewErr.Message,
		}})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
		"code":    "INTERNAL",
		"message": "审片服务内部错误",
	}})
}

func (h *ReviewHandler) load(c *gin.Context) (*service.Review, bool) {
	id := c.Param("id")
	if !domain.IsValidReviewID(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
			"code": "REVIEW_NOT_FOUND", "message": "这条审片链接不存在或已过期",
		}})
		return nil, false
	}
	review, err := h.reviewService.Get(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, service.ErrReviewNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
				"code": "REVIEW_NOT_FOUND", "message": "这条审片链接不存在或已过期",
			}})
		} else {
			writeReviewError(c, err)
		}
		return nil, false
	}
	return review, true
}

func (h *ReviewHandler) requireManageToken(c *gin.Context, review *service.Review) bool {
	header := c.GetHeader("Authorization")
	token := ""
	if strings.HasPrefix(header, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}
	if err := h.reviewService.VerifyManageToken(review, token); err != nil {
		writeReviewError(c, err)
		return false
	}
	return true
}

// Create 建包。走网页登录态（jwtAuth），归属用户第一个团队。
// POST /v1/reviews
func (h *ReviewHandler) Create(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{
			"code": "UNAUTHORIZED", "message": "需要先登录 www.threevideo.com",
		}})
		return
	}

	var input service.CreateReviewInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "MISSING_FIELD", "message": "请求体解析失败：" + err.Error(),
		}})
		return
	}
	input.OwnerUserID = subject.UserID
	if h.teamService != nil {
		if teams, err := h.teamService.ListTeams(c.Request.Context(), subject.UserID); err == nil && len(teams) > 0 {
			input.TeamID = teams[0].ID
		}
	}

	result, err := h.reviewService.Create(c.Request.Context(), &input)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

// Get 返回评审页所需的一切：清单、锚点、评论、现签媒体地址。
// GET /v1/reviews/:id
func (h *ReviewHandler) Get(c *gin.Context) {
	review, ok := h.load(c)
	if !ok {
		return
	}
	targets, err := h.reviewService.ListTargets(c.Request.Context(), review.ID)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	notes, err := h.reviewService.ListNotes(c.Request.Context(), review.ID)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	media := gin.H{}
	if review.ProxyKey != nil && *review.ProxyKey != "" {
		url, err := h.reviewService.PresignProxyDownload(c.Request.Context(), *review.ProxyKey)
		if err != nil {
			writeReviewError(c, err)
			return
		}
		media["proxyUrl"] = url
	}
	if review.VttKey != nil && *review.VttKey != "" {
		// 字幕走同源 Go 中转，不用 presigned GET：<track> 是浏览器跨域 fetch，
		// S3 桶上没配 CORS 时会静默失败，字幕就是不出来。
		media["vttUrl"] = h.reviewService.VTTURL(review.ID)
	}
	c.JSON(http.StatusOK, gin.H{
		"reviewId":     review.ID,
		"projectName":  review.ProjectName,
		"timelineName": review.TimelineName,
		"durationMs":   review.DurationMs,
		"frameRate":    review.FrameRate,
		"status":       review.Status,
		"expiresAt":    review.ExpiresAt.UTC().Format(time.RFC3339),
		"targets":      targets,
		"notes":        reviewNoteViews(notes),
		"media":        media,
	})
}

// GetVTT 把已转好的 WebVTT 从对象存储读出来同源返回。
// GET /v1/reviews/:id/subtitle.vtt（公开，链接即凭证）
func (h *ReviewHandler) GetVTT(c *gin.Context) {
	review, ok := h.load(c)
	if !ok {
		return
	}
	if review.VttKey == nil || *review.VttKey == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
			"code": "REVIEW_SUBTITLE_NOT_FOUND", "message": "这条审片没有字幕",
		}})
		return
	}
	data, err := h.reviewService.GetVTT(c.Request.Context(), *review.VttKey)
	if err != nil {
		if errors.Is(err, service.ErrReviewObjectNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
				"code": "REVIEW_SUBTITLE_NOT_FOUND", "message": "字幕文件不存在",
			}})
			return
		}
		writeReviewError(c, err)
		return
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Data(http.StatusOK, "text/vtt; charset=utf-8", data)
}

// ListNotes 供评论回收。GET /v1/reviews/:id/notes.json
func (h *ReviewHandler) ListNotes(c *gin.Context) {
	review, ok := h.load(c)
	if !ok {
		return
	}
	notes, err := h.reviewService.ListNotes(c.Request.Context(), review.ID)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"notes": reviewNoteViews(notes)})
}

// PostNote 网页留言（公开）。POST /v1/reviews/:id/notes
func (h *ReviewHandler) PostNote(c *gin.Context) {
	review, ok := h.load(c)
	if !ok {
		return
	}
	if review.Status != domain.ReviewStatusReady {
		c.JSON(http.StatusConflict, gin.H{"error": gin.H{
			"code": "REVIEW_NOT_READY", "message": "审片还没就绪（作者正在上传），稍后再留",
		}})
		return
	}
	var input domain.ReviewNoteInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "EMPTY_BODY", "message": "请求体解析失败",
		}})
		return
	}
	result, err := h.reviewService.ImportNotes(c.Request.Context(), review, []domain.ReviewNoteInput{input}, false)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	if result.Imported == 0 {
		reason := "empty-body"
		if len(result.Skipped) > 0 {
			reason = result.Skipped[0].Reason
		}
		writeNoteRejection(c, reason)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"note": reviewNoteView(result.Notes[0])})
}

func writeNoteRejection(c *gin.Context, reason string) {
	messages := map[string]string{
		"empty-body":          "正文不能为空",
		"body-too-long":       "正文超过 2000 字",
		"unknown-target-kind": "锚点类型不认识（只认 shot / clip / timeline）",
		"unknown-target":      "这个镜头不在本片里",
		"out-of-range":        "时间码超出范围",
		"too-many":            "这条审片最多 500 条评论",
	}
	status, code := http.StatusUnprocessableEntity, "EMPTY_BODY"
	switch reason {
	case "too-many":
		status, code = http.StatusConflict, "NOTE_LIMIT_REACHED"
	case "out-of-range":
		code = "OUT_OF_RANGE"
	case "unknown-target":
		code = "UNKNOWN_TARGET"
	case "body-too-long":
		code = "BODY_TOO_LONG"
	case "unknown-target-kind":
		code = "UNKNOWN_TARGET_KIND"
	}
	c.JSON(status, gin.H{"error": gin.H{
		"code": code, "message": messages[reason], "index": 0, "reason": reason,
	}})
}

// PutSubtitle 字幕原文（作者侧 manageToken）。PUT /v1/reviews/:id/subtitle
func (h *ReviewHandler) PutSubtitle(c *gin.Context) {
	review, ok := h.load(c)
	if !ok || !h.requireManageToken(c, review) {
		return
	}
	reader := http.MaxBytesReader(c.Writer, c.Request.Body, int64(domain.MaxReviewSubtitleBytes)+1)
	data, err := io.ReadAll(reader)
	if err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": gin.H{
			"code": "SUBTITLE_TOO_LARGE", "message": "字幕超过 2MB 上限",
		}})
		return
	}
	if err := h.reviewService.PutSubtitle(c.Request.Context(), review, data); err != nil {
		writeReviewError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ImportNotes 随包评论导入（作者侧 manageToken）。POST /v1/reviews/:id/notes:import
func (h *ReviewHandler) ImportNotes(c *gin.Context) {
	review, ok := h.load(c)
	if !ok || !h.requireManageToken(c, review) {
		return
	}
	var body struct {
		Notes []domain.ReviewNoteInput `json:"notes"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "INVALID_NOTES", "message": "notes 必须是数组",
		}})
		return
	}
	if len(body.Notes) > domain.MaxReviewNotes {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "TOO_MANY_NOTES", "message": "一次最多导入 500 条",
		}})
		return
	}
	result, err := h.reviewService.ImportNotes(c.Request.Context(), review, body.Notes, true)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"imported": result.Imported, "skipped": result.Skipped})
}

// Finalize 收尾（作者侧 manageToken）。POST /v1/reviews/:id/finalize
func (h *ReviewHandler) Finalize(c *gin.Context) {
	review, ok := h.load(c)
	if !ok || !h.requireManageToken(c, review) {
		return
	}
	if err := h.reviewService.Finalize(c.Request.Context(), review); err != nil {
		writeReviewError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"reviewUrl": h.reviewService.ReviewURL(review.ID)})
}

// Delete 删包（作者侧 manageToken）。DELETE /v1/reviews/:id
func (h *ReviewHandler) Delete(c *gin.Context) {
	review, ok := h.load(c)
	if !ok || !h.requireManageToken(c, review) {
		return
	}
	if err := h.reviewService.Delete(c.Request.Context(), review); err != nil {
		writeReviewError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PanelList 团队面板列出当前用户所有团队下的审片。
// GET /api/v1/team/reviews（jwtAuth），返回与面板其他端点一致的标准 envelope。
func (h *ReviewHandler) PanelList(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 || h.teamService == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHORIZED", "message": "需要先登录"})
		return
	}
	teams, err := h.teamService.ListTeams(c.Request.Context(), subject.UserID)
	if err != nil {
		writeReviewError(c, err)
		return
	}
	items := make([]gin.H, 0)
	for _, team := range teams {
		reviews, err := h.reviewService.ListByTeam(c.Request.Context(), team.ID, 100)
		if err != nil {
			writeReviewError(c, err)
			return
		}
		for _, review := range reviews {
			notes, err := h.reviewService.CountReviewNotes(c.Request.Context(), review.ID)
			if err != nil {
				writeReviewError(c, err)
				return
			}
			items = append(items, gin.H{
				"reviewId":     review.ID,
				"projectName":  review.ProjectName,
				"timelineName": review.TimelineName,
				"teamId":       team.ID,
				"teamName":     team.Name,
				"status":       review.Status,
				"noteCount":    notes,
				"durationMs":   review.DurationMs,
				"createdAt":    review.CreatedAt.UTC().Format(time.RFC3339),
				"expiresAt":    review.ExpiresAt.UTC().Format(time.RFC3339),
				"reviewUrl":    h.reviewService.ReviewURL(review.ID),
			})
		}
	}
	response.Success(c, gin.H{"items": items})
}

// PanelDelete 团队面板删审片：团队管理员及以上，且 team_id 必须与审片归属一致。
// DELETE /api/v1/team/reviews/:id?team_id=<id>
func (h *ReviewHandler) PanelDelete(c *gin.Context) {
	review, ok := h.load(c)
	if !ok {
		return
	}
	teamID, err := strconv.ParseInt(c.Query("team_id"), 10, 64)
	if err != nil || teamID <= 0 || teamID != review.TeamID {
		c.JSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN", "message": "只能删除本团队的审片"})
		return
	}
	if err := h.reviewService.Delete(c.Request.Context(), review); err != nil {
		writeReviewError(c, err)
		return
	}
	response.Success(c, nil)
}

func reviewNoteView(note *service.ReviewNote) gin.H {
	out := gin.H{
		"id":         note.ID,
		"targetKind": note.TargetKind,
		"targetId":   note.TargetID,
		"author":     note.Author,
		"body":       note.Body,
		"createdAt":  note.CreatedAt.UTC().Format(time.RFC3339),
	}
	if note.AtMs != nil {
		out["atMs"] = *note.AtMs
	}
	if note.Resolved {
		out["resolved"] = true
	}
	return out
}

func reviewNoteViews(notes []*service.ReviewNote) []gin.H {
	out := make([]gin.H, 0, len(notes))
	for _, note := range notes {
		out = append(out, reviewNoteView(note))
	}
	return out
}
