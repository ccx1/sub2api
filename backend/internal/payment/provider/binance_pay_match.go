package provider

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

func (b *BinancePay) QueryPaymentOrder(ctx context.Context, order payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if order.CreatedAt.IsZero() || !order.ExpiresAt.After(order.CreatedAt) {
		return nil, fmt.Errorf("binance pay order time window is invalid")
	}
	if time.Since(order.CreatedAt) > 23*time.Hour {
		if !order.ExpiresAt.After(time.Now()) {
			return nil, fmt.Errorf("binance pay order requires manual reconciliation")
		}
		// A configured checkout may outlive the shared recent-history cache.
		budget := 16
		rows, err := b.readReceiptWindow(ctx, order.CreatedAt.UnixMilli(), time.Now().UnixMilli(), &budget)
		if err != nil {
			return nil, err
		}
		return matchBinanceReceipt(rows, b.receiverID, order)
	}
	rows, err := b.recentReceipts(ctx)
	if err != nil {
		return nil, err
	}
	return matchBinanceReceipt(rows, b.receiverID, order)
}

func matchBinanceReceipt(rows []binanceReceipt, receiverID string, order payment.OrderQueryRequest) (*payment.QueryOrderResponse, error) {
	expected, err := parseUIDPaymentAmount(order.Amount)
	if err != nil || !expected.IsPositive() || !expected.Equal(expected.Truncate(2)) || order.Reference == "" {
		return nil, fmt.Errorf("invalid Binance Pay order amount")
	}
	var found *binanceReceipt
	for i := range rows {
		r := &rows[i]
		if (order.BinanceOrderID != "" && r.OrderID != order.BinanceOrderID) || (r.Note != "" && r.Note != order.Reference) || r.OrderType != "C2C" || r.Currency != "USDT" || r.TransactionID == "" || r.ReceiverInfo.BinanceID.String() != receiverID || r.TransactionTime < order.CreatedAt.UnixMilli() || r.TransactionTime > order.ExpiresAt.UnixMilli() || r.TransactionTime > time.Now().Add(time.Minute).UnixMilli() {
			continue
		}
		amount, err := parseUIDPaymentAmount(r.Amount)
		if err != nil || !amount.IsPositive() || !amount.Equal(expected) {
			continue
		}
		if found != nil && found.TransactionID != r.TransactionID {
			return nil, fmt.Errorf("multiple Binance Pay receipts match; manual reconciliation required")
		}
		found = r
	}
	if found == nil {
		return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
	}
	metadata := map[string]string{"currency": "USDT", "receiver_id": receiverID, "crypto_amount": expected.StringFixed(2), "payment_reference": found.Note, "transaction_time_ms": strconv.FormatInt(found.TransactionTime, 10)}
	if order.BinanceOrderID != "" {
		metadata["verified_binance_order_id"] = found.OrderID
	}
	return &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, TradeNo: found.TransactionID, Amount: expected.InexactFloat64(), PaidAt: time.UnixMilli(found.TransactionTime).UTC().Format(time.RFC3339), Metadata: metadata}, nil
}
