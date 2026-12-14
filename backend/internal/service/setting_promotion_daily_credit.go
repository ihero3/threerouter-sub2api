package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"
)

// PromotionDailyCreditSettings 是「运营推广」每日赠送金额配置。
//
// 规则（用户拍板 2026-12）：
//   - 默认关闭，管理员显式开启后才对用户可见；
//   - 每日金额后台可配，默认 1 USD；
//   - 运营日按 Timezone 计算，默认 America/Los_Angeles（美西时间）；
//   - 用户手动领取，同一运营日重复领取不叠加；
//   - 当日未用完的额度随运营日切换作废，不结转；
//   - 仅在网关按量计费时优先抵扣，不提现、不抵扣订阅/卡密。
type PromotionDailyCreditSettings struct {
	Enabled   bool    `json:"enabled"`
	AmountUSD float64 `json:"amount_usd"`
	Timezone  string  `json:"timezone"`
}

const (
	// promotionDailyCreditMaxAmountUSD 是后台可配的每日金额上限，
	// 防止误填天文数字造成资损。
	promotionDailyCreditMaxAmountUSD = 10_000.0
	// DefaultPromotionDailyCreditTimezone 默认美西时间。
	DefaultPromotionDailyCreditTimezone = "America/Los_Angeles"

	promotionDailyCreditCacheTTL  = 60 * time.Second
	promotionDailyCreditErrorTTL  = 5 * time.Second
	promotionDailyCreditDBTimeout = 5 * time.Second
)

type cachedPromotionDailyCreditSettings struct {
	settings  PromotionDailyCreditSettings
	expiresAt int64 // unix nano
}

// DefaultPromotionDailyCreditSettings 返回默认配置：关闭、每日 1 USD、美西时区。
func DefaultPromotionDailyCreditSettings() PromotionDailyCreditSettings {
	return PromotionDailyCreditSettings{
		Enabled:   false,
		AmountUSD: 1,
		Timezone:  DefaultPromotionDailyCreditTimezone,
	}
}

var promotionDailyCreditLocationMu sync.Mutex
var promotionDailyCreditLocations = map[string]*time.Location{}

// loadPromotionDailyCreditLocation 加载并缓存 IANA 时区。
// 未配置或非法时区回退 UTC，绝不因配置问题让请求失败。
func loadPromotionDailyCreditLocation(name string) *time.Location {
	name = strings.TrimSpace(name)
	if name == "" {
		name = DefaultPromotionDailyCreditTimezone
	}
	promotionDailyCreditLocationMu.Lock()
	defer promotionDailyCreditLocationMu.Unlock()
	if loc, ok := promotionDailyCreditLocations[name]; ok {
		return loc
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		loc = time.UTC
	}
	promotionDailyCreditLocations[name] = loc
	return loc
}

// PromotionDailyCreditDate 返回某时刻在指定时区下的运营日（YYYY-MM-DD）。
// 日期字符串直接作为数据库 grant_date，天然实现「过期不结转」。
func PromotionDailyCreditDate(now time.Time, timezone string) string {
	return now.In(loadPromotionDailyCreditLocation(timezone)).Format("2006-01-02")
}

// PromotionDailyCreditDateForSettings 使用当前时间计算运营日。
var promotionDailyCreditNow = time.Now

func PromotionDailyCreditToday(s PromotionDailyCreditSettings) string {
	return PromotionDailyCreditDate(promotionDailyCreditNow(), s.Timezone)
}

