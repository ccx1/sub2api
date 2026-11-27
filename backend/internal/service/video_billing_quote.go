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
	resolved := s.resolveOpenAIChannelPricing(ctx, model, key)
	if resolved != nil {
		if resolved.Mode != BillingModeVideo && resolved.Mode != BillingModePerRequest {
			return nil, fmt.Errorf("video requires explicit per-second or per-request pricing")
		}
		unit := s.resolver.GetRequestTierPrice(resolved, resolution)
		if unit <= 0 {
			unit = resolved.DefaultPerRequestPrice
		}
		if !(unit > 0) || math.IsNaN(unit) || math.IsInf(unit, 0) {
			return nil, fmt.Errorf("video price is missing or invalid")
		}
		return &VideoTariffSnapshot{Mode: resolved.Mode, UnitPrice: unit}, nil
	}
	if !apiKeyHasConfiguredVideoPrice(key, model, resolution) {
		return nil, fmt.Errorf("configure an explicit video price before creating a task")
	}
	cost := s.billingService.CalculateVideoCost(model, resolution, 1, 1, videoPriceConfigFromAPIKey(key), 1)
	if cost == nil || !(cost.ActualCost > 0) || math.IsNaN(cost.ActualCost) || math.IsInf(cost.ActualCost, 0) {
		return nil, fmt.Errorf("video price is missing or invalid")
	}
	return &VideoTariffSnapshot{Mode: BillingModeVideo, UnitPrice: cost.ActualCost}, nil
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
		rate = s.ResolveUserGroupRateMultiplier(ctx, key.User.ID, *key.GroupID, key.Group.RateMultiplier)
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
