package service

import (
	"context"
	"sync"
	"testing"
	"time"
)

// ---------------- 共享 IP 风险扫描单测（不依赖 DB / Redis） ----------------

// candidateCall 记录一次查询的参数，用于断言「两档合并为单次扫描」。
type candidateCall struct {
	shortMin    int
	shortWindow time.Duration
	longMin     int
	longWindow  time.Duration
}

// candidateResult 是 fake 按调用顺序吐出的双档结果（runOnce 现在只查一次）。
type candidateResult struct {
	shortIDs []int64
	longIDs  []int64
	err      error
}

type fakeSharedIPLister struct {
	queue []candidateResult
	calls []candidateCall
}

func (f *fakeSharedIPLister) ListSharedIPRiskCandidates(
	_ context.Context,
	shortMin int,
	shortWindow time.Duration,
	longMin int,
	longWindow time.Duration,
) ([]int64, []int64, error) {
	f.calls = append(f.calls, candidateCall{
		shortMin:    shortMin,
		shortWindow: shortWindow,
		longMin:     longMin,
		longWindow:  longWindow,
	})
	if len(f.queue) == 0 {
		return nil, nil, nil
	}
	r := f.queue[0]
	f.queue = f.queue[1:]
	return r.shortIDs, r.longIDs, r.err
}

// fakeClusterMarker 记录 MarkIPClusterAbuse 的调用。
type fakeClusterMarker struct {
	mu    sync.Mutex
	calls []clusterMarkCall
}

type clusterMarkCall struct {
	userIDs []int64
	reason  string
}

func (f *fakeClusterMarker) MarkIPClusterAbuse(_ context.Context, userIDs []int64, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, clusterMarkCall{userIDs: userIDs, reason: reason})
}

func (f *fakeClusterMarker) snapshot() []clusterMarkCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]clusterMarkCall, len(f.calls))
	copy(out, f.calls)
	return out
}

// TestSharedIPScan_SingleQueryDoubleTierParams 锁死「两档合并为一次查询」：
// 只扫一次 10 天窗口，快速档 1 天 ≥3、长期档 10 天 ≥5 作为参数传入。
// 改口径必须有意为之并同步本测试。
func TestSharedIPScan_SingleQueryDoubleTierParams(t *testing.T) {
	lister := &fakeSharedIPLister{queue: []candidateResult{{}}}
	marker := &fakeClusterMarker{}
	svc := NewSharedIPRiskScanService(lister, marker)

	svc.runOnce()

	if len(lister.calls) != 1 {
		t.Fatalf("expected exactly 1 merged query, got %d", len(lister.calls))
	}
	call := lister.calls[0]
	if call.shortMin != sharedIPRiskShortMinUsers || call.shortWindow != sharedIPRiskShortWindow {
		t.Fatalf("short tier = %d/%s, want %d/%s",
			call.shortMin, call.shortWindow, sharedIPRiskShortMinUsers, sharedIPRiskShortWindow)
	}
	if call.longMin != sharedIPRiskMinUsers || call.longWindow != sharedIPRiskWindow {
		t.Fatalf("long tier = %d/%s, want %d/%s",
			call.longMin, call.longWindow, sharedIPRiskMinUsers, sharedIPRiskWindow)
	}
}

// TestSharedIPScan_TierConstants 锁死双档常量（用户拍板 2026-11-20）。
func TestSharedIPScan_TierConstants(t *testing.T) {
	if sharedIPRiskShortWindow != 24*time.Hour {
		t.Fatalf("short window = %s, want 24h", sharedIPRiskShortWindow)
	}
	if sharedIPRiskShortMinUsers != 3 {
		t.Fatalf("short minUsers = %d, want 3", sharedIPRiskShortMinUsers)
	}
	if sharedIPRiskWindow != 10*24*time.Hour {
		t.Fatalf("long window = %s, want 10 days", sharedIPRiskWindow)
	}
	if sharedIPRiskMinUsers != 5 {
		t.Fatalf("long minUsers = %d, want 5", sharedIPRiskMinUsers)
	}
}

func newScanServiceForTest(lister *fakeSharedIPLister, marker *fakeClusterMarker) *SharedIPRiskScanService {
	return NewSharedIPRiskScanService(lister, marker)
}

// fakeExemptionCheck 供 IP 一致性相关测试复用。
type fakeExemptionCheck struct {
	exempt map[int64]bool
}

func (f *fakeExemptionCheck) IsExempt(_ context.Context, userID int64) bool {
	return f.exempt[userID]
}
func (f *fakeExemptionCheck) Invalidate(_ int64) {}

// TestSharedIPScan_ShortTierMarksSuspect 快速档命中 → 统一内核处置（suspect + 扣费）。
func TestSharedIPScan_ShortTierMarksSuspect(t *testing.T) {
	lister := &fakeSharedIPLister{queue: []candidateResult{
		{shortIDs: []int64{1, 2, 3}}, // 快速档命中
	}}
	marker := &fakeClusterMarker{}
	svc := newScanServiceForTest(lister, marker)

	svc.runOnce()

	calls := marker.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected 1 cluster mark call, got %d", len(calls))
	}
	if len(calls[0].userIDs) != 3 {
		t.Fatalf("expected 3 user IDs, got %d", len(calls[0].userIDs))
	}
	if calls[0].reason != sharedIPRiskReason {
		t.Fatalf("unexpected reason: %q", calls[0].reason)
	}
}

// TestSharedIPScan_LongTierMarksSuspect 长期档命中 → 统一内核处置。
func TestSharedIPScan_LongTierMarksSuspect(t *testing.T) {
	lister := &fakeSharedIPLister{queue: []candidateResult{
		{longIDs: []int64{7, 8}}, // 长期档命中
	}}
	marker := &fakeClusterMarker{}
	svc := newScanServiceForTest(lister, marker)

	svc.runOnce()

	calls := marker.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected 1 cluster mark call, got %d", len(calls))
	}
	if len(calls[0].userIDs) != 2 {
		t.Fatalf("expected 2 user IDs, got %d", len(calls[0].userIDs))
	}
}

func TestSharedIPScan_NoCandidatesIsNoop(t *testing.T) {
	lister := &fakeSharedIPLister{}
	marker := &fakeClusterMarker{}
	svc := newScanServiceForTest(lister, marker)

	svc.runOnce()

	if len(marker.snapshot()) != 0 {
		t.Fatal("no candidates must produce no marks")
	}
}

func TestSharedIPScan_ListFailureIsNoop(t *testing.T) {
	lister := &fakeSharedIPLister{queue: []candidateResult{
		{err: context.DeadlineExceeded},
	}}
	marker := &fakeClusterMarker{}
	svc := newScanServiceForTest(lister, marker)

	svc.runOnce() // 不应 panic

	if len(marker.snapshot()) != 0 {
		t.Fatal("list failure must not mark anyone")
	}
}
