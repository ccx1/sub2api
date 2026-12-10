//go:build unit

package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestBEpusdtFrozenRateSignedRequestAndGatewayAdoption(t *testing.T) {
	for _, returned := range []map[string]any{{"rate": "7.0500"}, {"exchange_rate": "7.05"}, {"rate": "7.05", "exchange_rate": "7.05"}, {}, {"rate": "7"}, {"rate": "7.05", "exchange_rate": "8"}} {
		t.Run(stringJSON(returned), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var fields map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&fields))
				require.Equal(t, "7.05", fields["rate"])
				require.Equal(t, bepusdtSign(fields, "test-token"), fields["signature"])
				response := map[string]any{"trade_id": "upstream", "order_id": "local", "fiat": "CNY", "amount": "70.5", "payment_url": "https://gateway.example/pay/upstream"}
				for k, v := range returned {
					response[k] = v
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status_code": 200, "data": response})
			}))
			defer server.Close()
			cfg := testBEpusdtConfig(server.URL)
			cfg["rateMode"] = "local"
			b, err := NewBEpusdt("7", cfg)
			require.NoError(t, err)
			_, err = b.CreatePayment(t.Context(), payment.CreatePaymentRequest{OrderID: "local", Amount: "70.50", PaymentType: "usdt.trc20", ExchangeRate: "7.05"})
			if len(returned) > 0 && returned["rate"] != "7" && returned["exchange_rate"] != "8" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func stringJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestBEpusdtLocalRateFailsBeforeHTTPWhenMissingOrInvalid(t *testing.T) {
	cfg := testBEpusdtConfig("https://never-call.invalid")
	cfg["rateMode"] = "local"
	b, err := NewBEpusdt("7", cfg)
	require.NoError(t, err)
	for _, rate := range []string{"", "0", "-1", "NaN", "1e1000", "1.1234567890123"} {
		_, err = b.CreatePayment(t.Context(), payment.CreatePaymentRequest{OrderID: "local", Amount: "7", PaymentType: "usdt.trc20", ExchangeRate: rate})
		require.Error(t, err)
	}
	cfg["rateMode"] = "invalid"
	_, err = NewBEpusdt("7", cfg)
	require.Error(t, err)
}
