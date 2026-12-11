package server

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// 端点前缀与装配链静态门禁：历史上出现过"改了 ProviderSet 但忘改 wire_gen.go"
// 造成功能静默不生效的问题（见 country_guard_wiring_test.go），云同步照此锁死。
func TestProjectSyncRoutesWiringIsPresent(t *testing.T) {
	routerSrc, err := os.ReadFile("router.go")
	require.NoError(t, err)
	require.Contains(t, string(routerSrc), "routes.RegisterProjectSyncRoutes(r, projectSyncHandler, projectMediaHandler, jwtAuth)",
		"云同步必须挂在根 gin.Engine（/v1/projects），不能挂到 /api/v1 网关组")

	httpSrc, err := os.ReadFile("http.go")
	require.NoError(t, err)
	require.Contains(t, string(httpSrc), "reviewHandler, projectSyncHandler, projectMediaHandler, ipConsistencyService",
		"ProvideRouter 必须透传 projectSyncHandler 给 SetupRouter")

	wireSrc, err := os.ReadFile("../../cmd/server/wire_gen.go")
	require.NoError(t, err)
	require.Contains(t, string(wireSrc), "projectSyncHandler := handler.NewProjectSyncHandler(projectSyncService)",
		"wire_gen.go 必须手工补上 service→handler 装配")
	require.Contains(t, string(wireSrc), "reviewHandler, projectSyncHandler, projectMediaHandler, ipConsistencyService, geoIPService)",
		"wire_gen.go 的 ProvideRouter 调用必须手工补上 projectSyncHandler")
}
