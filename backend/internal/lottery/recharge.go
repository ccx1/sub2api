package lottery

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/shopspring/decimal"
)

type rechargeOrder struct {
	Amount, Pay, Fee, Refund, Status string
	RefundAt                         sql.NullTime
	Snapshot                         []byte
}

type qualificationSnapshot struct {
	Version      int    `json:"version"`
	Currency     string `json:"currency"`
	PrincipalCNY string `json:"principal_cny"`
	Principal    string `json:"principal"`
	CNYRate      string `json:"cny_rate"`
}

func (s *Service) recharge(ctx context.Context, userID int64, cfg Config) (int64, int64, error) {
	query := `SELECT amount::text,pay_amount::text,fee_rate::text,refund_amount::text,status,refund_at,provider_snapshot
		FROM payment_orders WHERE user_id=$1 AND order_type='balance' AND completed_at IS NOT NULL`
	args := []any{userID}
	if cfg.RechargeBasis == "period" {
		query += " AND completed_at >= $2"
		args = append(args, cfg.StartsAt)
		if cfg.EndsAt != nil {
			query += " AND completed_at < $3"
			args = append(args, cfg.EndsAt)
		}
	}
	rows, err := s.conn(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var total, pending int64
	for rows.Next() {
		var o rechargeOrder
		if err = rows.Scan(&o.Amount, &o.Pay, &o.Fee, &o.Refund, &o.Status, &o.RefundAt, &o.Snapshot); err != nil {
			return 0, 0, err
		}
		cents, valid := qualificationCents(o)
		if !valid {
			pending++
			continue
		}
		if cents > 9007199254740991-total {
			return 0, 0, invalid("累计充值金额超出安全范围")
		}
		total += cents
	}
	return total, pending, rows.Err()
}

func qualificationCents(o rechargeOrder) (int64, bool) {
	var fields map[string]json.RawMessage
	if len(o.Snapshot) > 0 && json.Unmarshal(o.Snapshot, &fields) != nil {
		return 0, false
	}
	var principal decimal.Decimal
	var valid bool
	if raw, ok := fields["lottery_qualification"]; ok {
		principal, valid = snapshotPrincipal(raw)
	} else {
		currency := "CNY"
		if raw, ok := fields["currency"]; ok {
			if json.Unmarshal(raw, &currency) != nil {
				return 0, false
			}
		}
		if strings.ToUpper(strings.TrimSpace(currency)) != "CNY" {
			return 0, false
		}
		principal, valid = historicalPrincipal(o.Pay, o.Fee)
	}
	if !valid {
		return 0, false
	}
	if (o.Status == "REFUNDED" || o.Status == "PARTIALLY_REFUNDED") && o.RefundAt.Valid {
		amount, err := decimal.NewFromString(o.Amount)
		if err != nil || !amount.IsPositive() {
			return 0, false
		}
		refund, err := decimal.NewFromString(o.Refund)
		if err != nil || refund.IsNegative() || refund.GreaterThan(amount) {
			return 0, false
		}
		principal = principal.Mul(amount.Sub(refund)).Div(amount).Round(2)
	}
	value := principal.Mul(decimal.NewFromInt(100))
	if value.IsNegative() || value.GreaterThan(decimal.NewFromInt(9007199254740991)) {
		return 0, false
	}
	return value.IntPart(), true
}

func snapshotPrincipal(raw []byte) (decimal.Decimal, bool) {
	var snapshot qualificationSnapshot
	if json.Unmarshal(raw, &snapshot) != nil || snapshot.Version != 1 {
		return decimal.Zero, false
	}
	cny, err := decimal.NewFromString(snapshot.PrincipalCNY)
	if err != nil || cny.IsNegative() || !cny.Equal(cny.Round(2)) {
		return decimal.Zero, false
	}
	p, err := decimal.NewFromString(snapshot.Principal)
	if err != nil || !p.IsPositive() {
		return decimal.Zero, false
	}
	rate, err := decimal.NewFromString(snapshot.CNYRate)
	if err != nil || !rate.IsPositive() {
		return decimal.Zero, false
	}
	if snapshot.Currency == "" || strings.EqualFold(snapshot.Currency, "CNY") && !rate.Equal(decimal.NewFromInt(1)) {
		return decimal.Zero, false
	}
	return cny, p.Mul(rate).Round(2).Equal(cny)
}

// 历史手续费按最小支付单位向上取整，二分反算后重新正算验证，避免除法舍入猜本金。
func historicalPrincipal(payRaw, feeRaw string) (decimal.Decimal, bool) {
	pay, err := decimal.NewFromString(payRaw)
	if err != nil || !pay.IsPositive() || !pay.Equal(pay.Round(2)) {
		return decimal.Zero, false
	}
	fee, err := decimal.NewFromString(feeRaw)
	if err != nil || fee.IsNegative() || fee.GreaterThan(decimal.NewFromInt(10000)) {
		return decimal.Zero, false
	}
	cents := pay.Mul(decimal.NewFromInt(100))
	if cents.GreaterThan(decimal.NewFromInt(9007199254740991)) {
		return decimal.Zero, false
	}
	lo, hi := int64(1), cents.IntPart()
	for lo <= hi {
		mid := lo + (hi-lo)/2
		due := mid + decimal.NewFromInt(mid).Mul(fee).Div(decimal.NewFromInt(100)).Ceil().IntPart()
		if due == cents.IntPart() {
			return decimal.NewFromInt(mid).Div(decimal.NewFromInt(100)), true
		}
		if due < cents.IntPart() {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return decimal.Zero, false
}
