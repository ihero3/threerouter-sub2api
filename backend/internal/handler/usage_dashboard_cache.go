package handler

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"golang.org/x/sync/singleflight"
)

const (
	userDashboardStatsCacheTTL        = 15 * time.Second
	userDashboardStatsCacheMaxEntries = 4096
)

type userDashboardStatsCacheEntry struct {
	stats     *usagestats.UserDashboardStats
	expiresAt time.Time
}

type userDashboardStatsCache struct {
	mu          sync.RWMutex
	ttl         time.Duration
	entries     map[int64]userDashboardStatsCacheEntry
	lastCleanup time.Time
	sf          singleflight.Group
}

var errNilUserDashboardStats = errors.New("dashboard stats loader returned nil")

func newUserDashboardStatsCache(ttl time.Duration) *userDashboardStatsCache {
	if ttl <= 0 {
		ttl = userDashboardStatsCacheTTL
	}
	return &userDashboardStatsCache{ttl: ttl, entries: make(map[int64]userDashboardStatsCacheEntry)}
}

func (c *userDashboardStatsCache) get(userID int64) (*usagestats.UserDashboardStats, bool) {
	if c == nil || userID <= 0 {
		return nil, false
	}
	now := time.Now()
	c.mu.RLock()
	entry, ok := c.entries[userID]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if !now.Before(entry.expiresAt) {
		c.mu.Lock()
		delete(c.entries, userID)
		c.mu.Unlock()
		return nil, false
	}
	// The cache is immutable after insertion; readers may share the snapshot.
	return entry.stats, true
}

func (c *userDashboardStatsCache) getOrLoad(
	ctx context.Context,
	userID int64,
	load func() (*usagestats.UserDashboardStats, error),
) (*usagestats.UserDashboardStats, bool, error) {
	if load == nil {
		return nil, false, errors.New("dashboard stats loader is nil")
	}
	if c == nil || userID <= 0 {
		stats, err := load()
		return stats, false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if stats, ok := c.get(userID); ok {
		return stats, true, nil
	}

	key := strconv.FormatInt(userID, 10)
	type loadResult struct {
		value any
		err   error
	}
	// Buffer the result so a cancelled waiter can return immediately without
	// stranding the shared loader goroutine on a send nobody will receive.
	sharedResult := make(chan loadResult, 1)
	go func() {
		value, err, _ := c.sf.Do(key, func() (any, error) {
			if stats, ok := c.get(userID); ok {
				return dashboardStatsCacheResult{stats: stats, hit: true}, nil
			}
			stats, err := load()
			if err != nil {
				return nil, err
			}
			if stats == nil {
				return nil, errNilUserDashboardStats
			}
			now := time.Now()
			c.mu.Lock()
			if now.Sub(c.lastCleanup) >= c.ttl {
				for id, candidate := range c.entries {
					if !now.Before(candidate.expiresAt) {
						delete(c.entries, id)
					}
				}
				c.lastCleanup = now
			}
			if _, exists := c.entries[userID]; !exists && len(c.entries) >= userDashboardStatsCacheMaxEntries {
				// 先清过期项，仍在阈值上才按任意顺序淘汰；否则活跃用户少、条目早已过期时
				// 每次插入都要白删一遍有效缓存。
				for id, entry := range c.entries {
					if !now.Before(entry.expiresAt) {
						delete(c.entries, id)
					}
				}
				for id := range c.entries {
					if len(c.entries) < userDashboardStatsCacheMaxEntries {
						break
					}
					delete(c.entries, id)
				}
			}
			c.entries[userID] = userDashboardStatsCacheEntry{
				stats:     stats,
				expiresAt: now.Add(c.ttl),
			}
			c.mu.Unlock()
			return dashboardStatsCacheResult{stats: stats}, nil
		})
		sharedResult <- loadResult{value: value, err: err}
	}()

	var loaded loadResult
	select {
	case <-ctx.Done():
		// The shared load owns its result and cache publication. If this waiter
		// disconnects, it returns immediately; another concurrent caller joins the
		// existing singleflight and still receives the completed value.
		return nil, false, ctx.Err()
	case loaded = <-sharedResult:
	}
	if loaded.err != nil {
		return nil, false, loaded.err
	}
	cacheResult, ok := loaded.value.(dashboardStatsCacheResult)
	if !ok {
		return nil, false, context.Canceled
	}
	return cacheResult.stats, cacheResult.hit, nil
}

type dashboardStatsCacheResult struct {
	stats *usagestats.UserDashboardStats
	hit   bool
}
