//go:build unit

package service

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelUltrafastPricingRejectsNonFiniteAndNonPositive(t *testing.T) {
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, field := range []string{"fast", "flex", "ultrafast"} {
			card := ChannelModelPricing{}
			switch field {
			case "fast":
				card.FastMultiplier = &value
			case "flex":
				card.FlexMultiplier = &value
			default:
				card.UltrafastMultiplier = &value
			}
			require.Error(t, checkPricesNotNegative(card), field)
		}
	}
	for _, value := range []float64{0.000001, 1, 1.25, 3} {
		require.NoError(t, checkPricesNotNegative(ChannelModelPricing{UltrafastMultiplier: &value}))
	}
	require.NoError(t, checkPricesNotNegative(ChannelModelPricing{}), "缺字段沿用模型默认")
}

func TestChannelCacheTTLAllocationKeepsIndependentWriteFamilies(t *testing.T) {
	service := newTestBillingService()
	pricing := &ModelPricing{SupportsCacheBreakdown: true, CacheCreation5mPrice: 1, CacheCreation1hPrice: 2}
	tokens := UsageTokens{CacheCreationTokens: 10, CacheCreation5mTokens: 2, CacheCreation1hTokens: 3}
	require.Equal(t, 13.0, service.computeCacheCreationCost(pricing, tokens, 9, 1), "未分类5个token按5m补齐，不能漏计")
	longPrice := 5.0
	pricing.CacheCreation12hPricePerToken = &longPrice
	tokens.CacheCreation30mTokens, tokens.CacheCreation12hTokens = 4, 6
	require.Equal(t, 66.0, service.computeCacheCreationCost(pricing, tokens, 9, 1), "完整30m/12h桶优先且互斥，不再叠加5m/1h")
	zero := 0.0
	pricing.CacheCreation12hPricePerToken = &zero
	require.Equal(t, 36.0, service.computeCacheCreationCost(pricing, tokens, 9, 1), "显式12h零价不能回退")
}

func TestChannelUltrafastPricingOverridesBothBillingPaths(t *testing.T) {
	svc := &BillingService{fallbackPrices: make(map[string]*ModelPricing)}
	svc.initFallbackPricing()
	tokens := UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000, CacheCreationTokens: 1_000_000, CacheReadTokens: 1_000_000}
	for _, tc := range []struct {
		name string
		card string
		want float64
	}{
		{"unset", `{}`, 6},
		{"null", `{"ultrafast_multiplier":null}`, 6},
		{"custom", `{"ultrafast_multiplier":3}`, 3},
		{"standard price", `{"ultrafast_multiplier":1}`, 1},
		{"fractional", `{"ultrafast_multiplier":1.25}`, 1.25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var card ChannelModelPricing
			require.NoError(t, json.Unmarshal([]byte(tc.card), &card))
			card.Platform = PlatformOpenAI
			card.Models = []string{"gpt-6-astra"}
			card.InputPrice = pricingMultiplier(1e-6)
			card.OutputPrice = pricingMultiplier(2e-6)
			card.CacheWritePrice = pricingMultiplier(3e-6)
			card.CacheReadPrice = pricingMultiplier(0.1e-6)
			card.FastMultiplier = pricingMultiplier(2.5)
			card.FlexMultiplier = pricingMultiplier(0.4)
			groupID := int64(8907)
			resolver := NewModelPricingResolver(newChannelServiceWithPricings(groupID, []ChannelModelPricing{card}), svc)
			for name, calculate := range map[string]func(string) (*CostBreakdown, error){
				"legacy": func(tier string) (*CostBreakdown, error) {
					return svc.calculateCostInternalWithPolicy("gpt-6-astra", tokens, 1, tier, &card, false)
				},
				"unified": func(tier string) (*CostBreakdown, error) {
					return svc.CalculateCostUnified(CostInput{
						Ctx: context.Background(), Model: "gpt-6-astra", GroupID: &groupID,
						Tokens: tokens, RateMultiplier: 1, ServiceTier: tier, Resolver: resolver,
						DisableModelLongContextPricing: true,
					})
				},
			} {
				t.Run(name, func(t *testing.T) {
					cost, err := calculate(" UltraFast ")
					require.NoError(t, err)
					require.InDelta(t, tc.want, cost.InputCost, 1e-12)
					require.InDelta(t, 2*tc.want, cost.OutputCost, 1e-12)
					require.InDelta(t, 3*tc.want, cost.CacheCreationCost, 1e-12)
					require.InDelta(t, 0.1*tc.want, cost.CacheReadCost, 1e-12)
					for tier, multiplier := range map[string]float64{"priority": 2.5, "flex": 0.4, "default": 1} {
						control, err := calculate(tier)
						require.NoError(t, err)
						require.InDelta(t, multiplier, control.InputCost, 1e-12)
					}
				})
			}
			card.Intervals = []PricingInterval{{MinTokens: 100, InputMultiplier: pricingMultiplier(2)}}
			resolver = NewModelPricingResolver(newChannelServiceWithPricings(groupID, []ChannelModelPricing{card}), svc)
			intervalCost, err := svc.CalculateCostUnified(CostInput{
				Ctx: context.Background(), Model: "gpt-6-astra", GroupID: &groupID,
				Tokens: tokens, RateMultiplier: 1, ServiceTier: "ultrafast", Resolver: resolver,
				DisableModelLongContextPricing: true,
			})
			require.NoError(t, err)
			require.InDelta(t, 2*tc.want, intervalCost.InputCost, 1e-12)
			// A channel override must not mutate the model's shared default.
			catalog, err := svc.GetModelPricing("gpt-6-astra")
			require.NoError(t, err)
			require.Equal(t, 6.0, configuredServiceTierMultiplier("ultrafast", catalog))
		})
	}
}
