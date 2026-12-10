//go:build unit

package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestBinanceRequestsUseConfiguredHTTPProxy(t *testing.T) {
	var signedRequests atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Empty(t, r.Header.Get("Proxy-Authorization"))
		if r.URL.Path == "/api/v3/time" {
			fmt.Fprintf(w, `{"serverTime":%d}`, time.Now().UnixMilli())
			return
		}
		signedRequests.Add(1)
		require.Equal(t, "test-key", r.Header.Get("X-MBX-APIKEY"))
		query := r.URL.Query()
		signature := query.Get("signature")
		query.Del("signature")
		mac := hmac.New(sha256.New, []byte("test-secret"))
		_, _ = mac.Write([]byte(query.Encode()))
		require.Equal(t, hex.EncodeToString(mac.Sum(nil)), signature)
		switch r.URL.Path {
		case "/sapi/v1/account/apiRestrictions":
			fmt.Fprint(w, `{"enableReading":true}`)
		case "/api/v3/account":
			fmt.Fprint(w, `{"uid":123}`)
		case "/sapi/v1/pay/transactions":
			fmt.Fprint(w, `{"code":"000000","success":true,"data":[]}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	var connections atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		require.Equal(t, http.MethodConnect, r.Method)
		require.Equal(t, strings.TrimPrefix(upstream.URL, "https://"), r.Host)
		require.Equal(t, "Basic dXNlcjpwYXNzd29yZA==", r.Header.Get("Proxy-Authorization"))
		destination, err := net.Dial("tcp", r.Host)
		require.NoError(t, err)
		defer destination.Close()
		client, _, err := w.(http.Hijacker).Hijack()
		require.NoError(t, err)
		defer client.Close()
		_, err = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
		require.NoError(t, err)
		go func() { _, _ = io.Copy(destination, client) }()
		_, _ = io.Copy(client, destination)
	}))
	defer proxy.Close()

	b, err := NewBinancePay("1", map[string]string{
		"apiKey": "test-key", "secretKey": "test-secret", "receiverId": "123", "proxyUrl": strings.Replace(proxy.URL, "://", "://user:password@", 1),
	})
	require.NoError(t, err)
	b.apiBase = upstream.URL
	transport := b.httpClient.Transport.(*http.Transport)
	transport.TLSClientConfig = upstream.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	t.Cleanup(transport.CloseIdleConnections)
	_, err = b.CreatePayment(context.Background(), payment.CreatePaymentRequest{LocalOrderID: 42})
	require.NoError(t, err)
	_, err = b.recentReceipts(context.Background())
	require.NoError(t, err)
	require.Positive(t, connections.Load())
	require.Equal(t, int32(3), signedRequests.Load())
}

func TestBinanceProxyFailureDoesNotFallBackToDirect(t *testing.T) {
	var directCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directCalls.Add(1)
		fmt.Fprint(w, `{"serverTime":123}`)
	}))
	defer upstream.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer proxy.Close()
	b, err := NewBinancePay("1", map[string]string{
		"apiKey": "test-key", "secretKey": "test-secret", "receiverId": "123", "proxyUrl": proxy.URL,
	})
	require.NoError(t, err)
	b.apiBase = upstream.URL
	var clock any
	err = b.request(context.Background(), "/api/v3/time", nil, false, &clock)
	require.ErrorContains(t, err, "407")
	require.Zero(t, directCalls.Load())
}

func TestBinanceReceiptCacheChangesWithProxy(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer upstream.Close()
	b := binanceTestProvider(t)
	b.apiBase = upstream.URL
	_, err := b.recentReceipts(context.Background())
	require.Error(t, err)
	_, err = b.recentReceipts(context.Background())
	require.Error(t, err)
	require.Equal(t, int32(1), calls.Load())
	b.proxyURL = "http://different-proxy.example:8080"
	_, err = b.recentReceipts(context.Background())
	require.Error(t, err)
	require.Equal(t, int32(2), calls.Load(), "a changed route must not reuse the previous error")
}

func TestBinanceProxyValidationDoesNotExposeCredentials(t *testing.T) {
	for _, proxyURL := range []string{"http://user:password@%zz", "file:///tmp/proxy"} {
		_, err := NewBinancePay("1", map[string]string{
			"apiKey": "test-key", "secretKey": "test-secret", "receiverId": "123", "proxyUrl": proxyURL,
		})
		require.ErrorContains(t, err, "proxy URL")
		require.NotContains(t, err.Error(), "user")
		require.NotContains(t, err.Error(), "password")
	}
}
