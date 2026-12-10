package service

import (
	"context"
	"strconv"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func isUIDPayment(kind string) bool {
	return kind == payment.TypeBinancePay || kind == payment.TypeOKXPay
}

func resumedUIDOrder(order *dbent.PaymentOrder) *CreateOrderResponse {
	if order.PaymentType == payment.TypeBinancePay {
		return resumedBinanceOrder(order)
	}
	return resumedOKXOrder(order)
}

func (s *PaymentService) prepareUIDOrder(ctx context.Context, req CreateOrderRequest) (*CreateOrderResponse, error) {
	if !isUIDPayment(req.PaymentType) {
		return nil, nil
	}
	if req.CouponID != 0 {
		return nil, infraerrors.BadRequest("UID_COUPON_UNSUPPORTED", "UID payment does not support coupons")
	}
	var order *dbent.PaymentOrder
	var err error
	if req.PaymentType == payment.TypeBinancePay {
		order, err = findBinancePendingOrder(ctx, s.entClient, req)
	} else {
		order, err = findOKXPendingOrder(ctx, s.entClient, req)
	}
	if err != nil || order == nil {
		return nil, err
	}
	return resumedUIDOrder(order), nil
}

func (s *PaymentService) quoteUIDOrder(ctx context.Context, req *CreateOrderRequest, sel *payment.InstanceSelection, currency, amount string) error {
	if sel == nil || !isUIDPayment(sel.ProviderKey) {
		return nil
	}
	if sel.ProviderKey != req.PaymentType {
		return infraerrors.BadRequest("UID_PROVIDER_MISMATCH", "UID method and provider must match")
	}
	var err error
	if sel.ProviderKey == payment.TypeBinancePay {
		req.binanceQuote, err = s.quoteBinancePayment(ctx, currency, amount)
	} else {
		req.okxQuote, err = s.quoteOKXPayment(ctx, currency, amount)
	}
	return err
}

func (s *PaymentService) admitUIDOrder(ctx context.Context, tx *dbent.Tx, req CreateOrderRequest, sel *payment.InstanceSelection) (*dbent.PaymentOrder, error) {
	if !isUIDPayment(req.PaymentType) {
		return nil, nil
	}
	if sel == nil || sel.ProviderKey != req.PaymentType {
		return nil, infraerrors.BadRequest("UID_PROVIDER_MISMATCH", "UID method and provider must match")
	}
	if req.PaymentType == payment.TypeBinancePay {
		if err := lockBinanceOrderUser(ctx, tx, req.UserID); err != nil {
			return nil, err
		}
		old, err := findBinancePendingOrder(ctx, tx.Client(), req)
		if old != nil || err != nil {
			return old, err
		}
		if err := s.validateBinanceSelectionInTx(ctx, tx, req, sel); err != nil {
			return nil, err
		}
		return nil, checkBinanceCreationRate(ctx, tx, req.UserID, req.ClientIP)
	}
	if err := lockOKXOrderUser(ctx, tx, req.UserID); err != nil {
		return nil, err
	}
	old, err := findOKXPendingOrder(ctx, tx.Client(), req)
	if old != nil || err != nil {
		return old, err
	}
	if err := s.validateOKXSelectionInTx(ctx, tx, req, sel); err != nil {
		return nil, err
	}
	return nil, checkOKXCreationRate(ctx, tx, req.UserID, req.ClientIP)
}

func uidOrderTimeout(sel *payment.InstanceSelection, fallback int) (int, error) {
	if sel == nil || !isUIDPayment(sel.ProviderKey) {
		return fallback, nil
	}
	value := 5
	if raw := strings.TrimSpace(sel.Config["orderTimeoutMinutes"]); raw != "" {
		var err error
		value, err = strconv.Atoi(raw)
		if err != nil || value < 1 || value > 60 {
			return 0, infraerrors.BadRequest("UID_TIMEOUT_INVALID", "UID order timeout must be 1–60 minutes")
		}
	}
	return value, nil
}

func reserveUIDOrder(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder, sel *payment.InstanceSelection) (*dbent.PaymentOrder, error) {
	if sel == nil {
		return order, nil
	}
	switch sel.ProviderKey {
	case payment.TypeBinancePay:
		return reserveBinancePaymentAmount(ctx, tx, order, sel.Config)
	case payment.TypeOKXPay:
		return reserveOKXPaymentAmount(ctx, tx, order, sel.Config)
	default:
		return order, nil
	}
}

func addUIDOrderSnapshot(snapshot map[string]any, sel *payment.InstanceSelection, req CreateOrderRequest) {
	if sel == nil || !isUIDPayment(sel.ProviderKey) {
		return
	}
	snapshot["requested_amount"] = strconv.FormatFloat(req.Amount, 'f', -1, 64)
	snapshot["merchant_id"] = strings.TrimSpace(sel.Config["receiverId"])
	snapshot["currency"] = paymentProviderConfigCurrency(sel.ProviderKey, sel.Config)
	if q := req.binanceQuote; q != nil {
		snapshot["crypto_base_amount"], snapshot["crypto_rate"], snapshot["rate_quoted_at"] = q.BaseAmount, q.Rate, q.QuotedAt
	}
	if q := req.okxQuote; q != nil {
		snapshot["crypto_base_amount"], snapshot["crypto_rate"], snapshot["rate_quoted_at"] = q.BaseAmount, q.Rate, q.QuotedAt
	}
}
