//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIRPMCountsEachPhysicalEgress(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(string(rune('0'+limit)), func(t *testing.T) {
			proxy := proxyForTest(1, "synthetic-proxy.invalid", 8080)
			proxy.FallbackMode = FallbackModeDirect
			account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ProxyID: &proxy.ID, Proxy: proxy, Extra: map[string]any{"base_rpm": limit}}
			cache := &openAIRPMTestCache{counts: map[int64]int{}}
			calls := 0
			s := &OpenAIGatewayService{rpmCache: cache, httpUpstream: &runtimeFallbackUpstream{do: func(req *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
				calls++
				if calls == 1 {
					trace := httptrace.ContextClientTrace(req.Context())
					require.NotNil(t, trace)
					trace.GetConn("synthetic-provider.invalid:443")
					return nil, syscall.ECONNREFUSED
				}
				require.Empty(t, proxy)
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			}}}
			req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://synthetic-provider.invalid/responses", strings.NewReader(`{"input":"synthetic"}`))
			require.NoError(t, err)
			resp, err := s.doOpenAIUpstream(req, proxy.URL(), account)
			require.Equal(t, limit, calls)
			require.Equal(t, limit, cache.counts[account.ID])
			if limit == 1 {
				require.ErrorIs(t, err, ErrOpenAIRPMExhausted)
				require.Nil(t, resp)
			} else {
				require.NoError(t, err)
				require.NoError(t, resp.Body.Close())
			}
		})
	}
}
