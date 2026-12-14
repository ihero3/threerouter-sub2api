package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRiskIPRegistryMigration(t *testing.T) {
	content, err := FS.ReadFile("286_create_risk_ip_registry.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")

	// 两张表：IP 维度的结论 + IP × 用户 维度的证据。
	require.Contains(t, sql, "CREATE TABLE IF NOT EXISTS risk_ip_blacklist")
	require.Contains(t, sql, "ip_address VARCHAR(64) PRIMARY KEY")
	require.Contains(t, sql, "status VARCHAR(16) NOT NULL DEFAULT 'active'")
	require.Contains(t, sql, "CREATE TABLE IF NOT EXISTS risk_ip_user_links")
	require.Contains(t, sql, "PRIMARY KEY (ip_address, user_id)")

	// 入库必须可重入：重复禁用同一个用户不能把证据数刷高（主键去重由仓储的
	// ON CONFLICT DO NOTHING 保证，这里校验证据表的主键与反查索引）。
	require.Contains(t, sql, "idx_risk_ip_user_links_user")
	require.Contains(t, sql, "idx_risk_ip_blacklist_status_updated")

	// 默认值播种不能覆盖管理员自定义配置。
	require.Contains(t, sql, "ON CONFLICT (key) DO NOTHING")
	require.Contains(t, sql, "registration_ip_blacklist_enabled")
	require.Contains(t, sql, "registration_ip_blacklist_min_disabled_users")
}
