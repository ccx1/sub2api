//go:build unit && integration

package service

import (
	"context"
	"maps"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type uidPostgresQueryProvider struct {
	paymentFulfillmentTestProvider
	t        *testing.T
	order    *dbent.PaymentOrder
	metadata map[string]string
	calls    int
}

func (p *uidPostgresQueryProvider) QueryPaymentOrder(_ context.Context, req payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	p.calls++
	require.Equal(p.t, p.order.OutTradeNo, req.OrderID)
	require.Equal(p.t, psSnapshotStringValue(p.order.ProviderSnapshot["crypto_amount"]), req.Amount)
	require.Equal(p.t, psSnapshotStringValue(p.order.ProviderSnapshot["payment_reference"]), req.Reference)
	require.Equal(p.t, p.order.CreatedAt, req.CreatedAt)
	require.Equal(p.t, p.order.ExpiresAt, req.ExpiresAt)
	amount, err := strconv.ParseFloat(req.Amount, 64)
	require.NoError(p.t, err)
	return &payment.QueryOrderResponse{TradeNo: "synthetic-unique-receipt", Status: payment.ProviderStatusPaid,
		Amount: amount, Metadata: maps.Clone(p.metadata)}, nil
}

func uidPostgresClaim(s *PaymentService, ctx context.Context, kind string, order *dbent.PaymentOrder, trade string, metadata map[string]string) error {
	if kind == payment.TypeBinancePay {
		return s.claimBinanceReceiptWithMetadata(ctx, order, trade, metadata)
	}
	return s.claimOKXReceiptWithMetadata(ctx, order, trade, metadata)
}

func TestUIDPostgresReceiptsSettlementAndRefundBoundaries(t *testing.T) {
	for _, kind := range []string{payment.TypeBinancePay, payment.TypeOKXPay} {
		t.Run(kind, func(t *testing.T) {
			s, db := uidPostgresFixture(t)
			ctx := t.Context()
			sel := uidPostgresSelection(t, s, kind)
			user := uidPostgresUser(t, s)
			req := uidPostgresOrderRequest(t, s, sel, user)
			order, err := uidPostgresCreate(s, ctx, req, sel, user)
			require.NoError(t, err)
			order = s.entClient.PaymentOrder.UpdateOneID(order.ID).SetPayURL("/payment/synthetic").SaveX(ctx)
			metadata := uidPostgresMetadata(order)
			credited, creditCalls := 0.0, 0
			users := &mockUserRepo{getByIDUser: user}
			users.updateBalanceFn = func(_ context.Context, id int64, amount float64) error {
				require.Equal(t, user.ID, id)
				credited += amount
				creditCalls++
				return nil
			}
			s.userRepo = users
			s.redeemService = NewRedeemService(&paymentFulfillmentRedeemRepo{}, users, nil,
				&paymentFulfillmentRedeemCacheStub{}, nil, s.entClient, nil, nil)
			for _, mutation := range []func(map[string]string){
				func(m map[string]string) { m["receiver_id"] = "999" },
				func(m map[string]string) { m["crypto_amount"] = "9.99" },
				func(m map[string]string) {
					m["payment_reference"] = ""
					m["transaction_time_ms"] = strconv.FormatInt(order.CreatedAt.Add(-time.Millisecond).UnixMilli(), 10)
				},
				func(m map[string]string) {
					m["payment_reference"] = ""
					m["transaction_time_ms"] = strconv.FormatInt(order.ExpiresAt.Add(time.Millisecond).UnixMilli(), 10)
				},
			} {
				bad := maps.Clone(metadata)
				mutation(bad)
				err = s.HandlePaymentNotification(ctx, &payment.PaymentNotification{OrderID: order.OutTradeNo,
					TradeNo: "invalid-receipt", Amount: order.PayAmount, Status: payment.NotificationStatusSuccess, Metadata: bad}, kind)
				require.Error(t, err)
				require.Equal(t, OrderStatusPending, s.entClient.PaymentOrder.GetX(ctx, order.ID).Status)
				require.Zero(t, credited)
			}
			err = s.HandlePaymentNotification(ctx, &payment.PaymentNotification{OrderID: order.OutTradeNo,
				TradeNo: "invalid-receipt", Amount: order.PayAmount + 1, Status: payment.NotificationStatusSuccess, Metadata: metadata}, kind)
			require.Error(t, err)
			query := &uidPostgresQueryProvider{paymentFulfillmentTestProvider: paymentFulfillmentTestProvider{key: kind,
				supportedTypes: []payment.PaymentType{kind}}, t: t, order: order, metadata: metadata}
			restore := replacePaymentProviderFactoryForTest(t, query)
			t.Cleanup(restore)
			require.Equal(t, checkPaidResultAlreadyPaid, s.reconcilePaid(ctx, order))
			require.Equal(t, 1, query.calls)
			completed := s.entClient.PaymentOrder.GetX(ctx, order.ID)
			require.Equal(t, OrderStatusCompleted, completed.Status)
			require.Equal(t, 132.0, credited)
			require.Equal(t, 1, creditCalls)
			require.Equal(t, 66.0, completed.PayAmount, "ledger must retain original fiat amount")
			notification := &payment.PaymentNotification{OrderID: order.OutTradeNo, TradeNo: "synthetic-unique-receipt",
				Amount: order.PayAmount, Status: payment.NotificationStatusSuccess, Metadata: metadata}
			require.NoError(t, s.HandlePaymentNotification(ctx, notification, kind))
			require.NoError(t, uidPostgresClaim(s, ctx, kind, order, notification.TradeNo, metadata))
			require.Equal(t, 132.0, credited)
			require.Equal(t, 1, creditCalls)
			otherUser := uidPostgresUser(t, s)
			other, err := uidPostgresCreate(s, ctx, uidPostgresOrderRequest(t, s, sel, otherUser), sel, otherUser)
			require.NoError(t, err)
			err = uidPostgresClaim(s, ctx, kind, other, notification.TradeNo, uidPostgresMetadata(other))
			require.ErrorContains(t, err, "another order")
			err = uidPostgresClaim(s, ctx, kind, order, "another-receipt-same-order", metadata)
			require.ErrorContains(t, err, "different receipt")
			table := "binance_payment_receipts"
			if kind == payment.TypeOKXPay {
				table = "okx_payment_receipts"
			}
			var receipts int
			require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&receipts))
			require.Equal(t, 1, receipts)
			_, err = s.validateRefundRequest(ctx, order.ID, user.ID)
			require.Equal(t, "USER_REFUND_DISABLED", infraerrors.FromError(err).Reason)
			plan, early, err := s.PrepareRefund(ctx, order.ID, 0, "synthetic request", true, true)
			require.Equal(t, "REFUND_DISABLED", infraerrors.FromError(err).Reason)
			require.Nil(t, plan)
			require.Nil(t, early)
			require.Equal(t, 132.0, credited)
		})
	}
}
