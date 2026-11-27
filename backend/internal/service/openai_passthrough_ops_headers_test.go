//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPassthroughReportedHeadersActualHTTP(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "7", r.Header.Get("X-End-User"))
		require.Equal(t, "relay-static-secret", r.Header.Get("X-Static"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_value","message":"invalid input"}}`))
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: &sseLifecycleLoopbackUpstream{client: server.Client(), target: target}}
	account := &Account{ID: 905, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1,
		Status: StatusActive, Schedulable: true, Extra: map[string]any{"openai_passthrough": true},
		Credentials: map[string]any{"api_key": "fixture-token", credKeyHeaderOverrideEnabled: true,
			credKeyHeaderOverrides: map[string]any{"x-end-user": "{{user_id}}", "x-static": "relay-static-secret"}}}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(headerOverrideUserContext())
	c.Request.Header.Set("X-End-User", "client-spoof")
	_, err = svc.Forward(c.Request.Context(), c, account, []byte(`{"model":"gpt-5.4","input":"fixture"}`))
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.EqualValues(t, 1, calls.Load())
	raw, exists := c.Get(OpsUpstreamErrorsKey)
	require.True(t, exists)
	events, ok := raw.([]*OpsUpstreamErrorEvent)
	require.True(t, ok)
	require.Len(t, events, 1)
	require.Equal(t, map[string]string{"x-end-user": "7"}, events[0].ReportedHeaders)
	headerOverrideScopeFromContext(c.Request.Context()).record(account.ID, "x-end-user", "later-change")
	require.Equal(t, "7", events[0].ReportedHeaders["x-end-user"], "attempt telemetry must be an immutable snapshot")
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{AccountID: account.ID + 1, UpstreamStatusCode: 400})
	raw, exists = c.Get(OpsUpstreamErrorsKey)
	require.True(t, exists)
	events, ok = raw.([]*OpsUpstreamErrorEvent)
	require.True(t, ok)
	require.Len(t, events, 2)
	require.Nil(t, events[1].ReportedHeaders)
	encoded := marshalOpsUpstreamErrors(events)
	require.NotNil(t, encoded)
	require.NotContains(t, *encoded, "relay-static-secret")
	require.NotContains(t, *encoded, "client-spoof")
	restored, err := ParseOpsUpstreamErrors(*encoded)
	require.NoError(t, err)
	require.Equal(t, events[0].ReportedHeaders, restored[0].ReportedHeaders)
}
