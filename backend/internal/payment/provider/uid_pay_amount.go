package provider

import (
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"
)

var uidPaymentAmountPattern = regexp.MustCompile(`^[0-9]{1,7}(\.[0-9]{1,8})?$`)

// 上游金额可带代币精度，但不接受指数或无界数字，避免异常载荷触发大整数扩展。
func parseUIDPaymentAmount(raw string) (decimal.Decimal, error) {
	if !uidPaymentAmountPattern.MatchString(raw) {
		return decimal.Zero, fmt.Errorf("invalid UID payment amount")
	}
	amount, err := decimal.NewFromString(raw)
	if err != nil || !amount.IsPositive() {
		return decimal.Zero, fmt.Errorf("invalid UID payment amount")
	}
	return amount, nil
}
