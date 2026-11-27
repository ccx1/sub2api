//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/upstreamroute"
	"github.com/stretchr/testify/require"
)

type cachedProxyHTTP struct {
	geminiCompatHTTPUpstreamStub
	proxyURL string
}

func (s *cachedProxyHTTP) Do(req *http.Request, proxyURL string, id int64, concurrency int) (*http.Response, error) {
	s.proxyURL = proxyURL
	return s.geminiCompatHTTPUpstreamStub.Do(req, proxyURL, id, concurrency)
}

func TestGeminiCachedContentProxyLifecycle(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPatch, http.MethodDelete} {
		for _, policy := range []string{RandomProxyEmptyPoolPolicyReject, RandomProxyEmptyPoolPolicyDisable, RandomProxyEmptyPoolPolicyDirect, "selected"} {
			t.Run(method+"/"+policy, func(t *testing.T) {
				account := randomProxyAccount(policy)
				account.Platform, account.Type = PlatformGemini, AccountTypeAPIKey
				account.Credentials = map[string]any{"api_key": "fixture-key"}
				repo := &pluginDirectoryProxyRepo{account: account}
				if policy == "selected" {
					repo.proxy = &Proxy{ID: 7, Status: StatusActive, Protocol: "http", Host: "proxy.invalid", Port: 8080}
				}
				httpStub := &cachedProxyHTTP{geminiCompatHTTPUpstreamStub: geminiCompatHTTPUpstreamStub{response: &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}}}
				svc := NewGeminiCachedContentService(nil, &GeminiMessagesCompatService{accountRepo: repo, httpUpstream: httpStub}, nil)
				_, err := svc.doUpstream(context.Background(), account, method, "https://generativelanguage.googleapis.com/v1beta/cachedContents/fixture", nil, time.Second)
				if policy == RandomProxyEmptyPoolPolicyReject || policy == RandomProxyEmptyPoolPolicyDisable {
					require.ErrorIs(t, err, ErrRandomProxyUnavailable)
					require.ErrorIs(t, err, ErrGeminiCachedContentRequestNotSent)
					require.Zero(t, httpStub.calls)
					if policy == RandomProxyEmptyPoolPolicyDisable {
						require.Equal(t, []int64{account.ID}, repo.disabledIDs)
					}
					return
				}
				require.NoError(t, err)
				require.Equal(t, 1, repo.globalCalls)
				require.Equal(t, account.ID, upstreamroute.AccountIDFromContext(httpStub.lastReq.Context()))
				require.Equal(t, policy == RandomProxyEmptyPoolPolicyDirect, RegionalEgressBypassFromContext(httpStub.lastReq.Context()))
				if policy == "selected" {
					require.Equal(t, repo.proxy.URL(), httpStub.proxyURL)
				} else {
					require.Empty(t, httpStub.proxyURL)
				}
			})
		}
	}
}

func TestGeminiModelsGETPreservesRegionalAccountContext(t *testing.T) {
	account := randomProxyAccount(RandomProxyEmptyPoolPolicyDirect)
	account.Platform, account.Type = PlatformGemini, AccountTypeAPIKey
	account.randomProxyDirectResolved = true
	upstream := &geminiCompatHTTPUpstreamStub{response: &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"models":[]}`))}}
	svc := &GeminiMessagesCompatService{httpUpstream: upstream}
	req, err := http.NewRequest(http.MethodGet, "https://generativelanguage.googleapis.com/v1beta/models", nil)
	require.NoError(t, err)
	_, err = svc.doGeminiModelsGET(req, account)
	require.NoError(t, err)
	require.Equal(t, account.ID, upstreamroute.AccountIDFromContext(upstream.lastReq.Context()))
	require.True(t, RegionalEgressBypassFromContext(upstream.lastReq.Context()))
}
