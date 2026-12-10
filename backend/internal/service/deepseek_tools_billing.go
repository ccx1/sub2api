package service

import (
	"context"
	"fmt"
	"math"
	"strings"
)

func isDeepseekToolPricingPattern(pattern string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	for _, endpoint := range []string{"search", "fetch", "ocr", "asr", "tts"} {
		if pattern == "deepseek-tools-"+endpoint {
			return true
		}
	}
	return false
}

// 独立工具不走 Token 价卡；一个计费单位分别为调用、页、秒或字符。
func (s *BillingService) calculateDeepseekToolCost(ctx context.Context, resolver *ModelPricingResolver, apiKey *APIKey, usage DeepseekToolsUsage, multiplier float64) (*CostBreakdown, error) {
	cost := &CostBreakdown{BillingMode: string(BillingModePerRequest)}
	if usage.Units <= 0 {
		return cost, nil
	}
	prices := map[string]float64{"search": 0.75 / 1000, "fetch": 0.75 / 1000, "ocr": 0.225 / 1000, "asr": 0.116 / 3600, "tts": 0.45 / 10000}
	unitPrice, ok := prices[usage.Endpoint]
	if !ok {
		return nil, fmt.Errorf("unknown DeepSeek billing endpoint %q", usage.Endpoint)
	}
	if math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return nil, fmt.Errorf("invalid DeepSeek billing multiplier")
	}
	if resolver != nil && apiKey != nil && apiKey.Group != nil {
		group, model := apiKey.Group, usage.Model()
		ctx = WithResolvedTargetPlatform(ctx, PlatformDeepseek)
		pricing, source := matchDeepseekGroupToolPricing(group, model), PricingSourceGroup
		if pricing == nil {
			pricing, source = resolver.lookupChannelPricingNormalized(ctx, group.ID, model), PricingSourceChannel
		}
		if pricing != nil && pricing.BillingMode == BillingModePerRequest {
			resolved := resolver.resolveConfiguredPricing(pricing, model, source)
			return s.CalculateCostUnified(CostInput{Ctx: ctx, Model: model, GroupID: &group.ID, Group: group,
				RequestCount: usage.Units, SizeTier: "deepseek_" + usage.Endpoint,
				RateMultiplier: multiplier, Resolver: resolver, Resolved: resolved})
		}
	}
	cost.TotalCost = unitPrice * float64(usage.Units)
	cost.ActualCost = cost.TotalCost * math.Max(0, multiplier)
	return cost, nil
}

func matchDeepseekGroupToolPricing(group *Group, model string) *ChannelModelPricing {
	// Composite 中同名价卡按供应商隔离，先具体 DeepSeek，再旧未标平台卡。
	platforms := []string{PlatformDeepseek, ""}
	if group.Platform == PlatformComposite {
		platforms = []string{PlatformDeepseek, PlatformComposite, ""}
	}
	for _, platform := range platforms {
		filtered := *group
		filtered.ModelPricing = nil
		for _, entry := range group.ModelPricing {
			if entry.Platform == platform && entry.BillingMode == BillingModePerRequest {
				filtered.ModelPricing = append(filtered.ModelPricing, entry)
			}
		}
		if pricing := matchGroupModelPricing(&filtered, model); pricing != nil {
			return pricing
		}
	}
	return nil
}
