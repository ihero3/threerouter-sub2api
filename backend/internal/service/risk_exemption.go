package service

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// 全局自动风控豁免检查器。
//
// 用户命中以下任一条件时，跳过一切自动处罚（自动标注异常、扣减余额、自动禁用）：
//   - 充过值/支付过（payment_orders 真实支付成功 = 真实付费支持者；口径与
//     HasPaidRecharge 一致：paid_at 非空 + PAID/RECHARGING/COMPLETED + 余额充值/
//     订阅购买，兑换码、管理员调账、邀请返利提现不算）
//   - 已人工复核放行（user_risk_review_exemptions，迁移 253）
//   - IP 白名单（IPConsistencySettings.WhitelistUserIDs / WhitelistIPs）
//
// 提过工单（users.ticket_flag / tickets）不再是豁免条件：工单是任何人都能提交的
// 动作，不能作为逃避一切自动处罚的凭据。
//
// 白名单判断本就在 IPConsistencyService.CheckUser 内用进程内设置缓存完成、零 DB，
// 本检查器只负责需要查库的前两项（充值付费 / 复核豁免），
// 并用进程内 TTL 缓存兜住鉴权热路径：一个用户在 TTL 内最多查一次库，绝不让豁免
// 判断拖慢每个 API 请求。两项用 OR 合并为一次 DB 往返（isRiskExemptByIDSQL）。
//
// 失效语义：
//   - 管理端 AdminReviewUserRisk、支付充值自动解封成功后主动 Invalidate，立即生效；
//   - 缓存过期（TTL）自然淘汰；
//   - DB / 缓存异常一律 fail-open 视作「不豁免」——风控判定链路不能反过来把
//     扣减/禁用判断整条短路掉；豁免是「额外放行」，缺数据时回到原有处罚逻辑更安全。
//     （注意与 ip_consistency 的 Redis fail-open 不同：那里放行是为了不误伤，
//     这里若 fail-open 成「豁免」会让本该处罚的用户永久逃逸，方向相反。）

const (
	riskExemptionCacheTTL = 30 * time.Second
	// Each process holds its own user set; cap the cache so one-off users cannot grow it indefinitely.
	riskExemptionCacheMaxEntries = 16384
)

// RiskExemptionRepository 供豁免检查器查询 DB 的窄接口。
type RiskExemptionRepository interface {
	IsRiskExemptByID(ctx context.Context, id int64) (bool, error)
}

// RiskExemptionBatchRepository 批量豁免查询（由 *userRepository 实现，可选能力）。
// 未实现时批量路径回退逐用户 IsRiskExemptByID。
type RiskExemptionBatchRepository interface {
	// ListRiskExemptUserIDs 返回 ids 中命中豁免的用户集合。
	ListRiskExemptUserIDs(ctx context.Context, ids []int64) (map[int64]struct{}, error)
}

// RiskExemptionChecker 全局自动风控豁免检查器（并发安全）。
type RiskExemptionChecker struct {
	repo RiskExemptionRepository
	ttl  time.Duration

	mu    sync.RWMutex
	cache map[int64]riskExemptionEntry
}

type riskExemptionEntry struct {
	exempt    bool
	expiresAt time.Time
}

// NewRiskExemptionChecker 创建豁免检查器。ttl<=0 时用默认值。
func NewRiskExemptionChecker(repo RiskExemptionRepository, ttl time.Duration) *RiskExemptionChecker {
	if ttl <= 0 {
		ttl = riskExemptionCacheTTL
	}
	return &RiskExemptionChecker{repo: repo, ttl: ttl, cache: make(map[int64]riskExemptionEntry)}
}

