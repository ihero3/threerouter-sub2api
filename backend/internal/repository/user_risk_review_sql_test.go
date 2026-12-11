package repository

import (
	"strings"
	"testing"
)

// 这些测试不依赖真实数据库：SQL 语句本身是权威，这里把它抽成常量后
// 直接对字符串做契约断言，锁住安全约束，防止后续改动误删关键条件。

// TestBumpUserRiskMarksSQL_AdminNeverDisabled 覆盖「admin 账号不被批量 SQL 停用」。
func TestBumpUserRiskMarksSQL_AdminNeverDisabled(t *testing.T) {
	sql := bumpUserRiskMarksSQL

	// abnormal 才停用，且仅限非 admin。
	if !strings.Contains(sql, "WHEN v.level = 'abnormal' AND COALESCE(u.role, '') <> 'admin' THEN 'disabled'") {
		t.Fatal("SQL must disable only abnormal non-admin users")
	}
	// suspect 不动 status：CASE 的 ELSE 必须保留原值。
	if !strings.Contains(sql, "ELSE u.status") {
		t.Fatal("SQL must preserve status for non-abnormal marks")
	}
	// admin 排除必须同时出现在 status CASE 与 WHERE（整体不参与打标）两处，双保险。
	if strings.Count(sql, "COALESCE(u.role, '') <> 'admin'") < 2 {
		t.Fatal("SQL must exclude admin both in the status CASE and in WHERE")
	}
	// 只升不降：abnormal 不能被后续 suspect 扫描抹掉。
	if !strings.Contains(sql, ">= CASE COALESCE(u.risk_level, '')") {
		t.Fatal("SQL must keep the monotonic (only-raise) rank guard")
	}
	// status 的写入必须走 CASE，不能是无条件覆盖。
	if !strings.Contains(sql, "status = CASE") {
		t.Fatal("SQL must set status via a CASE expression")
	}
	// 全局豁免：充过值支付过（真实付费支持者）/ 已复核放行的用户不接受任何自动打标。
	for _, want := range []string{
		"NOT EXISTS (SELECT 1 FROM user_risk_review_exemptions e WHERE e.user_id = u.id)",
		"NOT EXISTS (SELECT 1 FROM payment_orders p",
		"p.paid_at IS NOT NULL",
		"p.status IN ('PAID', 'RECHARGING', 'COMPLETED')",
		"p.order_type IN ('balance', 'subscription')",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("bump SQL missing exemption guard %q", want)
		}
	}
	// 提过工单不再是豁免条件：工单是任何人都能提交的动作，不得凭它逃过自动处罚。
	for _, banned := range []string{"ticket_flag", "FROM tickets"} {
		if strings.Contains(sql, banned) {
			t.Fatalf("bump SQL must not exempt ticket submitters, found %q", banned)
		}
	}
}

// TestBumpUserRiskMarksReturningSQL_SameGuardsAsBump 覆盖「带 RETURNING 的发信判定 SQL
// 与主 SQL 保持同一套豁免 / 只升不降 / admin 保护约束」。
//
// 两条语句各自独立，任何一条漏掉豁免守卫都会造成「付费用户 / 已复核放行用户被自动停用」，
// 因此这里对安全条件逐项做对齐断言。
func TestBumpUserRiskMarksReturningSQL_SameGuardsAsBump(t *testing.T) {
	sql := bumpUserRiskMarksReturningSQL

	for _, want := range []string{
		"WHEN v.level = 'abnormal' AND COALESCE(u.role, '') <> 'admin' THEN 'disabled'",
		"ELSE u.status",
		"status = CASE",
		"NOT EXISTS (SELECT 1 FROM user_risk_review_exemptions e WHERE e.user_id = u.id)",
		"NOT EXISTS (SELECT 1 FROM payment_orders p",
		"p.paid_at IS NOT NULL",
		"p.status IN ('PAID', 'RECHARGING', 'COMPLETED')",
		"p.order_type IN ('balance', 'subscription')",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("returning bump SQL missing guard %q", want)
		}
	}
	if strings.Count(sql, "COALESCE(u.role, '') <> 'admin'") < 2 {
		t.Fatal("returning bump SQL must exclude admin in both the status CASE and WHERE")
	}
	for _, banned := range []string{"ticket_flag", "FROM tickets"} {
		if strings.Contains(sql, banned) {
			t.Fatalf("returning bump SQL must not exempt ticket submitters, found %q", banned)
		}
	}
	// 新证据判定必须在 WHERE 里同时看「等级严格提升」与「原因集合新增」，
	// 只有满足其一的行才会被更新、才会进入 RETURNING。
	for _, want := range []string{"OR EXISTS (", "string_to_array(v.reasons, ',')", "NOT IN ("} {
		if !strings.Contains(sql, want) {
			t.Fatalf("returning bump SQL missing new-evidence clause %q", want)
		}
	}
	// WHERE 用严格 ">"（而非主 SQL 的 ">="）保证只升不降；这里断言 RETURNING 版
	// 确实带上了严格大于比较，避免有人把它改回 ">=" 导致平级也发邮件。
	if strings.Contains(sql, "END >=\n       CASE COALESCE(u.risk_level") {
		t.Fatal("returning bump SQL must use strict '>' in WHERE, not '>='")
	}
	// RETURNING 的布尔列必须恒为 TRUE：PG 的 RETURNING 看到的是 SET 后的新值，
	// 若在这里拿 u.risk_level 与 v.level 比较会恒 FALSE，导致邮件/缓存失效全失效。
	// 新证据的判定责任完全在 WHERE，因此 RETURNING 只能是常量 TRUE。
	if !strings.Contains(sql, "RETURNING u.id, u.risk_level, u.risk_reasons, TRUE") {
		t.Fatal("returning bump SQL must mark every returned row as new evidence (RETURNING ..., TRUE)")
	}
	if strings.Contains(sql, "ELSE FALSE") {
		t.Fatal("returning bump SQL must not re-derive is_new in RETURNING from post-SET values")
	}
}

