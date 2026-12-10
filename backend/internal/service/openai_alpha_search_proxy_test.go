package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAlphaSearchUsesHydratedRequestProxy(t *testing.T) {
	for _, mode := range []string{"direct", "fixed", "random", "empty"} {
		t.Run(mode, func(t *testing.T) {
			selected := &Proxy{ID: 70, Status: StatusActive, Protocol: "http", Host: "selected.example", Port: 1333}
			account := &Account{ID: 663, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
				Status: StatusActive, Schedulable: true, Concurrency: 1,
				Credentials: map[string]any{"api_key": "fixture", "base_url": "https://relay.example"}}
			if mode == "fixed" {
				account.ProxyID, account.Proxy = &selected.ID, selected
			} else if mode == "random" || mode == "empty" {
				account.Extra = map[string]any{ProxyModeExtraKey: ProxyModeRandom, RandomProxyEmptyPoolPolicyExtraKey: "reject"}
			}
			source := &proxyTransportSourceStub{current: account, selected: selected}
			if mode == "empty" {
				source.selected = nil
			}
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK,
				Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"output":"fixture"}`))}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream, accountRepo: source}
			hydrated, err := svc.hydrateSelectedAccountInGroup(context.Background(), nil, account)
			if mode == "empty" {
				require.Error(t, err)
				require.Empty(t, upstream.requests)
				return
			}
			require.NoError(t, err)
			body := []byte(`{"model":"gpt-6.2-sol","commands":{"search_query":[{"q":"fixture"}]}}`)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/alpha/search", bytes.NewReader(body))
			result, err := svc.ForwardAlphaSearch(context.Background(), c, hydrated, body)
			require.NoError(t, err)
			require.Equal(t, 1, result.WebSearchCalls)
			require.Len(t, upstream.requests, 1)
			if mode == "direct" {
				require.Empty(t, upstream.lastProxyURL)
			} else {
				require.Equal(t, selected.URL(), upstream.lastProxyURL)
			}
			require.Nil(t, account.Extra["proxy_id"], "请求时代理关联不能写入账号配置")
		})
	}
}
