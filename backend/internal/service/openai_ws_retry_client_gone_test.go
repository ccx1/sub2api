//go:build unit

package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestIssue1077BridgeLater401ClientGoneSkipsRetryPayload(t *testing.T) {
	for _, state := range []string{"connected", "client_gone"} {
		t.Run(state, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Gateway.DisableEncryptedAgentOwnerBinding = true
			cfg.Gateway.OpenAIWS.Enabled = true
			cfg.Gateway.OpenAIWS.OAuthEnabled = true
			cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
			cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
			cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3
			failureBody := &passthroughCloseTrackingReadCloser{Reader: strings.NewReader(`{"error":{"code":"invalid_api_key","type":"authentication_error"}}`)}
			upstream := &httpUpstreamRecorder{responses: []*http.Response{
				{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader("data: " + `{"type":"response.completed","response":{"id":"resp_first","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"first-ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n")),
				},
				{StatusCode: http.StatusUnauthorized, Header: make(http.Header), Body: failureBody},
			}}
			svc := &OpenAIGatewayService{
				cfg: cfg, httpUpstream: upstream, cache: &stubGatewayCache{},
				openaiWSResolver: NewOpenAIWSProtocolResolver(cfg), toolCorrector: NewCodexToolCorrector(),
			}
			account := &Account{
				ID: 129, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
				Status: StatusActive, Schedulable: true, Concurrency: 1,
				Extra: map[string]any{"openai_oauth_responses_websockets_v2_mode": OpenAIWSIngressModeHTTPBridge},
			}
			history := &ResponsesWSBridgeHistory{}
			afterSecond := make(chan struct{})
			var afterTurns []int
			var afterErr error
			var retainedBytes, opsStatus int
			var clientGone bool
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			server, done := startPassthroughLifecycleServerWithHooks(t, context.Background(), svc, account, func(c *gin.Context) *OpenAIWSIngressHooks {
				return &OpenAIWSIngressHooks{BridgeHistory: history, AfterTurn: func(turn int, _ *OpenAIForwardResult, turnErr error) {
					afterTurns = append(afterTurns, turn)
					if turn != 2 {
						return
					}
					afterErr, retainedBytes, opsStatus = turnErr, history.bytes, c.GetInt(OpsUpstreamStatusCodeKey)
					close(afterSecond)
					if state == "client_gone" {
						// Synchronize with the real socket reader after the 401 and
						// AfterTurn, before the retry builder can run. No sleep/race.
						reader := openAIWSIngressReaderFromContext(c)
						select {
						case <-reader.done:
							clientGone = reader.disconnected()
						case <-ctx.Done():
						}
					}
				}}
			})
			defer server.Close()
			client, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			require.NoError(t, err)
			defer func() { _ = client.CloseNow() }()
			require.NoError(t, client.Write(ctx, websocket.MessageText, []byte(`{"type":"response.create","model":"gpt-5.4","input":[{"role":"user","content":"first"}]}`)))
			_, completed, err := client.Read(ctx)
			require.NoError(t, err)
			require.Equal(t, "response.completed", gjson.GetBytes(completed, "type").String())
			require.NoError(t, client.Write(ctx, websocket.MessageText, []byte(`{"type":"response.create","model":"gpt-5.4","previous_response_id":"resp_first","input":[{"role":"user","content":"second"}]}`)))
			select {
			case <-afterSecond:
			case <-ctx.Done():
				t.Fatal("second HTTP error did not reach AfterTurn")
			}
			if state == "client_gone" {
				require.NoError(t, client.CloseNow())
			}
			select {
			case err = <-done:
			case <-ctx.Done():
				t.Fatal("bridge did not release the connection")
			}
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover)
			require.Equal(t, http.StatusUnauthorized, failover.StatusCode)
			require.Equal(t, http.StatusUnauthorized, opsStatus, "401 evidence must precede the cancellation gate")
			require.Equal(t, []int{1, 2}, afterTurns)
			require.True(t, failureBody.closed)
			require.Positive(t, retainedBytes, "the gate must cover retained history")
			require.Zero(t, history.bytes, "return must release the history budget")
			require.Len(t, upstream.requests, 2)
			retryPayload, retryCurrentTurn := OpenAIWSCurrentTurnRetryPayload(err)
			if state == "client_gone" {
				require.True(t, clientGone, "the ingress reader must observe the real client close before resuming")
				require.Same(t, afterErr, err, "return the original 401 instead of constructing a retry error/payload")
				require.False(t, retryCurrentTurn)
				require.Nil(t, retryPayload)
			} else {
				require.True(t, retryCurrentTurn, "connected clients retain current-turn failover")
				require.ErrorIs(t, err, afterErr)
				require.False(t, gjson.GetBytes(retryPayload, "previous_response_id").Exists())
				require.Len(t, gjson.GetBytes(retryPayload, "input").Array(), 3)
				require.Contains(t, string(retryPayload), "first-ok")
				require.Contains(t, string(retryPayload), "second")
			}
		})
	}
}
