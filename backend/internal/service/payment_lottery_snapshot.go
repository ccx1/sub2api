package service

import (
	"math"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

func addLotteryQualificationSnapshot(snapshot map[string]any, selection *payment.InstanceSelection, request CreateOrderRequest, principal float64) map[string]any {
	if request.OrderType != payment.OrderTypeBalance || principal <= 0 || math.IsNaN(principal) || math.IsInf(principal, 0) {
		return snapshot
	}
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	currency := payment.DefaultPaymentCurrency
	if selection != nil {
		currency = paymentProviderConfigCurrency(selection.ProviderKey, selection.Config)
	}
	qualification := map[string]any{
		"version": 1, "currency": currency,
		"principal": decimal.NewFromFloat(principal).String(),
	}
	if currency == payment.DefaultPaymentCurrency {
		qualification["principal_cny"] = decimal.NewFromFloat(principal).Round(2).StringFixed(2)
		qualification["cny_rate"] = "1"
	}
	// 未固定人民币汇率的外币订单留作待核，不借用充值倍率或订阅汇率推断资格。
	snapshot["lottery_qualification"] = qualification
	return snapshot
}
