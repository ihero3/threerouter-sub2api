package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 取消游客工单后，Create 必须在没有认证主体时直接 401，
// 绝不能写入 user_id=NULL 的匿名工单（service 传 nil 可确保不会误落库）。
func TestTicketHandlerCreateRequiresAuthenticatedSubject(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewTicketHandler(nil)
	router := gin.New()
	router.POST("/tickets", h.Create)

	req := httptest.NewRequest(http.MethodPost, "/tickets", strings.NewReader(
		`{"contact":"aib.com","title":"pp public","content":"pp public content"}`,
	))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}
