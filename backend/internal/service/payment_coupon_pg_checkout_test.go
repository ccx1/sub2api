//go:build unit && integration

package service

import (
	"context"
	"net/url"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestRechargeCouponPostgresCheckoutBindsFeeAndCredit(t *testing.T) {
	s, _ := couponTestDB(t)
	ctx := context.Background()
	user := matureCouponTestUser(t, s.entClient)
	settings := &paymentFulfillmentSettingRepoStub{values: map[string]string{SettingPaymentEnabled: "true", SettingRechargeFeeRate: "9"}}
	s.configService = NewPaymentConfigService(s.entClient, settings, nil)
	s.registry = payment.NewRegistry()
	s.userRepo = &mockUserRepo{getByIDUser: &User{ID: user.ID, Email: user.Email, Status: StatusActive}}
	s.loadBalancer = payment.NewDefaultLoadBalancer(s.entClient, nil)
	for i, fee := range []float64{1, 3} {
		_, err := s.entClient.PaymentProviderInstance.Create().SetProviderKey(payment.TypeEasyPay).SetName("gateway-" + strconv.Itoa(i)).
			SetConfig(`{"pid":"test","pkey":"test-fixture","apiBase":"https://gateway.invalid","notifyUrl":"https://merchant.invalid/notify","returnUrl":"https://merchant.invalid/payment/result"}`).
			SetSupportedTypes("alipay").SetPaymentMode("popup").SetFeeRate(fee).Save(ctx)
		require.NoError(t, err)
	}
	template, err := s.SaveCouponTemplate(ctx, 0, CouponTemplate{Name: "fixed", Kind: "fixed", Currency: "CNY", MinAmount: 100, Value: 10, ValidDays: 7, Enabled: true})
	require.NoError(t, err)
	ids, err := s.IssueCoupons(ctx, CouponIssueRequest{TemplateID: template.ID, UserIDs: []int64{user.ID}, Quantity: 1, RequestID: "test-fee-bound-coupon"})
	require.NoError(t, err)
	other := matureCouponTestUser(t, s.entClient)
	_, err = s.QuoteCoupon(ctx, other.ID, ids[0], 100, "alipay")
	require.ErrorIs(t, err, coupon.ErrUnavailable)
	q, err := s.QuoteCoupon(ctx, user.ID, ids[0], 100, "alipay")
	require.NoError(t, err)
	require.Contains(t, []float64{1, 3}, q.FeeRate)
	require.NotEmpty(t, q.InstanceID)
	second, err := s.QuoteCoupon(ctx, user.ID, ids[0], 100, "alipay")
	require.NoError(t, err)
	require.Equal(t, q, second)
	req := CreateOrderRequest{UserID: user.ID, Amount: 100, PaymentType: "alipay", ReturnURL: "https://merchant.invalid/payment/result", SrcHost: "merchant.invalid", CouponID: ids[0], CouponInstanceID: q.InstanceID, ExpectedCouponPayAmount: &q.PayAmount, ExpectedCouponCredited: &q.Credited}
	wrongCredit := q.Credited + 1
	req.ExpectedCouponCurrency = q.Currency
	req.ExpectedCouponCredited = &wrongCredit
	_, err = s.CreateOrder(ctx, req)
	require.Equal(t, "COUPON_QUOTE_CHANGED", infraerrors.FromError(err).Reason)
	require.Zero(t, s.entClient.PaymentOrder.Query().CountX(ctx))
	req.ExpectedCouponCredited = &q.Credited
	result, err := s.CreateOrder(ctx, req)
	require.NoError(t, err)
	order := s.entClient.PaymentOrder.GetX(ctx, result.OrderID)
	require.Equal(t, q.InstanceID, *order.ProviderInstanceID)
	require.Equal(t, q.Credited, order.Amount)
	require.Equal(t, q.PayAmount, order.PayAmount)
	u, err := url.Parse(result.PayURL)
	require.NoError(t, err)
	require.Equal(t, payment.FormatAmountForCurrency(q.PayAmount, "CNY"), u.Query().Get("money"))
}
