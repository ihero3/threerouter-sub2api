package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPIKeyAuthSnapshotGroupPricingRoundtrip(t *testing.T) {
	groupID := int64(50)
	inputPrice := 1e-6
	outputPrice := 2e-6
	apiKey := &APIKey{
		ID: 82, UserID: 40, GroupID: &groupID, Key: "sk-pricing-roundtrip", Status: StatusActive,
		User: &User{ID: 40, Status: StatusActive},
		Group: &Group{
			ID: groupID, Name: "pricing-roundtrip", Platform: PlatformAnthropic, Status: StatusActive,
			LongContextPricingEnabled: true,
			ModelPricing: []ChannelModelPricing{{
				Models: []string{"claude-sonnet-*"}, BillingMode: BillingModeToken,
				InputPrice: &inputPrice, OutputPrice: &outputPrice,
			}},
		},
	}
	svc := &APIKeyService{}

	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), apiKey)})
	require.NoError(t, err)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))

	materialized, used, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.NotNil(t, materialized.Group)
	require.True(t, materialized.Group.LongContextPricingEnabled)
	require.Equal(t, apiKey.Group.ModelPricing, materialized.Group.ModelPricing)

	billing := &BillingService{fallbackPrices: map[string]*ModelPricing{
		"claude-sonnet-4": {InputPricePerToken: 3e-6, OutputPricePerToken: 15e-6},
	}}
	resolver := NewModelPricingResolver(nil, billing)
	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", Group: materialized.Group})
	require.Equal(t, PricingSourceGroup, resolved.Source)
	require.True(t, resolved.longContextPricingEnabled)
	require.InDelta(t, inputPrice, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, outputPrice, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

// TestAPIKeyAuthSnapshotAudioPricingRoundtrip 分组四个音频价字段必须完整穿过
// 认证快照的 JSON 往返（与 L2 缓存同构）：漏掉 audio_price_per_sec 时，
// 网关拿到的 apiKey.Group 缺 PerSec，media_audio 计费会静默回退按分钟，
// 与配置面板的「按秒计费」不符（真实资损口径漂移）。
func TestAPIKeyAuthSnapshotAudioPricingRoundtrip(t *testing.T) {
	groupID := int64(51)
	perMin := 0.05
	perMChars := 15.0
	perHour := 0.10
	perSec := 0.02
	apiKey := &APIKey{
		ID: 83, UserID: 41, GroupID: &groupID, Key: "sk-audio-roundtrip", Status: StatusActive,
		User: &User{ID: 41, Status: StatusActive},
		Group: &Group{
			ID: groupID, Name: "audio-pricing-roundtrip", Platform: PlatformOpenAI, Status: StatusActive,
			RateMultiplier:               1,
			AudioRealtimePricePerMin:     &perMin,
			AudioTTSPricePerMillionChars: &perMChars,
			AudioSTTPricePerHour:         &perHour,
			AudioPricePerSec:             &perSec,
		},
	}
	svc := &APIKeyService{}

	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), apiKey)})
	require.NoError(t, err)
	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))

	materialized, used, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.NotNil(t, materialized.Group)

	require.NotNil(t, materialized.Group.AudioPricePerSec, "audio_price_per_sec 必须随快照往返保住")
	require.InDelta(t, perSec, *materialized.Group.AudioPricePerSec, 1e-12)
	require.NotNil(t, materialized.Group.AudioSTTPricePerHour)
	require.InDelta(t, perHour, *materialized.Group.AudioSTTPricePerHour, 1e-12)
	require.NotNil(t, materialized.Group.AudioRealtimePricePerMin)
	require.InDelta(t, perMin, *materialized.Group.AudioRealtimePricePerMin, 1e-12)
	require.NotNil(t, materialized.Group.AudioTTSPricePerMillionChars)
	require.InDelta(t, perMChars, *materialized.Group.AudioTTSPricePerMillionChars, 1e-12)

	// 快照物化出的 apiKey 必须能被音频计费层读到每秒价（否则回退按分钟）。
	cfg := groupAudioPriceConfigFromAPIKey(materialized)
	require.NotNil(t, cfg)
	require.NotNil(t, cfg.PerSec)
	require.InDelta(t, perSec, *cfg.PerSec, 1e-12)

	billing := NewBillingService(nil, nil)
	cost, _ := calculateAudioTaskCostBreakdown(context.Background(), billing, nil, materialized, "tts-1", 10, 10, 0)
	require.NotNil(t, cost)
	require.InDelta(t, 0.2, cost.ActualCost, 1e-9, "10 秒 × 每秒价 0.02 必须走按秒，而不是回退到按分钟")

	// 旧版本快照必须被淘汰（否则新字段缺失的旧快照仍会被当作有效快照复用）。
	cached.Snapshot.Version = apiKeyAuthSnapshotVersion - 1
	_, usedOld, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.False(t, usedOld, "版本号落后的快照必须淘汰回源")
}
