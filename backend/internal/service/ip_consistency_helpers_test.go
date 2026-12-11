package service

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
)

// 本文件放 IP 一致性相关测试共用的桩。2026-12-11 删除新用户首用规则时，
// 原定义在该规则专属测试文件里，被多个其它测试复用，故提到公共文件。

type fakeNewUserRiskMarker struct {
	calls []struct {
		userID  int64
		level   string
		reasons []string
	}
	// dedupe=true 模拟生产「只升不降」：同一用户第二次起返回 false（无新证据）。
	dedupe bool
	seen   map[int64]struct{}
}

func (f *fakeNewUserRiskMarker) MarkUserRisk(_ context.Context, userID int64, level string, reasons []string) bool {
	f.calls = append(f.calls, struct {
		userID  int64
		level   string
		reasons []string
	}{userID: userID, level: level, reasons: reasons})
	if !f.dedupe {
		return true
	}
	if f.seen == nil {
		f.seen = make(map[int64]struct{})
	}
	if _, ok := f.seen[userID]; ok {
		return false
	}
	f.seen[userID] = struct{}{}
	return true
}

// syncBuffer 并发安全的日志缓冲区：处罚走 goroutine，日志写入与断言可能交错。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureDebugLogs 临时把默认 slog handler 换成写入缓冲区的 debug handler。
func captureDebugLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}
