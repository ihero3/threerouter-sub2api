package service

import (
	"context"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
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
	// DailyUsage 返回当天运营日的赠送概览与逐请求抵扣明细（Usage 页「每日赠送」tab）。
	DailyUsage(ctx context.Context, userID int64, page, pageSize int) (*DailyBonusUsageResult, error)
}

// DailyBonusUsage 是 Usage 页「每日赠送」tab 的返回结构：当天的赠送概览 +
// 当天由赠送金额抵扣过的请求列表。
//
// 口径说明：
//   - GrantDate 是后台配置时区下的「运营日」（默认 America/Los_Angeles），不是用户本地
//     日期；赠送金额跨运营日作废，所以只展示 GrantDate 当天的数据。
//   - AmountUSD / RemainingUSD / CoveredTotal 沿用现有字段名，实际是站点用户币种
//     （USD 站点=USD，CNY 站点=CNY），由 Currency 标明。
//   - RequestCount / CoveredTotal 是当天由赠送金额抵扣过的请求数与总抵扣金额，
//     口径为「usage_logs.daily_credit_cost > 0」的请求之和（与抵扣流水表同源）。
//   - Records 分页返回，按 usage log 时间倒序；每行带 CoveredAmount（赠送抵扣）与
//     BalanceCharged（真正扣余额 = actual_cost - covered_amount）。
type DailyBonusUsage struct {
	Enabled      bool    `json:"enabled"`
	AmountUSD    float64 `json:"amount_usd"`
	Currency     string  `json:"currency"`
	Timezone     string  `json:"timezone"`
	GrantDate    string  `json:"grant_date"`
	Claimed      bool    `json:"claimed"`
	RemainingUSD float64 `json:"remaining_usd"`
	// RequestCount / CoveredTotal 当天由赠送金额抵扣的请求数与总抵扣金额。
	RequestCount int64   `json:"request_count"`
	CoveredTotal float64 `json:"covered_total"`
}

// DailyBonusUsageRecord 是「每日赠送」列表里的一行：usage log 的全部字段 +
// 本次被赠送金额抵扣的部分与真正扣余额的部分。
type DailyBonusUsageRecord struct {
	UsageLog
	CoveredAmount  float64 `json:"covered_amount"`
	BalanceCharged float64 `json:"balance_charged"`
}

// DailyBonusUsageResult 是「每日赠送」明细接口的分页结果。
type DailyBonusUsageResult struct {
	Global   DailyBonusUsage
	Records  []DailyBonusUsageRecord
	Total    int64
	Page     int
	PageSize int
	Pages    int
}

type promotionDailyCreditService struct {
	settings *SettingService
	repo     DailyCreditRepository
	usage    *UsageService
}

func NewPromotionDailyCreditService(settings *SettingService, repo DailyCreditRepository) PromotionDailyCreditService {
	return &promotionDailyCreditService{settings: settings, repo: repo}
}

// SetUsageService 注入用量读服务（可选依赖），供 DailyUsage 查询当天被抵扣的请求。
// 用 setter 而非构造函数参数，避免波及既有构造调用点与单测替身。
func (s *promotionDailyCreditService) SetUsageService(usage *UsageService) {
	if s == nil {
		return
	}
	s.usage = usage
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

const (
	dailyBonusDefaultPageSize = 20
	dailyBonusMaxPageSize     = 100
)

// DailyUsage 返回当天运营日的每日赠送概览，以及当天由赠送金额抵扣过的请求列表。
//
// 口径：
//   - 只查「当天运营日」：运营日按后台配置时区（默认 America/Los_Angeles）计算，
//     与该时区下当天 00:00 起的 usage_logs 对齐（北京时间与美西日期可能错开，
//     所以时间窗用运营日的起止时刻，而不是本机自然日）。
//   - 只列「确实被赠送抵扣」的请求：usage_logs.daily_credit_cost > 0。
//     每行 extra 字段 covered_amount = daily_credit_cost，
//     balance_charged = actual_cost - daily_credit_cost（真正扣余额的金额）。
//   - 活动关闭时返回 Enabled=false 与空列表（前端据此隐藏 tab）。
func (s *promotionDailyCreditService) DailyUsage(ctx context.Context, userID int64, page, pageSize int) (*DailyBonusUsageResult, error) {
	cfg := DefaultPromotionDailyCreditSettings()
	currency := BillingCurrency{Code: BalanceCurrencyUSD, Rate: 1}
	if s != nil && s.settings != nil {
		cfg = s.settings.GetPromotionDailyCreditSettingsCached(ctx)
		currency = s.settings.BillingCurrency(ctx)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = dailyBonusDefaultPageSize
	}
	if pageSize > dailyBonusMaxPageSize {
		pageSize = dailyBonusMaxPageSize
	}

	location := loadPromotionTimezoneLocation(cfg.Timezone)
	now := promotionDailyCreditNow().In(location)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	dayEnd := dayStart.AddDate(0, 0, 1)

	result := &DailyBonusUsageResult{
		Global: DailyBonusUsage{
			Enabled:   cfg.Enabled,
			AmountUSD: currency.USDToUserCurrency(cfg.AmountUSD),
			Currency:  currency.Code,
			Timezone:  cfg.Timezone,
			GrantDate: dayStart.Format("2006-01-02"),
		},
		Records:  []DailyBonusUsageRecord{},
		Page:     page,
		PageSize: pageSize,
	}
	if !cfg.Enabled || userID <= 0 {
		return result, nil
	}

	if s.repo != nil {
		grant, err := s.repo.GetGrant(ctx, userID, result.Global.GrantDate)
		if err != nil {
			return nil, err
		}
		if grant != nil {
			result.Global.Claimed = true
			result.Global.AmountUSD = grant.AmountUSD
			result.Global.RemainingUSD = grant.RemainingUSD
		}
	}
	// usage_logs 是异步落库的，用户也可能在结账后才领取（claim 在抵扣之后），
	// 所以有流水就照常查，不拿「未领取」当过滤条件；真没抵扣过的请求本来也不会被
	// daily_credit_cost > 0 选中。
	if s.usage == nil {
		return result, nil
	}

	count, coveredTotal, err := s.usage.AggregateDailyCreditUsage(ctx, userID, dayStart, dayEnd)
	if err != nil {
		return nil, err
	}
	result.Global.RequestCount = count
	result.Global.CoveredTotal = coveredTotal
	result.Total = count
	result.Pages = 0
	if count > 0 {
		result.Pages = int((count + int64(pageSize) - 1) / int64(pageSize))
	}
	if count == 0 {
		return result, nil
	}

	params := pagination.PaginationParams{Page: page, PageSize: pageSize}
	logs, pageInfo, err := s.usage.ListDailyCreditUsage(ctx, userID, dayStart, dayEnd, params)
	if err != nil {
		return nil, err
	}
	if pageInfo != nil {
		result.Total = pageInfo.Total
		result.Pages = pageInfo.Pages
	}

	records := make([]DailyBonusUsageRecord, 0, len(logs))
	for _, log := range logs {
		covered := log.DailyCreditCost
		if covered < 0 {
			covered = 0
		}
		balanceCharged := log.ActualCost - covered
		if balanceCharged < 0 {
			balanceCharged = 0
		}
		records = append(records, DailyBonusUsageRecord{
			UsageLog:       log,
			CoveredAmount:  covered,
			BalanceCharged: balanceCharged,
		})
	}
	result.Records = records
	return result, nil
}
