package service

import (
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestCouponQuoteAccounting(t *testing.T) {
	cfg := &PaymentConfig{BalanceRechargeMultiplier: 2, RechargeBonusMode: "bonus", RechargeBonusTiers: []RechargeBonusTier{{MinAmount: 100, BonusPercent: 20}}}
	c := coupon.Item{ID: 1, Status: "available", ExpiresAt: time.Now().Add(time.Hour), Snapshot: coupon.Template{Name: "test", Kind: "fixed", Currency: "CNY", MinAmount: 100, Value: 10, ValidDays: 7}}
	q, err := couponRechargeQuote(c, cfg, 100, "CNY")
	require.NoError(t, err)
	require.Equal(t, 90.0, q.PayBase)
	require.Equal(t, 200.0, q.Credited)
	require.Equal(t, 20.0, q.BonusAmount)
	c.Snapshot.Stackable = true
	q, err = couponRechargeQuote(c, cfg, 100, "CNY")
	require.NoError(t, err)
	require.Equal(t, 240.0, q.Credited)
	require.Equal(t, 60.0, q.BonusAmount)
	c.Snapshot.Kind = "bonus"
	q, err = couponRechargeQuote(c, cfg, 100, "CNY")
	require.NoError(t, err)
	require.Equal(t, 264.0, q.Credited)
	require.Equal(t, 64.0, q.BonusAmount)
	require.Equal(t, 24.0, q.CouponBonus)
	c.Status = "reserved"
	_, err = couponRechargeQuote(c, cfg, 100, "CNY")
	require.ErrorIs(t, err, coupon.ErrUnavailable)
	c.Status = "revoked"
	_, err = couponRechargeQuote(c, cfg, 100, "CNY")
	require.ErrorIs(t, err, coupon.ErrUnavailable)
	c.Status = "available"
	c.ExpiresAt = time.Now().Add(-time.Second)
	_, err = couponRechargeQuote(c, cfg, 100, "CNY")
	require.ErrorIs(t, err, coupon.ErrUnavailable)
}
