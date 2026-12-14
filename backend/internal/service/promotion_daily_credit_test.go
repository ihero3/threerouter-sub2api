package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type promoSettingRepoStub struct {
	SettingRepository
	values map[string]string
}

func newPromoSettingRepoStub() *promoSettingRepoStub {
	return &promoSettingRepoStub{values: map[string]string{}}
}

func (s *promoSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	value, ok := s.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return value, nil
}

func (s *promoSettingRepoStub) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

type promoDailyCreditRepoStub struct {
	grants map[string]*DailyCreditGrant
	claims int
}

func newPromoDailyCreditRepoStub() *promoDailyCreditRepoStub {
	return &promoDailyCreditRepoStub{grants: map[string]*DailyCreditGrant{}}
}

func grantKey(userID int64, date string) string {
	return strconv.FormatInt(userID, 10) + "|" + date
}

func (s *promoDailyCreditRepoStub) GetGrant(_ context.Context, userID int64, date string) (*DailyCreditGrant, error) {
	return s.grants[grantKey(userID, date)], nil
}

func (s *promoDailyCreditRepoStub) ClaimGrant(_ context.Context, userID int64, date string, amount float64) (*DailyCreditGrant, error) {
	s.claims++
	key := grantKey(userID, date)
	if existing, ok := s.grants[key]; ok {
		return existing, nil
	}
	now := time.Now()
	grant := &DailyCreditGrant{
		Date: date, AmountUSD: amount, RemainingUSD: amount, ClaimedAt: &now,
	}
	s.grants[key] = grant
	return grant, nil
}

func (s *promoDailyCreditRepoStub) RemainingUSD(ctx context.Context, userID int64, date string) (float64, error) {
	grant, err := s.GetGrant(ctx, userID, date)
	if err != nil || grant == nil {
		return 0, err
	}
	return grant.RemainingUSD, nil
}

func TestPromotionDailyCreditDefaultsAndDateFormat(t *testing.T) {
	cfg := DefaultPromotionDailyCreditSettings()
	require.False(t, cfg.Enabled)
	require.Equal(t, float64(1), cfg.AmountUSD)
	require.Equal(t, DefaultPromotionDailyCreditTimezone, cfg.Timezone)

	// 2026-01-01 07:00Z = 2025-12-31 23:00 美西时间（PST，UTC-8）；08:00Z 跨到 1 月 1 日。
	got := PromotionDailyCreditDate(time.Date(2026, 1, 1, 7, 0, 0, 0, time.UTC), cfg.Timezone)
	require.Equal(t, "2025-12-31", got)
	require.Equal(t, "2026-01-01", PromotionDailyCreditDate(time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC), cfg.Timezone))
	require.Equal(t, "2026-01-01", PromotionDailyCreditDate(time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC), "UTC"))
}

func TestPromotionDailyCreditSettingsReadWrite(t *testing.T) {
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}

	cfg, err := settings.GetPromotionDailyCreditSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, DefaultPromotionDailyCreditSettings(), cfg)

	want := PromotionDailyCreditSettings{Enabled: true, AmountUSD: 2.5, Timezone: "UTC"}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(context.Background(), &want))
	got, err := settings.GetPromotionDailyCreditSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, got)

	// 非法时区与超额金额必须被拒绝，避免计费时出现不可预期的日期/资损。
	require.Error(t, settings.SetPromotionDailyCreditSettings(context.Background(), &PromotionDailyCreditSettings{
		Enabled: true, AmountUSD: 1, Timezone: "Not/AZone",
	}))
	require.Error(t, settings.SetPromotionDailyCreditSettings(context.Background(), &PromotionDailyCreditSettings{
		Enabled: true, AmountUSD: promotionDailyCreditMaxAmountUSD + 1, Timezone: "UTC",
	}))
}

func TestPromotionDailyCreditClaimIsDailyIdempotent(t *testing.T) {
	originalNow := promotionDailyCreditNow
	t.Cleanup(func() { promotionDailyCreditNow = originalNow })
	promotionDailyCreditNow = func() time.Time {
		return time.Date(2026, 2, 2, 20, 0, 0, 0, time.UTC) // 美西 2026-02-02 12:00
	}

	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(context.Background(), &PromotionDailyCreditSettings{
		Enabled: true, AmountUSD: 1, Timezone: DefaultPromotionDailyCreditTimezone,
	}))
	grants := newPromoDailyCreditRepoStub()
	svc := NewPromotionDailyCreditService(settings, grants)

	first, err := svc.Claim(context.Background(), 42)
	require.NoError(t, err)
	require.True(t, first.Claimed)
	require.Equal(t, "2026-02-02", first.GrantDate)
	require.Equal(t, float64(1), first.RemainingUSD)

	second, err := svc.Claim(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, float64(1), second.RemainingUSD)
	require.Equal(t, 2, grants.claims, "同一天重复请求仍会走幂等 SQL，但金额不叠加")

	// 跨日重新领取：新的一行，不继承昨日剩余。
	promotionDailyCreditNow = func() time.Time {
		return time.Date(2026, 2, 3, 20, 0, 0, 0, time.UTC)
	}
	third, err := svc.Claim(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, "2026-02-03", third.GrantDate)
	require.Equal(t, float64(1), third.RemainingUSD)
}

func TestPromotionDailyCreditDisabledClaim(t *testing.T) {
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	svc := NewPromotionDailyCreditService(settings, newPromoDailyCreditRepoStub())
	_, err := svc.Claim(context.Background(), 7)
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrPromotionDailyCreditDisabled))
}

type promoBalanceCacheStub struct {
	BillingCache
}

func (s *promoBalanceCacheStub) GetUserBalance(context.Context, int64) (float64, error) {
	return 0, nil
}

func TestCheckBalanceEligibilityAllowsPromotionDailyCredit(t *testing.T) {
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}
	grants := newPromoDailyCreditRepoStub()

	svc := &BillingCacheService{
		cache:               &promoBalanceCacheStub{},
		settingService:      settings,
		dailyCreditProvider: grants,
	}
	withCredit := PromotionDailyCreditSettings{Enabled: true, AmountUSD: 1, Timezone: "UTC"}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(context.Background(), &withCredit))

	grantDate := PromotionDailyCreditToday(withCredit)
	_, err := grants.ClaimGrant(context.Background(), 9, grantDate, 1)
	require.NoError(t, err)
	require.NoError(t, svc.checkBalanceEligibility(context.Background(), 9))

	withoutCredit := PromotionDailyCreditSettings{Enabled: false, AmountUSD: 1, Timezone: "UTC"}
	require.NoError(t, settings.SetPromotionDailyCreditSettings(context.Background(), &withoutCredit))
	require.ErrorIs(t, svc.checkBalanceEligibility(context.Background(), 9), ErrInsufficientBalance)
}
