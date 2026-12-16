package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

var (
	ErrInvoiceDisabled = infraerrors.Forbidden("INVOICE_DISABLED", "自助开票未开启")
	errInvoiceChanged  = infraerrors.Conflict("INVOICE_CHANGED", "订单、申请状态或手续费已变化，请刷新后重试")
	errInvoiceInvalid  = infraerrors.BadRequest("INVOICE_INVALID", "请检查开票信息")
	invoiceTaxID       = regexp.MustCompile("^[A-Z0-9]{6,40}$")
	invoiceFeeText     = regexp.MustCompile("^[0-9]{1,12}([.][0-9]{1,8})?$")
)

type InvoiceApplication struct {
	OrderID     int64  `json:"order_id"`
	PreviousID  int64  `json:"previous_id"`
	ExpectedFee string `json:"expected_fee"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	TaxID       string `json:"tax_id"`
	Email       string `json:"email"`
}

func (a *InvoiceApplication) validate() error {
	a.Title = strings.TrimSpace(a.Title)
	a.Email = strings.TrimSpace(a.Email)
	a.TaxID = strings.ToUpper(strings.TrimSpace(a.TaxID))
	if a.Kind == "personal" {
		a.TaxID = ""
	} else if a.Kind != "company" || !invoiceTaxID.MatchString(a.TaxID) {
		return errInvoiceInvalid
	}
	addr, err := mail.ParseAddress(a.Email)
	if err != nil || addr.Address != a.Email || len(a.Email) > 254 || !validInvoiceLine(a.Title, 200) {
		return errInvoiceInvalid
	}
	if a.OrderID <= 0 || a.PreviousID < 0 || !invoiceFeeText.MatchString(a.ExpectedFee) {
		return errInvoiceInvalid
	}
	return nil
}

func validInvoiceLine(s string, max int) bool {
	return s != "" && utf8.RuneCountInString(s) <= max && !strings.ContainsAny(s, "\x00\r\n")
}

type InvoiceDecision struct {
	Status      string `json:"status"`
	InvoiceNo   string `json:"invoice_no"`
	DownloadURL string `json:"download_url"`
	Reason      string `json:"reason"`
}

func (d *InvoiceDecision) validate() error {
	if d.Status == "rejected" {
		d.Reason = strings.TrimSpace(d.Reason)
		d.InvoiceNo, d.DownloadURL = "", ""
		if d.Reason == "" || utf8.RuneCountInString(d.Reason) > 500 || strings.ContainsRune(d.Reason, 0) {
			return errInvoiceInvalid
		}
		return nil
	}
	d.Reason = ""
	d.InvoiceNo = strings.TrimSpace(d.InvoiceNo)
	d.DownloadURL = strings.TrimSpace(d.DownloadURL)
	if d.Status != "issued" || !validInvoiceLine(d.InvoiceNo, 80) || !validInvoiceLine(d.DownloadURL, 2048) {
		return errInvoiceInvalid
	}
	u, err := url.Parse(d.DownloadURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(d.DownloadURL, " \\") {
		return infraerrors.BadRequest("INVOICE_URL_INVALID", "请填写有效的 HTTPS 发票下载链接")
	}
	return nil
}

type invoiceDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func invoiceOne(ctx context.Context, db invoiceDB, query string, args []any, dest ...any) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	if err = rows.Scan(dest...); err != nil {
		return err
	}
	return rows.Close()
}

// 加锁后重新读取规则和订单，避免预览后改价、关停或重复提交造成非预期扣款。
func lockInvoiceQuote(ctx context.Context, tx *dbent.Tx, uid int64, a InvoiceApplication) (InvoiceOrder, error) {
	var raw string
	var order InvoiceOrder
	err := invoiceOne(ctx, tx, `SELECT value FROM settings WHERE key=$1 FOR SHARE`, []any{SettingKeyInvoice}, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return order, ErrInvoiceDisabled
	}
	if err != nil {
		return order, err
	}
	cfg, err := parseInvoiceSettings(raw)
	if err != nil || !cfg.Enabled {
		return order, ErrInvoiceDisabled
	}
	err = invoiceOne(ctx, tx, `SELECT `+invoiceOrderColumns+` FROM payment_orders o WHERE o.id=$1 AND o.user_id=$2 AND `+invoiceEligible+` FOR UPDATE`,
		[]any{a.OrderID, uid}, order.fields()...)
	if errors.Is(err, sql.ErrNoRows) {
		return order, errInvoiceChanged
	}
	if err != nil {
		return order, err
	}
	// 在订单行锁之后单独查询，等待其他事务的请求也能看到最新申请。
	var previous int64
	err = invoiceOne(ctx, tx, `SELECT COALESCE(MAX(id),0) FROM payment_invoices WHERE order_id=$1`, []any{a.OrderID}, &previous)
	if err != nil {
		return order, err
	}
	order.quote(cfg)
	if previous != a.PreviousID || order.Fee.String() != a.ExpectedFee {
		return order, errInvoiceChanged
	}
	return order, nil
}

func (s *PaymentService) ApplyInvoice(ctx context.Context, uid int64, a InvoiceApplication) (int64, error) {
	if err := a.validate(); err != nil {
		return 0, err
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	order, err := lockInvoiceQuote(ctx, tx, uid, a)
	if err != nil {
		return 0, err
	}
	var id int64
	err = invoiceOne(ctx, tx, `INSERT INTO payment_invoices
 (order_id,user_id,out_trade_no,pay_amount,base_amount,fee,threshold,percent,kind,title,tax_id,email)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
 ON CONFLICT (order_id) WHERE status <> 'rejected' DO NOTHING RETURNING id`,
		[]any{order.OrderID, uid, order.OutTradeNo, order.PayAmount, order.BaseAmount, order.Fee, order.Threshold, order.Percent, a.Kind, a.Title, a.TaxID, a.Email}, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errInvoiceChanged
	}
	if err != nil {
		return 0, err
	}
	err = s.finishInvoice(ctx, tx, invoiceAdjustment{id, uid, order.Fee.Neg()})
	return id, err
}

type invoiceAdjustment struct {
	id, uid int64
	delta   decimal.Decimal
}

func (s *PaymentService) DecideInvoice(ctx context.Context, id, adminID int64, d InvoiceDecision) error {
	if err := d.validate(); err != nil {
		return err
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if d.Status == "issued" {
		// 申请后发生退款时仍允许驳回退费，不允许继续确认出票。
		var oid int64
		err = invoiceOne(ctx, tx, `SELECT o.id FROM payment_orders o JOIN payment_invoices i ON i.order_id=o.id AND i.user_id=o.user_id
 WHERE i.id=$1 AND i.status='pending' AND o.pay_amount=i.pay_amount AND `+invoiceEligible+` FOR UPDATE OF o`, []any{id}, &oid)
		if errors.Is(err, sql.ErrNoRows) {
			return errInvoiceChanged
		}
		if err != nil {
			return err
		}
	}
	adj := invoiceAdjustment{id: id}
	err = invoiceOne(ctx, tx, `UPDATE payment_invoices SET status=$1, invoice_no=$2, download_url=$3, reason=$4,
 processed_at=NOW(),processed_by=$5 WHERE id=$6 AND status='pending' RETURNING user_id,fee`,
		[]any{d.Status, d.InvoiceNo, d.DownloadURL, d.Reason, adminID, id}, &adj.uid, &adj.delta)
	if errors.Is(err, sql.ErrNoRows) {
		return errInvoiceChanged
	}
	if err != nil {
		return err
	}
	if d.Status == "issued" {
		adj.delta = decimal.Zero
	}
	return s.finishInvoice(ctx, tx, adj)
}

func (s *PaymentService) finishInvoice(ctx context.Context, tx *dbent.Tx, adj invoiceAdjustment) error {
	if !adj.delta.IsZero() {
		if err := adj.apply(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if !adj.delta.IsZero() {
		s.invalidateRefundBalanceCache(context.WithoutCancel(ctx), adj.uid)
	}
	return nil
}

func (a invoiceAdjustment) apply(ctx context.Context, tx *dbent.Tx) error {
	query := `UPDATE users SET balance=balance+$1::numeric,updated_at=NOW() WHERE id=$2 AND deleted_at IS NULL`
	label, code := "开票手续费退回", "INV-R-"
	if a.delta.IsNegative() {
		query += ` AND status='active' AND balance >= -($1::numeric)`
		label, code = "开票手续费", "INV-F-"
	}
	result, err := tx.ExecContext(ctx, query, a.delta.String(), a.uid)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		if a.delta.IsPositive() {
			return infraerrors.Conflict("INVOICE_REFUND_FAILED", "用户不存在，未完成退费")
		}
		return infraerrors.Conflict("INVOICE_BALANCE_LOW", "账户不可用或余额不足，未扣款")
	}
	// 独立流水类型，不能累计充值或触发返利。
	result, err = tx.ExecContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,created_at,notes)
 VALUES($1,$2,$3::numeric,'used',$4,NOW(),NOW(),$5)`, fmt.Sprint(code, a.id), RedeemTypeInvoiceFee, a.delta.String(), a.uid, fmt.Sprintf("%s · 申请 #%d", label, a.id))
	if err != nil {
		return err
	}
	n, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("invoice balance history entry missing")
	}
	return nil
}
