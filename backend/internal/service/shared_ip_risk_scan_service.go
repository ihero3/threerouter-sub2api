package service

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// 共享 IP 风险周期扫描（B4/B5 合并后的周期触发端）。
//
// 与 IP 一致性风控（一个用户用了几个 IP）是两个正交维度：
//   - IP 一致性：按用户维度统计窗口内客户端 IP 数，命中打 suspect / 扣钱；
//   - 本扫描：按 IP 维度统计窗口内关联的不同用户数（注册 IP + 使用 IP 合并口径），
//     分两档处置（用户拍板 2026-11-20）：
//       1) 快速档：1 天窗口内同 IP ≥3 用户 → 统一内核处置；
//       2) 长期档：10 天窗口内同 IP ≥5 用户 → 统一内核处置
//          （与管理端展示口径 GetSharedUsageIPs 的 ≥5 对齐）。
//
//   2026-12-04 起 B4（注册 IP 关联）与本服务合并为统一内核：
//   打标、扣费、豁免全部由 IPConsistencyService.MarkIPClusterAbuse 统一处理，
//   共用幂等键 ipguard:ip-cluster-penalty:<userID>，消除重复扣费。
//   2026-12-14 起两档合并为一次查询：只扫一次 10 天窗口，用条件聚合同时算出
//   24h 与 10d 两档人数，避免每轮两条全表扫描。
//
// 阈值：
//   - 快速档 sharedIPRiskShortMinUsers = 3 / 1 天；长期档 sharedIPRiskMinUsers = 5 / 10 天。
//   - 打标走「只升不降」，两档均打 suspect（不再写 abnormal 自动禁用）。
//
// 幂等与安全：
//   - 多实例用 leader 锁选主，避免 N 份全表扫描；
//   - 扣费与邮件由统一内核的 24h 冷却幂等键保证不重复；
//   - DB / 缓存异常一律 fail-open：只记日志，绝不阻断业务。

const (
	sharedIPRiskScanInterval = 10 * time.Minute
	// sharedIPRiskScanTimeout 单轮扫描的整体超时，须小于 leader 锁 TTL。
	sharedIPRiskScanTimeout = 4 * time.Minute
	// sharedIPRiskLeaderLockKey / TTL 保证多实例只有一个跑全表扫描。
	sharedIPRiskLeaderLockKey = "shared_ip:risk:scan:leader"
	sharedIPRiskLeaderLockTTL = 6 * time.Minute
	// sharedIPRiskShortMinUsers / sharedIPRiskShortWindow 快速档：1 天窗口内同 IP ≥3 用户。
	// 抓「短时间批量注册+共用出口 IP」的团伙；窗口收紧到 1 天避免慢速共享误伤 NAT。
	sharedIPRiskShortMinUsers = 3
	sharedIPRiskShortWindow   = 24 * time.Hour
	// sharedIPRiskMinUsers / sharedIPRiskWindow 长期档：10 天窗口内同 IP ≥5 用户。
	// 与管理端展示口径 GetSharedUsageIPs（≥5）一致；命中打 suspect（2026-11-21 起
	// 不再打 abnormal 自动禁用）。
	sharedIPRiskMinUsers = 5
	// sharedIPRiskWindow 统计窗口：与 GetSharedUsageIPs 的展示口径一致（10 天）。
	// 最近一次调整：180→10 天，缩短窗口以减少公司/NAT 长期累积命中。
	sharedIPRiskWindow = 10 * 24 * time.Hour
	// sharedIPRiskReason 写入 risk_reasons 的原因码（两档共用，level 区分处置档位）。
	sharedIPRiskReason = "shared_ip_abuse"
)

// SharedIPUserLister 一次扫描返回快速档与长期档命中的用户 ID 集合（由 *usageLogRepository 实现）。
// B4/B5 统一使用合并口径（注册 IP + 使用 IP）；两档共用同一次 10 天窗口扫描。
type SharedIPUserLister interface {
	ListSharedIPRiskCandidates(ctx context.Context, shortMin int, shortWindow time.Duration, longMin int, longWindow time.Duration) (shortIDs, longIDs []int64, err error)
}

// SharedIPRiskScanService 周期扫描服务。
type SharedIPRiskScanService struct {
	userLister    SharedIPUserLister
	clusterMarker IPClusterAbuseMarker

	interval   time.Duration
	stopCh     chan struct{}
	stopOnce   sync.Once
	wg         sync.WaitGroup
	instanceID string

	lockCache LeaderLockCache
	db        *sql.DB
}

// NewSharedIPRiskScanService 创建扫描服务。依赖缺失时对应能力静默跳过、不影响主循环。
func NewSharedIPRiskScanService(
	lister SharedIPUserLister,
	clusterMarker IPClusterAbuseMarker,
) *SharedIPRiskScanService {
	return &SharedIPRiskScanService{
		userLister:    lister,
		clusterMarker: clusterMarker,
		interval:      sharedIPRiskScanInterval,
		stopCh:        make(chan struct{}),
		instanceID:    uuid.NewString(),
	}
}

// SetLeaderLock 注入多实例协调后端（cache 优先，db advisory 兜底）。
func (s *SharedIPRiskScanService) SetLeaderLock(cache LeaderLockCache, db *sql.DB) {
	if s == nil {
		return
	}
	s.lockCache = cache
	s.db = db
}

// Start 启动周期扫描。首轮立即执行一次，随后按 interval 触发。
func (s *SharedIPRiskScanService) Start() {
	if s == nil || s.userLister == nil || s.interval <= 0 {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		s.runOnce()
		for {
			select {
			case <-ticker.C:
				s.runOnce()
			case <-s.stopCh:
				return
			}
		}
	}()
}

// Stop 停止扫描并等待在途的一轮结束。
func (s *SharedIPRiskScanService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() { close(s.stopCh) })
	s.wg.Wait()
}

func (s *SharedIPRiskScanService) runOnce() {
	ctx, cancel := context.WithTimeout(context.Background(), sharedIPRiskScanTimeout)
	defer cancel()

	release, acquired := tryAcquireSingletonLeaderLock(ctx, s.lockCache, s.db, sharedIPRiskLeaderLockKey, s.instanceID, sharedIPRiskLeaderLockTTL)
	if !acquired {
		return
	}
	defer release()

	// 单次查询同时算出快速档（1 天 ≥3）与长期档（10 天 ≥5），只扫一次 10 天窗口。
	shortIDs, longIDs, err := s.userLister.ListSharedIPRiskCandidates(ctx,
		sharedIPRiskShortMinUsers, sharedIPRiskShortWindow,
		sharedIPRiskMinUsers, sharedIPRiskWindow)
	if err != nil {
		slog.Warn("shared ip risk scan: list candidates failed", "audit", true, "error", err)
		return
	}
	s.markTier(ctx, shortIDs, "short", sharedIPRiskShortMinUsers, sharedIPRiskShortWindow)
	s.markTier(ctx, longIDs, "long", sharedIPRiskMinUsers, sharedIPRiskWindow)
}

// markTier 处置单档命中用户（打标、扣费、豁免全部由 MarkIPClusterAbuse 统一处理）。
func (s *SharedIPRiskScanService) markTier(ctx context.Context, ids []int64, tier string, minUsers int, window time.Duration) {
	if len(ids) == 0 {
		return
	}
	if s.clusterMarker != nil {
		s.clusterMarker.MarkIPClusterAbuse(ctx, ids, sharedIPRiskReason)
	}
	slog.Info("shared ip risk scan tier completed",
		"audit", true,
		"tier", tier,
		"candidates", len(ids),
		"min_users", minUsers,
		"window", window.String(),
	)
}
