package provider

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyurl"
	"github.com/Wei-Shaw/sub2api/internal/pkg/proxyutil"
)

const okxAPIBase = "https://www.okx.com"

// OKXPay reconciles internal-transfer deposits. It never sends money or trades,
// and does not accept merchant webhooks or payer-supplied transaction claims.
type OKXPay struct {
	passphrase, proxyURL          string
	apiKey, secretKey, receiverID string
	currency                      string
	httpClient                    *http.Client
	apiBase                       string // Fixed in production; injectable only by package tests.
}

func NewOKXPay(_ string, cfg map[string]string) (*OKXPay, error) {
	for _, k := range []string{"apiKey", "secretKey", "passphrase", "receiverId"} {
		if strings.TrimSpace(cfg[k]) == "" {
			return nil, fmt.Errorf("okx pay config missing %s", k)
		}
	}
	if raw := strings.TrimSpace(cfg["orderTimeoutMinutes"]); raw != "" {
		minutes, err := strconv.Atoi(raw)
		if err != nil || minutes < 1 || minutes > 60 {
			return nil, fmt.Errorf("okx order timeout must be 1-60 minutes")
		}
	}
	currency, err := payment.NormalizePaymentCurrency(cfg["currency"])
	if err != nil {
		return nil, err
	}
	switch currency {
	case "CNY", "USD", "EUR", "GBP", "JPY":
	default:
		return nil, fmt.Errorf("unsupported OKX UID pricing currency")
	}
	receiverID := strings.TrimSpace(cfg["receiverId"])
	if uid, err := strconv.ParseUint(receiverID, 10, 64); err != nil || uid == 0 || strconv.FormatUint(uid, 10) != receiverID {
		return nil, fmt.Errorf("okx pay receiverId must be a OKX UID")
	}
	proxyURL, parsedProxyURL, err := proxyurl.Parse(cfg["proxyUrl"])
	if err != nil {
		return nil, fmt.Errorf("invalid OKX proxy URL")
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if parsedProxyURL != nil {
		baseTransport, ok := http.DefaultTransport.(*http.Transport)
		if !ok || baseTransport == nil {
			return nil, fmt.Errorf("OKX default transport is unavailable")
		}
		transport := baseTransport.Clone()
		transport.Proxy = nil
		transport.DisableKeepAlives = true
		if err := proxyutil.ConfigureTransportProxy(transport, parsedProxyURL); err != nil {
			return nil, fmt.Errorf("invalid OKX proxy configuration")
		}
		client.Transport = transport
	}
	return &OKXPay{apiKey: strings.TrimSpace(cfg["apiKey"]), secretKey: strings.TrimSpace(cfg["secretKey"]), passphrase: strings.TrimSpace(cfg["passphrase"]), receiverID: receiverID, proxyURL: proxyURL, currency: currency, apiBase: okxAPIBase, httpClient: client}, nil
}

func (*OKXPay) Name() string        { return "OKX Pay (USDT)" }
func (*OKXPay) ProviderKey() string { return payment.TypeOKXPay }
func (*OKXPay) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeOKXPay}
}
func (b *OKXPay) MerchantIdentityMetadata() map[string]string {
	return map[string]string{"receiver_id": b.receiverID, "currency": "USDT"}
}
func (b *OKXPay) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	if req.LocalOrderID <= 0 {
		return nil, fmt.Errorf("okx pay local order is required")
	}
	if err := b.validateAccount(ctx); err != nil {
		return nil, err
	}
	return &payment.CreatePaymentResponse{Currency: b.currency, PayURL: "/payment/okx?order_id=" + strconv.FormatInt(req.LocalOrderID, 10)}, nil
}
func (*OKXPay) QueryOrder(context.Context, string) (*payment.QueryOrderResponse, error) {
	return nil, fmt.Errorf("okx pay requires the original order amount and time window")
}
func (*OKXPay) VerifyNotification(context.Context, string, map[string]string) (*payment.PaymentNotification, error) {
	return nil, fmt.Errorf("personal OKX Pay does not support payment webhooks")
}
func (*OKXPay) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("okx pay refunds require manual handling")
}
