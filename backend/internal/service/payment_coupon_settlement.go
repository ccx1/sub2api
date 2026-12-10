package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"time"
)

// Order row must be locked before coupon rows, consistently with confirmation.
func releaseOrderCoupon(ctx context.Context, db coupon.DB, oid int64) error {
	_, err := db.ExecContext(ctx, `UPDATE user_recharge_coupons SET status='available',order_id=NULL WHERE order_id=$1 AND status='reserved'`, oid)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE recharge_coupon_orders SET status='released' WHERE order_id=$1 AND status='reserved'`, oid)
	return err
}
func (s *PaymentService) releaseFailedOrderCoupon(ctx context.Context, oid int64) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT status,paid_at FROM payment_orders WHERE id=$1 FOR UPDATE`, oid)
	if err != nil {
		return err
	}
	var status string
	var paid *time.Time
	if rows.Next() {
		err = rows.Scan(&status, &paid)
	} else {
		err = rows.Err()
		if err == nil {
			err = coupon.ErrUnavailable
		}
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if paid == nil && (status == OrderStatusFailed || status == OrderStatusPending) {
		if _, err = tx.PaymentOrder.UpdateOneID(oid).SetStatus(OrderStatusFailed).Save(ctx); err != nil {
			return err
		}
		if err = releaseOrderCoupon(ctx, tx.Client(), oid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var errCouponPaymentConflict = errors.New("coupon payment requires administrator review")

// An old payment may arrive after a cancelled order released its coupon. Keep
// the promised amounts intact, but require admin review when the coupon was
// subsequently reused or revoked. Never silently reduce a customer's credit.
func consumeOrderCoupon(ctx context.Context, db coupon.DB, o *dbent.PaymentOrder) error {
	rows, err := db.QueryContext(ctx, `SELECT coupon_id,status FROM recharge_coupon_orders WHERE order_id=$1`, o.ID)
	if err != nil {
		return err
	}
	var cid int64
	var state string
	found := rows.Next()
	if found {
		err = rows.Scan(&cid, &state)
	} else {
		err = rows.Err()
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !found {
		return coupon.ErrUnavailable
	}
	if state == "conflict" {
		return errCouponPaymentConflict
	}
	if state == "used" || state == "honored" {
		return nil
	}
	c, err := coupon.ReadOwned(ctx, db, cid, o.UserID, true)
	if err != nil {
		return err
	}
	if (c.Status == "available" && c.ExpiresAt.After(time.Now())) || ((c.Status == "reserved" || c.Status == "used") && c.OrderID != nil && *c.OrderID == o.ID) {
		if _, err = db.ExecContext(ctx, `UPDATE user_recharge_coupons SET status='used',order_id=$2,used_at=NOW() WHERE id=$1`, cid, o.ID); err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, `UPDATE recharge_coupon_orders SET status='used',used_at=NOW() WHERE order_id=$1`, o.ID)
		return err
	}
	if _, err = db.ExecContext(ctx, `UPDATE recharge_coupon_orders SET status='conflict' WHERE order_id=$1`, o.ID); err != nil {
		return err
	}
	details, _ := json.Marshal(map[string]any{"coupon_id": cid, "reason": "late payment after coupon released and reused or revoked; original credit retained for manual review"})
	if _, err = db.ExecContext(ctx, `INSERT INTO payment_audit_logs(order_id,action,operator,detail,created_at) VALUES($1,'COUPON_LATE_PAYMENT_CONFLICT','system',$2,NOW())`, fmt.Sprint(o.ID), string(details)); err != nil {
		return err
	}
	return errCouponPaymentConflict
}

func orderHasCoupon(o *dbent.PaymentOrder) bool {
	if o == nil {
		return false
	}
	_, ok := o.ProviderSnapshot["recharge_coupon_id"]
	return ok
}
func (s *PaymentService) confirmCouponOrder(ctx context.Context, o *dbent.PaymentOrder, tradeNo string, paid float64, pk string) error {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT status,paid_at FROM payment_orders WHERE id=$1 FOR UPDATE`, o.ID)
	if err != nil {
		return err
	}
	var status string
	var paidAt *time.Time
	if rows.Next() {
		err = rows.Scan(&status, &paidAt)
	} else {
		err = coupon.ErrUnavailable
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if paidAt != nil || psIsRefundStatus(status) || status == OrderStatusCompleted {
		if err = tx.Commit(); err != nil {
			return err
		}
		current, e := s.entClient.PaymentOrder.Get(ctx, o.ID)
		if e != nil {
			return e
		}
		if review, _ := current.ProviderSnapshot["coupon_review_required"].(bool); review {
			return nil
		}
		return s.alreadyProcessed(ctx, current)
	}
	// Reload the full persisted snapshot under the same row lock; a stale
	// caller must not carry pre-cancellation status or renew a recovery window.
	current, err := tx.PaymentOrder.Get(ctx, o.ID)
	if err != nil {
		return err
	}
	o = current
	// 本地支付策略允许取消或过期订单在网关确认收款后恢复；失败订单则须管理员确认。
	switch status {
	case OrderStatusFailed:
		if err = holdPaidCoupon(ctx, tx, o, tradeNo, paid, pk, "failed_order"); err != nil {
			return err
		}
		if err = releaseOrderCoupon(ctx, tx.Client(), o.ID); err != nil {
			return err
		}
		return tx.Commit()
	case OrderStatusPending, OrderStatusCancelled, OrderStatusExpired:
	default:
		return infraerrors.Conflict("INVALID_STATUS", "coupon order has no recoverable payment state")
	}
	err = consumeOrderCoupon(ctx, tx.Client(), o)
	conflict := errors.Is(err, errCouponPaymentConflict)
	if err != nil && !conflict {
		return err
	}
	if conflict {
		err = holdPaidCoupon(ctx, tx, o, tradeNo, paid, pk, "coupon_reused_or_revoked")
	} else {
		_, err = tx.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusPaid).SetPayAmount(paid).SetPaymentTradeNo(tradeNo).SetPaidAt(time.Now()).ClearFailedAt().ClearFailedReason().Save(ctx)
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if conflict {
		return nil
	}
	s.writeAuditLog(ctx, o.ID, "ORDER_PAID", pk, map[string]any{"tradeNo": tradeNo, "paidAmount": paid, "coupon": true})
	return s.executeFulfillment(ctx, o.ID)
}

func holdPaidCoupon(ctx context.Context, tx *dbent.Tx, o *dbent.PaymentOrder, tradeNo string, paid float64, pk, reason string) error {
	snapshot := make(map[string]any, len(o.ProviderSnapshot)+2)
	for key, value := range o.ProviderSnapshot {
		snapshot[key] = value
	}
	snapshot["payment_review_required"] = true
	snapshot["coupon_review_required"] = true
	now := time.Now()
	if _, err := tx.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusFailed).SetPayAmount(paid).
		SetPaymentTradeNo(tradeNo).SetPaidAt(now).SetFailedAt(now).
		SetFailedReason("优惠券订单已收款，请联系管理员审核到账").SetProviderSnapshot(snapshot).Save(ctx); err != nil {
		return err
	}
	detail, err := json.Marshal(map[string]any{"tradeNo": tradeNo, "paidAmount": paid, "provider": pk, "reason": reason})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO payment_audit_logs(order_id,action,operator,detail,created_at) VALUES($1,'PAYMENT_RECOVERY_REVIEW_REQUIRED','system',$2,NOW())`, fmt.Sprint(o.ID), string(detail))
	return err
}

// 调用方已在同一事务内锁定审核订单，并验证管理员的显式批准。
func approveOrderCoupon(ctx context.Context, tx *dbent.Tx, o *dbent.PaymentOrder) error {
	if err := consumeOrderCoupon(ctx, tx.Client(), o); err != nil && !errors.Is(err, errCouponPaymentConflict) {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE recharge_coupon_orders SET status='honored',used_at=NOW() WHERE order_id=$1 AND status IN ('conflict','released')`, o.ID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO payment_audit_logs(order_id,action,operator,detail,created_at) VALUES($1,'COUPON_CONFLICT_HONORED','admin','{"reason":"manual approval of original coupon benefit"}',NOW())`, fmt.Sprint(o.ID))
	return err
}
