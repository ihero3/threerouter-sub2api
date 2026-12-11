package middleware

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// validationLogKeyRepo 只覆盖鉴权查询，其余方法由内嵌接口兜底。
type validationLogKeyRepo struct {
	service.APIKeyRepository
	getByKeyErr error
}

func (r *validationLogKeyRepo) GetByKeyForAuth(_ context.Context, _ string) (*service.APIKey, error) {
	return nil, r.getByKeyErr
}

func newValidationLogRouter(t *testing.T, lookupErr error) *gin.Engine {
	t.Helper()
	cfg := &config.Config{RunMode: config.RunModeSimple}
	svc := service.NewAPIKeyService(&validationLogKeyRepo{getByKeyErr: lookupErr}, nil, nil, nil, nil, nil, cfg)
	router := gin.New()
	router.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
	router.GET("/v1/chat/completions", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	return router
}

func captureValidationLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

func validationLogRequest() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil)
	req.Header.Set("x-api-key", "some-key")
	return req.WithContext(context.WithValue(req.Context(), ctxkey.RequestID, "req-123"))
}

// TestAPIKeyAuthGetByKeyCanceledMarks499AndLogsRootCause 覆盖「客户端断开」：
// 按网关既有口径标 499（供 IgnoreContextCanceled 跳过 P1 日志），
// 同时把底层错误和 request_id 写进结构化日志，不再只剩一句通用 500。
func TestAPIKeyAuthGetByKeyCanceledMarks499AndLogsRootCause(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logs := captureValidationLog(t)
	router := newValidationLogRouter(t, fmt.Errorf("get api key: %w", context.Canceled))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, validationLogRequest())

	require.Equal(t, 499, w.Code)
	require.Empty(t, w.Body.String(), "client is gone; do not write a response body")
	require.Contains(t, logs.String(), "failed to validate API key")
	require.Contains(t, logs.String(), "req-123")
	require.Contains(t, logs.String(), "context canceled")
}

// TestAPIKeyAuthGetByKeyRealFailureStill500 对照：真正的后端故障仍返回 500，
// 客户端文案不变（纯英语），底层错误只进日志不下发客户端。
func TestAPIKeyAuthGetByKeyRealFailureStill500(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logs := captureValidationLog(t)
	router := newValidationLogRouter(t, errors.New("dial tcp: connection refused"))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, validationLogRequest())

	require.Equal(t, http.StatusInternalServerError, w.Code)
	require.Contains(t, w.Body.String(), "Failed to validate API key")
	require.Contains(t, logs.String(), "req-123")
	require.Contains(t, logs.String(), "connection refused")
	require.NotContains(t, w.Body.String(), "connection refused", "upstream/root-cause text must not reach the client")
}
