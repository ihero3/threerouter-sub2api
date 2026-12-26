package handler

// media_default_model_test.go — 视频缺省模型与媒体入口状态矩阵回归测试。
//
// 与生图 DefaultImageModel 同口径：视频入口未传 model 时补 DefaultVideoModel，
// 显式 model、生图缺省模型、音频入口与 Grok 原生链路均保持原有行为。

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDefaultVideoModelIsSeedance20Mini(t *testing.T) {
	require.Equal(t, "seedance-2.0-mini", DefaultVideoModel)
	require.Equal(t, service.MediaKindVideo, service.MediaKindFromModel(DefaultVideoModel, nil),
		"默认视频模型必须被模态判定为 video，否则会建出错误模态的任务")
	require.True(t, service.IsKnownVideoVendorModel(DefaultVideoModel),
		"默认视频模型必须命中 Seedance 厂商适配器")
}

func TestResolveMediaCreateModel_StatusMatrix(t *testing.T) {
	cases := []struct {
		name          string
		body          map[string]any
		defaultModel  string
		wantModel     string
		wantBodyModel any
	}{
		{
			name:          "视频入口未传 model -> 补默认视频模型并写回 body",
			body:          map[string]any{"prompt": "海浪"},
			defaultModel:  DefaultVideoModel,
			wantModel:     DefaultVideoModel,
			wantBodyModel: DefaultVideoModel,
		},
		{
			name:          "视频入口传空白 model -> 同样补默认",
			body:          map[string]any{"model": "   ", "prompt": "海浪"},
			defaultModel:  DefaultVideoModel,
			wantModel:     DefaultVideoModel,
			wantBodyModel: DefaultVideoModel,
		},
		{
			name:          "视频入口显式视频模型 -> 原样保留",
			body:          map[string]any{"model": "wan3.0-video", "prompt": "海浪"},
			defaultModel:  DefaultVideoModel,
			wantModel:     "wan3.0-video",
			wantBodyModel: "wan3.0-video",
		},
		{
			name:          "视频入口显式图片模型 -> 不覆盖，交由模态校验拦截",
			body:          map[string]any{"model": "qwen-image-3.0", "prompt": "猫"},
			defaultModel:  DefaultVideoModel,
			wantModel:     "qwen-image-3.0",
			wantBodyModel: "qwen-image-3.0",
		},
		{
			name:          "视频入口显式未知模型 -> 不覆盖，仍交由账号池判定",
			body:          map[string]any{"model": "custom-video", "prompt": "海浪"},
			defaultModel:  DefaultVideoModel,
			wantModel:     "custom-video",
			wantBodyModel: "custom-video",
		},
		{
			name:          "生图入口未传 defaultModel 且 model 缺省 -> 返回空，仍报 model is required",
			body:          map[string]any{"prompt": "猫"},
			defaultModel:  "",
			wantModel:     "",
			wantBodyModel: nil,
		},
		{
			name:          "生图入口已由归一化补 DefaultImageModel -> 原样保留",
			body:          map[string]any{"model": DefaultImageModel, "prompt": "猫"},
			defaultModel:  "",
			wantModel:     DefaultImageModel,
			wantBodyModel: DefaultImageModel,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveMediaCreateModel(tc.body, tc.defaultModel)
			require.Equal(t, tc.wantModel, got)
			require.Equal(t, tc.wantBodyModel, tc.body["model"])
		})
	}
}

func TestCreateMediaTask_NoDefaultStillRequiresModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{ID: 7})
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 42})
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/media/generations",
		bytes.NewReader([]byte(`{"prompt":"a cat"}`)))
	c.Request.Header.Set("Content-Type", "application/json")

	outcome := (&MediaGatewayHandler{}).createMediaTask(c, "")
	require.Nil(t, outcome.record)
	require.Equal(t, http.StatusBadRequest, outcome.status)
	require.Equal(t, "model is required", outcome.message)
}
