package handler

import (
	"math"
	"strconv"
	"strings"
)

func parseCouponOAuthAmount(raw string) *float64 {
	amount, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil
	}
	return &amount
}
