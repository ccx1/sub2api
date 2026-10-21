//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGrokOpsUpstreamErrorDetailPreservesGateLimitAndRedaction(t *testing.T) {
	body := []byte(`{"error":{"message":"unclassified xAI 403 https://upstream.test/?access_token=secret&key=other"}}`)
	require.Empty(t, (&OpenAIGatewayService{}).opsUpstreamErrorDetail(body))
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{LogUpstreamErrorBody: true, LogUpstreamErrorBodyMaxBytes: 2048}}}
	detail := svc.opsUpstreamErrorDetail(body)
	require.Contains(t, detail, "unclassified xAI 403")
	require.NotContains(t, detail, "secret")
	require.NotContains(t, detail, "other")
	detail = svc.opsUpstreamErrorDetail([]byte(`{"error":{"message":"unknown denial","access_token":"stored-secret","authorization":"Bearer private"}}`))
	require.Contains(t, detail, "unknown denial")
	require.NotContains(t, detail, "stored-secret")
	require.NotContains(t, detail, "Bearer private")
	svc.cfg.Gateway.LogUpstreamErrorBodyMaxBytes = 20
	require.LessOrEqual(t, len(svc.opsUpstreamErrorDetail(body)), 23)
	svc.cfg.Gateway.LogUpstreamErrorBodyMaxBytes = 0
	require.LessOrEqual(t, len(svc.opsUpstreamErrorDetail([]byte(strings.Repeat("x", 4096)))), 2051)
}

func TestGrokForwardErrorsRecordProviderDetailPerAttempt(t *testing.T) {
	for _, path := range []string{"responses", "chat"} {
		t.Run(path, func(t *testing.T) {
			account := grokChatBridgeTestAccount(41841)
			if path == "chat" {
				account.ID++
			}
			repo := &grokQuotaAccountRepo{mockAccountRepoForPlatform: &mockAccountRepoForPlatform{accountsByID: map[int64]*Account{account.ID: account}}}
			body := []byte(`{"model":"grok-4.5","input":"hello"}`)
			if path == "chat" {
				body = []byte(`{"model":"grok-4.5","messages":[{"role":"user","content":"hello"}]}`)
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/"+path, bytes.NewReader(body))
			c.Set("api_key", &APIKey{ID: 411})
			upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{"Xai-Request-Id": {"provider-attempt-id"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"unknown provider denial","access_token":"private-token"},"provider_reason":"important diagnostic"}`))}}
			svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{LogUpstreamErrorBody: true, LogUpstreamErrorBodyMaxBytes: 2048}}, accountRepo: repo, httpUpstream: upstream, grokTokenProvider: NewGrokTokenProvider(repo, nil)}
			var err error
			if path == "chat" {
				_, err = svc.forwardGrokChatCompletionsViaResponses(context.Background(), c, account, body, "synthetic-cache-identity", "")
			} else {
				_, err = svc.forwardGrokResponses(context.Background(), c, account, body, "grok-4.5", false, time.Now())
			}
			require.Error(t, err)
			require.Len(t, upstream.requests, 1, "fixture must exercise the provider error path")
			value, ok := c.Get(OpsUpstreamErrorsKey)
			require.True(t, ok)
			events := value.([]*OpsUpstreamErrorEvent)
			require.NotEmpty(t, events)
			require.Contains(t, events[0].Detail, "important diagnostic", "synthetic event=%+v; upstream=%+v", *events[0], upstream.resp)
			require.NotContains(t, events[0].Detail, "private-token")
			require.Equal(t, "provider-attempt-id", events[0].UpstreamRequestID)
		})
	}
}
