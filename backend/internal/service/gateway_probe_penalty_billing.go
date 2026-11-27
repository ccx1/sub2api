package service

import (
	"context"
	"time"
)

type probePenaltyBillingInput struct {
	Result          *ForwardResult
	Account         *Account
	APIKey          *APIKey
	Cost            *CostBreakdown
	BillingModel    string
	Multiplier      float64
	ImageMultiplier float64
	PricingAt       time.Time
}

func (s *GatewayService) applyProbePenaltyBilling(ctx context.Context, input probePenaltyBillingInput) error {
	result := input.Result
	if !result.ProbePenaltyEligible || input.Account.ProbePenaltyMinimum() <= 0 || IsExclusivePrivateRequest(input.APIKey) {
		return nil
	}
	if input.Cost == nil || (input.Cost.BillingMode != "" && input.Cost.BillingMode != string(BillingModeToken)) {
		return nil
	}
	if !s.ProbePenaltySettlementEnabled() {
		return ErrBillingServiceUnavailable
	}
	outputPrice := 0.0
	if input.Cost != nil && result.Usage.OutputTokens > 0 {
		outputPrice = input.Cost.OutputCost / float64(result.Usage.OutputTokens) * input.Multiplier
	} else if input.Cost != nil {
		one := *result
		one.Usage.OutputTokens = 1
		if quote := s.calculateRecordUsageCost(ctx, &one, input.APIKey, input.BillingModel, input.Multiplier, input.ImageMultiplier, input.PricingAt); quote != nil {
			outputPrice = quote.OutputCost * input.Multiplier
		}
	}
	penalty, err := calculateProbePenalty(input.Cost, input.Account.ProbePenaltyMinimum(), outputPrice, result.Usage.OutputTokens)
	if err != nil {
		return err
	}
	result.ProbePenalty = penalty
	if penalty != nil {
		input.Cost.ActualCost = penalty.ActualCost
	}
	return nil
}
