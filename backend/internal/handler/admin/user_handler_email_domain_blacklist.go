package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// 垃圾邮箱域库管理端接口（与垃圾 IP 库对称）。
//
// 自动拦截必然会有误伤（共用域名的公司/学校/小众邮箱服务），所以必须给管理员
// 一条「看证据 + 放行」的通道；放行只改 status，证据与命中次数保留。

// ListRiskEmailDomains GET /admin/risk/email-domains
// 支持 status（active/watch/released）、query（域/原因/备注模糊匹配）、page、page_size。
func (h *UserHandler) ListRiskEmailDomains(c *gin.Context) {
	if h == nil || h.ipReputation == nil {
		response.Error(c, 503, "email domain blacklist is not available")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "50"))

	entries, total, err := h.ipReputation.ListRiskEmailDomains(c.Request.Context(), service.RiskEmailDomainFilter{
		Status:   strings.TrimSpace(c.Query("status")),
		Query:    strings.TrimSpace(c.Query("query")),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"items":     entries,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// UpdateRiskEmailDomainRequest 人工封禁/放行/降级观察请求体。
type UpdateRiskEmailDomainRequest struct {
	Status string `json:"status" binding:"required,oneof=active watch released"`
	Note   string `json:"note"`
}

// UpdateRiskEmailDomain PATCH /admin/risk/email-domains/:domain
// status=released 用于纠正误伤：证据保留，但注册不再拦截。
func (h *UserHandler) UpdateRiskEmailDomain(c *gin.Context) {
	if h == nil || h.ipReputation == nil {
		response.Error(c, 503, "email domain blacklist is not available")
		return
	}
	var req UpdateRiskEmailDomainRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.ipReputation.SetRiskEmailDomainStatus(c.Request.Context(), c.Param("domain"), req.Status, req.Note); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}

// BackfillRiskEmailDomains POST /admin/risk/email-domains/backfill
// 把历史禁用/判风险用户的邮箱域一次性回溯入库。只处理还没有域证据的用户，可重复调用。
func (h *UserHandler) BackfillRiskEmailDomains(c *gin.Context) {
	if h == nil || h.ipReputation == nil {
		response.Error(c, 503, "email domain blacklist is not available")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "500"))
	processed, err := h.ipReputation.BackfillRiskEmailDomains(c.Request.Context(), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"processed": processed})
}
