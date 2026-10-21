//go:build unit

package service

import (
	"context"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

type refundMerchantQueryProvider struct {
	refundProviderTestDouble
	appID      string
	queryCalls int
}

func (p *refundMerchantQueryProvider) ProviderKey() string { return payment.TypeAlipay }

func (p *refundMerchantQueryProvider) MerchantIdentityMetadata() map[string]string {
	return map[string]string{"app_id": p.appID}
}

func (p *refundMerchantQueryProvider) QueryRefund(context.Context, payment.RefundQueryRequest) (*payment.RefundResponse, error) {
	p.queryCalls++
	return &payment.RefundResponse{RefundID: "rf_test", Status: payment.ProviderStatusPending}, nil
}

func TestQueryAndFinalizeRefundChecksMerchantSnapshotBeforeQuery(t *testing.T) {
	for _, appID := range []string{"original-app", "another-app"} {
		t.Run(appID, func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			order := createPendingRefundOrderWithDetailForTest(t, ctx, client, "query-merchant",
				`{"refundID":"rf_test","deductionHeld":true,"deductionType":"balance","balanceDeducted":60}`)
			instanceID, err := strconv.ParseInt(psStringValue(order.ProviderInstanceID), 10, 64)
			require.NoError(t, err)
			require.NoError(t, client.PaymentProviderInstance.UpdateOneID(instanceID).SetProviderKey(payment.TypeAlipay).Exec(ctx))
			require.NoError(t, client.PaymentOrder.UpdateOneID(order.ID).
				SetPaymentType(payment.TypeAlipay).SetProviderKey(payment.TypeAlipay).
				SetProviderSnapshot(map[string]any{
					"schema_version": 1, "provider_instance_id": psStringValue(order.ProviderInstanceID),
					"provider_key": payment.TypeAlipay, "merchant_app_id": "original-app",
				}).Exec(ctx))
			require.NoError(t, client.User.UpdateOneID(order.UserID).SetBalance(40).SetTotalRecharged(1000).Exec(ctx))
			prov := &refundMerchantQueryProvider{appID: appID}
			restore := replacePaymentProviderFactoryForTest(t, prov)
			defer restore()
			svc := &PaymentService{entClient: client, loadBalancer: &captureLoadBalancer{}}

			result, err := svc.QueryAndFinalizeRefund(ctx, order.ID)
			if appID == "original-app" {
				require.NoError(t, err)
				require.False(t, result.Success)
				require.Equal(t, 1, prov.queryCalls)
			} else {
				require.ErrorContains(t, err, "alipay app_id mismatch")
				require.Nil(t, result)
				require.Zero(t, prov.queryCalls, "a different merchant must not be queried")
				audit, err := client.PaymentAuditLog.Query().Where(
					paymentauditlog.OrderIDEQ(strconv.FormatInt(order.ID, 10)),
					paymentauditlog.ActionEQ("REFUND_PROVIDER_METADATA_MISMATCH"),
				).Only(ctx)
				require.NoError(t, err)
				require.Contains(t, audit.Detail, "alipay app_id mismatch")
			}
			storedOrder, err := client.PaymentOrder.Get(ctx, order.ID)
			require.NoError(t, err)
			require.Equal(t, OrderStatusRefundPending, storedOrder.Status)
			storedUser, err := client.User.Get(ctx, order.UserID)
			require.NoError(t, err)
			require.Equal(t, 40.0, storedUser.Balance)
			require.Equal(t, 1000.0, storedUser.TotalRecharged)
		})
	}
}
