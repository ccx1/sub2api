package provider

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

func (b *OKXPay) QueryPaymentOrder(ctx context.Context, order payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if order.CreatedAt.IsZero() || !order.ExpiresAt.After(order.CreatedAt) {
		return nil, fmt.Errorf("okx pay order time window is invalid")
	}
	if time.Since(order.CreatedAt) > 23*time.Hour {
		return nil, fmt.Errorf("OKX order requires manual reconciliation")
	}

	rows, err := b.recentReceipts(ctx)
	if err != nil {
		return nil, err
	}
	return matchOKXReceipt(rows, b.receiverID, order)
}

func matchOKXReceipt(rows []okxReceipt, receiverID string, order payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	expected, err := parseUIDPaymentAmount(order.Amount)
	if err != nil || !expected.IsPositive() || !expected.Equal(expected.Truncate(2)) || order.Reference == "" {
		return nil, fmt.Errorf("invalid OKX order amount")
	}
	var found *okxReceipt
	var paidAt int64
	for i := range rows {
		r := &rows[i]
		ts, err := strconv.ParseInt(r.Timestamp, 10, 64)
		if err != nil || ts < order.CreatedAt.UnixMilli() || ts > order.ExpiresAt.UnixMilli() || ts > time.Now().Add(time.Minute).UnixMilli() || r.State != "2" || r.Currency != "USDT" || r.DepositID == "" || r.FromWithdrawalID == "" {
			continue
		}
		amount, err := parseUIDPaymentAmount(r.Amount)
		if err != nil || !amount.Equal(expected) {
			continue
		}
		if found != nil && found.DepositID != r.DepositID {
			return nil, fmt.Errorf("multiple OKX deposits match; manual reconciliation required")
		}
		found = r
		paidAt = ts
	}
	if found == nil {
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
	}
	return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: found.DepositID, Amount: expected.InexactFloat64(), PaidAt: time.UnixMilli(paidAt).UTC().Format(time.RFC3339), Metadata: map[string]string{"currency": "USDT", "receiver_id": receiverID, "crypto_amount": expected.StringFixed(2), "transaction_time_ms": strconv.FormatInt(paidAt, 10)}}, nil
}
