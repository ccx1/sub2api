package service

import (
	"context"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type couponFinalSelection struct {
	InstanceID string
	Currency   string
	PayAmount  float64
	Credited   float64
}

func validCouponExpectation(req CreateOrderRequest) bool {
	return req.ExpectedCouponPayAmount != nil && req.ExpectedCouponCredited != nil &&
		isValidProviderAmount(*req.ExpectedCouponPayAmount) && isValidProviderAmount(*req.ExpectedCouponCredited) &&
		strings.TrimSpace(req.CouponInstanceID) != "" && len(req.CouponInstanceID) <= 128 &&
		len(strings.TrimSpace(req.ExpectedCouponCurrency)) == 3
}

func validateCouponFinalSelection(req CreateOrderRequest, selected couponFinalSelection) error {
	if !validCouponExpectation(req) || req.CouponInstanceID != selected.InstanceID ||
		strings.ToUpper(strings.TrimSpace(req.ExpectedCouponCurrency)) != selected.Currency ||
		*req.ExpectedCouponPayAmount != selected.PayAmount || *req.ExpectedCouponCredited != selected.Credited {
		return infraerrors.Conflict("COUPON_QUOTE_CHANGED", "优惠金额或到账金额已变化，请重新确认后下单")
	}
	return nil
}

func validWeChatCouponQuote(claims WeChatPaymentResumeClaims) bool {
	return claims.CouponID == 0 || validCouponExpectation(CreateOrderRequest{
		CouponInstanceID: claims.CouponInstanceID, ExpectedCouponPayAmount: claims.ExpectedCouponPayAmount,
		ExpectedCouponCredited: claims.ExpectedCouponCredited, ExpectedCouponCurrency: claims.ExpectedCouponCurrency,
	})
}

func addRechargeCouponSnapshot(snapshot map[string]any, req CreateOrderRequest, cfg *PaymentConfig) map[string]any {
	if req.CouponID <= 0 || req.couponQuote == nil {
		return snapshot
	}
	if snapshot == nil {
		snapshot = map[string]any{}
	}
	snapshot["recharge_coupon_id"] = req.CouponID
	snapshot["currency"] = req.couponQuote.Currency
	snapshot["coupon_name"] = req.couponQuote.Name
	snapshot["coupon_discount"] = req.couponQuote.DiscountAmount
	snapshot["coupon_bonus"] = req.couponQuote.CouponBonus
	snapshot["coupon_multiplier"] = cfg.BalanceRechargeMultiplier
	return snapshot
}

func (s *PaymentService) cancelPendingCouponAware(ctx context.Context, order *dbent.PaymentOrder, status string) (int, error) {
	if !orderHasCoupon(order) {
		return s.entClient.PaymentOrder.Update().Where(paymentorder.IDEQ(order.ID), paymentorder.StatusEQ(OrderStatusPending)).SetStatus(status).Save(ctx)
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	count, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(order.ID), paymentorder.StatusEQ(OrderStatusPending)).SetStatus(status).Save(ctx)
	if err != nil {
		return 0, err
	}
	if count > 0 {
		if err = releaseOrderCoupon(ctx, tx.Client(), order.ID); err != nil {
			return 0, err
		}
	}
	return count, tx.Commit()
}
