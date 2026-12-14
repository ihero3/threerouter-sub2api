package middleware

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const clientRequestIDHeader = "X-Client-Request-ID"

// clientRequestIDLoggerBoundKey 标记「已把 client_request_id 绑到 ctx logger」。
// 该中间件既可能挂在路由组上、又可能挂在单条路由上，重复执行时靠这个标记
// 保证日志字段只追加一次，不会出现两个同名 key。
type clientRequestIDLoggerBoundKey struct{}

// ClientRequestID ensures every request has a unique client_request_id in request.Context().
//
// This is used by the Ops monitoring module for end-to-end request correlation.
func ClientRequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request == nil {
			c.Next()
			return
		}

		ctx := c.Request.Context()
		id, _ := ctx.Value(ctxkey.ClientRequestID).(string)
		id = strings.TrimSpace(id)
		if id != "" {
			normalized, valid := normalizeCorrelationID(id)
			if valid {
				id = normalized
			} else {
				id = uuid.New().String()
			}
		} else {
			id = uuid.New().String()
		}

		c.Header(clientRequestIDHeader, id)
		ctx = context.WithValue(ctx, ctxkey.ClientRequestID, id)
		// 沿用已有 ID 与新生成 ID 两条分支都要绑日志字段（此前只有新生成分支绑，
		// 预置 ID 的请求在日志里看不到 client_request_id）。
		if bound, _ := ctx.Value(clientRequestIDLoggerBoundKey{}).(bool); !bound {
			requestLogger := logger.FromContext(ctx).With(zap.String("client_request_id", id))
			ctx = logger.IntoContext(ctx, requestLogger)
			ctx = context.WithValue(ctx, clientRequestIDLoggerBoundKey{}, true)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
