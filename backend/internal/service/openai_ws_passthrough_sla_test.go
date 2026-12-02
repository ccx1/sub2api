//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type ranxiSLALocalWSDialer struct {
	url   string
	calls atomic.Int32
}

func (d *ranxiSLALocalWSDialer) Dial(ctx context.Context, _ string, headers http.Header, _ string) (openAIWSClientConn, int, http.Header, error) {
	d.calls.Add(1)
	conn, resp, err := coderws.Dial(ctx, d.url, &coderws.DialOptions{HTTPHeader: headers})
	if err != nil {
		return nil, 0, nil, err
	}
	return &coderOpenAIWSClientConn{conn: conn}, resp.StatusCode, resp.Header, nil
}

func TestRanxiWSPassthroughContextUsageExcludedFromSLA(t *testing.T) {
	var generations atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := coderws.Accept(w, r, &coderws.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, raw, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		if gjson.GetBytes(raw, "type").String() != "response.create" {
			return
		}
		generations.Add(1)
		_ = conn.Write(r.Context(), coderws.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_sla"}}`))
		_ = conn.Write(r.Context(), coderws.MessageText, []byte(`{"type":"response.failed","response":{"id":"resp_sla","status":"failed","error":{"code":"context_length_exceeded","type":"invalid_request_error","message":"prompt is too long"},"usage":{"input_tokens":17,"output_tokens":2}}}`))
		_, _, _ = conn.Read(r.Context())
	}))
	defer peer.Close()
	cfg := passthroughLifecycleConfig()
	svc := newPassthroughLifecycleService(cfg, newStagedPassthroughConn())
	dialer := &ranxiSLALocalWSDialer{url: "ws" + strings.TrimPrefix(peer.URL, "http")}
	svc.openaiWSPassthroughDialer = dialer
	results := make(chan *OpenAIForwardResult, 2)
	turnErrors := make(chan error, 2)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		results <- result
		turnErrors <- err
	}}
	server, done := startPassthroughLifecycleServer(t, t.Context(), svc, passthroughLifecycleAccount(), hooks)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.1","input":"hello","stream":true}`)
	defer client.CloseNow()
	for {
		raw, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
		require.NoError(t, err)
		if gjson.GetBytes(raw, "type").String() == "response.failed" {
			break
		}
	}
	select {
	case result := <-results:
		require.NotNil(t, result)
		require.True(t, result.SLAExcluded)
		require.True(t, result.ObservedUsageOnError)
		require.Equal(t, 17, result.Usage.InputTokens)
		require.Equal(t, 2, result.Usage.OutputTokens)
		require.ErrorIs(t, <-turnErrors, errGatewayContextRejection)
	case <-time.After(3 * time.Second):
		t.Fatal("missing AfterTurn result")
	}
	require.NoError(t, client.CloseNow())
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("passthrough did not finish")
	}
	require.Empty(t, results, "one upstream terminal produces one usage result")
	require.EqualValues(t, 1, generations.Load())
	require.EqualValues(t, 1, dialer.calls.Load())
}