func normalizePromotionDailyCreditSettings(s *PromotionDailyCreditSettings) {
	if s == nil {
		return
	}
	if s.AmountUSD < 0 || math.IsNaN(s.AmountUSD) || math.IsInf(s.AmountUSD, 0) {
		s.AmountUSD = 0
	}
	if s.AmountUSD > promotionDailyCreditMaxAmountUSD {
		s.AmountUSD = promotionDailyCreditMaxAmountUSD
	}
	s.Timezone = strings.TrimSpace(s.Timezone)
	if s.Timezone == "" {
		s.Timezone = DefaultPromotionDailyCreditTimezone
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil {
		s.Timezone = DefaultPromotionDailyCreditTimezone
	}
}

// GetPromotionDailyCreditSettings 直读 DB 获取配置，缺失/空/非法 JSON 一律回退默认值。
func (s *SettingService) GetPromotionDailyCreditSettings(ctx context.Context) (PromotionDailyCreditSettings, error) {
	if s == nil || s.settingRepo == nil {
		return DefaultPromotionDailyCreditSettings(), nil
	}
	value, err := s.settingRepo.GetValue(ctx, SettingKeyPromotionDailyCreditSettings)
	if err != nil {
		if errors.Is(err, ErrSettingNotFound) {
			return DefaultPromotionDailyCreditSettings(), nil
		}
		return DefaultPromotionDailyCreditSettings(), fmt.Errorf("get promotion daily credit settings: %w", err)
	}
	if strings.TrimSpace(value) == "" {
		return DefaultPromotionDailyCreditSettings(), nil
	}
	settings := PromotionDailyCreditSettings{}
	if err := json.Unmarshal([]byte(value), &settings); err != nil {
		slog.Warn("failed to unmarshal promotion daily credit settings, falling back to defaults",
			"error", err, "key", SettingKeyPromotionDailyCreditSettings)
		return DefaultPromotionDailyCreditSettings(), nil
	}
	normalizePromotionDailyCreditSettings(&settings)
	return settings, nil
}

// SetPromotionDailyCreditSettings 保存配置并立即刷新当前节点缓存。
func (s *SettingService) SetPromotionDailyCreditSettings(ctx context.Context, settings *PromotionDailyCreditSettings) error {
	if settings == nil {
		return fmt.Errorf("settings cannot be nil")
	}
	if settings.AmountUSD < 0 || math.IsNaN(settings.AmountUSD) || math.IsInf(settings.AmountUSD, 0) {
		return fmt.Errorf("daily credit amount must be a finite non-negative number")
	}
	if settings.AmountUSD > promotionDailyCreditMaxAmountUSD {
		return fmt.Errorf("daily credit amount must be at most %.0f", promotionDailyCreditMaxAmountUSD)
	}
	timezone := strings.TrimSpace(settings.Timezone)
	if timezone == "" {
		timezone = DefaultPromotionDailyCreditTimezone
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return fmt.Errorf("invalid timezone: %s", settings.Timezone)
	}
	if s == nil || s.settingRepo == nil {
		return fmt.Errorf("setting repository is nil")
	}
	settings.Timezone = timezone
	normalizePromotionDailyCreditSettings(settings)
	data, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("marshal promotion daily credit settings: %w", err)
	}
	if err := s.settingRepo.Set(ctx, SettingKeyPromotionDailyCreditSettings, string(data)); err != nil {
		return err
	}
	s.storePromotionDailyCreditCache(*settings, promotionDailyCreditCacheTTL)
	return nil
}

// GetPromotionDailyCreditSettingsCached 返回进程内缓存的配置（60s TTL）。
// 领取接口与计费链路都会调用；DB 失败时沿用最近一次已知值，不改变用户可见行为。
func (s *SettingService) GetPromotionDailyCreditSettingsCached(ctx context.Context) PromotionDailyCreditSettings {
	if s == nil || s.settingRepo == nil {
		return DefaultPromotionDailyCreditSettings()
	}
	if cached, ok := s.promotionDailyCreditCache.Load().(*cachedPromotionDailyCreditSettings); ok && cached != nil {
		if time.Now().UnixNano() < cached.expiresAt {
			return cached.settings
		}
	}

	result, _, _ := s.promotionDailyCreditSF.Do("promotion_daily_credit_settings", func() (any, error) {
		if cached, ok := s.promotionDailyCreditCache.Load().(*cachedPromotionDailyCreditSettings); ok && cached != nil {
			if time.Now().UnixNano() < cached.expiresAt {
				return cached.settings, nil
			}
		}
		if ctx == nil {
			ctx = context.Background()
		}
		dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), promotionDailyCreditDBTimeout)
		defer cancel()

		settings, err := s.GetPromotionDailyCreditSettings(dbCtx)
		if err != nil {
			slog.Warn("failed to get promotion daily credit settings", "error", err)
			fallback := DefaultPromotionDailyCreditSettings()
			if prior, ok := s.promotionDailyCreditCache.Load().(*cachedPromotionDailyCreditSettings); ok && prior != nil {
				fallback = prior.settings
			}
			s.storePromotionDailyCreditCache(fallback, promotionDailyCreditErrorTTL)
			return fallback, nil
		}
		s.storePromotionDailyCreditCache(settings, promotionDailyCreditCacheTTL)
		return settings, nil
	})
	if settings, ok := result.(PromotionDailyCreditSettings); ok {
		return settings
	}
	return DefaultPromotionDailyCreditSettings()
}

func (s *SettingService) storePromotionDailyCreditCache(settings PromotionDailyCreditSettings, ttl time.Duration) {
	s.promotionDailyCreditCache.Store(&cachedPromotionDailyCreditSettings{
		settings:  settings,
		expiresAt: time.Now().Add(ttl).UnixNano(),
	})
}
