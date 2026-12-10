package service

import "math"

// CustomerCostDetails 保存实际参与扣费的 Standard 报价，不根据当前分组配置重建历史。
type CustomerCostDetails struct {
	ClaudeRecovery *ClaudeRecoveryCostReceipt `json:"claude_recovery,omitempty"`
	Version                      int                  `json:"version"`
	FreeFast                     bool                 `json:"free_fast"`
	FreeUltrafast                bool                 `json:"free_ultrafast"`
	HeaderTimeoutRetries         int                  `json:"header_timeout_retries,omitempty"`
	RetryFactor                  float64              `json:"retry_factor,omitempty"`
	InputCost                    float64              `json:"input_cost"`
	OutputCost                   float64              `json:"output_cost"`
	ImageInputCost               float64              `json:"image_input_cost"`
	ImageOutputCost              float64              `json:"image_output_cost"`
	CacheCreationCost            float64              `json:"cache_creation_cost"`
	CacheReadCost                float64              `json:"cache_read_cost"`
	TotalCost                    float64              `json:"total_cost"`
	ActualCost                   float64              `json:"actual_cost"`
	Multiplier                   float64              `json:"multiplier"`
	ImageMinimumCharge           float64              `json:"image_minimum_charge,omitempty"`
	ImageMinimumChargeAdjustment float64              `json:"image_minimum_charge_adjustment,omitempty"`
	ProbePenalty                 *ProbePenaltyReceipt `json:"probe_penalty,omitempty"`
}

func newCustomerCostDetails(cost *CostBreakdown, tier string, multiplier float64) *CustomerCostDetails {
	if cost == nil || (cost.BillingMode != "" && cost.BillingMode != string(BillingModeToken)) {
		return nil
	}
	sum := cost.InputCost + cost.OutputCost + cost.ImageInputCost + cost.ImageOutputCost + cost.CacheCreationCost + cost.CacheReadCost
	for _, value := range []float64{sum, cost.InputCost, cost.OutputCost, cost.ImageInputCost, cost.ImageOutputCost, cost.CacheCreationCost, cost.CacheReadCost, cost.TotalCost, cost.ActualCost, multiplier} {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return nil
		}
	}
	if math.Abs(sum-cost.TotalCost) > 1e-12*math.Max(1, cost.TotalCost) || math.Abs(sum*multiplier-cost.ActualCost) > 1e-12*math.Max(1, cost.ActualCost) {
		return nil
	}
	return &CustomerCostDetails{
		Version: 1, FreeFast: tier == "priority" || tier == "fast", FreeUltrafast: tier == OpenAIFastTierUltrafast,
		InputCost: cost.InputCost, OutputCost: cost.OutputCost, ImageInputCost: cost.ImageInputCost, ImageOutputCost: cost.ImageOutputCost,
		CacheCreationCost: cost.CacheCreationCost, CacheReadCost: cost.CacheReadCost,
		TotalCost: cost.TotalCost, ActualCost: cost.ActualCost, Multiplier: multiplier,
	}
}
