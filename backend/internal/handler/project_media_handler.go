package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ProjectMediaHandler 提供 P2-4 L3-A 的四个成片端点 + 一条只读额度查询。
//
// 与 L2 一样走裸 JSON（不套 response.Success），失败体
// {"error":{"code","message"}}，客户端（插件与网页）读同一份形状。
// 端点挂在同一个 /v1/projects 组下，复用 L2 的 jwtAuth 与成员判定。
type ProjectMediaHandler struct {
	svc *service.ProjectMediaService
}

func NewProjectMediaHandler(svc *service.ProjectMediaService) *ProjectMediaHandler {
	return &ProjectMediaHandler{svc: svc}
}

type projectMediaUploadRequest struct {
	Kind       string `json:"kind"`
	FileName   string `json:"fileName"`
	Bytes      int64  `json:"bytes"`
	DurationMs int64  `json:"durationMs"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Revision   int64  `json:"revision"`
}

// UploadURL POST /v1/projects/:id/media/upload-url
func (h *ProjectMediaHandler) UploadURL(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	var body projectMediaUploadRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		projectSyncBindError(c, err)
		return
	}
	result, err := h.svc.CreateUpload(c.Request.Context(), userID, c.Param("id"), &service.ProjectMediaUploadInput{
		Kind:       body.Kind,
		FileName:   body.FileName,
		Bytes:      body.Bytes,
		DurationMs: body.DurationMs,
		Width:      body.Width,
		Height:     body.Height,
		Revision:   body.Revision,
	})
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

type projectMediaConfirmRequest struct {
	MediaID string `json:"mediaId"`
}

// Confirm POST /v1/projects/:id/media
func (h *ProjectMediaHandler) Confirm(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	var body projectMediaConfirmRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		projectSyncBindError(c, err)
		return
	}
	if body.MediaID == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "MISSING_FIELD", "message": "mediaId 不能为空",
		}})
		return
	}
	media, err := h.svc.Confirm(c.Request.Context(), userID, c.Param("id"), body.MediaID)
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"media": media})
}

// Usage GET /v1/projects/usage
//
// 只看当前登录者自己作为 owner 的用量，不接 projectId——额度本来就按 owner 记，
// 让调用方传项目 id 只会多一次「这个项目属不属于我」的判定和越权面。
func (h *ProjectMediaHandler) Usage(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	usage, err := h.svc.Usage(c.Request.Context(), userID)
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, usage)
}

// List GET /v1/projects/:id/media
func (h *ProjectMediaHandler) List(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	media, err := h.svc.List(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"media": media})
}

// Delete DELETE /v1/projects/:id/media/:mediaId
func (h *ProjectMediaHandler) Delete(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	if err := h.svc.Delete(c.Request.Context(), userID, c.Param("id"), c.Param("mediaId")); err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
