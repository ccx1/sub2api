package service

import "math"

// 仅生成上游成本快照，不写入账本，也不使用用户/分组售价倍率。
func channelMonitorV3ProbeCost(usage *pelicanTestUsageCollector, billing *BillingService, account *Account) *float64 {
	if usage == nil || billing == nil || account == nil {
		return nil
	}
	total, priced := 0.0, false
	for _, request := range usage.requests {
		if !request.seen {
			continue
		}
		cost, err := billing.CalculateCostWithServiceTier(request.model, request.tokens, 1, request.serviceTier)
		if err != nil || cost == nil {
			continue
		}
		amount := cost.TotalCost * account.CostMultiplier()
		if math.IsNaN(amount) || math.IsInf(amount, 0) || amount < 0 {
			continue
		}
		total += amount
		priced = true
	}
	if !priced {
		return nil
	}
	return &total
}
