package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// PromotionFreeAccessWindowSettings 是「运营推广」免限时段配置。
//
// 时段内对所有登录用户跳过三道频率/额度限制：
//   - 未充值用户每小时 token 上限（HourlyTokenGate）；
//   - 用户级每分钟请求数 RPM（含分组 RPM）；
//   - 用户级最大并发数。
//
// 不跳过：余额/订阅/平台额度校验、计费、用量记账、上游账号级并发、
// API Key 5h/1d/7d 窗口限额。免限 != 免费。
//
// 小时制按配置时区计算，[StartHour, EndHour) 左闭右开；StartHour > EndHour
// 表示跨午夜（如 22→2）。StartHour == EndHour 无意义，保存时拒绝。
type PromotionFreeAccessWindowSettings struct {
	Enabled   bool   `json:"enabled"`
	StartHour int    `json:"start_hour"`
	EndHour   int    `json:"end_hour"`
	Timezone  string `json:"timezone"`
}

const (
	promotionFreeAccessWindowCacheTTL  = 60 * time.Second
	promotionFreeAccessWindowErrorTTL  = 5 * time.Second
	promotionFreeAccessWindowDBTimeout = 5 * time.Second
)

type cachedPromotionFreeAccessWindowSettings struct {
	settings  PromotionFreeAccessWindowSettings
	expiresAt int64 // unix nano
}

// promotionFreeAccessWindowNow 便于契约测试固定时钟。
var promotionFreeAccessWindowNow = time.Now

// DefaultPromotionFreeAccessWindowSettings 默认关闭；示例时段美西 19:00-20:00。
func DefaultPromotionFreeAccessWindowSettings() PromotionFreeAccessWindowSettings {
	return PromotionFreeAccessWindowSettings{
		Enabled:   false,
		StartHour: 19,
		EndHour:   20,
		Timezone:  DefaultPromotionDailyCreditTimezone,
	}
}

func normalizePromotionFreeAccessWindowSettings(s *PromotionFreeAccessWindowSettings) {
	if s == nil {
		return
	}
	if s.StartHour < 0 || s.StartHour > 23 {
		s.StartHour = 19
	}
	if s.EndHour < 0 || s.EndHour > 23 {
		s.EndHour = 20
	}
	if s.StartHour == s.EndHour {
		s.EndHour = (s.EndHour + 1) % 24
	}
	s.Timezone = strings.TrimSpace(s.Timezone)
	if s.Timezone == "" {
		s.Timezone = DefaultPromotionDailyCreditTimezone
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil {
		s.Timezone = DefaultPromotionDailyCreditTimezone
	}
}

// promotionFreeAccessWindowContains 判断时刻是否落在免限时段内。
// 支持跨午夜：StartHour > EndHour 时，命中 [start,24h) 或 [0,end)。
func promotionFreeAccessWindowContains(cfg PromotionFreeAccessWindowSettings, now time.Time) bool {
	if !cfg.Enabled || cfg.StartHour < 0 || cfg.StartHour > 23 || cfg.EndHour < 0 || cfg.EndHour > 23 || cfg.StartHour == cfg.EndHour {
		return false
	}
	hour := now.In(loadPromotionTimezoneLocation(cfg.Timezone)).Hour()
	if cfg.StartHour < cfg.EndHour {
		return hour >= cfg.StartHour && hour < cfg.EndHour
	}
	return hour >= cfg.StartHour || hour < cfg.EndHour
}

// IsPromotionFreeAccessWindowActive 判断当前是否处于免限时段。
// 热路径每周目只做一次 atomic 读；DB 读取走 60s 缓存 + singleflight。
func (s *SettingService) IsPromotionFreeAccessWindowActive(ctx context.Context) bool {
	if s == nil {
		return false
	}
	return promotionFreeAccessWindowContains(s.GetPromotionFreeAccessWindowCached(ctx), promotionFreeAccessWindowNow())
}

// GetPromotionFreeAccessWindowSettings 直读 DB；缺失/空/非法 JSON 回退默认值。
func (s *SettingService) GetPromotionFreeAccessWindowSettings(ctx context.Context) (PromotionFreeAccessWindowSettings, error) {
	if s == nil || s.settingRepo == nil {
		return DefaultPromotionFreeAccessWindowSettings(), nil
	}
	value, err := s.settingRepo.GetValue(ctx, SettingKeyPromotionFreeAccessWindow)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return DefaultPromotionFreeAccessWindowSettings(), nil
		}
		return DefaultPromotionFreeAccessWindowSettings(), fmt.Errorf("get promotion free access window: %w", err)
	}
	if strings.TrimSpace(value) == "" {
		return DefaultPromotionFreeAccessWindowSettings(), nil
	}
	cfg := PromotionFreeAccessWindowSettings{}
	if err := json.Unmarshal([]byte(value), &cfg); err != nil {
		slog.Warn("failed to unmarshal promotion free access window, falling back to defaults",
			"error", err, "key", SettingKeyPromotionFreeAccessWindow)
		return DefaultPromotionFreeAccessWindowSettings(), nil
	}
	normalizePromotionFreeAccessWindowSettings(&cfg)
	return cfg, nil
}

