package service

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
)

// ReconcileBEpusdtPaymentOrders keeps confirmed transfers recoverable after a short RPC outage.
func (s *PaymentService) ReconcileBEpusdtPaymentOrders(ctx context.Context) (int, error) {
	orders, err := s.entClient.PaymentOrder.Query().Where(
		paymentorder.ProviderKeyEQ(payment.TypeBEpusdt),
		func(selector *sql.Selector) {
			selector.Where(sqljson.ValueEQ(selector.C(paymentorder.FieldProviderSnapshot), "embedded", sqljson.Path("collection_mode")))
		},
		paymentorder.Or(paymentorder.StatusEQ(OrderStatusPending), paymentorder.And(paymentorder.StatusEQ(OrderStatusExpired), paymentorder.ExpiresAtGTE(time.Now().Add(-bepusdtOrderRecoveryWindow)))),
	).Order(dbent.Asc(paymentorder.FieldUpdatedAt)).Limit(pendingPaymentReconcileLimit).All(ctx)
	if err != nil {
		return 0, err
	}
	recovered := 0
	for _, order := range orders {
		if ctx.Err() != nil {
			return recovered, ctx.Err()
		}
		if s.reconcilePaid(ctx, order) == checkPaidResultAlreadyPaid {
			recovered++
		}
	}
	return recovered, nil
}
