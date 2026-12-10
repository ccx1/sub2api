//go:build unit && integration

package service

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func uidPostgresChainSignature(fields map[string]any) string {
	keys := make([]string, 0, len(fields))
	for key, value := range fields {
		if key != "signature" && value != nil && value != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", key, fields[key]))
	}
	sum := md5.Sum([]byte(strings.Join(parts, "&") + "synthetic-token"))
	return hex.EncodeToString(sum[:])
}

func uidPostgresChainInstance(t *testing.T, s *PaymentService, base, mode string) *dbent.PaymentProviderInstance {
	t.Helper()
	cfg := map[string]string{"apiBase": base, "apiToken": "synthetic-token", "currency": "CNY",
		"notifyUrl": "https://merchant.invalid/api/v1/payment/webhook/bepusdt", "returnUrl": "https://merchant.invalid/payment/result"}
	if mode != "" {
		cfg["rateMode"] = mode
	}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	inst, err := s.entClient.PaymentProviderInstance.Create().SetProviderKey(payment.TypeBEpusdt).SetName("synthetic-chain").
		SetConfig(string(raw)).SetEnabled(true).SetSupportedTypes("usdt.trc20").Save(t.Context())
	require.NoError(t, err)
	return inst
}

func uidPostgresChainRequest(user *User) CreateOrderRequest {
	return CreateOrderRequest{UserID: user.ID, Amount: 66, PaymentType: "usdt.trc20", OrderType: payment.OrderTypeBalance,
		ReturnURL: "https://merchant.invalid/payment/result", SrcHost: "merchant.invalid", ClientIP: "127.0.0.1"}
}

func TestUIDPostgresChainLocalRateFrozenAndGatewayRejection(t *testing.T) {
	s, _ := uidPostgresFixture(t)
	user := uidPostgresUser(t, s)
	s.userRepo = &mockUserRepo{getByIDUser: user}
	var mu sync.Mutex
	requests := make([]map[string]any, 0, 3)
	badRate := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/v1/order/create-transaction", r.URL.Path)
		var fields map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
		require.Equal(t, uidPostgresChainSignature(fields), fields["signature"], "frozen rate must be inside signed payload")
		mu.Lock()
		requests = append(requests, fields)
		rate := fields["rate"]
		if badRate {
			rate = "99.99"
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "data": map[string]any{
			"order_id": fields["order_id"], "trade_id": "synthetic-chain-trade", "fiat": "CNY", "trade_type": fields["trade_type"],
			"amount": fields["amount"], "exchange_rate": rate, "payment_url": "https://gateway.invalid/pay/synthetic"}})
	}))
	defer server.Close()
	uidPostgresChainInstance(t, s, server.URL, "local")
	policy := UIDRatePolicy{Crypto: "USDT", Currency: "CNY", Source: "manual", FixedRate: "6.6"}
	require.NoError(t, s.configService.SaveChainRatePolicy(t.Context(), policy))
	first, err := s.CreateOrder(t.Context(), uidPostgresChainRequest(user))
	require.NoError(t, err)
	stored := s.entClient.PaymentOrder.GetX(t.Context(), first.OrderID)
	require.NotEmpty(t, psStringValue(stored.PayURL))
	require.Equal(t, "6.6", stored.ProviderSnapshot["chain_rate"])
	require.Equal(t, "USDT", stored.ProviderSnapshot["chain_crypto"])
	require.Equal(t, "CNY", stored.ProviderSnapshot["chain_fiat"])
	require.Equal(t, "local", stored.ProviderSnapshot["chain_rate_mode"])
	policy.FixedRate = "7.7"
	require.NoError(t, s.configService.SaveChainRatePolicy(t.Context(), policy))
	second, err := s.CreateOrder(t.Context(), uidPostgresChainRequest(user))
	require.NoError(t, err)
	require.NotEqual(t, first.OrderID, second.OrderID)
	secondStored := s.entClient.PaymentOrder.GetX(t.Context(), second.OrderID)
	require.Equal(t, "7.7", secondStored.ProviderSnapshot["chain_rate"])
	require.Equal(t, stored.ProviderSnapshot, s.entClient.PaymentOrder.GetX(t.Context(), first.OrderID).ProviderSnapshot)
	mu.Lock()
	require.Len(t, requests, 2)
	require.Equal(t, "6.6", requests[0]["rate"])
	require.Equal(t, "7.7", requests[1]["rate"])
	badRate = true
	mu.Unlock()
	_, err = s.CreateOrder(t.Context(), uidPostgresChainRequest(user))
	require.Error(t, err)
	failed, err := s.entClient.PaymentOrder.Query().Where(paymentorder.StatusEQ(OrderStatusFailed)).Only(t.Context())
	require.NoError(t, err)
	require.Empty(t, psStringValue(failed.PayURL))
	require.Nil(t, failed.PaidAt)
	require.Equal(t, "7.7", failed.ProviderSnapshot["chain_rate"])
}

func TestUIDPostgresChainMissingQuoteAndGatewayDefault(t *testing.T) {
	for _, mode := range []string{"local", ""} {
		t.Run("mode_"+mode, func(t *testing.T) {
			s, _ := uidPostgresFixture(t)
			user := uidPostgresUser(t, s)
			s.userRepo = &mockUserRepo{getByIDUser: user}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var fields map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
				require.NotContains(t, fields, "rate", "default gateway mode must preserve the old payload")
				require.Equal(t, uidPostgresChainSignature(fields), fields["signature"])
				_ = json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "data": map[string]any{
					"order_id": fields["order_id"], "trade_id": "synthetic-default", "fiat": "CNY", "amount": fields["amount"],
					"trade_type": fields["trade_type"], "payment_url": "https://gateway.invalid/pay/default"}})
			}))
			defer server.Close()
			uidPostgresChainInstance(t, s, server.URL, mode)
			result, err := s.CreateOrder(t.Context(), uidPostgresChainRequest(user))
			if mode == "local" {
				require.Error(t, err)
				require.Nil(t, result)
				require.Zero(t, calls)
				require.Zero(t, s.entClient.PaymentOrder.Query().CountX(t.Context()))
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			order := s.entClient.PaymentOrder.GetX(t.Context(), result.OrderID)
			require.NotContains(t, order.ProviderSnapshot, "chain_rate")
			require.NotEmpty(t, psStringValue(order.PayURL))
		})
	}
}

func TestUIDPostgresLateCreateFailurePreservesPaidOrder(t *testing.T) {
	for _, status := range []string{OrderStatusPaid, OrderStatusCompleted} {
		t.Run(status, func(t *testing.T) {
			s, _ := uidPostgresFixture(t)
			user := uidPostgresUser(t, s)
			s.userRepo = &mockUserRepo{getByIDUser: user}
			var paidID int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var fields map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
				order, err := s.entClient.PaymentOrder.Query().Where(paymentorder.OutTradeNo(fmt.Sprint(fields["order_id"]))).Only(t.Context())
				require.NoError(t, err)
				paidID = order.ID
				require.NoError(t, s.entClient.PaymentOrder.UpdateOneID(order.ID).SetStatus(status).SetPaidAt(time.Now()).Exec(t.Context()))
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()
			uidPostgresChainInstance(t, s, server.URL, "")
			_, err := s.CreateOrder(t.Context(), uidPostgresChainRequest(user))
			require.Error(t, err)
			require.Positive(t, paidID)
			paid := s.entClient.PaymentOrder.GetX(t.Context(), paidID)
			require.Equal(t, status, paid.Status)
			require.NotNil(t, paid.PaidAt)
		})
	}
}
