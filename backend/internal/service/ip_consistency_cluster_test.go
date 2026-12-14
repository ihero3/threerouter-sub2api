package service

import (
	"context"
	"sync"
	"testing"
	"time"
)

// ---------------- 团伙风险批量处置（MarkIPClusterAbuse）测试 ----------------

type fakeBatchRiskMarker struct {
	mu          sync.Mutex
	batchCalls  [][]int64
	singleCalls []int64
}

func (f *fakeBatchRiskMarker) MarkUserRisk(_ context.Context, userID int64, _ string, _ []string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.singleCalls = append(f.singleCalls, userID)
	return true
}

func (f *fakeBatchRiskMarker) MarkUserRiskBatch(_ context.Context, userIDs []int64, _ string, _ []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batchCalls = append(f.batchCalls, append([]int64(nil), userIDs...))
}

func (f *fakeBatchRiskMarker) snapshot() ([][]int64, []int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	batches := make([][]int64, len(f.batchCalls))
	copy(batches, f.batchCalls)
	singles := append([]int64(nil), f.singleCalls...)
	return batches, singles
}

type fakeBatchExemptionCheck struct {
	exempt map[int64]bool
}

func (f *fakeBatchExemptionCheck) IsExempt(_ context.Context, userID int64) bool {
	return f.exempt[userID]
}

func (f *fakeBatchExemptionCheck) Invalidate(_ int64) {}

func (f *fakeBatchExemptionCheck) ExcludeExempt(_ context.Context, userIDs []int64) []int64 {
	out := make([]int64, 0, len(userIDs))
	for _, id := range userIDs {
		if f.exempt[id] {
			continue
		}
		out = append(out, id)
	}
	return out
}

// TestMarkIPClusterAbuse_BatchesExcludesAndDedupes 锁定批量语义：
// 去重 + 过滤非法 ID、一次批量写 suspect、批量豁免（付费/复核用户不处罚）。
func TestMarkIPClusterAbuse_BatchesExcludesAndDedupes(t *testing.T) {
	svc := NewIPConsistencyService(&fakeIPConsistencyCache{}, penaltySettings())
	marker := &fakeBatchRiskMarker{}
	svc.SetNewUserRiskMarker(marker)
	svc.SetRiskExemptionChecker(&fakeBatchExemptionCheck{exempt: map[int64]bool{2: true}})

	svc.MarkIPClusterAbuse(context.Background(), []int64{1, 2, 2, 0, -1, 3}, "shared_ip_abuse")

	batches, singles := marker.snapshot()
	if len(singles) != 0 {
		t.Fatalf("batch marker must be used instead of per-user writes, got %v", singles)
	}
	if len(batches) != 1 {
		t.Fatalf("expected exactly one batch mark call, got %d", len(batches))
	}
	want := []int64{1, 3}
	if len(batches[0]) != len(want) || batches[0][0] != want[0] || batches[0][1] != want[1] {
		t.Fatalf("batch payload = %v, want %v (deduped, exempt user excluded)", batches[0], want)
	}
}

// TestMarkIPClusterAbuse_ChunksLargeBatches 锁定单批上限：超过 batchSize 的候选按批滚动，
// 避免把一次扫描的全部候选塞进一条 SQL。
func TestMarkIPClusterAbuse_ChunksLargeBatches(t *testing.T) {
	svc := NewIPConsistencyService(&fakeIPConsistencyCache{}, penaltySettings())
	marker := &fakeBatchRiskMarker{}
	svc.SetNewUserRiskMarker(marker)

	ids := make([]int64, ipClusterAbuseBatchSize+10)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	svc.MarkIPClusterAbuse(context.Background(), ids, "shared_ip_abuse")

	batches, _ := marker.snapshot()
	if len(batches) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(batches))
	}
	if len(batches[0]) != ipClusterAbuseBatchSize || len(batches[1]) != 10 {
		t.Fatalf("unexpected chunk sizes: %d / %d", len(batches[0]), len(batches[1]))
	}
}

// TestMarkIPClusterAbuse_ClaimsPenaltyPerUser 扣费仍逐个走 24h 幂等键（不能因为批量而合并成一个键）。
func TestMarkIPClusterAbuse_ClaimsPenaltyPerUser(t *testing.T) {
	svc := NewIPConsistencyService(&fakeIPConsistencyCache{}, penaltySettings())
	svc.SetNewUserRiskMarker(&fakeBatchRiskMarker{})
	locker := &fakePenaltyLocker{}
	svc.SetPenaltyService(&fakePenalty{started: make(chan struct{}, 4)}, locker)

	svc.MarkIPClusterAbuse(context.Background(), []int64{41, 42}, "shared_ip_abuse")

	deadline := time.After(3 * time.Second)
	for {
		if calls, _, _, ttl := locker.snapshot(); calls == 2 {
			if ttl != 24*time.Hour {
				t.Fatalf("penalty cooldown changed unexpectedly: %s", ttl)
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("expected one penalty claim per user")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// TestMarkIPClusterAbuseAsync_DoesNotBlock 存量回溯补打标必须异步，注册请求不能等它跑完。
func TestMarkIPClusterAbuseAsync_DoesNotBlock(t *testing.T) {
	svc := NewIPConsistencyService(&fakeIPConsistencyCache{}, penaltySettings())
	marker := &fakeBatchRiskMarker{}
	svc.SetNewUserRiskMarker(marker)

	svc.MarkIPClusterAbuseAsync(context.Background(), []int64{9}, "registration_ip_correlation")

	deadline := time.After(3 * time.Second)
	for {
		if batches, _ := marker.snapshot(); len(batches) == 1 {
			if len(batches[0]) != 1 || batches[0][0] != 9 {
				t.Fatalf("unexpected async batch payload: %v", batches[0])
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("async mark did not run")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
