package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type freeWindowUsageCacheStub struct {
	BillingCache
	used int64
}

func (s *freeWindowUsageCacheStub) GetUserHourlyTokenUsage(context.Context, int64, int64) (int64, error) {
	return s.used, nil
}

func fixPromotionWindowClock(t *testing.T) {
	t.Helper()
	original := promotionFreeAccessWindowNow
	t.Cleanup(func() { promotionFreeAccessWindowNow = original })
	promotionFreeAccessWindowNow = func() time.Time {
		return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	}
}

func newFreeWindowSettings(t *testing.T, enabled bool) *SettingService {
	t.Helper()
	fixPromotionWindowClock(t)
	settings := &SettingService{settingRepo: newPromoSettingRepoStub()}
	settings.storeHourlyTokenLimitCache(HourlyTokenLimitSettings{
		NonRechargedEnabled: true,
		NonRechargedLimit:   10,
	}, time.Minute)
	cfg := PromotionFreeAccessWindowSettings{
		Enabled: enabled, StartHour: 0, EndHour: 23, Timezone: "UTC",
	}
	settings.storePromotionFreeAccessWindowCache(cfg, time.Minute)
	return settings
}

func TestHourlyTokenGateSkippedInFreeAccessWindow(t *testing.T) {
	ctx := context.Background()
	settings := newFreeWindowSettings(t, true)
	svc := &BillingCacheService{
		cache:          &freeWindowUsageCacheStub{used: 999},
		settingService: settings,
	}

	_, err := svc.HourlyTokenGate(ctx, 42)
	require.NoError(t, err, "免限时段内即使小时用量已超额也不拦截")

	settings.storePromotionFreeAccessWindowCache(PromotionFreeAccessWindowSettings{
		Enabled: false, StartHour: 19, EndHour: 20, Timezone: "UTC",
	}, time.Minute)
	_, err = svc.HourlyTokenGate(ctx, 42)
	require.ErrorIs(t, err, ErrHourlyTokenLimitExceeded, "时段外恢复原有 402 限额")
}

type freeWindowRPMCacheStub struct {
	UserRPMCache
	calls int
}

func (s *freeWindowRPMCacheStub) IncrementUserRPM(context.Context, int64) (int, error) {
	s.calls++
	return 2, nil
}

func (s *freeWindowRPMCacheStub) IncrementUserGroupRPM(context.Context, int64, int64) (int, error) {
	s.calls++
	return 2, nil
}

func TestCheckRPMSkippedInFreeAccessWindow(t *testing.T) {
	ctx := context.Background()
	settings := newPromotionFreeAccessWindowTestSettings(t)
	rpmCache := &freeWindowRPMCacheStub{}
	svc := &BillingCacheService{userRPMCache: rpmCache, settingService: settings}

	require.NoError(t, svc.checkRPM(ctx, &User{ID: 7, RPMLimit: 1}, nil))
	require.Equal(t, 0, rpmCache.calls, "免限时段不应递增 RPM 计数")

	settings.storePromotionFreeAccessWindowCache(PromotionFreeAccessWindowSettings{
		Enabled: false, StartHour: 19, EndHour: 20, Timezone: "UTC",
	}, time.Minute)
	require.ErrorIs(t, svc.checkRPM(ctx, &User{ID: 7, RPMLimit: 1}, nil), ErrUserRPMExceeded)
	require.Positive(t, rpmCache.calls, "时段外恢复原有 RPM 判定")
}

type freeWindowConcurrencyCacheStub struct {
	ConcurrencyCache
	calls int
}

func (s *freeWindowConcurrencyCacheStub) AcquireUserSlot(context.Context, int64, int, string) (bool, error) {
	s.calls++
	return false, nil
}

func TestUserConcurrencySkippedInFreeAccessWindow(t *testing.T) {
	ctx := context.Background()
	settings := newPromotionFreeAccessWindowTestSettings(t)
	cache := &freeWindowConcurrencyCacheStub{}
	svc := NewConcurrencyService(cache)
	svc.SetSettingService(settings)

	result, err := svc.AcquireUserSlot(ctx, 9, 1)
	require.NoError(t, err)
	require.True(t, result.Acquired)
	require.Equal(t, 0, cache.calls, "免限时段不应占用用户并发槽位")

	settings.storePromotionFreeAccessWindowCache(PromotionFreeAccessWindowSettings{
		Enabled: false, StartHour: 19, EndHour: 20, Timezone: "UTC",
	}, time.Minute)
	result, err = svc.AcquireUserSlot(ctx, 9, 1)
	require.NoError(t, err)
	require.False(t, result.Acquired)
	require.Positive(t, cache.calls, "时段外恢复原有并发上限")
}

func newPromotionFreeAccessWindowTestSettings(t *testing.T) *SettingService {
	t.Helper()
	fixPromotionWindowClock(t)
	settings := &SettingService{settingRepo: newPromoSettingRepoStub()}
	cfg := PromotionFreeAccessWindowSettings{Enabled: true, StartHour: 0, EndHour: 23, Timezone: "UTC"}
	settings.storePromotionFreeAccessWindowCache(cfg, time.Minute)
	return settings
}
