package service

import (
	"context"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
	"time"
)

type CouponQuote struct {
	InstanceID     string  `json:"instance_id,omitempty"`
	CouponID       int64   `json:"coupon_id"`
	Name           string  `json:"name"`
	Currency       string  `json:"currency"`
	OriginalAmount float64 `json:"original_amount"`
	PayBase        float64 `json:"pay_base"`
	PayAmount      float64 `json:"pay_amount"`
	Credited       float64 `json:"credited"`
	BonusAmount    float64 `json:"bonus_amount"`
	DiscountAmount float64 `json:"discount_amount"`
	CouponBonus    float64 `json:"coupon_bonus"`
	FeeRate        float64 `json:"fee_rate"`
}

func couponRechargeQuote(c coupon.Item, cfg *PaymentConfig, amount float64, currency string) (*CouponQuote, error) {
	if c.Status != "available" || !c.ExpiresAt.After(time.Now()) {
		return nil, coupon.ErrUnavailable
	}
	config := *cfg
	if !c.Snapshot.Stackable {
		config.RechargeBonusTiers = nil
	}
	base := quoteRechargeBonus(&config, amount, currency)
	discount, bonus, err := coupon.Calculate(c.Snapshot, amount, base.PayBase, base.Credited, currency, int32(payment.CurrencyMaxFractionDigits(currency)))
	if err != nil {
		return nil, err
	}
	payBase := decimal.NewFromFloat(base.PayBase).Sub(decimal.NewFromFloat(discount)).InexactFloat64()
	credited := decimal.NewFromFloat(base.Credited).Add(decimal.NewFromFloat(bonus)).Round(2).InexactFloat64()
	// All free credit is excluded from affiliate and recharge reward principal.
	free := decimal.NewFromFloat(credited).Sub(decimal.NewFromFloat(calculateCreditedBalance(payBase, cfg.BalanceRechargeMultiplier))).Round(2).InexactFloat64()
	_, pay, err := calculateCreateOrderPayAmountForOrderType(payBase, cfg.RechargeFeeRate, currency, payment.OrderTypeBalance, cfg.SubscriptionUSDToCNYRate)
	if err != nil {
		return nil, err
	}
	return &CouponQuote{CouponID: c.ID, Name: c.Snapshot.Name, Currency: currency, OriginalAmount: amount, PayBase: payBase, PayAmount: pay, Credited: credited, BonusAmount: free, DiscountAmount: discount, CouponBonus: bonus, FeeRate: cfg.RechargeFeeRate}, nil
}
func (s *PaymentService) QuoteCoupon(ctx context.Context, uid, id int64, amount float64, method string, subtypes ...string) (*CouponQuote, error) {
	if uid <= 0 || id <= 0 || method == "" || !isValidProviderAmount(amount) {
		return nil, coupon.ErrInvalid
	}
	if isUIDPayment(NormalizeVisibleMethod(method)) {
		return nil, infraerrors.BadRequest("UID_COUPON_UNSUPPORTED", "UID payment does not support coupons")
	}
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, infraerrors.Forbidden("PAYMENT_DISABLED", "payment system is disabled")
	}
	req := CreateOrderRequest{UserID: uid, Amount: amount, PaymentType: NormalizeVisibleMethod(method), OrderType: payment.OrderTypeBalance}
	if len(subtypes) > 0 {
		req.PaymentSubtype = subtypes[0]
	}
	if req.PaymentSubtype != "" && (req.PaymentType != payment.TypeStripe || !payment.IsStripePaymentSubtype(req.PaymentSubtype)) {
		return nil, infraerrors.BadRequest("PAYMENT_SUBTYPE_REQUIRED", "select a supported Stripe payment method")
	}
	if _, err = s.validateOrderInput(ctx, req, cfg); err != nil {
		return nil, err
	}
	currency, err := s.configService.ValidateMethodCurrencyConsistency(ctx, req.PaymentType)
	if err != nil {
		return nil, err
	}
	c, err := coupon.ReadOwned(ctx, s.entClient, id, uid, false)
	if err != nil {
		return nil, err
	}
	q, err := couponRechargeQuote(c, cfg, amount, currency)
	if err != nil {
		return nil, err
	}
	if err = s.validateStripeFeeSelection(ctx, req); err != nil {
		return nil, err
	}
	quoteCtx := payment.WithInstanceQuote(ctx, req.PaymentSubtype, func(inst *dbent.PaymentProviderInstance) (*payment.InstanceQuote, error) {
		rate, source, err := payment.ResolveOrderInstanceFee(inst, req.PaymentType, req.PaymentSubtype, cfg.RechargeFeeRate)
		if err != nil {
			return nil, infraerrors.BadRequest("PAYMENT_SUBTYPE_REQUIRED", err.Error())
		}
		instanceCurrency := s.configService.pcInstancePaymentCurrency(inst)
		if instanceCurrency != q.Currency {
			return nil, coupon.ErrUnavailable
		}
		str, pay, err := calculateCreateOrderPayAmount(q.PayBase, rate, instanceCurrency)
		if err != nil {
			return nil, err
		}
		return &payment.InstanceQuote{FeeRate: rate, FeeSource: source, PaymentSubtype: req.PaymentSubtype, PayAmount: pay, PayAmountText: str}, nil
	})
	sel, err := s.selectCreateOrderInstance(payment.WithInstanceSelection(quoteCtx, "", true), req, cfg, q.PayAmount)
	if err != nil {
		return nil, err
	}
	if err = s.validateSelectedCreateOrderInstance(ctx, req, sel); err != nil {
		return nil, err
	}
	if paymentProviderConfigCurrency(sel.ProviderKey, sel.Config) != q.Currency {
		return nil, coupon.ErrUnavailable
	}
	q.InstanceID = sel.InstanceID
	if sel.Quote != nil {
		if err = validateSelectedCreateOrderAmountCurrency(sel.Quote.PayAmountText, sel); err != nil {
			return nil, err
		}
		q.FeeRate, q.PayAmount = sel.Quote.FeeRate, sel.Quote.PayAmount
	}
	return q, nil
}
func (s *PaymentService) reserveOrderCoupon(ctx context.Context, tx *dbent.Tx, req CreateOrderRequest, o *dbent.PaymentOrder, cfg *PaymentConfig) error {
	if req.CouponID == 0 {
		return nil
	}
	if req.couponQuote == nil || o == nil {
		return coupon.ErrInvalid
	}
	c, err := coupon.ReadOwned(ctx, tx.Client(), req.CouponID, req.UserID, true)
	if err != nil {
		return err
	}
	feeConfig := *cfg
	feeConfig.RechargeFeeRate = o.FeeRate
	q, err := couponRechargeQuote(c, &feeConfig, req.Amount, req.couponQuote.Currency)
	if err != nil {
		return err
	}
	if q.PayAmount != o.PayAmount || q.Credited != o.Amount || q.BonusAmount != o.BonusAmount {
		return infraerrors.Conflict("COUPON_QUOTE_CHANGED", "优惠金额已变化，请重新下单")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE user_recharge_coupons SET status='reserved',order_id=$2 WHERE id=$1`, c.ID, o.ID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO recharge_coupon_orders(order_id,coupon_id,user_id,original_amount,discount_amount,bonus_amount,currency) VALUES($1,$2,$3,$4,$5,$6,$7)`, o.ID, c.ID, req.UserID, req.Amount, q.DiscountAmount, q.CouponBonus, q.Currency)
	return err
}
