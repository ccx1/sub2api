//go:build unit

package handler

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestRechargeCouponResumeKeepsSignedSelection(t *testing.T) {
	pay, credited := 18.5, 40.0
	for _, requested := range []int64{0, 17} {
		req := CreateOrderRequest{CouponID: requested}
		err := applyWeChatPaymentResumeClaims(&req, &service.WeChatPaymentResumeClaims{OpenID: "openid", CouponID: 17,
			CouponInstanceID: "instance-a", ExpectedCouponPayAmount: &pay, ExpectedCouponCredited: &credited, ExpectedCouponCurrency: "CNY"})
		require.NoError(t, err)
		require.Equal(t, int64(17), req.CouponID)
		require.Equal(t, "instance-a", req.CouponInstanceID)
		require.Equal(t, pay, *req.ExpectedCouponPayAmount)
		require.Equal(t, credited, *req.ExpectedCouponCredited)
		require.Equal(t, "CNY", req.ExpectedCouponCurrency)
	}
	for _, claims := range []service.WeChatPaymentResumeClaims{
		{OpenID: "openid", CouponID: -1},
		{OpenID: "openid", CouponID: 18},
		{OpenID: "openid", CouponID: 0},
	} {
		req := CreateOrderRequest{CouponID: 17}
		require.Error(t, applyWeChatPaymentResumeClaims(&req, &claims))
	}
}

func TestRechargeCouponOAuthContextRoundTrip(t *testing.T) {
	encoded, err := encodeWeChatPaymentOAuthContext(wechatPaymentOAuthContext{CouponID: 17, PaymentType: "wxpay", Amount: "20"})
	require.NoError(t, err)
	decoded, err := decodeWeChatPaymentOAuthContext(encoded)
	require.NoError(t, err)
	require.Equal(t, int64(17), decoded.CouponID)
}
