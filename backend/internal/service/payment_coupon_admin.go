package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/coupon"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"sort"
	"time"
)

type CouponTemplate = coupon.Template
type UserCoupon = coupon.Item

func (s *PaymentService) ListCouponTemplates(ctx context.Context) ([]CouponTemplate, error) {
	rows, err := s.entClient.QueryContext(ctx, `SELECT id,name,kind,currency,min_amount,value,max_discount,valid_days,stackable,enabled,max_issues,per_user_limit,issued_count FROM recharge_coupon_templates ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []CouponTemplate{}
	for rows.Next() {
		var t CouponTemplate
		if err = rows.Scan(&t.ID, &t.Name, &t.Kind, &t.Currency, &t.MinAmount, &t.Value, &t.MaxDiscount, &t.ValidDays, &t.Stackable, &t.Enabled, &t.MaxIssues, &t.PerUserLimit, &t.IssuedCount); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *PaymentService) SaveCouponTemplate(ctx context.Context, id int64, t CouponTemplate) (CouponTemplate, error) {
	if err := t.Validate(); err != nil {
		return t, err
	}
	var q string
	args := []any{t.Name, t.Kind, t.Currency, t.MinAmount, t.Value, t.MaxDiscount, t.ValidDays, t.Stackable, t.Enabled, t.MaxIssues, t.PerUserLimit}
	if id == 0 {
		q = `INSERT INTO recharge_coupon_templates(name,kind,currency,min_amount,value,max_discount,valid_days,stackable,enabled,max_issues,per_user_limit) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`
	} else {
		q = `UPDATE recharge_coupon_templates SET name=$1,kind=$2,currency=$3,min_amount=$4,value=$5,max_discount=$6,valid_days=$7,stackable=$8,enabled=$9,max_issues=$10,per_user_limit=$11,updated_at=NOW() WHERE id=$12 RETURNING id`
		args = append(args, id)
	}
	rows, err := s.entClient.QueryContext(ctx, q, args...)
	if err != nil {
		return t, err
	}
	if rows.Next() {
		err = rows.Scan(&id)
	} else {
		err = coupon.ErrUnavailable
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return t, err
	}
	return coupon.ReadTemplate(ctx, s.entClient, id, false)
}

type CouponIssueRequest struct {
	TemplateID int64   `json:"template_id"`
	UserIDs    []int64 `json:"user_ids"`
	Quantity   int     `json:"quantity"`
	RequestID  string  `json:"request_id"`
}

func (s *PaymentService) IssueCoupons(ctx context.Context, r CouponIssueRequest) ([]int64, error) {
	if r.TemplateID < 1 || len(r.UserIDs) == 0 || len(r.UserIDs) > 100 || r.Quantity < 1 || r.Quantity > 100 || len(r.UserIDs)*r.Quantity > 1000 || len(r.RequestID) < 16 || len(r.RequestID) > 80 {
		return nil, coupon.ErrInvalid
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	r.UserIDs = append([]int64(nil), r.UserIDs...)
	sort.Slice(r.UserIDs, func(i, j int) bool { return r.UserIDs[i] < r.UserIDs[j] })
	unique := make([]int64, 0, len(r.UserIDs))
	for _, uid := range r.UserIDs {
		if uid <= 0 {
			return nil, coupon.ErrInvalid
		}
		if len(unique) == 0 || unique[len(unique)-1] != uid {
			unique = append(unique, uid)
		}
	}
	r.UserIDs = unique
	payload, _ := json.Marshal(r)
	hash := fmt.Sprintf("%x", sha256.Sum256(payload))
	if _, err = tx.ExecContext(ctx, `INSERT INTO recharge_coupon_issuances(request_id,request_hash) VALUES($1,$2) ON CONFLICT DO NOTHING`, r.RequestID, hash); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT request_hash,coupon_ids FROM recharge_coupon_issuances WHERE request_id=$1 FOR UPDATE`, r.RequestID)
	if err != nil {
		return nil, err
	}
	var savedHash string
	var savedIDs []byte
	if rows.Next() {
		err = rows.Scan(&savedHash, &savedIDs)
	} else {
		err = coupon.ErrInvalid
	}
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if savedHash != hash {
		return nil, infraerrors.Conflict("COUPON_REQUEST_CHANGED", "同一发放请求不能修改内容")
	}
	if len(savedIDs) > 0 {
		var result []int64
		if err = json.Unmarshal(savedIDs, &result); err != nil {
			return nil, err
		}
		return result, tx.Commit()
	}
	for _, uid := range r.UserIDs {
		if _, err = tx.ExecContext(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, uid); err != nil {
			return nil, err
		}
	}
	ids := []int64{}
	for _, uid := range r.UserIDs {
		issued, e := coupon.Issue(ctx, tx.Client(), r.TemplateID, uid, r.Quantity, "admin", fmt.Sprintf("admin:%s:%d", r.RequestID, uid), time.Now())
		if e != nil {
			return nil, e
		}
		ids = append(ids, issued...)
	}
	raw, _ := json.Marshal(ids)
	if _, err = tx.ExecContext(ctx, `UPDATE recharge_coupon_issuances SET coupon_ids=$2 WHERE request_id=$1`, r.RequestID, string(raw)); err != nil {
		return nil, err
	}
	return ids, tx.Commit()
}

func (s *PaymentService) RevokeCoupon(ctx context.Context, id int64) error {
	result, err := s.entClient.ExecContext(ctx, `UPDATE user_recharge_coupons SET status='revoked' WHERE id=$1 AND status='available'`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return coupon.ErrUnavailable
	}
	return nil
}
