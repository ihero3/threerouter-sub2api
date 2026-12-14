package repository

import (
	"strings"
	"testing"
)

// 这些测试不依赖真实数据库：直接对 SQL 字符串做契约断言，锁住安全约束。

func TestSharedIPRiskCandidatesSQL_Contracts(t *testing.T) {
	sql := sharedIPRiskCandidatesSQL
	for _, want := range []string{
		"WITH recent AS MATERIALIZED",
		"UNION ALL",
		"users",
		"register_ip",
		"usage_logs",
		"ip_address",
		"COUNT(DISTINCT user_id) FILTER (WHERE created_at >= $2)",
		"HAVING COUNT(DISTINCT user_id) FILTER (WHERE created_at >= $2) >= $1",
		"COUNT(DISTINCT user_id) >= $3",
		"JOIN users u ON u.id = r.user_id",
		"created_at >= $4",
		"u.deleted_at IS NULL",
		"ip_address <> ''",
		"register_ip <> ''",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("shared IP candidates SQL missing %q", want)
		}
	}
	// 两档阈值都必须是参数而非硬编码，便于运营调整。
	if !strings.Contains(sql, ">= $1") || !strings.Contains(sql, ">= $3") {
		t.Fatal("both tier thresholds must be parameterized ($1 / $3)")
	}
	// 必须是只读查询：绝不在这里写标记或扣钱。
	upper := strings.ToUpper(sql)
	if strings.Contains(upper, "UPDATE ") || strings.Contains(upper, "INSERT ") || strings.Contains(upper, "DELETE ") {
		t.Fatal("shared IP scan SQL must stay read-only")
	}
}

// TestGetSharedUsageIPsSQLWindowIsTenDays 锁住管理端展示口径与处罚扫描一致：
// 展示 SQL 必须用 10 天窗口，否则会出现「处罚按 10 天、展示按 180 天」的口径分裂。
func TestGetSharedUsageIPsSQLWindowIsTenDays(t *testing.T) {
	if !strings.Contains(sharedUsageIPsSQL, "interval '10 days'") {
		t.Fatal("GetSharedUsageIPs SQL must use a 10-day window to match the risk scan")
	}
	if strings.Contains(sharedUsageIPsSQL, "interval '180 days'") {
		t.Fatal("GetSharedUsageIPs SQL still references the old 180-day window")
	}
}

func TestListSharedIPRiskCandidates_NoExecutorReturnsError(t *testing.T) {
	// 无 sql 执行器时返回错误而不是 panic。
	r := &usageLogRepository{}
	if _, _, err := r.ListSharedIPRiskCandidates(t.Context(), 0, 0, 0, 0); err == nil {
		t.Fatal("expected error when sql executor is not configured")
	}
}
