//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type queryableRealEasyPay struct {
	payment.Provider
	queryStatus string
}

func (p *queryableRealEasyPay) QueryRefund(context.Context, payment.RefundQueryRequest) (*payment.RefundResponse, error) {
	return &payment.RefundResponse{RefundID: "observed", Status: p.queryStatus}, nil
}

func TestUnknownRefundRealHTTPRetainsDeductionUntilConfirmed(t *testing.T) {
	for _, mode := range []string{"eof", "invalid", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			order := createCompletedRefundableOrderForTest(t, ctx, client, "unknown-"+mode)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, order.OutTradeNo, r.FormValue("out_trade_no"))
				switch mode {
				case "eof":
					conn, _, err := w.(http.Hijacker).Hijack()
					require.NoError(t, err)
					_ = conn.Close()
				case "invalid":
					_, _ = io.WriteString(w, `{"msg":"accepted?"}`)
				case "rejected":
					_, _ = io.WriteString(w, `{"code":-1,"msg":"permission denied"}`)
				}
			}))
			defer server.Close()
			real, err := provider.NewEasyPay("test", map[string]string{"pid": "test", "pkey": "fake", "apiBase": server.URL, "notifyUrl": "https://example.invalid/notify", "returnUrl": "https://example.invalid/return"})
			require.NoError(t, err)
			prov := &queryableRealEasyPay{Provider: real, queryStatus: "unrecognized"}
			restore := replacePaymentProviderFactoryForTest(t, prov)
			defer restore()
			wallet := &refundHoldWallet{balance: 100}
			svc := &PaymentService{entClient: client, loadBalancer: &captureLoadBalancer{}, userRepo: wallet.repo(t, client, order.UserID)}
			plan, early, err := svc.PrepareRefund(ctx, order.ID, 0, "unknown regression", false, true)
			require.NoError(t, err)
			require.Nil(t, early)
			result, err := svc.ExecuteRefund(ctx, plan)
			require.NoError(t, err)
			require.False(t, result.Success)
			stored, err := client.PaymentOrder.Get(ctx, order.ID)
			require.NoError(t, err)
			if mode == "rejected" {
				require.Equal(t, OrderStatusCompleted, stored.Status)
				require.Equal(t, 100.0, wallet.balance)
				require.Equal(t, 1, wallet.restoreCalls)
				user, err := client.User.Get(ctx, order.UserID)
				require.NoError(t, err)
				require.Zero(t, user.TotalRecharged)
				return
			}
			require.Equal(t, OrderStatusRefundPending, stored.Status)
			require.Zero(t, wallet.balance)
			require.Zero(t, wallet.restoreCalls)
			_, _, err = svc.PrepareRefund(ctx, order.ID, 0, "retry", true, true)
			require.Equal(t, "INVALID_STATUS", infraerrors.Reason(err))
			require.EqualValues(t, 1, calls.Load())
			_, err = svc.QueryAndFinalizeRefund(ctx, order.ID)
			require.ErrorContains(t, err, "remains unknown")
			require.Zero(t, wallet.restoreCalls)
			prov.queryStatus = payment.ProviderStatusSuccess
			result, err = svc.QueryAndFinalizeRefund(ctx, order.ID)
			require.NoError(t, err)
			require.True(t, result.Success)
			require.Equal(t, 1, wallet.deductCalls)
			require.Zero(t, wallet.balance)
			require.EqualValues(t, 1, calls.Load())
			stored, err = client.PaymentOrder.Get(ctx, order.ID)
			require.NoError(t, err)
			require.Equal(t, OrderStatusRefunded, stored.Status)
		})
	}
}
