//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type uidRateMemorySettings struct {
	SettingRepository
	mu     sync.Mutex
	values map[string]string
	err    error
}

func (r *uidRateMemorySettings) GetValue(ctx context.Context, key string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.values[key], r.err
}

func (r *uidRateMemorySettings) Set(ctx context.Context, key, value string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	r.values[key] = value
	return nil
}

type uidRateRoundTrip func(*http.Request) (*http.Response, error)

func (f uidRateRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func uidRateFixture(t *testing.T) (*PaymentConfigService, *uidRateMemorySettings) {
	t.Helper()
	repo := &uidRateMemorySettings{values: make(map[string]string)}
	return NewPaymentConfigService(nil, repo, nil), repo
}

func uidRateResponse(body string, status int) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func setUIDRateTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func TestUIDRateManualPersistedPolicyAndNoImplicitUSD(t *testing.T) {
	svc, repo := uidRateFixture(t)
	_, _, err := svc.QuoteUIDRate(t.Context(), "USD")
	require.Error(t, err)
	policy := UIDRatePolicy{Currency: "cny", Source: "manual", FixedRate: "6.6200", Adjustment: "-0.5"}
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	rate, quotedAt, err := NewPaymentConfigService(nil, repo, nil).QuoteUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	require.Equal(t, "6.62", rate.String())
	require.False(t, quotedAt.IsZero())
	setUIDRateTransport(t, uidRateRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("manual synchronization must not fetch a provider")
		return nil, nil
	}))
	views, err := svc.SyncUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	require.Len(t, views, 5)
	require.Equal(t, "0", views[0].Adjustment)
	require.Equal(t, "6.62", views[0].EffectiveRate)
}

func TestUIDRateSourceAdjustmentFailureStalenessAndDirection(t *testing.T) {
	svc, repo := uidRateFixture(t)
	policy := UIDRatePolicy{Currency: "CNY", Source: "binance_c2c", Adjustment: "-0.05", TradeType: "SELL"}
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	_, _, err := svc.QuoteUIDRate(t.Context(), "CNY")
	require.Error(t, err)
	body := `{"code":"000000","success":true,"data":{"asset":"USDT","fiat":"CNY","price":"6.650000000001"}}`
	status := http.StatusOK
	setUIDRateTransport(t, uidRateRoundTrip(func(request *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, request.Method)
		require.Equal(t, "https", request.URL.Scheme)
		require.Equal(t, "www.binance.com", request.URL.Host)
		require.Equal(t, "/bapi/c2c/v1/public/c2c/agent/quote-price", request.URL.Path)
		require.Equal(t, "USDT", request.URL.Query().Get("asset"))
		require.Equal(t, policy.TradeType, request.URL.Query().Get("tradeType"))
		require.Empty(t, request.Header.Get("Authorization"))
		return uidRateResponse(body, status), nil
	}))
	_, err = svc.SyncUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	rate, _, err := svc.QuoteUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	require.Equal(t, "6.600000000001", rate.String())
	for _, invalid := range []string{`{}`, `{"code":"bad"}`, `{"code":"000000","success":false,"data":{"asset":"USDT","fiat":"CNY","price":"7"}}`, `{"code":"000000","data":{"asset":"USDT","fiat":"USD","price":"7"}}`} {
		body = invalid
		_, err = svc.SyncUIDRate(t.Context(), "CNY")
		require.Error(t, err)
		rate, _, err = svc.QuoteUIDRate(t.Context(), "CNY")
		require.NoError(t, err)
		require.Equal(t, "6.600000000001", rate.String())
	}
	status = http.StatusTooManyRequests
	_, err = svc.SyncUIDRate(t.Context(), "CNY")
	require.ErrorContains(t, err, "429")
	policy.Adjustment = "-6.650000000001"
	require.Error(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	policy.Adjustment, policy.TradeType = "0", "BUY"
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	_, _, err = svc.QuoteUIDRate(t.Context(), "CNY")
	require.Error(t, err, "must not reuse SELL quotation")
	status, body = http.StatusOK, `{"code":"000000","data":{"asset":"USDT","fiat":"CNY","price":6.7}}`
	_, err = svc.SyncUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	record, err := svc.readUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	record.QuotedAt = time.Now().Add(-uidRateMaxAge - time.Second)
	raw, err := json.Marshal(record)
	require.NoError(t, err)
	require.NoError(t, repo.Set(t.Context(), uidRateSettingKey("CNY"), string(raw)))
	_, _, err = svc.QuoteUIDRate(t.Context(), "CNY")
	require.Error(t, err)
	policy.Source = "coingecko"
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	views, err := svc.UIDRatePolicies(t.Context())
	require.NoError(t, err)
	require.Empty(t, views[0].BaseRate)
	require.Empty(t, views[0].QuotedAt)
}

