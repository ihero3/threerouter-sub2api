package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPromotionFreeAccessWindowDefaults(t *testing.T) {
	cfg := DefaultPromotionFreeAccessWindowSettings()
	require.False(t, cfg.Enabled)
	require.Equal(t, 19, cfg.StartHour)
	require.Equal(t, 20, cfg.EndHour)
	require.Equal(t, DefaultPromotionDailyCreditTimezone, cfg.Timezone)
	require.False(t, promotionFreeAccessWindowContains(cfg, time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)))
}

func TestPromotionFreeAccessWindowContains(t *testing.T) {
	cfg := PromotionFreeAccessWindowSettings{Enabled: true, StartHour: 19, EndHour: 20, Timezone: "UTC"}
	require.True(t, promotionFreeAccessWindowContains(cfg, time.Date(2026, 12, 14, 19, 0, 0, 0, time.UTC)))
	require.True(t, promotionFreeAccessWindowContains(cfg, time.Date(2026, 12, 14, 19, 59, 59, 0, time.UTC)))
	require.False(t, promotionFreeAccessWindowContains(cfg, time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)), "结束小时不包含")
	require.False(t, promotionFreeAccessWindowContains(cfg, time.Date(2026, 12, 14, 18, 59, 59, 0, time.UTC)))

	// 跨午夜：22:00 → 02:00。
	cross := PromotionFreeAccessWindowSettings{Enabled: true, StartHour: 22, EndHour: 2, Timezone: "UTC"}
	require.True(t, promotionFreeAccessWindowContains(cross, time.Date(2026, 12, 14, 22, 30, 0, 0, time.UTC)))
	require.True(t, promotionFreeAccessWindowContains(cross, time.Date(2026, 12, 14, 1, 30, 0, 0, time.UTC)))
	require.False(t, promotionFreeAccessWindowContains(cross, time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)))

	// 美西时段按配置时区判定；07:00Z = 美西 23:00，落在 22→2 内。
	la := PromotionFreeAccessWindowSettings{Enabled: true, StartHour: 22, EndHour: 2, Timezone: DefaultPromotionDailyCreditTimezone}
	require.True(t, promotionFreeAccessWindowContains(la, time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC)))
}

func TestPromotionFreeAccessWindowSettingsReadWrite(t *testing.T) {
	repo := newPromoSettingRepoStub()
	settings := &SettingService{settingRepo: repo}

	cfg, err := settings.GetPromotionFreeAccessWindowSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, DefaultPromotionFreeAccessWindowSettings(), cfg)

	want := PromotionFreeAccessWindowSettings{Enabled: true, StartHour: 19, EndHour: 20, Timezone: "UTC"}
	require.NoError(t, settings.SetPromotionFreeAccessWindowSettings(context.Background(), &want))
	got, err := settings.GetPromotionFreeAccessWindowSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, got)

	require.Error(t, settings.SetPromotionFreeAccessWindowSettings(context.Background(), &PromotionFreeAccessWindowSettings{
		Enabled: true, StartHour: 19, EndHour: 19, Timezone: "UTC",
	}))
	require.Error(t, settings.SetPromotionFreeAccessWindowSettings(context.Background(), &PromotionFreeAccessWindowSettings{
		Enabled: true, StartHour: 24, EndHour: 20, Timezone: "UTC",
	}))
	require.Error(t, settings.SetPromotionFreeAccessWindowSettings(context.Background(), &PromotionFreeAccessWindowSettings{
		Enabled: true, StartHour: 19, EndHour: 20, Timezone: "Bad/Zone",
	}))
}