// IsExempt 判断用户是否命中充值付费 / 复核放行豁免。
// 命中缓存直接返回；未命中查一次库并写缓存。异常一律 fail-open 为「不豁免」。
func (c *RiskExemptionChecker) IsExempt(ctx context.Context, userID int64) bool {
	if c == nil || c.repo == nil || userID <= 0 {
		return false
	}
	c.mu.RLock()
	entry, ok := c.cache[userID]
	c.mu.RUnlock()
	if ok && time.Now().Before(entry.expiresAt) {
		return entry.exempt
	}

	exempt, err := c.repo.IsRiskExemptByID(ctx, userID)
	if err != nil {
		slog.Warn("risk exemption check failed, fail-open to not exempt",
			"audit", true, "user_id", userID, "error", err)
		return false
	}

	c.mu.Lock()
	// 只覆盖未命中或已过期的项；并发回源时后来者不抢占更新鲜的结果。
	if cur, exists := c.cache[userID]; !exists || !time.Now().Before(cur.expiresAt) {
		if !exists && len(c.cache) >= riskExemptionCacheMaxEntries {
			c.evictExpiredOrOverflowLocked()
		}
		c.cache[userID] = riskExemptionEntry{exempt: exempt, expiresAt: time.Now().Add(c.ttl)}
	}
	c.mu.Unlock()
	return exempt
}

// evictExpiredOrOverflowLocked keeps the cache bounded under rapid user churn.
// Every entry has the same cache value semantics, so arbitrary overflow eviction is safe.
func (c *RiskExemptionChecker) evictExpiredOrOverflowLocked() {
	now := time.Now()
	for id, entry := range c.cache {
		if !now.Before(entry.expiresAt) {
			delete(c.cache, id)
		}
	}
	for id := range c.cache {
		if len(c.cache) < riskExemptionCacheMaxEntries {
			break
		}
		delete(c.cache, id)
	}
}

// ExcludeExempt 批量返回未被豁免（仍需处置）的用户子集。
// 先命中进程内缓存，未命中的用一条批量 SQL 查库并回填缓存；查询失败按「不豁免」
// fail-open，与 IsExempt 的单用户语义完全一致。
func (c *RiskExemptionChecker) ExcludeExempt(ctx context.Context, userIDs []int64) []int64 {
	if len(userIDs) == 0 {
		return nil
	}
	if c == nil || c.repo == nil {
		return userIDs
	}

	now := time.Now()
	exempt := make(map[int64]bool, len(userIDs))
	misses := make([]int64, 0, len(userIDs))

	c.mu.RLock()
	for _, id := range userIDs {
		if id <= 0 {
			continue
		}
		if entry, ok := c.cache[id]; ok && now.Before(entry.expiresAt) {
			exempt[id] = entry.exempt
			continue
		}
		misses = append(misses, id)
	}
	c.mu.RUnlock()

	if len(misses) > 0 {
		if batchRepo, ok := c.repo.(RiskExemptionBatchRepository); ok {
			found, err := batchRepo.ListRiskExemptUserIDs(ctx, misses)
			if err != nil {
				slog.Warn("batch risk exemption check failed, fail-open to not exempt",
					"audit", true, "users", len(misses), "error", err)
			} else {
				c.mu.Lock()
				if len(c.cache)+len(misses) >= riskExemptionCacheMaxEntries {
					c.evictExpiredOrOverflowLocked()
				}
				for _, id := range misses {
					_, isExempt := found[id]
					exempt[id] = isExempt
					c.cache[id] = riskExemptionEntry{exempt: isExempt, expiresAt: now.Add(c.ttl)}
				}
				c.mu.Unlock()
			}
		} else {
			for _, id := range misses {
				exempt[id] = c.IsExempt(ctx, id)
			}
		}
	}

	out := make([]int64, 0, len(userIDs))
	for _, id := range userIDs {
		if id <= 0 || exempt[id] {
			continue
		}
		out = append(out, id)
	}
	return out
}

// Invalidate 主动失效某用户的豁免缓存。管理端人工复核放行后调用，立即生效（工单标记不影响豁免）。
func (c *RiskExemptionChecker) Invalidate(userID int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	delete(c.cache, userID)
	c.mu.Unlock()
}
