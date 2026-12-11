package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ProjectSyncHandler 提供 P2-3 L2 的六个云同步端点。
//
// 与审片一致走裸 JSON（不套 response.Success）：插件客户端直接读
// project/syncJson/revision 字段；失败体统一 {"error":{"code","message"}}。
// 端点挂在根 /v1/projects，全部由 jwtAuth 前置鉴权。
type ProjectSyncHandler struct {
	svc *service.ProjectSyncService
}

func NewProjectSyncHandler(svc *service.ProjectSyncService) *ProjectSyncHandler {
	return &ProjectSyncHandler{svc: svc}
}

func writeProjectSyncError(c *gin.Context, err error) {
	var syncErr *service.ProjectSyncError
	if errors.As(err, &syncErr) {
		body := gin.H{"error": gin.H{
			"code":    syncErr.Code,
			"message": syncErr.Message,
		}}
		if syncErr.Conflict != nil {
			// P.3：只转发双方 summary + 远端 syncJson，不替用户算/选字段。
			body["current"] = syncErr.Conflict.Current
			body["yours"] = gin.H{"summary": syncErr.Conflict.YoursSummary}
		}
		c.JSON(syncErr.Status, body)
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{
		"code": "INTERNAL", "message": "云端项目服务内部错误",
	}})
}

func projectSyncUserID(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{
			"code": "UNAUTHORIZED", "message": "需要先登录 www.threevideo.com",
		}})
		return 0, false
	}
	return subject.UserID, true
}

func projectSyncBindError(c *gin.Context, err error) {
	c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
		"code": "MISSING_FIELD", "message": "请求体解析失败：" + err.Error(),
	}})
}

// Create POST /v1/projects
func (h *ProjectSyncHandler) Create(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	var req struct {
		Name      string `json:"name"`
		ClientKey string `json:"clientKey"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		projectSyncBindError(c, err)
		return
	}
	view, created, err := h.svc.Create(c.Request.Context(), userID, req.Name, req.ClientKey)
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	status := http.StatusOK // 幂等命中既有项目不返回 201
	if created {
		status = http.StatusCreated
	}
	c.JSON(status, gin.H{"project": view})
}

// List GET /v1/projects
func (h *ProjectSyncHandler) List(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	projects, err := h.svc.List(c.Request.Context(), userID)
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"projects": projects})
}

// GetSync GET /v1/projects/:id/sync?revision=
func (h *ProjectSyncHandler) GetSync(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	var revision *int64
	if raw, exists := c.GetQuery("revision"); exists && raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
				"code": "INVALID_FIELD", "message": "revision 非法",
			}})
			return
		}
		revision = &parsed
	}
	snapshot, notModified, err := h.svc.GetSync(c.Request.Context(), userID, c.Param("id"), revision)
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	if notModified {
		c.Status(http.StatusNotModified)
		return
	}
	c.JSON(http.StatusOK, snapshot)
}

// CommitSync PUT /v1/projects/:id/sync
func (h *ProjectSyncHandler) CommitSync(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	var req struct {
		// 用指针区分「缺字段」与合法的 baseRevision=0（首次提交）。
		BaseRevision *int64          `json:"baseRevision"`
		ContentHash  string          `json:"contentHash"`
		Summary      json.RawMessage `json:"summary"`
		SyncJSON     string          `json:"syncJson"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		projectSyncBindError(c, err)
		return
	}
	if req.BaseRevision == nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": gin.H{
			"code": "MISSING_FIELD", "message": "baseRevision 必填",
		}})
		return
	}
	revision, err := h.svc.Commit(c.Request.Context(), userID, c.Param("id"), &service.ProjectSyncCommitInput{
		BaseRevision: *req.BaseRevision,
		ContentHash:  req.ContentHash,
		Summary:      req.Summary,
		SyncJSON:     req.SyncJSON,
	})
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"revision": revision})
}

// Revisions GET /v1/projects/:id/revisions
func (h *ProjectSyncHandler) Revisions(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	revisions, err := h.svc.Revisions(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"revisions": revisions})
}

// AddMember POST /v1/projects/:id/members
func (h *ProjectSyncHandler) AddMember(c *gin.Context) {
	userID, ok := projectSyncUserID(c)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		projectSyncBindError(c, err)
		return
	}
	member, err := h.svc.AddMember(c.Request.Context(), userID, c.Param("id"), req.Email, req.Role)
	if err != nil {
		writeProjectSyncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"member": member})
}
