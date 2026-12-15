package service

import (
	"os"
	"strings"
	"testing"
)

// TestSiteProfileBalanceCurrencyBackfill 锁死历史 site_profiles 的币种回填：
// B 站线上配置里没有 balance_currency，读取时必须得到 CNY；A 站及未知站点
// 一律保持 USD，避免把主站金额展示改成人民币。
func TestSiteProfileBalanceCurrencyBackfill(t *testing.T) {
	profiles := parseSiteProfiles(`{"site_a":{"name":"Three Router"},"site_b":{"name":"ThreeVideo"}}`)
	if got := profiles["site_a"].BalanceCurrency; got != BalanceCurrencyUSD {
		t.Fatalf("site_a balance currency = %q, want %s", got, BalanceCurrencyUSD)
	}
	if got := profiles["site_b"].BalanceCurrency; got != BalanceCurrencyCNY {
		t.Fatalf("site_b balance currency = %q, want %s", got, BalanceCurrencyCNY)
	}

	// 显式配置优先：管理员可把 site_b 改回 USD。
	explicit := parseSiteProfiles(`{"site_a":{"balance_currency":"CNY"},"site_b":{"balance_currency":"USD"}}`)
	if got := explicit["site_a"].BalanceCurrency; got != BalanceCurrencyCNY {
		t.Fatalf("explicit site_a currency = %q, want CNY", got)
	}
	if got := explicit["site_b"].BalanceCurrency; got != BalanceCurrencyUSD {
		t.Fatalf("explicit site_b currency = %q, want USD", got)
	}

	// 非法值回落 USD，绝不把未知币种透给前端。
	invalid := parseSiteProfiles(`{"site_b":{"balance_currency":"BTC"}}`)
	if got := invalid["site_b"].BalanceCurrency; got != BalanceCurrencyUSD {
		t.Fatalf("invalid currency = %q, want USD", got)
	}
}

func TestBalanceCurrencyForActiveSite(t *testing.T) {
	legacy := map[string]string{
		SettingKeySiteProfiles: `{"site_a":{"name":"A"},"site_b":{"name":"B"}}`,
		SettingKeyActiveSite:   "site_b",
	}
	if got := balanceCurrencyForActiveSite(legacy); got != BalanceCurrencyCNY {
		t.Fatalf("active site_b currency = %q, want CNY", got)
	}

	// A 站没有 active_site / site_profiles 设置项，必须保持美元。
	if got := balanceCurrencyForActiveSite(map[string]string{}); got != BalanceCurrencyUSD {
		t.Fatalf("empty settings currency = %q, want USD", got)
	}
}

func TestParsePaymentConfigBalanceCurrency(t *testing.T) {
	svc := &PaymentConfigService{}
	cfg := svc.parsePaymentConfig(map[string]string{
		SettingKeySiteProfiles: `{"site_a":{"name":"A"},"site_b":{"name":"B"}}`,
		SettingKeyActiveSite:   "site_b",
	})
	if cfg.BalanceCurrency != BalanceCurrencyCNY {
		t.Fatalf("payment config balance currency = %q, want CNY", cfg.BalanceCurrency)
	}
	if got := svc.parsePaymentConfig(nil).BalanceCurrency; got != BalanceCurrencyUSD {
		t.Fatalf("default payment config balance currency = %q, want USD", got)
	}
}

// TestBalanceCurrencyWiringGuards 锁住后端到前端的四段链路：public settings、
// SSR 注入、DTO 与支付配置/checkout。任何一处漏改，前端首屏会读到 undefined
// 并把 B 站重新显示成美元。
func TestBalanceCurrencyWiringGuards(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return string(b)
	}

	public := read("setting_public.go")
	if strings.Count(public, "BalanceCurrency:") < 2 {
		t.Fatal("setting_public.go must map balance currency in both public settings and SSR injection")
	}
	if !strings.Contains(public, `json:"balance_currency"`) {
		t.Fatal("PublicSettingsInjectionPayload must expose balance_currency")
	}
	dto := read("../handler/dto/settings.go")
	if !strings.Contains(dto, `json:"balance_currency"`) {
		t.Fatal("dto.PublicSettings must expose balance_currency")
	}
	handler := read("../handler/setting_handler.go")
	if !strings.Contains(handler, "BalanceCurrency:") {
		t.Fatal("setting handler must pass balance currency to the DTO")
	}
	paymentHandler := read("../handler/payment_handler.go")
	if !strings.Contains(paymentHandler, "BalanceCurrency:") {
		t.Fatal("checkout info must expose balance currency")
	}
}
