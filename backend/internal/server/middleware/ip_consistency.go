package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// enforceUserIPConsistency 在鉴权通过后校验用户 IP 一致性。
//
// 判定与处罚都在 service 层：窗口内出现 3 个及以上不同客户端 IP 时，统一处置为
// suspect 标记 + 扣减到 floor + 通知邮件（不再自动禁用）。返回 false 表示请求已被中断。
func enforceUserIPConsistency(
	c *gin.Context,
	ipConsistency *service.IPConsistencyService,
	userID int64,
	role string,
) bool {
	if ipConsistency == nil {
		return true
	}
	violation := ipConsistency.CheckUser(c.Request.Context(), userID, role, SecurityClientIP(c))
	if violation == nil {
		return true
	}
	MarkIngressRejected(c, IngressRejectUserRiskReview)
	if violation.Reason == service.IPConsistencyViolationReasonRegistrationRisk {
		AbortWithError(c, http.StatusForbidden, service.UserRiskAccessBlockedCode, service.UserRiskAccessBlockedMessage)
		return false
	}
	AbortWithError(c, http.StatusForbidden, "USER_IP_MISMATCH",
		"Account restricted: multiple client IPs detected within the monitoring window")
	return false
}

// UserIPConsistencyGuard 鉴权之后按 context 中的 AuthSubject 校验 IP 一致性。
// 用于那些不走 api_key_auth / jwt_auth 的鉴权链路（如 Gemini 原生端点）。
func UserIPConsistencyGuard(ipConsistency *service.IPConsistencyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ipConsistency == nil {
			c.Next()
			return
		}
		subject, ok := GetAuthSubjectFromContext(c)
		if !ok {
			c.Next()
			return
		}
		role := c.GetString(string(ContextKeyUserRole))
		if !enforceUserIPConsistency(c, ipConsistency, subject.UserID, role) {
			return
		}
		c.Next()
	}
}

// enforceInviterFirstUseRisk 在「被邀请人首次调用 API」时评估其邀请人风险。
// 非阻断：只触发异步评估与处罚（罚邀请人），被邀请人的请求照常放行。
func enforceInviterFirstUseRisk(c *gin.Context, ipConsistency *service.IPConsistencyService, userID int64) {
	if ipConsistency == nil || userID <= 0 {
		return
	}
	ipConsistency.EvaluateInviterRiskOnFirstUse(c.Request.Context(), userID)
}

// InviterFirstUseRiskGuard 给「API Key 已从 context 取出」的鉴权链路补上邀请人首用风险
// 评估（被邀请人首次调用时评估其邀请人，非阻断）。用于 Google 风格鉴权
// （/v1beta、/antigravity/v1beta），避免在多个鉴权构造函数间反复传参。
//
// 2026-12-11：原 NewUserFirstUseIPGuard 里的「新用户注册后 3min IP 不一致」规则已删除
// （当时已硬编码关闭，纯清理）；此处只保留邀请人评估职责。
func InviterFirstUseRiskGuard(ipConsistency *service.IPConsistencyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ipConsistency == nil {
			c.Next()
			return
		}
		apiKey, ok := GetAPIKeyFromContext(c)
		if !ok || apiKey == nil || apiKey.User == nil {
			c.Next()
			return
		}
		enforceInviterFirstUseRisk(c, ipConsistency, apiKey.User.ID)
		c.Next()
	}
}
