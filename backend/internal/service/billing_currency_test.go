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

func TestBillingCurrencyCNYSiteRejectsOneToOneRate(t *testing.T) {
	svc := NewSettingService(&billingCurrencySettingRepoStub{values: map[string]string{
		SettingKeyActiveSite:            "site_b",
		SettingKeySiteProfiles:          `{"site_b":{"name":"ThreeVideo"}}`,
		SettingSubscriptionUSDToCNYRate: "1",
	}}, nil)

	got := svc.BillingCurrency(context.Background())
	require.Equal(t, BalanceCurrencyCNY, got.Code)
	require.Equal(t, defaultUSDToCNYRate, got.Rate)
	require.InDelta(t, 7.2, got.USDToUserCurrency(1), 1e-9)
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

func TestUsageBillingCommandConvertsBalanceCostOnly(t *testing.T) {
	p := &postUsageBillingParams{
		Cost:            &CostBreakdown{TotalCost: 0.1, ActualCost: 0.1},
		User:            &User{ID: 1},
		APIKey:          &APIKey{ID: 2},
		Account:         &Account{ID: 3},
		BillingCurrency: BillingCurrency{Code: BalanceCurrencyCNY, Rate: 7.2},
	}

	cmd := buildUsageBillingCommand("req-billing-currency", nil, p)
	require.NotNil(t, cmd)
	require.InDelta(t, 0.72, cmd.BalanceCost, 1e-9, "CNY 站点余额按汇率扣款")
	require.Zero(t, cmd.SubscriptionCost, "订阅额度保持 USD 计量")
}
