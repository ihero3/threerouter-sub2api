package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestIsMediaGenerationRoutePathMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		method string
		path   string
		want   bool
	}{
		{"POST", "/v1/images/generations", true},
		{"POST", "/v1/images/edits", true},
		{"POST", "/v1/images/generations/async", true},
		{"POST", "/v1/images/batches", true},
		{"POST", "/v1/videos/generations", true},
		{"POST", "/v1/videos/edits", true},
		{"POST", "/v1/videos/extensions", true},
		{"POST", "/v1/video-tasks", true},
		{"POST", "/v1/media/generations", true},
		{"POST", "/v1/audio/speech", true},
		{"POST", "/v1/audio/transcriptions", true},
		{"POST", "/v1/audio/translations", true},
		{"POST", "/v1/tts", true},
		{"POST", "/v1/stt", true},
		{"POST", "/v1/voice_clone", true},
		{"POST", "/v1/t2a_async_v2", true},
		{"POST", "/images/generations", true},
		{"POST", "/api/v3/contents/generations/tasks", true},
		{"GET", "/v1/images/generations/by-request/req1", false},
		{"GET", "/v1/media/med_1", false},
		{"POST", "/v1/chat/completions", false},
		{"POST", "/v1/responses", false},
		{"GET", "/v1/models", false},
	}
	for _, tc := range cases {
		t.Run(tc.method+"_"+tc.path, func(t *testing.T) {
			engine := gin.New()
			engine.Use(mediaGenerationContext)
			got := false
			engine.Handle(tc.method, tc.path, func(ctx *gin.Context) {
				got = service.IsMediaGenerationContext(ctx.Request.Context())
			})
			req := httptest.NewRequest(tc.method, tc.path, nil)
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, tc.want, got)
		})
	}
}
