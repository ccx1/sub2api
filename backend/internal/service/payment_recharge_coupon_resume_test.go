//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRechargeCouponResumeTokenBindsIdentity(t *testing.T) {
	svc := NewPaymentResumeService([]byte("coupon-isolated-test-signing-key"))
	pay, credited := 18.5, 40.0
	for _, id := range []int64{0, 17} {
		token, err := svc.CreateWeChatPaymentResumeToken(WeChatPaymentResumeClaims{OpenID: "openid", CouponID: id,
			CouponInstanceID: "instance-a", ExpectedCouponPayAmount: &pay, ExpectedCouponCredited: &credited, ExpectedCouponCurrency: "CNY"})
		require.NoError(t, err)
		claims, err := svc.ParseWeChatPaymentResumeToken(token)
		require.NoError(t, err)
		require.Equal(t, id, claims.CouponID)
		if id > 0 {
			require.Equal(t, wechatPaymentResumeTokenType+"_coupon", claims.TokenType)
			require.Equal(t, "instance-a", claims.CouponInstanceID)
			require.Equal(t, pay, *claims.ExpectedCouponPayAmount)
			require.Equal(t, credited, *claims.ExpectedCouponCredited)
			require.Equal(t, "CNY", claims.ExpectedCouponCurrency)
		}
	}
	_, err := svc.CreateWeChatPaymentResumeToken(WeChatPaymentResumeClaims{OpenID: "openid", CouponID: -1})
	require.Error(t, err)
	for _, claims := range []WeChatPaymentResumeClaims{
		{OpenID: "openid", CouponID: 17, TokenType: wechatPaymentResumeTokenType},
		{OpenID: "openid", CouponID: 0, TokenType: wechatPaymentResumeTokenType + "_coupon"},
		{OpenID: "openid", CouponID: -1, TokenType: wechatPaymentResumeTokenType},
	} {
		claims.ExpiresAt = time.Now().Add(time.Hour).Unix()
		token, err := svc.createSignedToken(claims)
		require.NoError(t, err)
		_, err = svc.ParseWeChatPaymentResumeToken(token)
		require.Error(t, err)
	}
}
