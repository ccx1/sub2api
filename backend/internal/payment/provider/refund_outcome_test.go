package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/smartwalle/alipay/v3"
	"github.com/stretchr/testify/require"
)

func TestEasyPayRefundClassifiesUnknownAfterRealPost(t *testing.T) {
	for _, mode := range []string{"eof", "timeout", "invalid", "missing_code", "5xx", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "refund", r.URL.Query().Get("act"))
				switch mode {
				case "eof":
					conn, _, err := w.(http.Hijacker).Hijack()
					require.NoError(t, err)
					_ = conn.Close()
				case "timeout":
					select {
					case <-r.Context().Done():
					case <-time.After(300 * time.Millisecond):
					}
				case "invalid":
					_, _ = io.WriteString(w, "not-json")
				case "missing_code":
					_, _ = io.WriteString(w, `{"msg":"accepted?"}`)
				case "5xx":
					w.WriteHeader(http.StatusBadGateway)
				case "rejected":
					_, _ = io.WriteString(w, `{"code":-1,"msg":"permission denied"}`)
				}
			}))
			defer server.Close()
			prov, err := NewEasyPay("test", map[string]string{"pid": "test", "pkey": "fake", "apiBase": server.URL, "notifyUrl": "https://example.invalid/notify", "returnUrl": "https://example.invalid/return"})
			require.NoError(t, err)
			prov.httpClient.Timeout = 100 * time.Millisecond
			_, err = prov.Refund(context.Background(), payment.RefundRequest{OrderID: "order", Amount: "1.00"})
			require.Error(t, err)
			require.Equal(t, mode != "rejected", payment.IsRefundOutcomeUnknown(err))
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestRefundFailuresBeforePostRemainRetryable(t *testing.T) {
	prov, err := NewEasyPay("test", map[string]string{"pid": "test", "pkey": "fake", "apiBase": "://bad", "notifyUrl": "https://example.invalid/notify", "returnUrl": "https://example.invalid/return"})
	require.NoError(t, err)
	_, err = prov.Refund(context.Background(), payment.RefundRequest{OrderID: "order", Amount: "1.00"})
	require.Error(t, err)
	require.False(t, payment.IsRefundOutcomeUnknown(err))
	_, err = prov.Refund(context.Background(), payment.RefundRequest{Amount: "1.00"})
	require.Error(t, err)
	require.False(t, payment.IsRefundOutcomeUnknown(err))
}

func TestAirwallexRefundAuthFailureDoesNotBecomeUnknown(t *testing.T) {
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authentication/login" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"bad credential"}`)
			return
		}
		writes.Add(1)
		w.WriteHeader(500)
	}))
	defer server.Close()
	prov := &Airwallex{config: map[string]string{"apiBase": server.URL, "apiKey": "fake", "clientId": "fake"}, httpClient: server.Client()}
	_, err := prov.Refund(context.Background(), payment.RefundRequest{TradeNo: "intent", Amount: "1.00"})
	require.Error(t, err)
	require.False(t, payment.IsRefundOutcomeUnknown(err))
	require.Zero(t, writes.Load())
}

func TestAirwallexRefundWriteFailureBecomesUnknown(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusBadGateway} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/authentication/login" {
					_, _ = io.WriteString(w, `{"token":"test","expires_at":"2099-01-01T00:00:00Z"}`)
					return
				}
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"message":"provider error"}`)
			}))
			defer server.Close()
			prov := &Airwallex{config: map[string]string{"apiBase": server.URL, "apiKey": "fake", "clientId": "fake"}, httpClient: server.Client()}
			_, err := prov.Refund(context.Background(), payment.RefundRequest{TradeNo: "intent", Amount: "1.00"})
			require.Error(t, err)
			require.Equal(t, status >= 500, payment.IsRefundOutcomeUnknown(err))
		})
	}
}

func TestAlipayRefundUnknownRetainsStableQueryID(t *testing.T) {
	original := alipayTradeRefund
	t.Cleanup(func() { alipayTradeRefund = original })
	for _, code := range []alipay.Code{alipay.CodeUnknowError, alipay.CodeInvalidParam, ""} {
		alipayTradeRefund = func(context.Context, *alipay.Client, alipay.TradeRefund) (*alipay.TradeRefundRsp, error) {
			return &alipay.TradeRefundRsp{Error: alipay.Error{Code: code}}, nil
		}
		prov := &Alipay{client: &alipay.Client{}}
		response, err := prov.Refund(context.Background(), payment.RefundRequest{OrderID: "sub2_order", Amount: "1.00"})
		require.Error(t, err)
		require.Equal(t, code != alipay.CodeInvalidParam, payment.IsRefundOutcomeUnknown(err))
		if payment.IsRefundOutcomeUnknown(err) {
			require.Equal(t, "sub2_order-refund-100", response.RefundID)
		}
	}
}
