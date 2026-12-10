//go:build unit

package service

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPaymentRateScheduleOnlyRefreshesConfiguredAutomaticPairsFairly(t *testing.T) {
	svc, _ := uidRateFixture(t)
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), UIDRatePolicy{Currency: "CNY", Source: "manual", FixedRate: "7"}))
	for _, crypto := range []string{"USDT", "USDC", "ETH"} {
		require.NoError(t, svc.SaveChainRatePolicy(t.Context(), UIDRatePolicy{Crypto: crypto, Currency: "USD", Source: "coingecko"}))
	}
	var requests []string
	setUIDRateTransport(t, uidRateRoundTrip(func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("ids")
		requests = append(requests, id)
		return uidRateResponse(`{"`+id+`":{"usd":2}}`, 200), nil
	}))
	require.NoError(t, svc.syncDuePaymentRates(t.Context()))
	require.Len(t, requests, 2)
	require.NoError(t, svc.syncDuePaymentRates(t.Context()))
	require.Equal(t, []string{"tether", "usd-coin", "ethereum"}, requests)
	require.NoError(t, svc.syncDuePaymentRates(t.Context()))
	require.Len(t, requests, 3)
	rate, _, err := svc.QuoteUIDRate(t.Context(), "CNY")
	require.NoError(t, err)
	require.Equal(t, "7", rate.String())
}

func TestPaymentRateScheduleFailureKeepsQuoteAndDoesNotHotLoop(t *testing.T) {
	svc, _ := uidRateFixture(t)
	require.NoError(t, svc.SaveChainRatePolicy(t.Context(), UIDRatePolicy{Crypto: "TRX", Currency: "USD", Source: "coingecko"}))
	require.NoError(t, svc.changeRate(t.Context(), "TRX", "USD", func(r uidRateRecord) (uidRateRecord, error) {
		r.BaseRate, r.QuotedAt = "0.12", time.Now()
		return r, nil
	}))
	calls := 0
	setUIDRateTransport(t, uidRateRoundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		return uidRateResponse(`{}`, http.StatusTooManyRequests), nil
	}))
	require.Error(t, svc.syncDuePaymentRates(t.Context()))
	require.NoError(t, svc.syncDuePaymentRates(t.Context()))
	require.Equal(t, 1, calls)
	rate, _, err := svc.QuoteChainRate(t.Context(), "TRX", "USD")
	require.NoError(t, err)
	require.Equal(t, "0.12", rate.String())
}
