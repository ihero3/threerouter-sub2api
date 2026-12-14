package handler

import (
	"sync"
	"time"
)

// balanceCircuitBreaker 对「短时间内连续余额不足」的 API Key 做进程内熔断。
//
// 背景：线上存在单个账号余额耗尽后仍以每秒级频率重试的情况，每个请求都会完整
// 走完安全审计、内容审核与计费资格校验并写多条日志，却必然失败。这里在进入审计
// 链路之前直接短路，避免无效计算与日志放大。
//
// 只做进程内状态：多实例部署时各实例独立判断，最坏情况是各实例都熔断一次，
// 不会漏放；状态表有上限并随窗口过期回收，不引入额外 Redis 依赖。
const (
	balanceBreakerThreshold  = 20               // 统计窗口内连续余额不足次数阈值
	balanceBreakerWindow     = 10 * time.Minute // 统计窗口
	balanceBreakerCooldown   = 5 * time.Minute  // 熔断持续时长
	balanceBreakerMaxEntries = 4096             // 状态表上限，防止内存无界增长
)

type balanceBreakerState struct {
	failures     int
	lastFailure  time.Time
	blockedUntil time.Time
}

type balanceCircuitBreaker struct {
	mu     sync.Mutex
	states map[int64]*balanceBreakerState
}

func newBalanceCircuitBreaker() *balanceCircuitBreaker {
	return &balanceCircuitBreaker{states: make(map[int64]*balanceBreakerState)}
}

// tripped 报告该 API Key 是否处于熔断期。
func (b *balanceCircuitBreaker) tripped(keyID int64) bool {
	if b == nil || keyID <= 0 {
		return false
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.states[keyID]
	if !ok {
		return false
	}
	if now.After(st.blockedUntil) {
		if now.Sub(st.lastFailure) > balanceBreakerWindow {
			delete(b.states, keyID)
		}
		return false
	}
	return true
}

// recordInsufficient 记录一次余额不足；窗口内达到阈值后开启熔断。
func (b *balanceCircuitBreaker) recordInsufficient(keyID int64) {
	if b == nil || keyID <= 0 {
		return
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.states) >= balanceBreakerMaxEntries {
		b.evictLocked(now)
	}
	st, ok := b.states[keyID]
	if !ok {
		if len(b.states) >= balanceBreakerMaxEntries {
			return
		}
		st = &balanceBreakerState{}
		b.states[keyID] = st
	}
	if now.Sub(st.lastFailure) > balanceBreakerWindow {
		st.failures = 0
	}
	st.failures++
	st.lastFailure = now
	if st.failures >= balanceBreakerThreshold {
		st.blockedUntil = now.Add(balanceBreakerCooldown)
	}
}

// reset 在计费资格校验通过后清除失败计数。
func (b *balanceCircuitBreaker) reset(keyID int64) {
	if b == nil || keyID <= 0 {
		return
	}
	b.mu.Lock()
	delete(b.states, keyID)
	b.mu.Unlock()
}

// evictLocked 清理已过窗口且不在熔断期的状态；调用方必须持有锁。
func (b *balanceCircuitBreaker) evictLocked(now time.Time) {
	for id, st := range b.states {
		if now.After(st.blockedUntil) && now.Sub(st.lastFailure) > balanceBreakerWindow {
			delete(b.states, id)
		}
	}
}
