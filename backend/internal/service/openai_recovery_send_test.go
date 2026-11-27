//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type recoveryShortWriter struct{ gin.ResponseWriter }

func (w recoveryShortWriter) Write(body []byte) (int, error) { return len(body) - 1, nil }

func TestRecoveryRealHTTPDelivery(t *testing.T) {
	for _, mode := range []string{"json", "sse", "short_write"} {
		t.Run(mode, func(t *testing.T) { testRecoveryRealHTTPDelivery(t, mode) })
	}
}

func testRecoveryRealHTTPDelivery(t *testing.T, mode string) {
	t.Helper()
	item := `{"type":"agent_message","author":"test-agent","recipient":"test-child","encrypted_content":"synthetic-delivered-task"}`
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/responses", r.URL.Path)
		require.Equal(t, "Bearer synthetic-test-key", r.Header.Get("Authorization"))
		require.Equal(t, "fixture-opaque-reference", gjson.GetBytes(body, "input.0.content.1.encrypted_content").String())
		response := `{"id":"resp_delivered_test","status":"completed","model":"gpt-6-astra","output":[` + item + `],"usage":{"input_tokens":4,"output_tokens":2}}`
		if mode == "sse" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":"+response+"}\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()
	upstream := &codexTicketFuncUpstream{do: func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme+"://"+req.URL.Host != server.URL {
			return nil, fmt.Errorf("unmodeled HTTP destination")
		}
		return server.Client().Do(req)
	}}
	svc := newStreamLineageHTTPService(upstream)
	svc.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 30
	svc.cfg.Security.URLAllowlist.AllowPrivateHosts = true
	account := newStreamLineageHTTPAccount()
	account.Credentials["api_key"], account.Credentials["base_url"] = "synthetic-test-key", server.URL
	body := []byte(issue715OpaqueBody)
	if mode == "sse" {
		body = []byte(strings.TrimSuffix(string(body), "}") + `,"stream":true}`)
	}
	c, _ := newStreamLineageTestContext("real-delivery-test")
	c.Set("api_key", &APIKey{ID: 715, AllowLongContext: true})
	ctx := svc.WithOpenAIAgentMessageRecovery(context.Background(), c, body, "real-delivery-test", "gpt-6-astra")
	c.Request = c.Request.WithContext(ctx)
	if mode == "short_write" {
		c.Writer = recoveryShortWriter{c.Writer}
	}
	result, err := svc.Forward(ctx, c, account, body)
	require.EqualValues(t, 1, requests.Load())
	require.NotNil(t, result)
	require.Equal(t, 4, result.Usage.InputTokens)
	require.Equal(t, 2, result.Usage.OutputTokens)
	if mode == "short_write" {
		require.Error(t, err)
		require.True(t, result.ClientDisconnect)
	} else {
		require.NoError(t, err)
	}
	probe, _ := json.Marshal(map[string]any{"model": "gpt-6-astra", "input": []json.RawMessage{json.RawMessage(item)}})
	continued := svc.WithOpenAIAgentMessageRecovery(context.Background(), c, probe, "real-delivery-test", "gpt-6-astra")
	if mode == "short_write" {
		require.Error(t, svc.checkOpenAIAgentRecoveryAccount(continued, account))
		return
	}
	require.True(t, openAIAgentRecoveryBound(continued))
	require.NoError(t, svc.checkOpenAIAgentRecoveryAccount(continued, account))
	other := *account
	other.ID++
	require.Error(t, svc.checkOpenAIAgentRecoveryAccount(continued, &other))
}
