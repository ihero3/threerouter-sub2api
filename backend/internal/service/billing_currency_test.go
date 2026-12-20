package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type billingCurrencySettingRepoStub struct {
	values map[string]string
}

func (s *billingCurrencySettingRepoStub) Get(_ context.Context, key string) (*Setting, error) {
	return &Setting{Key: key, Value: s.values[key]}, nil
}

func (s *billingCurrencySettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	return s.values[key], nil
}

func (s *billingCurrencySettingRepoStub) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

func (s *billingCurrencySettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = s.values[key]
	}
	return out, nil
}

func (s *billingCurrencySettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	for key, value := range values {
		s.values[key] = value
	}
	return nil
}

func (s *billingCurrencySettingRepoStub) GetAll(_ context.Context) (map[string]string, error) {
	return s.values, nil
}

func (s *billingCurrencySettingRepoStub) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

func TestBillingCurrencyCNYSiteUsesDirectCNYPrices(t *testing.T) {
	svc := NewSettingService(&billingCurrencySettingRepoStub{values: map[string]string{
		SettingKeyActiveSite:            "site_b",
		SettingKeySiteProfiles:          `{"site_b":{"name":"ThreeVideo"}}`,
		SettingSubscriptionUSDToCNYRate: "1",
	}}, nil)

	got := svc.BillingCurrency(context.Background())
	require.Equal(t, BalanceCurrencyCNY, got.Code)
	require.Equal(t, float64(1), got.Rate)
	require.InDelta(t, 0.2613, got.USDToUserCurrency(0.2613), 1e-9, "CNY 站点价格数字直接是人民币，不再乘汇率")
}

func TestBillingCurrencyUSDSiteKeepsHistory(t *testing.T) {
	svc := NewSettingService(&billingCurrencySettingRepoStub{values: map[string]string{
		SettingKeyActiveSite:            "site_a",
		SettingKeySiteProfiles:          `{"site_b":{"name":"ThreeVideo"}}`,
		SettingSubscriptionUSDToCNYRate: "7.2",
	}}, nil)

	got := svc.BillingCurrency(context.Background())
	require.Equal(t, BalanceCurrencyUSD, got.Code)
	require.Equal(t, float64(1), got.Rate)
	require.InDelta(t, 0.1, got.USDToUserCurrency(0.1), 1e-9)
}

func TestUsageBillingCommandUsesDirectSiteCurrencyForAllQuotas(t *testing.T) {
	p := &postUsageBillingParams{
		Cost:          &CostBreakdown{TotalCost: 1.005, ActualCost: 1.3065},
		User:          &User{ID: 1},
		APIKey:        &APIKey{ID: 2, Quota: 100},
		Account:       &Account{ID: 3},
		APIKeyService: &apiKeyQuotaUpdaterStub{},
	}

	cmd := buildUsageBillingCommand("req-billing-currency", nil, p)
	require.NotNil(t, cmd)
	require.InDelta(t, 1.3065, cmd.BalanceCost, 1e-9, "价格数字直接是站点币种，余额不二次换算")
	require.InDelta(t, 1.3065, cmd.APIKeyQuotaCost, 1e-9, "API Key 额度与余额同口径")
	require.Zero(t, cmd.SubscriptionCost, "余额请求不占订阅额度")
}

func TestUsageBillingCommandUsesDirectCostForSubscriptionQuota(t *testing.T) {
	p := &postUsageBillingParams{
		Cost:               &CostBreakdown{TotalCost: 1.005, ActualCost: 1.3065},
		User:               &User{ID: 1},
		APIKey:             &APIKey{ID: 2, Quota: 100},
		Account:            &Account{ID: 3},
		Subscription:       &UserSubscription{ID: 4},
		IsSubscriptionBill: true,
	}

	cmd := buildUsageBillingCommand("req-billing-currency-sub", nil, p)
	require.NotNil(t, cmd)
	require.InDelta(t, 1.3065, cmd.SubscriptionCost, 1e-9, "订阅额度不再保留 USD 内部口径")
	require.Zero(t, cmd.BalanceCost, "订阅请求不扣余额")
}
