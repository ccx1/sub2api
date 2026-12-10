package service

import (
	"context"
	"encoding/json"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	"time"
)

func (s *PaymentService) ListCoupons(ctx context.Context, userID, templateID int64, status, search string, page, pageSize int) ([]UserCoupon, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	if page > 1000000 || len(search) > 254 {
		return nil, 0, coupon.ErrInvalid
	}
	switch status {
	case "", "available", "reserved", "used", "expired", "revoked":
	default:
		return nil, 0, coupon.ErrInvalid
	}
	const from = ` FROM user_recharge_coupons c JOIN users u ON u.id=c.user_id LEFT JOIN recharge_coupon_orders co ON co.order_id=c.order_id LEFT JOIN payment_orders o ON o.id=c.order_id WHERE ($1=0 OR c.user_id=$1) AND ($2=0 OR c.template_id=$2) AND ($3='' OR CASE WHEN c.status='available' AND c.expires_at<=NOW() THEN 'expired' ELSE c.status END=$3) AND ($4='' OR c.user_id::text=$4 OR c.id::text=$4 OR strpos(lower(u.email),lower($4))>0)`
	args := []any{userID, templateID, status, search}
	rows, err := s.entClient.QueryContext(ctx, `SELECT COUNT(*)`+from, args...)
	if err != nil {
		return nil, 0, err
	}
	var total int
	if rows.Next() {
		err = rows.Scan(&total)
	} else {
		err = rows.Err()
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err = s.entClient.QueryContext(ctx, `SELECT c.id,c.template_id,c.user_id,u.email,c.snapshot,c.source,CASE WHEN c.status='available' AND c.expires_at<=NOW() THEN 'expired' ELSE c.status END,c.order_id,c.expires_at,c.used_at,c.created_at,COALESCE(o.status,''),COALESCE(co.discount_amount,0),COALESCE(co.bonus_amount,0)`+from+` ORDER BY c.id DESC LIMIT $5 OFFSET $6`, append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := []UserCoupon{}
	for rows.Next() {
		var c UserCoupon
		var raw []byte
		if err = rows.Scan(&c.ID, &c.TemplateID, &c.UserID, &c.UserEmail, &raw, &c.Source, &c.Status, &c.OrderID, &c.ExpiresAt, &c.UsedAt, &c.CreatedAt, &c.OrderStatus, &c.DiscountAmount, &c.BonusAmount); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(raw, &c.Snapshot); err != nil {
			return nil, 0, err
		}
		if userID > 0 {
			c.UserEmail = ""
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// CouponUsage keeps every reservation, release, redemption and reviewed conflict
// visible after a coupon moves to a different order.
type CouponUsage struct {
	OrderID        int64      `json:"order_id"`
	CouponID       int64      `json:"coupon_id"`
	UserID         int64      `json:"user_id"`
	UserEmail      string     `json:"user_email,omitempty"`
	Name           string     `json:"name"`
	Status         string     `json:"status"`
	OrderStatus    string     `json:"order_status"`
	OriginalAmount float64    `json:"original_amount"`
	DiscountAmount float64    `json:"discount_amount"`
	BonusAmount    float64    `json:"bonus_amount"`
	Currency       string     `json:"currency"`
	CreatedAt      time.Time  `json:"created_at"`
	UsedAt         *time.Time `json:"used_at"`
}

func (s *PaymentService) ListCouponUsage(ctx context.Context, uid int64, search, status string, page, size int) ([]CouponUsage, int, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	if page > 1000000 || len(search) > 254 {
		return nil, 0, coupon.ErrInvalid
	}
	switch status {
	case "", "reserved", "released", "used", "conflict", "honored":
	default:
		return nil, 0, coupon.ErrInvalid
	}
	const from = ` FROM recharge_coupon_orders r JOIN user_recharge_coupons c ON c.id=r.coupon_id JOIN users u ON u.id=r.user_id JOIN payment_orders o ON o.id=r.order_id WHERE ($1=0 OR r.user_id=$1) AND ($2='' OR r.coupon_id::text=$2 OR r.order_id::text=$2 OR r.user_id::text=$2 OR strpos(lower(u.email),lower($2))>0) AND ($3='' OR r.status=$3)`
	args := []any{uid, search, status}
	rows, err := s.entClient.QueryContext(ctx, `SELECT COUNT(*)`+from, args...)
	if err != nil {
		return nil, 0, err
	}
	var total int
	if rows.Next() {
		err = rows.Scan(&total)
	} else {
		err = rows.Err()
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err = s.entClient.QueryContext(ctx, `SELECT r.order_id,r.coupon_id,r.user_id,u.email,c.snapshot->>'name',r.status,o.status,r.original_amount,r.discount_amount,r.bonus_amount,r.currency,r.created_at,r.used_at`+from+` ORDER BY r.order_id DESC LIMIT $4 OFFSET $5`, append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := []CouponUsage{}
	for rows.Next() {
		var r CouponUsage
		if err = rows.Scan(&r.OrderID, &r.CouponID, &r.UserID, &r.UserEmail, &r.Name, &r.Status, &r.OrderStatus, &r.OriginalAmount, &r.DiscountAmount, &r.BonusAmount, &r.Currency, &r.CreatedAt, &r.UsedAt); err != nil {
			return nil, 0, err
		}
		if uid > 0 {
			r.UserEmail = ""
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

type PaymentCouponSummary struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	DiscountAmount float64 `json:"discount_amount"`
	BonusAmount    float64 `json:"bonus_amount"`
	ReviewRequired bool    `json:"review_required"`
}

func PaymentOrderCoupon(o *dbent.PaymentOrder) *PaymentCouponSummary {
	if !orderHasCoupon(o) {
		return nil
	}
	raw, _ := json.Marshal(o.ProviderSnapshot["recharge_coupon_id"])
	var id int64
	_ = json.Unmarshal(raw, &id)
	name, _ := o.ProviderSnapshot["coupon_name"].(string)
	discount, _ := o.ProviderSnapshot["coupon_discount"].(float64)
	bonus, _ := o.ProviderSnapshot["coupon_bonus"].(float64)
	review, _ := o.ProviderSnapshot["coupon_review_required"].(bool)
	return &PaymentCouponSummary{ID: id, Name: name, DiscountAmount: discount, BonusAmount: bonus, ReviewRequired: review}
}
