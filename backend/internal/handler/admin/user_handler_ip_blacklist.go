package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// 垃圾 IP 库管理端接口。
//
// 需求背景：禁用账号用过的 IP 会被自动入库并在注册时拦截。自动拦截必然会有误伤
// （NAT、校园网、机房共用出口），所以必须给管理员一条「看证据 + 放行」的通道，
// 否则一次误判就会永久堵死一整片用户。

// ListRiskIPBlacklist GET /admin/risk/ip-blacklist
// 支持 status（active/released）、query（IP/原因/备注模糊匹配）、page、page_size。
func (h *UserHandler) ListRiskIPBlacklist(c *gin.Context) {
	if h == nil || h.ipReputation == nil {
		response.Error(c, 503, "ip blacklist is not available")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "50"))

	entries, total, err := h.ipReputation.ListRiskIPBlacklist(c.Request.Context(), service.RiskIPListFilter{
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

// UpdateRiskIPBlacklistRequest 人工封禁/放行请求体。
type UpdateRiskIPBlacklistRequest struct {
	Status string `json:"status" binding:"required,oneof=active released"`
	Note   string `json:"note"`
}

// UpdateRiskIPBlacklist PATCH /admin/risk/ip-blacklist/:ip
// status=released 用于纠正误伤：证据保留，但注册不再拦截。
func (h *UserHandler) UpdateRiskIPBlacklist(c *gin.Context) {
	if h == nil || h.ipReputation == nil {
		response.Error(c, 503, "ip blacklist is not available")
		return
	}
	var req UpdateRiskIPBlacklistRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.ipReputation.SetRiskIPStatus(c.Request.Context(), c.Param("ip"), req.Status, req.Note); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}

// BackfillRiskIPBlacklist POST /admin/risk/ip-blacklist/backfill
// 把历史禁用 / 判风险（suspect、abnormal）用户的 IP 一次性回溯入库。
// 只处理还没有证据的用户，可重复调用。
func (h *UserHandler) BackfillRiskIPBlacklist(c *gin.Context) {
	if h == nil || h.ipReputation == nil {
		response.Error(c, 503, "ip blacklist is not available")
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "500"))
	processed, err := h.ipReputation.BackfillRiskUsers(c.Request.Context(), limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"processed": processed})
}
