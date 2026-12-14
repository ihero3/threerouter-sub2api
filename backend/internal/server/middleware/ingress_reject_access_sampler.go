package middleware

import (
	"sync"
	"time"
)

const (
	ingressRejectAccessLogLimit       = 20
	ingressRejectAccessLogWindow      = time.Second
	ingressRejectDroppedSummaryPeriod = 30 * time.Second

	// 单 IP 的访问日志预算：同一 IP 每分钟最多留 10 条被拒请求日志。
	//
	// 为什么在全局预算之外再加一层：线上实测一个零余额客户端以 10 req/s 死循环重试，
	// 24h 打出 7 万条 402/403、占全站日志量 88%。全局预算 20/s 对 10/s 的洪水
	// 完全不设防，等于没采样——所以必须按 IP 维度收紧。
	// 10/min 足够留下取证线索（前 10 条），剩余量由 ops_ingress_reject_aggregates 聚合。
	ingressRejectAccessLogPerIPLimit  = 10
	ingressRejectAccessLogPerIPWindow = time.Minute
	// 单 IP 窗口表容量上限：攻击者轮换 IP 时也不能让内存无界增长。
	ingressRejectAccessLogPerIPMaxEntries = 8192
)

type ingressRejectAccessSampler struct {
	mu            sync.Mutex
	limit         int
	window        time.Duration
	summaryPeriod time.Duration
	windowStart   time.Time
	emitted       int
	dropped       uint64
	lastSummary   time.Time

	perIPLimit   int
	perIPWindow  time.Duration
	perIPMaxSize int
	perIP        map[string]*ingressRejectIPWindow
}

type ingressRejectIPWindow struct {
	start   time.Time
	emitted int
}

func newIngressRejectAccessSampler(limit int, window, summaryPeriod time.Duration) *ingressRejectAccessSampler {
	return &ingressRejectAccessSampler{
		limit:         limit,
		window:        window,
		summaryPeriod: summaryPeriod,
		perIPLimit:    ingressRejectAccessLogPerIPLimit,
		perIPWindow:   ingressRejectAccessLogPerIPWindow,
		perIPMaxSize:  ingressRejectAccessLogPerIPMaxEntries,
		perIP:         make(map[string]*ingressRejectIPWindow, 64),
	}
}

// allow 保留原有语义：只看全局固定窗口预算（不区分来源）。
func (s *ingressRejectAccessSampler) allow(now time.Time) (allowed bool, droppedSummary uint64) {
	return s.allowFor(now, "")
}

// allowFor 同时应用「单 IP 预算」与「全局预算」。
// clientIP 为空时退化为纯全局预算（便于测试与无 IP 场景）。
func (s *ingressRejectAccessSampler) allowFor(now time.Time, clientIP string) (allowed bool, droppedSummary uint64) {
	if s == nil || s.limit <= 0 || s.window <= 0 {
		return false, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if clientIP != "" && !s.allowIPLocked(now, clientIP) {
		return false, s.countDroppedLocked(now)
	}

	if s.windowStart.IsZero() || now.Sub(s.windowStart) >= s.window || now.Before(s.windowStart) {
		s.windowStart = now
		s.emitted = 0
	}
	if s.emitted < s.limit {
		s.emitted++
		return true, 0
	}
	return false, s.countDroppedLocked(now)
}

// allowIPLocked 判断该 IP 在当前窗口内是否还有日志预算。调用方需持有锁。
func (s *ingressRejectAccessSampler) allowIPLocked(now time.Time, clientIP string) bool {
	if s.perIPLimit <= 0 || s.perIPWindow <= 0 {
		return true
	}
	entry, ok := s.perIP[clientIP]
	if !ok || now.Sub(entry.start) >= s.perIPWindow || now.Before(entry.start) {
		if !ok && s.perIPMaxSize > 0 && len(s.perIP) >= s.perIPMaxSize {
			// 表满：先清过期项；仍然满就放弃这条 IP 的独立预算（退化为全局预算），
			// 宁可少一次优化，也不让内存被轮换 IP 撑爆。
			s.sweepIPLocked(now)
			if len(s.perIP) >= s.perIPMaxSize {
				return true
			}
		}
		s.perIP[clientIP] = &ingressRejectIPWindow{start: now, emitted: 1}
		return true
	}
	if entry.emitted >= s.perIPLimit {
		return false
	}
	entry.emitted++
	return true
}

// sweepIPLocked 清理已过期的 IP 窗口。调用方需持有锁。
func (s *ingressRejectAccessSampler) sweepIPLocked(now time.Time) {
	for key, entry := range s.perIP {
		if now.Sub(entry.start) >= s.perIPWindow {
			delete(s.perIP, key)
		}
	}
}

// countDroppedLocked 累加丢弃计数，并按周期返回一次汇总值。调用方需持有锁。
func (s *ingressRejectAccessSampler) countDroppedLocked(now time.Time) uint64 {
	s.dropped++
	if s.summaryPeriod > 0 && (s.lastSummary.IsZero() || now.Sub(s.lastSummary) >= s.summaryPeriod) {
		dropped := s.dropped
		s.dropped = 0
		s.lastSummary = now
		return dropped
	}
	return 0
}

var globalIngressRejectAccessSampler = newIngressRejectAccessSampler(
	ingressRejectAccessLogLimit,
	ingressRejectAccessLogWindow,
	ingressRejectDroppedSummaryPeriod,
)
