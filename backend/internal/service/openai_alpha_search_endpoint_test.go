//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAlphaSearchEndpointUnsupportedMessageBoundaries(t *testing.T) {
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	for _, tc := range []struct {
		message string
		want    bool
	}{
		{"channel does not support /v1/alpha/search (request id: x)", true},
		{"alpha/search is NOT SUPPORTED by this channel", true},
		{"Unsupported endpoint: /v1/alpha/search", true},
		{"Route '/v1/alpha/search' is unsupported.", true},
		{"The requested endpoint /v1/alpha/search is not implemented", true},
		{"timeout calling /v1/alpha/search", false},
		{"channel does not support /v1/responses", false},
		{"unsupported parameter for /v1/alpha/search", false},
		{"timeout for search query: channel does not support /v1/alpha/search", false},
		{"channel does not support /v1/alpha/search/results", false},
	} {
		t.Run(tc.message, func(t *testing.T) {
			require.Equal(t, tc.want, isOpenAIAlphaSearchEndpointUnsupported(account, 502, tc.message))
		})
	}
	for _, status := range []int{400, 401, 403, 429, 600} {
		require.False(t, isOpenAIAlphaSearchEndpointUnsupported(account, status, "channel does not support /v1/alpha/search"))
	}
}

type alphaSearchEndpointFixture struct {
	svc     *OpenAIGatewayService
	repo    *alphaSearchAccountStateRepo
	account *Account
	calls   atomic.Int32
	body    []byte
}

func newAlphaSearchEndpointFixture(t *testing.T, status int, response string) *alphaSearchEndpointFixture {
	t.Helper()
	f := &alphaSearchEndpointFixture{repo: &alphaSearchAccountStateRepo{}, body: []byte(`{"model":"gpt-5.6-sol","commands":{"search_query":[{"q":"fixture"}]}}`)}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		require.Equal(t, "/v1/alpha/search", r.URL.Path)
		require.Equal(t, "Bearer fixture-search-key", r.Header.Get("Authorization"))
		requestBody, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.JSONEq(t, string(f.body), string(requestBody))
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(server.Close)
	cfg := &config.Config{}
	f.svc = &OpenAIGatewayService{cfg: cfg, httpUpstream: videoLoopbackUpstream{client: server.Client()}, accountRepo: f.repo,
		rateLimitService: NewRateLimitService(f.repo, nil, cfg, nil, nil)}
	f.account = &Account{ID: 7461, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "fixture-search-key", "base_url": server.URL,
			"pool_mode": true, "pool_mode_retry_status_codes": []any{400, 404, 405, 500, 502, 503}}}
	return f
}

func (f *alphaSearchEndpointFixture) forward() (*OpenAIForwardResult, error, *gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/alpha/search", strings.NewReader(string(f.body)))
	result, err := f.svc.ForwardAlphaSearch(context.Background(), c, f.account, f.body)
	return result, err, c, rec
}

func TestAlphaSearchEndpointRejectionActualHTTPHasNoModelSideEffects(t *testing.T) {
	for _, status := range []int{400, 404, 405, 500, 502, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			const response = `{"error":{"message":"channel does not support /v1/alpha/search"}}`
			f := newAlphaSearchEndpointFixture(t, status, response)
			for range 3 {
				result, err, c, rec := f.forward()
				var failover *UpstreamFailoverError
				require.ErrorAs(t, err, &failover)
				require.Nil(t, result)
				require.Equal(t, OpenAIAlphaSearchRejectedReason, failover.Reason)
				require.False(t, failover.RetryableOnSameAccount)
				require.False(t, c.Writer.Written())
				require.Zero(t, f.repo.setErrorCalls)
				require.Zero(t, f.svc.getOpenAIAccountModelTransientState().size())
				require.False(t, f.svc.isOpenAIAccountRequestRuntimeBlocked(f.account, "gpt-5.6-sol", false))
				f.svc.WriteAlphaSearchResponse(c, failover.StatusCode, failover.ResponseHeaders, failover.ResponseBody)
				require.Equal(t, status, rec.Code)
				require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
				require.JSONEq(t, response, rec.Body.String())
			}
			require.Equal(t, int32(3), f.calls.Load())
		})
	}
}

func TestAlphaSearchEndpointRequestAndAccessErrorsKeepClassification(t *testing.T) {
	for _, code := range []string{"cyber_policy", "context_length_exceeded", "session_blocked_by_cyber_policy"} {
		t.Run(code, func(t *testing.T) {
			response := `{"error":{"code":"` + code + `","message":"channel does not support /v1/alpha/search"}}`
			f := newAlphaSearchEndpointFixture(t, 500, response)
			result, err, _, rec := f.forward()
			require.NoError(t, err)
			require.Nil(t, result)
			require.Equal(t, 500, rec.Code)
			require.JSONEq(t, response, rec.Body.String())
			require.Zero(t, f.repo.setErrorCalls)
		})
	}
	for _, status := range []int{400, 404, 405, 500} {
		f := newAlphaSearchEndpointFixture(t, status, `{"error":{"code":"organization_disabled","message":"channel does not support /v1/alpha/search"}}`)
		_, err, _, _ := f.forward()
		var failover *UpstreamFailoverError
		require.ErrorAs(t, err, &failover)
		require.Equal(t, OpenAIUpstreamAccessStateReason, failover.Reason)
		if status == 400 || status == 500 {
			require.Equal(t, 1, f.repo.setErrorCalls)
		} else {
			require.Zero(t, f.repo.setErrorCalls)
		}
	}
}

func TestAlphaSearchEndpointOrdinaryUpstreamFailureKeepsModelCooldown(t *testing.T) {
	f := newAlphaSearchEndpointFixture(t, 500, `{"error":{"message":"upstream temporarily unavailable"}}`)
	f.account.Credentials["pool_mode"] = false
	for range 3 {
		result, err, _, _ := f.forward()
		var failover *UpstreamFailoverError
		require.ErrorAs(t, err, &failover)
		require.Nil(t, result)
		require.NotEqual(t, OpenAIAlphaSearchRejectedReason, failover.Reason)
	}
	require.True(t, f.svc.isOpenAIAccountRequestRuntimeBlocked(f.account, "gpt-5.6-sol", false))
}
