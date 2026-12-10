//go:build unit

package service

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRechargeCouponSelectionChecksAllConfirmedTerms(t *testing.T) {
	pay, credited := 18.5, 40.0
	req := CreateOrderRequest{CouponID: 17, CouponInstanceID: "instance-a", ExpectedCouponCurrency: "CNY",
		ExpectedCouponPayAmount: &pay, ExpectedCouponCredited: &credited}
	quote := couponFinalSelection{InstanceID: "instance-a", Currency: "CNY", PayAmount: pay, Credited: credited}
	require.NoError(t, validateCouponFinalSelection(req, quote))
	for _, changed := range []couponFinalSelection{
		{InstanceID: "instance-b", Currency: "CNY", PayAmount: pay, Credited: credited},
		{InstanceID: "instance-a", Currency: "USD", PayAmount: pay, Credited: credited},
		{InstanceID: "instance-a", Currency: "CNY", PayAmount: 19, Credited: credited},
		{InstanceID: "instance-a", Currency: "CNY", PayAmount: pay, Credited: 39},
	} {
		require.Error(t, validateCouponFinalSelection(req, changed))
	}
	req.ExpectedCouponCredited = nil
	require.Error(t, validateCouponFinalSelection(req, quote))
	nan := math.NaN()
	req.ExpectedCouponCredited = &nan
	require.Error(t, validateCouponFinalSelection(req, quote))
}
