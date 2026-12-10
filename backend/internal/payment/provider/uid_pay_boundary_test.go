//go:build unit

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestBinanceRejectsFutureReceiptEvenWithReference(t *testing.T) {
	now := time.Now().Truncate(time.Millisecond)
	order := payment.OrderQueryRequest{Reference: "fixture", Amount: "10.00", CreatedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}
	r := binanceReceipt{Note: "fixture", OrderType: "C2C", TransactionID: "future", TransactionTime: now.Add(2 * time.Minute).UnixMilli(), Amount: "10.00", Currency: "USDT"}
	r.ReceiverInfo.BinanceID = "123"
	got, err := matchBinanceReceipt([]binanceReceipt{r}, "123", order)
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPending, got.Status)
}

func TestBinanceRejectsMalformedPermissionsAndClock(t *testing.T) {
	for _, response := range []string{`{"enableReading":true,"enableWithdrawals":"true"}`, `{"enableReading":true,"enableWithdrawals":null}`, `{"enableReading":null}`} {
		t.Run(response, func(t *testing.T) {
			b := binanceTestProvider(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v3/time" {
					fmt.Fprintf(w, `{"serverTime":%d}`, time.Now().UnixMilli())
					return
				}
				_, _ = w.Write([]byte(response))
			}))
			defer server.Close()
			b.apiBase = server.URL
			require.Error(t, b.validateAccount(context.Background()))
		})
	}
	b := binanceTestProvider(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"serverTime":0}`)) }))
	defer server.Close()
	b.apiBase = server.URL
	require.EqualError(t, b.validateAccount(context.Background()), "binance pay clock is invalid")
}

func TestUIDProviderRedirectNeverForwardsCredentials(t *testing.T) {
	var calls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, destination.URL, http.StatusFound) }))
	defer redirect.Close()
	b := binanceTestProvider(t)
	b.apiBase = redirect.URL
	var target any
	err := b.request(context.Background(), "/sapi/v1/account/apiRestrictions", nil, true, &target)
	require.EqualError(t, err, "binance pay HTTP status 302")
	p, err := NewOKXPay("1", okxFixtureConfig())
	require.NoError(t, err)
	p.apiBase = redirect.URL
	err = p.request(context.Background(), "/api/v5/public/time", nil, false, &target)
	require.EqualError(t, err, "OKX HTTP status 302")
	require.Zero(t, calls.Load())
}

func TestUIDReceiptCacheWaitRespectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := binanceTestProvider(t)
	_, err := b.recentReceipts(ctx)
	require.ErrorIs(t, err, context.Canceled)
	p, err := NewOKXPay("1", okxFixtureConfig())
	require.NoError(t, err)
	_, err = p.recentReceipts(ctx)
	require.ErrorIs(t, err, context.Canceled)
	gate := make(uidReceiptGate, 1)
	require.NoError(t, gate.acquire(context.Background()))
	timeout, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	require.ErrorIs(t, gate.acquire(timeout), context.DeadlineExceeded)
	gate.release()
}

func TestUIDCancellationDoesNotPoisonReceiptCache(t *testing.T) {
	for _, name := range []string{"binance", "okx"} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			transport := uidCancelRoundTrip(func(r *http.Request) (*http.Response, error) {
				if calls.Add(1) == 1 {
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				return nil, errors.New("fixture unavailable")
			})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			defer cancel()
			var recent func(context.Context) error
			if name == "binance" {
				b := binanceTestProvider(t)
				b.apiBase = "http://cancellation-fixture.invalid"
				b.httpClient.Transport = transport
				recent = func(c context.Context) error { _, e := b.recentReceipts(c); return e }
			} else {
				p, e := NewOKXPay("1", okxFixtureConfig())
				require.NoError(t, e)
				p.apiBase = "http://cancellation-fixture.invalid"
				p.httpClient.Transport = transport
				recent = func(c context.Context) error { _, e := p.recentReceipts(c); return e }
			}
			require.ErrorIs(t, recent(ctx), context.DeadlineExceeded)
			require.Error(t, recent(context.Background()))
			require.Equal(t, int32(2), calls.Load(), "canceled work must not become a shared cached failure")
		})
	}
}

type uidCancelRoundTrip func(*http.Request) (*http.Response, error)

func (f uidCancelRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
