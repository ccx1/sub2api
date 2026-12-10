//go:build unit && integration

package service

import (
	"context"
	"encoding/json"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRechargeCouponPostgresFulfillmentAndManualReview(t *testing.T) {
	s, _ := couponTestDB(t)
	ctx := context.Background()
	u := matureCouponTestUser(t, s.entClient)
	template, err := s.SaveCouponTemplate(ctx, 0, CouponTemplate{Name: "test", Kind: "fixed", Currency: "CNY", MinAmount: 100, Value: 10, ValidDays: 7, Enabled: true})
	require.NoError(t, err)
	ids, err := s.IssueCoupons(ctx, CouponIssueRequest{TemplateID: template.ID, UserIDs: []int64{u.ID}, Quantity: 2, RequestID: "fulfillment-coupon-request"})
	require.NoError(t, err)
	cfg := &PaymentConfig{BalanceRechargeMultiplier: 2, MaxPendingOrders: 10}
	create := func(id int64) *dbent.PaymentOrder {
		c, e := coupon.ReadOwned(ctx, s.entClient, id, u.ID, false)
		require.NoError(t, e)
		q, e := couponRechargeQuote(c, cfg, 100, "CNY")
		require.NoError(t, e)
		o, e := s.createOrderInTx(ctx, CreateOrderRequest{UserID: u.ID, CouponID: id, Amount: 100, OrderType: payment.OrderTypeBalance, couponQuote: q}, &User{ID: u.ID, Email: u.Email}, nil, cfg, q.Credited, q.PayBase, 0, q.PayAmount, q.BonusAmount, nil)
		require.NoError(t, e)
		return o
	}
	credited := 0.0
	repo := &paymentFulfillmentRedeemRepo{}
	users := &mockUserRepo{getByIDUser: &User{ID: u.ID}}
	users.updateBalanceFn = func(_ context.Context, id int64, amount float64) error { credited += amount; return nil }
	s.userRepo = users
	s.redeemService = NewRedeemService(repo, users, nil, &paymentFulfillmentRedeemCacheStub{}, nil, s.entClient, nil, nil)
	o := create(ids[0])
	require.NoError(t, s.confirmCouponOrder(ctx, o, "trade-1", 90, "test"))
	require.NoError(t, s.confirmCouponOrder(ctx, o, "trade-1", 90, "test"))
	require.Equal(t, 200.0, credited)
	c, err := coupon.ReadOwned(ctx, s.entClient, ids[0], u.ID, false)
	require.NoError(t, err)
	require.Equal(t, "used", c.Status)
	// Simulate an existing refund transition: the spent coupon stays spent.
	s.entClient.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusRefunded).ExecX(ctx)
	c, err = coupon.ReadOwned(ctx, s.entClient, ids[0], u.ID, false)
	require.NoError(t, err)
	require.Equal(t, "used", c.Status)
	expired := create(ids[1])
	_, err = s.cancelCore(ctx, expired, OrderStatusExpired, "system", "test expiry")
	require.NoError(t, err)
	c, err = coupon.ReadOwned(ctx, s.entClient, ids[1], u.ID, false)
	require.NoError(t, err)
	require.Equal(t, "available", c.Status)
	failed := create(ids[1])
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.NoError(t, s.releaseFailedOrderCoupon(cancelled, failed.ID))
	require.Equal(t, OrderStatusFailed, s.entClient.PaymentOrder.GetX(ctx, failed.ID).Status)
	require.NoError(t, s.releaseFailedOrderCoupon(ctx, failed.ID))
	latest := create(ids[1])
	require.NoError(t, s.confirmCouponOrder(ctx, failed, "late-trade", 90, "test"))
	require.Equal(t, 200.0, credited)
	require.Error(t, s.RetryFulfillment(ctx, failed.ID))
	require.NoError(t, s.RetryFulfillmentWithApproval(ctx, failed.ID, true))
	require.Equal(t, 400.0, credited)
	require.Error(t, s.RetryFulfillment(ctx, failed.ID))
	require.Equal(t, 400.0, credited)
	c, err = coupon.ReadOwned(ctx, s.entClient, ids[1], u.ID, false)
	require.NoError(t, err)
	require.Equal(t, "reserved", c.Status)
	require.Equal(t, latest.ID, *c.OrderID)
	_, err = s.cancelCore(ctx, latest, OrderStatusCancelled, "user", "test cancel")
	require.NoError(t, err)
	c, err = coupon.ReadOwned(ctx, s.entClient, ids[1], u.ID, false)
	require.NoError(t, err)
	require.Equal(t, "available", c.Status)
	history, _, err := s.ListCouponUsage(ctx, u.ID, "", "honored", 1, 20)
	require.NoError(t, err)
	require.Len(t, history, 1)
}

func TestCouponOrderSummaryDoesNotExposeProviderCredentials(t *testing.T) {
	order := &dbent.PaymentOrder{ProviderSnapshot: map[string]any{"recharge_coupon_id": float64(7), "coupon_name": "满100减10", "coupon_discount": float64(10), "coupon_bonus": float64(0), "currency": "CNY", "coupon_review_required": true, "api_key": "private-key", "private_config": "secret"}}
	summary := PaymentOrderCoupon(order)
	require.NotNil(t, summary)
	require.True(t, summary.ReviewRequired)
	raw, err := json.Marshal(summary)
	require.NoError(t, err)
	require.Contains(t, string(raw), "满100减10")
	require.NotContains(t, string(raw), "private-key")
	require.NotContains(t, string(raw), "secret")
	require.Nil(t, PaymentOrderCoupon(&dbent.PaymentOrder{}))
}
