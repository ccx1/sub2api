//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const paymentRatesHTTPPath = "/api/v1/admin/payment"

type paymentRatesHTTPSettings struct {
	service.SettingRepository
	mu     sync.RWMutex
	values map[string]string
}

func (s *paymentRatesHTTPSettings) GetValue(_ context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, exists := s.values[key]
	if !exists {
		return "", service.ErrSettingNotFound
	}
	return value, nil
}

func (s *paymentRatesHTTPSettings) Set(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = value
	return nil
}

type paymentRatesHTTPResult struct {
	status int
	body   string
	Code   int    `json:"code"`
	Reason string `json:"reason"`
	Data   struct {
		Saved    bool                        `json:"saved"`
		Policies []service.UIDRatePolicyView `json:"policies"`
	} `json:"data"`
}

type paymentRatesHTTPHarness struct {
	t      *testing.T
	router *gin.Engine
}

type paymentRatesHTTPTransport func(*http.Request) (*http.Response, error)

func (transport paymentRatesHTTPTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func newPaymentRatesHTTPHarness(t *testing.T) *paymentRatesHTTPHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	repo := &paymentRatesHTTPSettings{values: make(map[string]string)}
	handler := NewPaymentHandler(nil, service.NewPaymentConfigService(nil, repo, nil))
	router := gin.New()
	routes := router.Group(paymentRatesHTTPPath)
	routes.GET("/uid-rates", handler.GetUIDRates)
	routes.PUT("/uid-rates", handler.SaveUIDRate)
	routes.POST("/uid-rates/sync", handler.SyncUIDRates)
	routes.GET("/chain-rates", handler.GetChainRates)
	routes.PUT("/chain-rates", handler.SaveChainRate)
	routes.POST("/chain-rates/sync", handler.SyncChainRates)
	return &paymentRatesHTTPHarness{t: t, router: router}
}

func (h *paymentRatesHTTPHarness) request(method, path string, payload any) paymentRatesHTTPResult {
	h.t.Helper()
	var body bytes.Buffer
	if payload != nil {
		require.NoError(h.t, json.NewEncoder(&body).Encode(payload))
	}
	request := httptest.NewRequest(method, paymentRatesHTTPPath+path, &body)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	h.router.ServeHTTP(response, request)
	result := paymentRatesHTTPResult{status: response.Code, body: response.Body.String()}
	require.NoError(h.t, json.Unmarshal(response.Body.Bytes(), &result), result.body)
	return result
}

func (h *paymentRatesHTTPHarness) policy(result paymentRatesHTTPResult, currency string) service.UIDRatePolicyView {
	h.t.Helper()
	require.Equal(h.t, http.StatusOK, result.status, result.body)
	require.Zero(h.t, result.Code, result.body)
	require.Len(h.t, result.Data.Policies, 5)
	for _, policy := range result.Data.Policies {
		if policy.Currency == currency {
			return policy
		}
	}
	h.t.Fatalf("currency %s missing in response: %s", currency, result.body)
	return service.UIDRatePolicyView{}
}

func TestPaymentRatesHTTPUIDCryptoRejectPreservesStoredPolicy(t *testing.T) {
	h := newPaymentRatesHTTPHarness(t)
	policy := service.UIDRatePolicy{Currency: "CNY", Source: "manual", FixedRate: "7.2", Adjustment: "-9", TradeType: "SELL"}
	saved := h.request(http.MethodPut, "/uid-rates", policy)
	require.Equal(t, http.StatusOK, saved.status, saved.body)
	require.True(t, saved.Data.Saved)

	for _, crypto := range []string{"USDT", "ETH"} {
		invalid := policy
		invalid.Crypto, invalid.FixedRate = crypto, "999"
		rejected := h.request(http.MethodPut, "/uid-rates", invalid)
		require.Equal(t, http.StatusBadRequest, rejected.status, rejected.body)
		require.Equal(t, "UID_RATE_INVALID", rejected.Reason)
		loaded := h.policy(h.request(http.MethodGet, "/uid-rates", nil), "CNY")
		require.Equal(t, "7.2", loaded.EffectiveRate)
		require.Empty(t, loaded.Crypto)
		require.Equal(t, "0", loaded.Adjustment)
	}

	policy.FixedRate = "7.123456789012"
	saved = h.request(http.MethodPut, "/uid-rates", policy)
	require.Equal(t, http.StatusOK, saved.status, saved.body)
	require.True(t, saved.Data.Saved)
	loaded := h.policy(h.request(http.MethodGet, "/uid-rates", nil), "CNY")
	require.Equal(t, policy.FixedRate, loaded.EffectiveRate)
}

