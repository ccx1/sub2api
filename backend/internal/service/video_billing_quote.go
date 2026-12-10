package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
)

// VideoTariffSnapshot 只保存创建时的计价依据，不保存账号或凭据。
type VideoTariffSnapshot struct {
	Mode           BillingMode `json:"mode"`
	UnitPrice      float64     `json:"unit_price"`
	RateMultiplier *float64    `json:"rate_multiplier,omitempty"`
}

func (q *VideoTariffSnapshot) Fingerprint() string {
	if q == nil {
		return ""
	}
	encoded, err := json.Marshal(q)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func (s *OpenAIGatewayService) QuoteOpenAIVideo(ctx context.Context, key *APIKey, model, resolution string) (*VideoTariffSnapshot, error) {
	if s == nil || s.billingService == nil || key == nil || key.Group == nil {
		return nil, fmt.Errorf("video pricing is unavailable")
	}
	key = s.apiKeyWithFreshVideoPricing(ctx, key)
	resolved := s.resolveOpenAIChannelPricing(ctx, model, key)
	if resolved != nil && resolved.Mode != BillingModeVideo && resolved.Mode != BillingModePerRequest {
		return nil, fmt.Errorf("video requires explicit per-second or per-request pricing")
	}
	preferCard := resolved != nil && (resolved.Source == PricingSourceGroup || resolution == "4k" && resolvedVideoHasExactTier(resolved, resolution))
	if !preferCard && apiKeyHasConfiguredVideoPrice(key, model, resolution) {
		cost := s.billingService.CalculateVideoCost(model, resolution, 1, 1, videoPriceConfigFromAPIKey(key), 1)
		return checkedVideoTariff(BillingModeVideo, cost.ActualCost)
	}
	if resolved != nil {
		unit := s.resolver.GetRequestTierPrice(resolved, resolution)
		if unit <= 0 {
			unit = resolved.DefaultPerRequestPrice
		}
		return checkedVideoTariff(resolved.Mode, unit)
	}
	return nil, fmt.Errorf("configure an explicit video price before creating a task")
}

func checkedVideoTariff(mode BillingMode, unit float64) (*VideoTariffSnapshot, error) {
	if !(unit > 0) || math.IsNaN(unit) || math.IsInf(unit, 0) {
		return nil, fmt.Errorf("video price is missing or invalid")
	}
	return &VideoTariffSnapshot{Mode: mode, UnitPrice: unit}, nil
}

func resolvedVideoHasExactTier(resolved *ResolvedPricing, resolution string) bool {
	if resolved == nil || resolved.Source != PricingSourceChannel ||
		(resolved.Mode != BillingModeVideo && resolved.Mode != BillingModePerRequest && resolved.Mode != BillingModeImage) {
		return false
	}
	for _, tier := range resolved.RequestTiers {
		if tier.TierLabel == resolution && tier.PerRequestPrice != nil {
			return true
		}
	}
	return false
}

func (s *OpenAIGatewayService) apiKeyWithFreshVideoPricing(ctx context.Context, key *APIKey) *APIKey {
	if key == nil || key.GroupID == nil || s == nil || s.channelService == nil || s.channelService.groupRepo == nil {
		return key
	}
	fresh, err := s.channelService.groupRepo.GetByIDLite(ctx, *key.GroupID)
	if err != nil || fresh == nil || fresh.ID != *key.GroupID {
		return key
	}
	group := *fresh
	if key.Group != nil {
		group = *key.Group
	}
	// 只刷新单价，不改请求时已确定的分组/用户优惠和独立视频倍率。
	group.ModelPricing, group.VideoModelPrices = fresh.ModelPricing, fresh.VideoModelPrices
	group.VideoPrice480P, group.VideoPrice720P, group.VideoPrice1080P = fresh.VideoPrice480P, fresh.VideoPrice720P, fresh.VideoPrice1080P
	clone := *key
	clone.Group = &group
	return &clone
}

func (s *OpenAIGatewayService) calculateVideoCostWithExactDuration(model, resolution string, count, seconds int, config *VideoPriceConfig, rate float64) *CostBreakdown {
	cost := s.billingService.CalculateVideoCost(model, resolution, count, 1, config, rate)
	cost.TotalCost *= float64(seconds)
	cost.ActualCost *= float64(seconds)
	return cost
}

func (s *OpenAIGatewayService) FreezeVideoTariffMultiplier(ctx context.Context, key *APIKey, account *Account, tariff *VideoTariffSnapshot) error {
	if tariff == nil || key == nil || key.User == nil || account == nil {
		return fmt.Errorf("video quote context is missing")
	}
	rate := 1.0
	if s.cfg != nil {
		rate = s.cfg.Default.RateMultiplier
	}
	if key.GroupID != nil && key.Group != nil {
		rate = s.ResolveUserGroupRateMultiplier(withGroupUsagePolicySnapshot(ctx, key), key.User.ID, *key.GroupID, key.Group.RateMultiplier)
	}
	rate = resolveVideoRateMultiplier(key, rate*account.UserGroupRateMultiplier())
	if rate < 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return fmt.Errorf("invalid video rate multiplier")
	}
	tariff.RateMultiplier = &rate
	return nil
}

func (q *VideoTariffSnapshot) CompletionCost(seconds float64) (float64, error) {
	if q == nil || q.UnitPrice <= 0 || math.IsNaN(q.UnitPrice) || math.IsInf(q.UnitPrice, 0) {
		return 0, fmt.Errorf("invalid accepted video quote")
	}
	units := 1.0
	switch q.Mode {
	case BillingModeVideo:
		if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return 0, fmt.Errorf("invalid completed video duration")
		}
		units = seconds
	case BillingModePerRequest:
	default:
		return 0, fmt.Errorf("invalid accepted video billing mode")
	}
	cost := q.UnitPrice * units
	if math.IsNaN(cost) || math.IsInf(cost, 0) {
		return 0, fmt.Errorf("completed video cost exceeds supported range")
	}
	return cost, nil
}
