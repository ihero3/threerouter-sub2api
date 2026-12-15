package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 公开模型名单必须完全由已配置账号/渠道决定：没有任何配置时返回空数组，
// 而不是把项目内置默认模型塞回模型广场。
func TestPublicModelsDoesNotFallBackToBuiltInDefaults(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &GatewayHandler{} // gatewayService nil → GetAvailableModels 无来源

	r := gin.New()
	r.GET("/models", h.PublicModels)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/models", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Object string   `json:"object"`
		Data   []string `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "list", body.Object)
	require.Empty(t, body.Data, "no configured models must yield an empty list, not built-in defaults")
}
