package service

import (
	"context"
	"strings"
	"testing"
)

// countSuspectWarn 统计文本日志中「threshold client ips」这条 WARN 出现的次数。
func countSuspectWarn(logs string) int {
	n := 0
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, "user marked suspect: threshold client ips") && strings.Contains(line, "level=WARN") {
			n++
		}
	}
	return n
}

// TestCheckUser_SuspectWarnOnlyOnNewEvidence 锁定 7118/7120 工单的修复：
// suspect 只升不降，同一账号在窗口内每次请求都会命中 CheckUser，但只有第一次
// （真的新增证据）该记 WARN；后续重复命中降级 DEBUG，避免日志刷屏。
// 拦截行为本身不变——每次命中仍然返回 violation 中断请求。
func TestCheckUser_SuspectWarnOnlyOnNewEvidence(t *testing.T) {
	buf := captureDebugLogs(t)
	cache := &fakeIPConsistencyCache{ips: []string{"1.1.1.1", "2.2.2.2", "3.3.3.3"}}
	marker := &fakeNewUserRiskMarker{dedupe: true}
	svc := NewIPConsistencyService(cache, enabledSettings(600))
	svc.SetNewUserRiskMarker(marker)

	ctx := context.Background()

	// 第一次命中：新证据 → WARN + audit=true。
	if v := svc.CheckUser(ctx, 42, "user", "3.3.3.3"); v == nil {
		t.Fatal("first hit must still block the request")
	}
	logs := buf.String()
	if got := countSuspectWarn(logs); got != 1 {
		t.Fatalf("first hit must emit exactly one WARN, got %d in:\n%s", got, logs)
	}
	if !strings.Contains(logs, "new_evidence=true") || !strings.Contains(logs, "audit=true") {
		t.Fatalf("new evidence must be marked audit=true:\n%s", logs)
	}

	// 第二、三次命中：无新证据 → 不再 WARN，但仍返回 violation。
	for i := 0; i < 2; i++ {
		if v := svc.CheckUser(ctx, 42, "user", "3.3.3.3"); v == nil {
			t.Fatalf("repeat hit #%d must still block the request", i+1)
		}
	}
	logs = buf.String()
	if got := countSuspectWarn(logs); got != 1 {
		t.Fatalf("repeat hits must not emit extra WARN, got %d in:\n%s", got, logs)
	}
	if !strings.Contains(logs, "new_evidence=false") {
		t.Fatalf("repeat hits must be visible as DEBUG with new_evidence=false:\n%s", logs)
	}
	if len(marker.calls) != 3 {
		t.Fatalf("marker should still be called on every hit (only logging is throttled), got %d", len(marker.calls))
	}
}

// TestCheckUser_SuspectWarnFallbackWhenNoMarker 未注入 marker 时无法判断是否新证据，
// 保持原行为（每次 WARN），避免丢日志。
func TestCheckUser_SuspectWarnFallbackWhenNoMarker(t *testing.T) {
	buf := captureDebugLogs(t)
	cache := &fakeIPConsistencyCache{ips: []string{"1.1.1.1", "2.2.2.2", "3.3.3.3"}}
	svc := NewIPConsistencyService(cache, enabledSettings(600))

	ctx := context.Background()
	svc.CheckUser(ctx, 42, "user", "3.3.3.3")
	svc.CheckUser(ctx, 42, "user", "3.3.3.3")

	if got := countSuspectWarn(buf.String()); got != 2 {
		t.Fatalf("without marker every hit must warn (fail-safe), got %d", got)
	}
}
