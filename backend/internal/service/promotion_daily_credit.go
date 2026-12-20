package service

import (
	"context"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// DailyCreditGrant 是「用户 + 运营日」的领取记录。
// 同一运营日只领取一次，RemainingUSD 随网关按量计费递减，跨日自然作废。
// 字段名沿用历史 AmountUSD/RemainingUSD，实际存储的是当前站点用户币种金额
// （USD 站点=USD，CNY 站点=CNY）；计费命令里的 BalanceCost 已是同币种。
type DailyCreditGrant struct {
	Date         string     `json:"date"`
	AmountUSD    float64    `json:"amount_usd"`
	RemainingUSD float64    `json:"remaining_usd"`
	ClaimedAt    *time.Time `json:"claimed_at,omitempty"`
}

// DailyCreditRepository 负责领取记录的持久化。
// 扣减不在此接口中：扣减必须与 usage_billing 的幂等落账在同一个 DB 事务里完成。
type DailyCreditRepository interface {
	GetGrant(ctx context.Context, userID int64, grantDate string) (*DailyCreditGrant, error)
	ClaimGrant(ctx context.Context, userID int64, grantDate string, amountUSD float64) (*DailyCreditGrant, error)
	RemainingUSD(ctx context.Context, userID int64, grantDate string) (float64, error)
}

// DailyCreditEligibilityProvider 供余额预检使用：有当日赠送额度时不应被 402 提前拦截。
type DailyCreditEligibilityProvider interface {
	RemainingUSD(ctx context.Context, userID int64, grantDate string) (float64, error)
}

var (
	ErrPromotionDailyCreditDisabled = infraerrors.Forbidden(
		"PROMOTION_DAILY_CREDIT_DISABLED",
		"daily credit promotion is not enabled",
	)
	ErrPromotionDailyCreditNotConfigured = infraerrors.BadRequest(
		"PROMOTION_DAILY_CREDIT_NOT_CONFIGURED",
		"daily credit amount must be greater than zero",
	)
)

// PromotionDailyCreditStatus 是用户端展示/status 接口的返回结构。
type PromotionDailyCreditStatus struct {
	Enabled      bool       `json:"enabled"`
	AmountUSD    float64    `json:"amount_usd"`
	Timezone     string     `json:"timezone"`
	GrantDate    string     `json:"grant_date"`
	Claimed      bool       `json:"claimed"`
	RemainingUSD float64    `json:"remaining_usd"`
	ClaimedAt    *time.Time `json:"claimed_at,omitempty"`
	// Currency 是 AmountUSD/RemainingUSD 当前实际使用的用户币种（USD / CNY）。
	Currency string `json:"currency"`
	// FreeAccessWindowActive 当前是否处于运营推广免限时段（token 小时限额 / 用户 RPM / 用户并发均放开）。
	FreeAccessWindowActive bool `json:"free_access_window_active"`
}

type PromotionDailyCreditService interface {
	Status(ctx context.Context, userID int64) (PromotionDailyCreditStatus, error)
	Claim(ctx context.Context, userID int64) (PromotionDailyCreditStatus, error)
}

type promotionDailyCreditService struct {
	settings *SettingService
	repo     DailyCreditRepository
}

func NewPromotionDailyCreditService(settings *SettingService, repo DailyCreditRepository) PromotionDailyCreditService {
	return &promotionDailyCreditService{settings: settings, repo: repo}
}

func (s *promotionDailyCreditService) Status(ctx context.Context, userID int64) (PromotionDailyCreditStatus, error) {
	cfg := DefaultPromotionDailyCreditSettings()
	if s != nil && s.settings != nil {
		cfg = s.settings.GetPromotionDailyCreditSettingsCached(ctx)
	}
	currency := BillingCurrency{Code: BalanceCurrencyUSD, Rate: 1}
	if s != nil && s.settings != nil {
		currency = s.settings.BillingCurrency(ctx)
	}
	status := PromotionDailyCreditStatus{
		Enabled:   cfg.Enabled,
		AmountUSD: currency.USDToUserCurrency(cfg.AmountUSD),
		Timezone:  cfg.Timezone,
		GrantDate: PromotionDailyCreditToday(cfg),
		Currency:  currency.Code,
	}
	if s != nil && s.settings != nil {
		status.FreeAccessWindowActive = s.settings.IsPromotionFreeAccessWindowActive(ctx)
	}
	if !cfg.Enabled || s == nil || s.repo == nil || userID <= 0 {
		return status, nil
	}
	grant, err := s.repo.GetGrant(ctx, userID, status.GrantDate)
	if err != nil {
		return status, err
	}
	if grant != nil {
		status.Claimed = true
		status.RemainingUSD = grant.RemainingUSD
		status.ClaimedAt = grant.ClaimedAt
	}
	return status, nil
}

func (s *promotionDailyCreditService) Claim(ctx context.Context, userID int64) (PromotionDailyCreditStatus, error) {
	cfg := DefaultPromotionDailyCreditSettings()
	if s != nil && s.settings != nil {
		loaded, err := s.settings.GetPromotionDailyCreditSettings(ctx)
		if err != nil {
			return PromotionDailyCreditStatus{Enabled: false}, err
		}
		cfg = loaded
	}
	if !cfg.Enabled {
		return PromotionDailyCreditStatus{Enabled: false}, ErrPromotionDailyCreditDisabled
	}
	if cfg.AmountUSD <= 0 {
		return PromotionDailyCreditStatus{Enabled: true, Timezone: cfg.Timezone}, ErrPromotionDailyCreditNotConfigured
	}
	if s == nil || s.repo == nil || userID <= 0 {
		return PromotionDailyCreditStatus{Enabled: true, Timezone: cfg.Timezone}, nil
	}
	currency := BillingCurrency{Code: BalanceCurrencyUSD, Rate: 1}
	if s.settings != nil {
		currency = s.settings.BillingCurrency(ctx)
	}
	grantDate := PromotionDailyCreditToday(cfg)
	grant, err := s.repo.ClaimGrant(ctx, userID, grantDate, currency.USDToUserCurrency(cfg.AmountUSD))
	if err != nil {
		return PromotionDailyCreditStatus{Enabled: true, Timezone: cfg.Timezone, GrantDate: grantDate}, err
	}
	// 领取后立即刷新进程内缓存，让下一个计费请求读到的配置一致。
	if s.settings != nil {
		s.settings.storePromotionDailyCreditCache(cfg, promotionDailyCreditCacheTTL)
	}
	status := PromotionDailyCreditStatus{
		Enabled:      true,
		AmountUSD:    grant.AmountUSD,
		Timezone:     cfg.Timezone,
		GrantDate:    grant.Date,
		Claimed:      true,
		RemainingUSD: grant.RemainingUSD,
		ClaimedAt:    grant.ClaimedAt,
		Currency:     currency.Code,
	}
	return status, nil
}