func TestPaymentRatesHTTPChainAndUIDPoliciesRemainIndependent(t *testing.T) {
	h := newPaymentRatesHTTPHarness(t)
	uid := service.UIDRatePolicy{Currency: "USD", Source: "manual", FixedRate: "1.01"}
	result := h.request(http.MethodPut, "/uid-rates", uid)
	require.Equal(t, http.StatusOK, result.status, result.body)
	chain := service.UIDRatePolicy{Crypto: "USDT", Currency: "USD", Source: "manual", FixedRate: "0.99"}
	result = h.request(http.MethodPut, "/chain-rates", chain)
	require.Equal(t, http.StatusOK, result.status, result.body)
	require.True(t, result.Data.Saved)

	chainView := h.policy(h.request(http.MethodGet, "/chain-rates?crypto=USDT", nil), "USD")
	require.Equal(t, "USDT", chainView.Crypto)
	require.Equal(t, "0.99", chainView.EffectiveRate)
	require.Equal(t, "1.01", h.policy(h.request(http.MethodGet, "/uid-rates", nil), "USD").EffectiveRate)
	chain.Crypto, chain.FixedRate = "ETH", "2500.123456789012"
	result = h.request(http.MethodPut, "/chain-rates", chain)
	require.Equal(t, http.StatusOK, result.status, result.body)
	require.Equal(t, chain.FixedRate, h.policy(h.request(http.MethodGet, "/chain-rates?crypto=ETH", nil), "USD").EffectiveRate)
	require.Equal(t, "0.99", h.policy(h.request(http.MethodGet, "/chain-rates?crypto=USDT", nil), "USD").EffectiveRate)
	uid.FixedRate = "1.02"
	result = h.request(http.MethodPut, "/uid-rates", uid)
	require.Equal(t, http.StatusOK, result.status, result.body)
	require.Equal(t, "1.02", h.policy(h.request(http.MethodGet, "/uid-rates", nil), "USD").EffectiveRate)
	require.Equal(t, chain.FixedRate, h.policy(h.request(http.MethodGet, "/chain-rates?crypto=ETH", nil), "USD").EffectiveRate)
	unset := h.policy(h.request(http.MethodGet, "/chain-rates?crypto=USDC", nil), "USD")
	require.Empty(t, unset.EffectiveRate)
	require.Equal(t, "CHAIN_RATE_UNCONFIGURED", unset.Error)
}

func TestPaymentRatesHTTPManualSynchronizationKeepsSavedQuotes(t *testing.T) {
	var outbound atomic.Int64
	original := http.DefaultTransport
	http.DefaultTransport = paymentRatesHTTPTransport(func(*http.Request) (*http.Response, error) {
		outbound.Add(1)
		return nil, errors.New("unexpected outbound exchange rate request")
	})
	t.Cleanup(func() { http.DefaultTransport = original })
	h := newPaymentRatesHTTPHarness(t)
	for _, crypto := range []string{"", "TON"} {
		path := "/uid-rates"
		if crypto != "" {
			path = "/chain-rates"
		}
		policy := service.UIDRatePolicy{Crypto: crypto, Currency: "EUR", Source: "manual", FixedRate: "6.123456789012", Adjustment: "100"}
		saved := h.request(http.MethodPut, path, policy)
		require.Equal(t, http.StatusOK, saved.status, saved.body)
		synced := h.request(http.MethodPost, path+"/sync", map[string]string{"crypto": crypto, "currency": "EUR"})
		loaded := h.policy(synced, "EUR")
		require.Equal(t, policy.FixedRate, loaded.EffectiveRate)
		require.Equal(t, policy.FixedRate, loaded.FixedRate)
		require.Equal(t, "0", loaded.Adjustment)
		require.Equal(t, crypto, loaded.Crypto)
	}
	require.Zero(t, outbound.Load())
}

func TestPaymentRatesHTTPRejectsInvalidInputsAndUnconfiguredChainSync(t *testing.T) {
	h := newPaymentRatesHTTPHarness(t)
	cases := []struct {
		name, method, path, reason string
		body                       any
	}{
		{"uid fiat", http.MethodPut, "/uid-rates", "UID_RATE_INVALID", service.UIDRatePolicy{Currency: "USDT", Source: "manual", FixedRate: "1"}},
		{"uid sync fiat", http.MethodPost, "/uid-rates/sync", "UID_RATE_INVALID", map[string]string{"currency": "BTC"}},
		{"chain fiat", http.MethodPut, "/chain-rates", "UID_RATE_INVALID", service.UIDRatePolicy{Crypto: "ETH", Currency: "USDT", Source: "manual", FixedRate: "1"}},
		{"chain crypto", http.MethodPut, "/chain-rates", "CHAIN_RATE_INVALID", service.UIDRatePolicy{Crypto: "BTC", Currency: "USD", Source: "manual", FixedRate: "1"}},
		{"chain get crypto", http.MethodGet, "/chain-rates?crypto=BTC", "CHAIN_RATE_INVALID", nil},
		{"chain get missing crypto", http.MethodGet, "/chain-rates", "CHAIN_RATE_INVALID", nil},
		{"chain sync crypto", http.MethodPost, "/chain-rates/sync", "CHAIN_RATE_INVALID", map[string]string{"crypto": "BTC", "currency": "USD"}},
		{"chain sync fiat", http.MethodPost, "/chain-rates/sync", "UID_RATE_INVALID", map[string]string{"crypto": "ETH", "currency": "BTC"}},
		{"chain missing policy", http.MethodPost, "/chain-rates/sync", "CHAIN_RATE_UNCONFIGURED", map[string]string{"crypto": "ETH", "currency": "USD"}},
		{"chain unsupported C2C", http.MethodPut, "/chain-rates", "CHAIN_RATE_INVALID", service.UIDRatePolicy{Crypto: "ETH", Currency: "USD", Source: "binance_c2c"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			result := h.request(test.method, test.path, test.body)
			require.Equal(t, http.StatusBadRequest, result.status, result.body)
			require.Equal(t, http.StatusBadRequest, result.Code, result.body)
			require.Equal(t, test.reason, result.Reason, result.body)
		})
	}
}
