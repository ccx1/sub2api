//go:build unit

package service

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestUIDRateRejectsCryptoWithoutCorruptingSavedPolicy(t *testing.T) {
	svc, repo := uidRateFixture(t)
	policy := UIDRatePolicy{Currency: "CNY", Source: "manual", FixedRate: "6.6"}
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
	for _, crypto := range []string{"USDC", "USDT", " ", "ETH"} {
		policy.Crypto = crypto
		require.Error(t, svc.SaveUIDRatePolicy(t.Context(), policy))
		rate, _, err := NewPaymentConfigService(nil, repo, nil).QuoteUIDRate(t.Context(), "CNY")
		require.NoError(t, err)
		require.Equal(t, "6.6", rate.String())
	}
	policy.Crypto, policy.FixedRate = "", "6.7"
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), policy))
}

func TestChainRatePoliciesIsolationAndAllCoinGeckoPairs(t *testing.T) {
	svc, _ := uidRateFixture(t)
	_, _, err := svc.QuoteChainRate(t.Context(), "USDT", "USD")
	require.Error(t, err)
	views, err := svc.ChainRatePolicies(t.Context(), "USDT")
	require.NoError(t, err)
	require.Equal(t, "CHAIN_RATE_UNCONFIGURED", views[0].Error)
	_, err = svc.SyncChainRate(t.Context(), "USDT", "USD")
	require.Error(t, err)
	require.NoError(t, svc.SaveUIDRatePolicy(t.Context(), UIDRatePolicy{Currency: "USD", Source: "manual", FixedRate: "1.01"}))
	for i, crypto := range chainRateCryptos {
		policy := UIDRatePolicy{Crypto: crypto, Currency: "USD", Source: "coingecko", Adjustment: "-0.05"}
		require.NoError(t, svc.SaveChainRatePolicy(t.Context(), policy))
		id, err := coinGeckoRateID(crypto)
		require.NoError(t, err)
		base := 10 + i
		setUIDRateTransport(t, uidRateRoundTrip(func(request *http.Request) (*http.Response, error) {
			require.Equal(t, "api.coingecko.com", request.URL.Host)
			require.Equal(t, id, request.URL.Query().Get("ids"))
			body, err := json.Marshal(map[string]any{id: map[string]int{"usd": base}})
			require.NoError(t, err)
			return uidRateResponse(string(body), 200), nil
		}))
		_, err = svc.SyncChainRate(t.Context(), crypto, "USD")
		require.NoError(t, err)
		rate, _, err := svc.QuoteChainRate(t.Context(), crypto, "USD")
		require.NoError(t, err)
		require.InDelta(t, float64(base)-0.05, rate.InexactFloat64(), 0.000001)
	}
	rate, _, err := svc.QuoteUIDRate(t.Context(), "USD")
	require.NoError(t, err)
	require.Equal(t, "1.01", rate.String())
	require.Error(t, svc.SaveChainRatePolicy(t.Context(), UIDRatePolicy{Crypto: "ETH", Currency: "USD", Source: "binance_c2c"}))
	_, err = svc.ChainRatePolicies(t.Context(), "BAD")
	require.Error(t, err)
}

func TestChainRateInvalidAdjustmentStalenessAndFrozenOrder(t *testing.T) {
	svc, repo := uidRateFixture(t)
	policy := UIDRatePolicy{Crypto: "USDT", Currency: "CNY", Source: "manual", FixedRate: "7.05"}
	require.NoError(t, svc.SaveChainRatePolicy(t.Context(), policy))
	paymentSvc := &PaymentService{configService: svc}
	req := CreateOrderRequest{PaymentType: "usdt.trc20"}
	sel := &payment.InstanceSelection{ProviderKey: payment.TypeBEpusdt, Config: map[string]string{"rateMode": "local"}}
	require.NoError(t, paymentSvc.quoteChainOrder(t.Context(), &req, sel, "CNY"))
	snapshot := map[string]any{}
	addChainOrderSnapshot(snapshot, req)
	policy.FixedRate = "8"
	require.NoError(t, svc.SaveChainRatePolicy(t.Context(), policy))
	require.Equal(t, "7.05", snapshot["chain_rate"])
	require.Equal(t, "USDT", snapshot["chain_crypto"])
	for _, method := range payment.BEpusdtTradeTypes() {
		require.NotEmpty(t, chainCryptoForMethod(method))
	}
	req.chainQuote = nil
	sel.Config["rateMode"] = "gateway"
	require.NoError(t, paymentSvc.quoteChainOrder(t.Context(), &req, sel, "CNY"))
	require.Nil(t, req.chainQuote)
	policy.Source, policy.Adjustment = "coingecko", "0"
	require.NoError(t, svc.SaveChainRatePolicy(t.Context(), policy))
	require.NoError(t, svc.changeRate(t.Context(), "USDT", "CNY", func(r uidRateRecord) (uidRateRecord, error) { r.BaseRate = "7"; r.QuotedAt = time.Now(); return r, nil }))
	policy.Adjustment = "-7"
	require.Error(t, svc.SaveChainRatePolicy(t.Context(), policy))
	r, _, err := svc.readRate(t.Context(), "USDT", "CNY")
	require.NoError(t, err)
	r.QuotedAt = time.Now().Add(-uidRateMaxAge - time.Minute)
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	require.NoError(t, repo.Set(t.Context(), chainRateSettingKey("USDT", "CNY"), string(raw)))
	_, _, err = svc.QuoteChainRate(t.Context(), "USDT", "CNY")
	require.Error(t, err)
}