// TestIsRiskExemptByIDSQL_ChecksReviewAndPaidRecharge 覆盖「豁免查询只看复核放行与充值付费」。
func TestIsRiskExemptByIDSQL_ChecksReviewAndPaidRecharge(t *testing.T) {
	sql := isRiskExemptByIDSQL
	for _, want := range []string{
		"user_risk_review_exemptions",
		"FROM payment_orders",
		"paid_at IS NOT NULL",
		"status IN ('PAID', 'RECHARGING', 'COMPLETED')",
		"order_type IN ('balance', 'subscription')",
		"OR EXISTS",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("exemption lookup SQL missing %q", want)
		}
	}
	// 工单豁免已移除，SQL 不得再引用 ticket_flag / tickets。
	for _, banned := range []string{"ticket_flag", "FROM tickets"} {
		if strings.Contains(sql, banned) {
			t.Fatalf("exemption lookup SQL must not exempt ticket submitters, found %q", banned)
		}
	}
}

// TestClearUserRiskReviewSQL_ClearsMarksAndReactivates 覆盖「复核放行清标记 + 恢复 active」的 SQL 契约。
func TestClearUserRiskReviewSQL_ClearsMarksAndReactivates(t *testing.T) {
	sql := clearUserRiskReviewSQL

	for _, want := range []string{
		"risk_level = ''",
		"risk_reasons = ''",
		"risk_updated_at = NULL",
		"status = 'active'",
		"deleted_at IS NULL",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("clear SQL missing %q", want)
		}
	}
	if !strings.Contains(sql, "WHERE id = $1") {
		t.Fatal("clear SQL must target a single user id")
	}
	// 放行 SQL 绝不能触碰其它用户或把所有用户复活。
	if strings.Contains(sql, "UPDATE users u") {
		t.Fatal("clear SQL must not be a bulk multi-table update")
	}
}

// TestClearUserRiskReviewSQL_RecordsScanExemption 覆盖「放行即登记全量扫描豁免」。
// 清标记与写豁免必须在同一条 CTE 语句里：拆成两次写会出现用户已恢复正常、
// 但豁免没落库，下一次扫描又把账号标回待复核。
func TestClearUserRiskReviewSQL_RecordsScanExemption(t *testing.T) {
	sql := clearUserRiskReviewSQL

	for _, want := range []string{
		"WITH cleared AS (",
		"RETURNING id",
		"INSERT INTO user_risk_review_exemptions (user_id, reviewed_at)",
		"SELECT id, NOW() FROM cleared",
		"ON CONFLICT (user_id) DO UPDATE SET reviewed_at = NOW()",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("clear SQL missing scan-exemption clause %q", want)
		}
	}
	// 只对本次实际放行的用户写豁免，绝不能按条件批量给所有用户加豁免。
	if !strings.Contains(sql, "WHERE id = $1") {
		t.Fatal("exemption must be scoped to the cleared user id")
	}
}

// TestMarkUserReviewedSQL_OnlyStampsExemption 覆盖「只标记已复核」的副作用边界。
// 这个入口给「没有风险标记但想豁免自动扫描」或「已被手动禁用」的用户用，
// 一旦误带上 status/risk/balance 写入，就会把管理员手动禁用的账号复活。
func TestMarkUserReviewedSQL_OnlyStampsExemption(t *testing.T) {
	sql := markUserReviewedSQL

	for _, want := range []string{
		"SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL",
		"INSERT INTO user_risk_review_exemptions (user_id, reviewed_at)",
		"SELECT id, NOW() FROM valid",
		"ON CONFLICT (user_id) DO UPDATE SET reviewed_at = NOW()",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("mark-reviewed SQL missing %q", want)
		}
	}
	// 只盖章：不得复活账号、清风险标记、动余额或写任何流水。
	for _, banned := range []string{
		"UPDATE users",
		"status =",
		"risk_level",
		"risk_reasons",
		"balance",
		"logs",
	} {
		if strings.Contains(sql, banned) {
			t.Fatalf("mark-reviewed SQL must not touch account state or balance, found %q", banned)
		}
	}
}

// TestListUserIDsForRiskScanSQL_SkipsReviewedUsers 覆盖「已人工放行 / 已付费的用户不再被全量扫描标回」。
func TestListUserIDsForRiskScanSQL_SkipsReviewedUsers(t *testing.T) {
	sql := listUserIDsForRiskScanSQL

	for _, want := range []string{
		"user_risk_review_exemptions",
		"NOT EXISTS",
		"e.user_id = u.id",
		"FROM payment_orders p",
		"p.paid_at IS NOT NULL",
		"p.status IN ('PAID', 'RECHARGING', 'COMPLETED')",
		"p.order_type IN ('balance', 'subscription')",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("risk scan SQL missing exemption clause %q", want)
		}
	}
	// 分批游标、软删除过滤、LIMIT 一个都不能被豁免条件挤掉。
	for _, want := range []string{
		"u.deleted_at IS NULL",
		"u.id > $1",
		"ORDER BY u.id",
		"LIMIT $2",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("risk scan SQL missing batch contract %q", want)
		}
	}
	// 扫描只读取数据，绝不在这里写标记。
	if strings.Contains(sql, "UPDATE ") || strings.Contains(sql, "INSERT ") {
		t.Fatal("risk scan SQL must stay read-only")
	}
}
