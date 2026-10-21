//go:build unit

package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestHeldRefundReturnRollsBackWithFailureAuditAndPreservesRechargeTotal(t *testing.T) {
	for _, balance := range []float64{40, -20} {
		t.Run(payment.FormatAmountForCurrency(balance, "USD"), func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			order := createPendingRefundOrderWithDetailForTest(t, ctx, client, "restore-transaction",
				`{"refundID":"rf_test","deductionHeld":true,"deductionType":"balance","balanceDeducted":60}`)
			require.NoError(t, client.User.UpdateOneID(order.UserID).SetBalance(balance).SetTotalRecharged(1000).Exec(ctx))
			svc := &PaymentService{entClient: client}
			plan := svc.refundFinalizePlan(order)
			detail, err := svc.latestRefundPendingDetail(ctx, order.ID)
			require.NoError(t, err)
			detail.applyTo(plan)

			failAudit := true
			client.PaymentAuditLog.Use(func(next dbent.Mutator) dbent.Mutator {
				return dbent.MutateFunc(func(ctx context.Context, m dbent.Mutation) (dbent.Value, error) {
					action, _ := m.(*dbent.PaymentAuditLogMutation).Action()
					if failAudit && action == "REFUND_FAILED" {
						return nil, errors.New("failure audit unavailable")
					}
					return next.Mutate(ctx, m)
				})
			})
			_, err = svc.finalizeRefundFailed(ctx, plan, errors.New("gateway failed"))
			require.ErrorContains(t, err, "failure audit unavailable")
			storedOrder, err := client.PaymentOrder.Get(ctx, order.ID)
			require.NoError(t, err)
			require.Equal(t, OrderStatusRefundPending, storedOrder.Status)
			storedUser, err := client.User.Get(ctx, order.UserID)
			require.NoError(t, err)
			require.Equal(t, balance, storedUser.Balance, "failed audit must roll back the balance return")
			require.Equal(t, 1000.0, storedUser.TotalRecharged)

			failAudit = false
			_, err = svc.finalizeRefundFailed(ctx, plan, errors.New("gateway failed"))
			require.NoError(t, err)
			storedUser, err = client.User.Get(ctx, order.UserID)
			require.NoError(t, err)
			require.Equal(t, balance+60, storedUser.Balance, "return the exact deduction even if balance became negative")
			require.Equal(t, 1000.0, storedUser.TotalRecharged, "a refund return is not a recharge")
			require.Equal(t, 1, countRefundAuditsForTest(t, ctx, client, order.ID, "REFUND_FAILED"))
		})
	}
}

func TestConcurrentHeldRefundFailureReturnsBalanceOnlyForClaimWinner(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "payment_orders" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "users" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`INSERT INTO "payment_audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "payment_orders" SET`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	svc := &PaymentService{entClient: client}
	plan := &RefundPlan{
		OrderID: 7, Order: &dbent.PaymentOrder{ID: 7, UserID: 9},
		DeductionType: payment.DeductionTypeBalance, BalanceToDeduct: 60, deductionHeld: true,
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			_, err := svc.finalizeRefundFailed(context.Background(), plan, errors.New("gateway failed"))
			results <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	var winners, conflicts int
	for err := range results {
		if err == nil {
			winners++
		} else {
			require.Equal(t, "CONFLICT", infraerrors.Reason(err))
			conflicts++
		}
	}
	require.Equal(t, 1, winners)
	require.Equal(t, 1, conflicts)
	require.NoError(t, mock.ExpectationsWereMet())
}