// SetPromotionFreeAccessWindowSettings 保存配置并立即刷新当前节点缓存。
func (s *SettingService) SetPromotionFreeAccessWindowSettings(ctx context.Context, cfg *PromotionFreeAccessWindowSettings) error {
	if cfg == nil {
		return fmt.Errorf("settings cannot be nil")
	}
	if cfg.StartHour < 0 || cfg.StartHour > 23 || cfg.EndHour < 0 || cfg.EndHour > 23 {
		return fmt.Errorf("hour must be between 0 and 23")
	}
	if cfg.StartHour == cfg.EndHour {
		return fmt.Errorf("start hour and end hour must differ")
	}
	timezone := strings.TrimSpace(cfg.Timezone)
	if timezone == "" {
		timezone = DefaultPromotionDailyCreditTimezone
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return fmt.Errorf("invalid timezone: %s", cfg.Timezone)
	}
	if s == nil || s.settingRepo == nil {
		return fmt.Errorf("setting repository is nil")
	}
	cfg.Timezone = timezone
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal promotion free access window: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyPromotionFreeAccessWindow, string(data)); err != nil {
		return err
	}
	s.storePromotionFreeAccessWindowCache(*cfg, promotionFreeAccessWindowCacheTTL)
	return nil
}

// GetPromotionFreeAccessWindowCached 返回 60s 进程内缓存的配置。
// DB 失败时沿用最近一次已知值，绝不阻塞网关请求。
func (s *SettingService) GetPromotionFreeAccessWindowCached(ctx context.Context) PromotionFreeAccessWindowSettings {
	if s == nil || s.settingRepo == nil {
		return DefaultPromotionFreeAccessWindowSettings()
	}
	if cached, ok := s.promotionFreeAccessWindowCache.Load().(*cachedPromotionFreeAccessWindowSettings); ok && cached != nil {
		if time.Now().UnixNano() < cached.expiresAt {
			return cached.settings
		}
	}

	result, _, _ := s.promotionFreeAccessWindowSF.Do("promotion_free_access_window", func() (any, error) {
		if cached, ok := s.promotionFreeAccessWindowCache.Load().(*cachedPromotionFreeAccessWindowSettings); ok && cached != nil {
			if time.Now().UnixNano() < cached.expiresAt {
				return cached.settings, nil
			}
		}
		if ctx == nil {
			ctx = context.Background()
		}
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), promotionFreeAccessWindowDBTimeout)
		defer cancel()

		cfg, err := s.GetPromotionFreeAccessWindowSettings(dbCtx)
		if err != nil {
			slog.Warn("failed to get promotion free access window", "error", err)
			fallback := DefaultPromotionFreeAccessWindowSettings()
			if prior, ok := s.promotionFreeAccessWindowCache.Load().(*cachedPromotionFreeAccessWindowSettings); ok && prior != nil {
				fallback = prior.settings
			}
			s.storePromotionFreeAccessWindowCache(fallback, promotionFreeAccessWindowErrorTTL)
			return fallback, nil
		}
		s.storePromotionFreeAccessWindowCache(cfg, promotionFreeAccessWindowCacheTTL)
		return cfg, nil
	})
	if cfg, ok := result.(PromotionFreeAccessWindowSettings); ok {
		return cfg
	}
	return DefaultPromotionFreeAccessWindowSettings()
}

func (s *SettingService) storePromotionFreeAccessWindowCache(cfg PromotionFreeAccessWindowSettings, ttl time.Duration) {
	s.promotionFreeAccessWindowCache.Store(&cachedPromotionFreeAccessWindowSettings{
		settings:  cfg,
		expiresAt: time.Now().Add(ttl).UnixNano(),
	})
}
