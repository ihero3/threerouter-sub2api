package admin

import (
	"github.com/gin-gonic/gin"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 审片对象存储的后台设置。与 image-storage 同形，但两者是独立的配置段：
// 审片是既有在用功能，不能被异步生图的开关牵连。

func (h *BackupHandler) GetReviewStorageConfig(c *gin.Context) {
	ctx := c.Request.Context()
	cfg, err := h.reviewStorage.Get(ctx)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"config":            cfg,
		"secret_configured": h.reviewStorage.SecretConfigured(ctx),
	})
}

func (h *BackupHandler) UpdateReviewStorageConfig(c *gin.Context) {
	var req service.ReviewStorageSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	cfg, err := h.reviewStorage.Update(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// TestReviewStorageConnection 真跑一次写-读-签-Range-删。
//
// 与 image-storage 的"仅构造 client"不同：这里必须真连一次，否则 endpoint 写错、
// 桶名不存在、AK 没权限都会显示"连接成功"，把故障推到用户传片那一刻。
func (h *BackupHandler) TestReviewStorageConnection(c *gin.Context) {
	var req service.ReviewStorageSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.reviewStorage.TestConnection(c.Request.Context(), req); err != nil {
		response.Success(c, gin.H{"ok": false, "message": err.Error()})
		return
	}
	response.Success(c, gin.H{"ok": true, "message": "connection successful"})
}