func TestUIDRateCoinGeckoValidationAndBoundedHTTP(t *testing.T) {
	policy := UIDRatePolicy{Currency: "EUR", Source: "coingecko"}
	setUIDRateTransport(t, uidRateRoundTrip(func(request *http.Request) (*http.Response, error) {
		require.Equal(t, "api.coingecko.com", request.URL.Host)
		require.Equal(t, "tether", request.URL.Query().Get("ids"))
		require.Equal(t, "eur", request.URL.Query().Get("vs_currencies"))
		return uidRateResponse(`{"tether":{"eur":0.987654321012}}`, 200), nil
	}))
	rate, err := fetchUIDRate(t.Context(), policy)
	require.NoError(t, err)
	require.Equal(t, "0.987654321012", rate.String())
	for _, value := range []string{"0", "-1", "NaN", "1e999999", "1000000001", "1.1234567890123"} {
		_, err := decodeUIDRateResponse([]byte(`{"tether":{"eur":"`+value+`"}}`), policy)
		require.Error(t, err)
	}
	for _, code := range []int{302, 500} {
		http.DefaultTransport = uidRateRoundTrip(func(*http.Request) (*http.Response, error) {
			return uidRateResponse(`{}`, code), nil
		})
		_, err = fetchUIDRate(t.Context(), policy)
		require.Error(t, err)
	}
	http.DefaultTransport = uidRateRoundTrip(func(*http.Request) (*http.Response, error) {
		return uidRateResponse(strings.Repeat("x", 64*1024+1), 200), nil
	})
	_, err = fetchUIDRate(t.Context(), policy)
	require.ErrorContains(t, err, "size")
	http.DefaultTransport = uidRateRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("private-provider-error-secret")
	})
	_, err = fetchUIDRate(t.Context(), policy)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private-provider-error-secret")
}

func TestUIDRateSyncDoesNotOverwriteNewPolicyAndCancellation(t *testing.T) {
	svc, _ := uidRateFixture(t)
	policy := UIDRatePolicy{Currency: "USD", Source: "coingecko"}
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	started, resume := make(chan struct{}), make(chan struct{})
	setUIDRateTransport(t, uidRateRoundTrip(func(*http.Request) (*http.Response, error) {
		close(started)
		<-resume
		return uidRateResponse(`{"tether":{"usd":1}}`, 200), nil
	}))
	done := make(chan error, 1)
	go func() { _, err := svc.SyncUIDRate(t.Context(), "USD"); done <- err }()
	<-started
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), UIDRatePolicy{Currency: "USD", Source: "manual", FixedRate: "1.01"}))
	close(resume)
	require.ErrorContains(t, <-done, "changed")
	rate, _, err := svc.QuoteUIDRate(t.Context(), "USD")
	require.NoError(t, err)
	require.Equal(t, "1.01", rate.String())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = svc.SyncUIDRate(ctx, "USD")
	require.ErrorIs(t, err, context.Canceled)
	for _, currency := range []string{"BAD", "", "USDT"} {
		require.Error(t, svc.SaveUIDRatePolicy(t.Context(), UIDRatePolicy{Currency: currency, Source: "manual", FixedRate: "1"}))
	}
}
