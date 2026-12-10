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

const binanceAPIBase = "https://api.binance.com"

// BinancePay reconciles personal C2C receipts. It never sends money or trades,
// and does not accept merchant webhooks or payer-supplied transaction claims.
type BinancePay struct {
	receiveLink                   string
	apiKey, secretKey, receiverID string
	proxyURL                      string
	currency                      string
	httpClient                    *http.Client
	apiBase                       string // Fixed in production; injectable only by package tests.
}

func NewBinancePay(_ string, cfg map[string]string) (*BinancePay, error) {
	for _, k := range []string{"apiKey", "secretKey", "receiverId"} {
		if strings.TrimSpace(cfg[k]) == "" {
			return nil, fmt.Errorf("binance pay config missing %s", k)
		}
	}
	receiveLink := strings.TrimSpace(cfg["receiveLink"])
	if receiveLink != "" && !ValidBinanceReceiveLink(receiveLink) {
		return nil, fmt.Errorf("invalid binance receive link")
	}
	if raw := strings.TrimSpace(cfg["orderTimeoutMinutes"]); raw != "" {
		minutes, err := strconv.Atoi(raw)
		if err != nil || minutes < 1 || minutes > 60 {
			return nil, fmt.Errorf("binance order timeout must be 1-60 minutes")
		}
	}
	currency, err := payment.NormalizePaymentCurrency(cfg["currency"])
	if err != nil {
		return nil, err
	}
	switch currency {
	case "CNY", "USD", "EUR", "GBP", "JPY":
	default:
		return nil, fmt.Errorf("unsupported Binance UID pricing currency")
	}
	receiverID := strings.TrimSpace(cfg["receiverId"])
	if uid, err := strconv.ParseUint(receiverID, 10, 64); err != nil || uid == 0 || strconv.FormatUint(uid, 10) != receiverID {
		return nil, fmt.Errorf("binance pay receiverId must be a Binance UID")
	}
	proxyURL, parsedProxyURL, err := proxyurl.Parse(cfg["proxyUrl"])
	if err != nil {
		return nil, fmt.Errorf("invalid Binance Pay proxy URL")
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if parsedProxyURL != nil {
		baseTransport, ok := http.DefaultTransport.(*http.Transport)
		if !ok || baseTransport == nil {
			return nil, fmt.Errorf("binance pay default transport is unavailable")
		}
		transport := baseTransport.Clone()
		// An explicitly configured proxy replaces any process-level proxy.
		transport.Proxy = nil
		// Providers can be constructed per order; do not leave an idle pool per lookup.
		transport.DisableKeepAlives = true
		if err := proxyutil.ConfigureTransportProxy(transport, parsedProxyURL); err != nil {
			return nil, fmt.Errorf("invalid Binance Pay proxy configuration")
		}
		client.Transport = transport
	}
	return &BinancePay{receiveLink: receiveLink, apiKey: strings.TrimSpace(cfg["apiKey"]), secretKey: strings.TrimSpace(cfg["secretKey"]), receiverID: receiverID, proxyURL: proxyURL, currency: currency, apiBase: binanceAPIBase, httpClient: client}, nil
}

func (*BinancePay) Name() string        { return "Binance Pay (USDT)" }
func (*BinancePay) ProviderKey() string { return payment.TypeBinancePay }
func (*BinancePay) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{payment.TypeBinancePay}
}
func (b *BinancePay) MerchantIdentityMetadata() map[string]string {
	return map[string]string{"receiver_id": b.receiverID, "currency": "USDT"}
}
func (b *BinancePay) CreatePayment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	if req.LocalOrderID <= 0 {
		return nil, fmt.Errorf("binance pay local order is required")
	}
	if err := b.validateAccount(ctx); err != nil {
		return nil, err
	}
	return &payment.CreatePaymentResponse{Currency: b.currency, QRCode: b.receiveLink, PayURL: "/payment/binance?order_id=" + strconv.FormatInt(req.LocalOrderID, 10)}, nil
}
func (*BinancePay) QueryOrder(context.Context, string) (*payment.QueryOrderResponse, error) {
	return nil, fmt.Errorf("binance pay requires the original order amount and time window")
}
func (*BinancePay) VerifyNotification(context.Context, string, map[string]string) (*payment.PaymentNotification, error) {
	return nil, fmt.Errorf("personal Binance Pay does not support payment webhooks")
}
func (*BinancePay) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("binance pay refunds require manual handling")
}
