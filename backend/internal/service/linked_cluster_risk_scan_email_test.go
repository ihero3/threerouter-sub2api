package service

import (
	"context"
	"testing"
	"time"
)

// 本文件锁定团伙扫描的邮件场景口径：命中「关联账号集群」时必须走 cluster 文案，
// 绝不能复用「邀请行为异常」文案——后者曾让 2242195115@qq.com 误以为系统乱发邮件。

type fakeClusterNodes struct {
	nodes []RecentRegistrationIP
	err   error
}

func (f *fakeClusterNodes) ListRecentRegistrationIPs(_ context.Context, _ time.Time) ([]RecentRegistrationIP, error) {
	return f.nodes, f.err
}

type fakeClusterUsedIPs struct {
	ips map[int64]string
	err error
}

func (f *fakeClusterUsedIPs) GetLatestUsedIPByUserIDs(_ context.Context, _ []int64) (map[int64]string, error) {
	return f.ips, f.err
}

type fakeClusterMarkWriter struct {
	marks []UserRiskMark
}

func (f *fakeClusterMarkWriter) BumpUserRiskMarksBatch(_ context.Context, marks []UserRiskMark) {
	f.marks = append(f.marks, marks...)
}

func TestLinkedClusterScan_UsesClusterRiskEmailNotInvite(t *testing.T) {
	now := time.Now()
	// 三个新号共享注册 IP，命中连通分量阈值 → 团伙扫描会发邮件。
	nodes := []RecentRegistrationIP{
		{UserID: 7118, RegisterIP: "155.254.104.139", CreatedAt: now},
		{UserID: 7120, RegisterIP: "155.254.104.139", CreatedAt: now},
		{UserID: 7121, RegisterIP: "155.254.104.139", CreatedAt: now},
	}
	notifier := &fakeInviteRiskEmailSender{}
	penalty := &fakePenalty{}
	marker := &fakeClusterMarkWriter{}

	svc := NewLinkedClusterRiskScanService(
		&fakeClusterNodes{nodes: nodes},
		&fakeClusterUsedIPs{ips: map[int64]string{}},
		marker,
		penalty,
		&fakeRiskExemption{},
		penaltySettings(),
	)
	svc.SetAffiliateNotifier(notifier)

	// 没有 leader lock backend 时 runOnce 直接放行，同步完成整个扫描。
	svc.runOnce()

	clusterIDs, clusterDedupe := notifier.clusterSnapshot()
	if len(clusterIDs) != 3 {
		t.Fatalf("cluster email must be sent to all 3 candidates, got %v", clusterIDs)
	}
	for _, want := range []int64{7118, 7120, 7121} {
		found := false
		for _, id := range clusterIDs {
			if id == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("cluster email missing user %d in %v", want, clusterIDs)
		}
	}
	if len(clusterDedupe) != 1 || !clusterDedupe[0] {
		t.Fatalf("cluster email must be deduped (24h), got %v", clusterDedupe)
	}

	if inviteIDs, _ := notifier.snapshot(); len(inviteIDs) != 0 {
		t.Fatalf("linked cluster scan must not send invite-risk email, got %v", inviteIDs)
	}

	if len(marker.marks) != 3 {
		t.Fatalf("all 3 candidates must be marked suspect, got %d", len(marker.marks))
	}
	for _, m := range marker.marks {
		if m.Level != AffiliateRiskLevelSuspect {
			t.Fatalf("cluster marks must be suspect, got %q", m.Level)
		}
	}
}
