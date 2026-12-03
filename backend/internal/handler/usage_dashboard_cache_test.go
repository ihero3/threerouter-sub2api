package handler

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/stretchr/testify/require"
)

// countDashboardCacheGoroutines counts goroutines whose stack includes this
// cache file, so the test is not confused by unrelated background goroutines.
func countDashboardCacheGoroutines(t *testing.T) int {
	t.Helper()
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	count := 0
	for _, block := range strings.Split(string(buf[:n]), "\n\n") {
		if strings.HasPrefix(block, "goroutine ") && strings.Contains(block, "usage_dashboard_cache.go:") {
			count++
		}
	}
	return count
}

func TestUserDashboardStatsCacheReusesAndCoalescesLoads(t *testing.T) {
	cache := newUserDashboardStatsCache(time.Minute)
	var calls atomic.Int32
	load := func() (*usagestats.UserDashboardStats, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return &usagestats.UserDashboardStats{TotalRequests: 7}, nil
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stats, _, err := cache.getOrLoad(context.Background(), 42, load)
			require.NoError(t, err)
			require.Equal(t, int64(7), stats.TotalRequests)
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), calls.Load())

	stats, hit, err := cache.getOrLoad(context.Background(), 42, load)
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, int64(7), stats.TotalRequests)
	require.Equal(t, int32(1), calls.Load())
}

func TestUserDashboardStatsCacheExpires(t *testing.T) {
	cache := newUserDashboardStatsCache(time.Millisecond)
	first, _, err := cache.getOrLoad(context.Background(), 1, func() (*usagestats.UserDashboardStats, error) {
		return &usagestats.UserDashboardStats{TotalRequests: 1}, nil
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), first.TotalRequests)

	time.Sleep(3 * time.Millisecond)
	second, hit, err := cache.getOrLoad(context.Background(), 1, func() (*usagestats.UserDashboardStats, error) {
		return &usagestats.UserDashboardStats{TotalRequests: 2}, nil
	})
	require.NoError(t, err)
	require.False(t, hit)
	require.Equal(t, int64(2), second.TotalRequests)
}

func TestUserDashboardStatsCacheRejectsNilLoaderAndResult(t *testing.T) {
	cache := newUserDashboardStatsCache(time.Minute)

	stats, hit, err := cache.getOrLoad(context.Background(), 1, nil)
	require.Nil(t, stats)
	require.False(t, hit)
	require.Error(t, err)

	stats, hit, err = cache.getOrLoad(context.Background(), 1, func() (*usagestats.UserDashboardStats, error) {
		return nil, nil
	})
	require.Nil(t, stats)
	require.False(t, hit)
	require.ErrorIs(t, err, errNilUserDashboardStats)
}

func TestUserDashboardStatsCachePrunesExpiredEntriesOnLoad(t *testing.T) {
	cache := newUserDashboardStatsCache(time.Millisecond)
	_, _, err := cache.getOrLoad(context.Background(), 1, func() (*usagestats.UserDashboardStats, error) {
		return &usagestats.UserDashboardStats{TotalRequests: 1}, nil
	})
	require.NoError(t, err)
	time.Sleep(3 * time.Millisecond)

	_, _, err = cache.getOrLoad(context.Background(), 2, func() (*usagestats.UserDashboardStats, error) {
		return &usagestats.UserDashboardStats{TotalRequests: 2}, nil
	})
	require.NoError(t, err)

	cache.mu.RLock()
	defer cache.mu.RUnlock()
	require.NotContains(t, cache.entries, int64(1))
	require.Contains(t, cache.entries, int64(2))
}

func TestUserDashboardStatsCacheIsBounded(t *testing.T) {
	cache := newUserDashboardStatsCache(time.Hour)
	for id := int64(1); id <= userDashboardStatsCacheMaxEntries+8; id++ {
		_, _, err := cache.getOrLoad(context.Background(), id, func() (*usagestats.UserDashboardStats, error) {
			return &usagestats.UserDashboardStats{TotalRequests: id}, nil
		})
		require.NoError(t, err)
	}

	cache.mu.RLock()
	size := len(cache.entries)
	cache.mu.RUnlock()
	require.LessOrEqual(t, size, userDashboardStatsCacheMaxEntries)
}

func TestUserDashboardStatsCacheWaiterCancellationDoesNotCancelSharedLoad(t *testing.T) {
	cache := newUserDashboardStatsCache(time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})
	load := func() (*usagestats.UserDashboardStats, error) {
		close(started)
		<-release
		return &usagestats.UserDashboardStats{TotalRequests: 7}, nil
	}

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstResult := make(chan error, 1)
	go func() {
		_, _, err := cache.getOrLoad(firstCtx, 9, load)
		firstResult <- err
	}()
	<-started

	cancelFirst()
	require.ErrorIs(t, <-firstResult, context.Canceled)

	secondResult := make(chan error, 1)
	go func() {
		stats, _, err := cache.getOrLoad(context.Background(), 9, load)
		if err == nil {
			if stats.TotalRequests != 7 {
				err = errUnexpectedDashboardStatsResult
			}
		}
		secondResult <- err
	}()
	close(release)
	require.NoError(t, <-secondResult)
}

func TestUserDashboardStatsCacheCancelledWaiterDoesNotLeakGoroutine(t *testing.T) {
	baseline := countDashboardCacheGoroutines(t)

	cache := newUserDashboardStatsCache(time.Minute)
	started := make(chan struct{})
	release := make(chan struct{})
	load := func() (*usagestats.UserDashboardStats, error) {
		close(started)
		<-release
		return &usagestats.UserDashboardStats{TotalRequests: 7}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancelled := make(chan error, 1)
	go func() {
		_, _, err := cache.getOrLoad(ctx, 101, load)
		cancelled <- err
	}()
	<-started
	cancel()
	require.ErrorIs(t, <-cancelled, context.Canceled)
	close(release)

	// The shared loader publishes its result after `release`. With an
	// unbuffered channel the goroutine blocks forever on the send because the
	// cancelled waiter is gone; a buffered channel lets it exit immediately.
	require.Eventually(t, func() bool {
		return countDashboardCacheGoroutines(t) <= baseline
	}, 2*time.Second, 10*time.Millisecond, "cancelled waiter leaked a loader goroutine")
}

var errUnexpectedDashboardStatsResult = errors.New("unexpected dashboard stats result")
