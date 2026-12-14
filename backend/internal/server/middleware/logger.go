package middleware

import (
	"context"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// skipAccessLogPath 判断请求路径是否跳过 access 日志。
// 覆盖健康检查/探针与内嵌前端静态资源（assets/ 下的内容哈希文件等）。
func skipAccessLogPath(path string) bool {
	switch path {
	case "/health", "/setup/status", "/favicon.ico":
		return true
	}
	return strings.HasPrefix(path, "/assets/")
}

// accessLogBaseLogger 构建 access 日志的基座 logger。
//
// 不能直接复用 logger.FromContext(ctx)：RequestLogger 已在它上面绑了
// component=http / request_id / path / method，再 With 一次同名字段会让同一条
// JSON 日志出现重复 key（解析器取最后一个，行内容白涨一倍）。access 日志的字段
// 必须在这里一次性给全：component=http.access、request_id、有值时才有 client_request_id。
func accessLogBaseLogger(ctx context.Context) *zap.Logger {
	fields := make([]zap.Field, 0, 3)
	fields = append(fields, zap.String("component", "http.access"))
	if requestID, _ := ctx.Value(ctxkey.RequestID).(string); strings.TrimSpace(requestID) != "" {
		fields = append(fields, zap.String("request_id", strings.TrimSpace(requestID)))
	}
	if clientRequestID, _ := ctx.Value(ctxkey.ClientRequestID).(string); strings.TrimSpace(clientRequestID) != "" {
		fields = append(fields, zap.String("client_request_id", strings.TrimSpace(clientRequestID)))
	}
	return logger.L().With(fields...)
}

// Logger 请求日志中间件
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 开始时间
		startTime := time.Now()

		// 请求路径
		path := c.Request.URL.Path

		// 处理请求
		c.Next()

		// 跳过健康检查、高频探针与内嵌前端静态资源的日志。
		// 静态资源请求与页面浏览量成正比，记录它们只会制造噪声。
		if skipAccessLogPath(path) {
			return
		}

		endTime := time.Now()
		latency := endTime.Sub(startTime)

		method := c.Request.Method
		statusCode := c.Writer.Status()
		clientIP := ip.GetClientIP(c)
		protocol := c.Request.Proto
		accountID, hasAccountID := c.Request.Context().Value(ctxkey.AccountID).(int64)
		platform, _ := c.Request.Context().Value(ctxkey.Platform).(string)
		model, _ := c.Request.Context().Value(ctxkey.Model).(string)
		reason, rejected := GetIngressRejectReason(c)
		if rejected {
			recordIngressReject(c, reason)
			// 采样同时看「单 IP 预算」和「全局预算」：单 IP 那一层是为了挡住
			// 「一个客户端死循环重试」这种洪水（线上曾一天 7 万条），
			// 全局那一层是为了兜住轮换 IP 的扫描。
			allowed, droppedSummary := globalIngressRejectAccessSampler.allowFor(endTime, clientIP)
			if droppedSummary > 0 {
				accessLogBaseLogger(c.Request.Context()).Info("ingress rejection access logs dropped",
					zap.Uint64("dropped_count", droppedSummary),
					zap.Bool(logger.OpsSystemLogSkipField, true),
				)
			}
			if !allowed {
				return
			}
		}

		fields := []zap.Field{
			zap.Int("status_code", statusCode),
			zap.Int64("latency_ms", latency.Milliseconds()),
			zap.String("client_ip", clientIP),
			zap.String("protocol", protocol),
			zap.String("method", method),
			zap.String("path", path),
		}
		if rejected {
			fields = append(fields,
				zap.String("ingress_reject_reason", string(reason)),
				zap.Bool(logger.OpsSystemLogSkipField, true),
			)
		}
		if hasAccountID && accountID > 0 {
			fields = append(fields, zap.Int64("account_id", accountID))
		}
		if platform != "" {
			fields = append(fields, zap.String("platform", platform))
		}
		if model != "" {
			fields = append(fields, zap.String("model", model))
		}

		l := accessLogBaseLogger(c.Request.Context()).With(fields...)
		l.Info("http request completed", zap.Time("completed_at", endTime))

		if len(c.Errors) > 0 {
			l.Warn("http request contains gin errors", zap.String("errors", c.Errors.String()))
		}
	}
}
