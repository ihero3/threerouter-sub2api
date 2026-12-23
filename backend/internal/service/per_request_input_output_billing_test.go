package service

import (
	"math"
	"testing"
)

func newTestInputOutputResolver() *ModelPricingResolver {
	return &ModelPricingResolver{}
}

func TestCalculatePerRequestCost_InputAndOutputPrices(t *testing.T) {
	resolver := newTestInputOutputResolver()
	bs := &BillingService{}

	tests := []struct {
		name     string
		resolved *ResolvedPricing
		input    CostInput
		want     float64
	}{
		{
			name: "legacy per_request_price only keeps original cost",
			resolved: &ResolvedPricing{
				Mode:                   BillingModeImage,
				DefaultPerRequestPrice: 0.05,
			},
			input: CostInput{
				RequestCount:    3,
				SizeTier:        "1K",
				InputImageCount: 2,
				Resolver:        resolver,
			},
			want: 0.15,
		},
		{
			name: "image split input and output prices",
			resolved: &ResolvedPricing{
				Mode:                         BillingModeImage,
				DefaultPerRequestInputPrice:  0.02,
				DefaultPerRequestOutputPrice: 0.05,
			},
			input: CostInput{
				RequestCount:    3,
				SizeTier:        "1K",
				InputImageCount: 2,
				Resolver:        resolver,
			},
			want: 0.19,
		},
		{
			name: "video split input images and output per second",
			resolved: &ResolvedPricing{
				Mode:                         BillingModeVideo,
				DefaultPerRequestInputPrice:  0.01,
				DefaultPerRequestOutputPrice: 0.3,
			},
			input: CostInput{
				UsageUnits:      5,
				SizeTier:        "720p",
				InputImageCount: 1,
				Resolver:        resolver,
			},
			want: 1.51,
		},
		{
			name: "tier prices override defaults for both input and output",
			resolved: &ResolvedPricing{
				Mode:                         BillingModeImage,
				DefaultPerRequestInputPrice:  0.02,
				DefaultPerRequestOutputPrice: 0.05,
				RequestTiers: []PricingInterval{
					{TierLabel: "1K", PerRequestInputPrice: floatPtr(0.01), PerRequestOutputPrice: floatPtr(0.03)},
					{TierLabel: "2K", PerRequestInputPrice: floatPtr(0.04), PerRequestOutputPrice: floatPtr(0.09)},
				},
			},
			input: CostInput{
				RequestCount:    2,
				SizeTier:        "2K",
				InputImageCount: 1,
				Resolver:        resolver,
			},
			want: 0.22,
		},
		{
			name: "tier legacy output price falls back when output price is nil",
			resolved: &ResolvedPricing{
				Mode:                        BillingModeImage,
				DefaultPerRequestInputPrice: 0.02,
				RequestTiers: []PricingInterval{
					{TierLabel: "1K", PerRequestPrice: floatPtr(0.11)},
				},
			},
			input: CostInput{
				RequestCount:    2,
				SizeTier:        "1K",
				InputImageCount: 1,
				Resolver:        resolver,
			},
			want: 0.24,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bd, err := bs.calculatePerRequestCost(tt.resolved, tt.input)
			if err != nil {
				t.Fatalf("calculatePerRequestCost() error = %v", err)
			}
			if math.Abs(bd.TotalCost-tt.want) > 1e-9 {
				t.Fatalf("TotalCost = %v, want %v", bd.TotalCost, tt.want)
			}
		})
	}
}

func TestMaxPerRequestPrice_IncludesInputAndOutput(t *testing.T) {
	resolved := &ResolvedPricing{
		Mode:                         BillingModeVideo,
		DefaultPerRequestInputPrice:  0.01,
		DefaultPerRequestOutputPrice: 0.3,
		RequestTiers: []PricingInterval{
			{TierLabel: "1080p", PerRequestInputPrice: floatPtr(0.02), PerRequestOutputPrice: floatPtr(0.8)},
		},
	}
	if got := maxPerRequestPrice(resolved); math.Abs(got-0.82) > 1e-9 {
		t.Fatalf("maxPerRequestPrice() = %v, want 0.82", got)
	}
	legacy := &ResolvedPricing{
		Mode:                   BillingModeVideo,
		DefaultPerRequestPrice: 0.3,
		RequestTiers: []PricingInterval{
			{TierLabel: "1080p", PerRequestPrice: floatPtr(0.8)},
		},
	}
	if got := maxPerRequestPrice(legacy); math.Abs(got-0.8) > 1e-9 {
		t.Fatalf("legacy maxPerRequestPrice() = %v, want 0.8", got)
	}
}
