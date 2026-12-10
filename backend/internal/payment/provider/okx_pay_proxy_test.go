//go:build unit

package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestOKXRequestsUseConfiguredProxyAndSignedReads(t *testing.T) {
	cfg := okxFixtureConfig()
	receipt, order := okxFixtureReceipt()
	var reads atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "http://okx-proxy-fixture.invalid", r.URL.Scheme+"://"+r.URL.Host)
		require.Equal(t, "Basic Zml4dHVyZTpzZWNyZXQ=", r.Header.Get("Proxy-Authorization"))
		if r.URL.Path == "/api/v5/public/time" {
			_, _ = fmt.Fprintf(w, `{"code":"0","data":[{"ts":"%d"}]}`, time.Now().UnixMilli())
			return
		}
		reads.Add(1)
		require.Equal(t, cfg["apiKey"], r.Header.Get("OK-ACCESS-KEY"))
		require.Equal(t, cfg["passphrase"], r.Header.Get("OK-ACCESS-PASSPHRASE"))
		mac := hmac.New(sha256.New, []byte(cfg["secretKey"]))
		_, _ = mac.Write([]byte(r.Header.Get("OK-ACCESS-TIMESTAMP") + "GET" + r.URL.RequestURI()))
		require.Equal(t, base64.StdEncoding.EncodeToString(mac.Sum(nil)), r.Header.Get("OK-ACCESS-SIGN"))
		switch r.URL.Path {
		case "/api/v5/account/config":
			_, _ = fmt.Fprintf(w, `{"code":"0","data":[{"uid":%q,"mainUid":%q,"perm":"read_only"}]}`, cfg["receiverId"], cfg["receiverId"])
		case "/api/v5/asset/deposit-history":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "0", "data": []okxReceipt{receipt}})
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	}))
	defer proxy.Close()
	cfg["proxyUrl"] = strings.Replace(proxy.URL, "://", "://fixture:secret@", 1)
	p, err := NewOKXPay("1", cfg)
	require.NoError(t, err)
	p.apiBase = "http://okx-proxy-fixture.invalid"
	_, err = p.CreatePayment(context.Background(), payment.CreatePaymentRequest{LocalOrderID: 42})
	require.NoError(t, err)
	result, err := p.QueryPaymentOrder(context.Background(), order)
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPaid, result.Status)
	require.Equal(t, int32(3), reads.Load())
}
