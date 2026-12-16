package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

const invoiceEligible = `o.status='COMPLETED' AND o.refund_amount=0 AND o.pay_amount>0
 AND o.order_type IN ('balance','subscription')
 AND COALESCE(NULLIF(upper(trim(o.provider_snapshot->>'currency')),''),'CNY')='CNY'`

const invoiceOrderColumns = `o.id,o.out_trade_no,o.pay_amount,
 CASE WHEN o.order_type='balance' THEN GREATEST(0,o.amount-GREATEST(o.bonus_amount,0)) ELSE o.amount END,
 o.order_type,COALESCE(o.completed_at,o.paid_at,o.created_at)`

type InvoiceOrder struct {
	OrderID     int64           `json:"order_id"`
	OutTradeNo  string          `json:"out_trade_no"`
	PayAmount   decimal.Decimal `json:"pay_amount"`
	BaseAmount  decimal.Decimal `json:"base_amount"`
	OrderType   string          `json:"order_type"`
	CompletedAt time.Time       `json:"completed_at"`
	PreviousID  int64           `json:"previous_id"`
	Fee         decimal.Decimal `json:"fee"`
	Threshold   float64         `json:"threshold"`
	Percent     float64         `json:"percent"`
}

func (o *InvoiceOrder) fields() []any {
	return []any{&o.OrderID, &o.OutTradeNo, &o.PayAmount, &o.BaseAmount, &o.OrderType, &o.CompletedAt}
}

func (o *InvoiceOrder) quote(cfg InvoiceSettings) {
	o.Fee = cfg.fee(o.PayAmount, o.BaseAmount)
	o.Threshold, o.Percent = cfg.Threshold, cfg.Percent
}

type InvoiceFilter struct {
	Page, Size      int
	Keyword, Status string
	OrderID         int64
}

func (q InvoiceFilter) valid() bool {
	return q.Page > 0 && q.Size > 0 && q.Size <= 100 && q.Page <= 1000000 && utf8.RuneCountInString(q.Keyword) <= 100 && q.OrderID >= 0
}

func (s *PaymentService) InvoiceOrders(ctx context.Context, uid int64, q InvoiceFilter, cfg InvoiceSettings) ([]InvoiceOrder, int64, error) {
	if uid <= 0 || !q.valid() {
		return nil, 0, errInvoiceInvalid
	}
	const from = ` FROM payment_orders o WHERE o.user_id=$1 AND ` + invoiceEligible + `
 AND NOT EXISTS (SELECT 1 FROM payment_invoices i WHERE i.order_id=o.id AND i.status<>'rejected')
 AND ($2::bigint=0 OR o.id=$2)
 AND ($3::text='' OR o.id::text=$3 OR strpos(lower(o.out_trade_no),lower($3))>0)`
	args := []any{uid, q.OrderID, strings.TrimSpace(q.Keyword)}
	var total int64
	if err := invoiceOne(ctx, s.entClient, "SELECT COUNT(*)"+from, args, &total); err != nil {
		return nil, 0, err
	}
	rows, err := s.entClient.QueryContext(ctx, "SELECT "+invoiceOrderColumns+`,
 COALESCE((SELECT MAX(id) FROM payment_invoices WHERE order_id=o.id),0)`+from+
		` ORDER BY o.id DESC LIMIT $4 OFFSET $5`, append(args, q.Size, (q.Page-1)*q.Size)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []InvoiceOrder{}
	for rows.Next() {
		var o InvoiceOrder
		if err = rows.Scan(append(o.fields(), &o.PreviousID)...); err != nil {
			return nil, 0, err
		}
		o.quote(cfg)
		items = append(items, o)
	}
	return items, total, rows.Err()
}

type InvoiceRecord struct {
	ID         int64           `json:"id"`
	OrderID    int64           `json:"order_id"`
	UserID     int64           `json:"user_id"`
	OutTradeNo string          `json:"out_trade_no"`
	PayAmount  decimal.Decimal `json:"pay_amount"`
	BaseAmount decimal.Decimal `json:"base_amount"`
	Fee        decimal.Decimal `json:"fee"`
	Threshold  float64         `json:"threshold"`
	Percent    float64         `json:"percent"`
	Kind       string          `json:"kind"`
	Title      string          `json:"title"`
	TaxID      string          `json:"tax_id"`
	Email      string          `json:"email"`
	InvoiceDecision
	CreatedAt   time.Time  `json:"created_at"`
	ProcessedAt *time.Time `json:"processed_at"`
	Eligible    bool       `json:"eligible"`
}

func (s *PaymentService) UserInvoices(ctx context.Context, uid int64, q InvoiceFilter) ([]InvoiceRecord, int64, error) {
	if uid <= 0 {
		return nil, 0, errInvoiceInvalid
	}
	return s.listInvoices(ctx, uid, q)
}

func (s *PaymentService) AdminInvoices(ctx context.Context, q InvoiceFilter) ([]InvoiceRecord, int64, error) {
	return s.listInvoices(ctx, 0, q)
}

func (s *PaymentService) listInvoices(ctx context.Context, uid int64, q InvoiceFilter) ([]InvoiceRecord, int64, error) {
	if !q.valid() || (q.Status != "" && q.Status != "pending" && q.Status != "issued" && q.Status != "rejected") {
		return nil, 0, errInvoiceInvalid
	}
	const from = ` FROM payment_invoices i JOIN payment_orders o ON o.id=i.order_id AND o.user_id=i.user_id
 WHERE ($1::bigint=0 OR i.user_id=$1) AND ($2::text='' OR i.status=$2)
 AND ($3::text='' OR i.order_id::text=$3 OR i.invoice_no=$3 OR strpos(lower(i.out_trade_no),lower($3))>0
 OR strpos(lower(i.title),lower($3))>0 OR strpos(lower(i.email),lower($3))>0)`
	args := []any{uid, q.Status, strings.TrimSpace(q.Keyword)}
	var total int64
	if err := invoiceOne(ctx, s.entClient, "SELECT COUNT(*)"+from, args, &total); err != nil {
		return nil, 0, err
	}
	rows, err := s.entClient.QueryContext(ctx, `SELECT i.id,i.order_id,i.user_id,i.out_trade_no,i.pay_amount,i.base_amount,i.fee,
 i.threshold,i.percent,i.kind,i.title,i.tax_id,i.email,i.status,i.invoice_no,i.download_url,i.reason,i.created_at,i.processed_at,
 (`+invoiceEligible+` AND o.pay_amount=i.pay_amount AND NOT EXISTS
 (SELECT 1 FROM payment_invoices newer WHERE newer.order_id=i.order_id AND newer.id>i.id))`+from+
		` ORDER BY i.id DESC LIMIT $4 OFFSET $5`, append(args, q.Size, (q.Page-1)*q.Size)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []InvoiceRecord{}
	for rows.Next() {
		var i InvoiceRecord
		err = rows.Scan(&i.ID, &i.OrderID, &i.UserID, &i.OutTradeNo, &i.PayAmount, &i.BaseAmount, &i.Fee, &i.Threshold, &i.Percent,
			&i.Kind, &i.Title, &i.TaxID, &i.Email, &i.Status, &i.InvoiceNo, &i.DownloadURL, &i.Reason, &i.CreatedAt, &i.ProcessedAt, &i.Eligible)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, i)
	}
	return items, total, rows.Err()
}
