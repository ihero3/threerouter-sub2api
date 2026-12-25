package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// 异步视频创建端在途预留的「异步引用」释放：任务写库成功 → 终态写点归还；
// 重复登记 / 重复释放都幂等（只归还一次引用）。

func TestMediaTaskService_RegisterInflightRelease_Idempotent(t *testing.T) {
	svc := &MediaTaskService{logger: zap.NewNop()}
	var called atomic.Int32
	release := func() { called.Add(1) }
	svc.RegisterInflightRelease("vid_1", release)
	svc.RegisterInflightRelease("vid_1", release) // same release, no-op

	// 未登记的 local 不存在时不 panic。
	svc.ReleaseInflightFor("vid_unknown")

	svc.ReleaseInflightFor("vid_1")
	svc.ReleaseInflightFor("vid_1") // 已释放，no-op
	require.Equal(t, int32(1), called.Load())

	// 释放后再次登记同一个 local 会重新进入登记表（新引用语义），但释放仍只由调用方负责：
	// 这里只验证「已释放后不会因为再次登记而自动再次调用」。
	svc.RegisterInflightRelease("vid_1", release)
	require.Equal(t, int32(1), called.Load())
	svc.ReleaseInflightFor("vid_1")
	require.Equal(t, int32(2), called.Load())
}

func TestMediaTaskService_ReleaseInflightFor_OnTerminalStatus(t *testing.T) {
	repo := &fakeMediaTaskRepoForWait{record: &MediaTaskRecord{LocalID: "vid_2", UserID: 1, Status: "processing"}}
	svc := &MediaTaskService{mediaTaskRepo: repo, logger: zap.NewNop()}
	var called atomic.Int32
	svc.RegisterInflightRelease("vid_2", func() { called.Add(1) })

	// 走终态写点：record 已是 processing 且超时 → PollTask 命中超时兜底 → UpdateStatusIfProcessing claimed=true。
	record := &MediaTaskRecord{
		ID:        1,
		LocalID:   "vid_2",
		UserID:    1,
		Status:    "processing",
		MediaKind: MediaKindVideo,
		CreatedAt: time.Now().Add(-(maxMediaTaskDurationBeforeFail + time.Minute)),
	}
	require.NoError(t, svc.PollTask(context.Background(), record))
	require.Equal(t, int32(1), called.Load(), "终态写点必须归还异步引用")
}
