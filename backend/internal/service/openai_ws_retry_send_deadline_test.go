package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRanxiWSRetryRechecksOwnerAndDeadlineBeforeSend(t *testing.T) {
	for _, scenario := range []string{"expired", "wrong_owner", "valid"} {
		t.Run(scenario, func(t *testing.T) {
			upstream := &openAIWSCaptureConn{events: [][]byte{[]byte(`{"type":"response.completed","response":{"id":"resp_deadline","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":0}}}`)}}
			svc := wsSSETestService(t, &wsSSETestDialer{conn: upstream}, &httpUpstreamRecorder{})
			svc.cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
			account := wsSSETestAccount()
			account.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModeCtxPool
			owner, deadline := account.ID, time.Now().Add(time.Minute)
			if scenario == "expired" {
				deadline = time.Now().Add(-time.Second)
			}
			if scenario == "wrong_owner" {
				owner++
			}
			done := make(chan error, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := coderws.Accept(w, r, nil)
				if err != nil {
					done <- err
					return
				}
				defer conn.CloseNow()
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer cancel()
				_, first, err := conn.Read(ctx)
				if err != nil {
					done <- err
					return
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = r
				ctx = WithOpenAISameAccountRetry(ctx, owner, &UpstreamFailoverError{RetryableOnSameAccount: true, SameAccountRetryDeadline: deadline})
				done <- svc.ProxyResponsesWebSocketFromClient(ctx, c, conn, account, "fixture-token", first, nil)
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			require.NoError(t, err)
			require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.4","input":"task"}`)))
			_, _, readErr := client.Read(ctx)
			if scenario == "valid" {
				require.NoError(t, readErr)
			} else {
				require.Error(t, readErr)
			}
			_ = client.CloseNow()
			select {
			case forwardErr := <-done:
				if scenario != "valid" {
					require.True(t, IsOpenAITurnAdmissionError(forwardErr))
				}
			case <-ctx.Done():
				t.Fatal("retry final-send gate did not terminate")
			}
			upstream.mu.Lock()
			writes := len(upstream.writes)
			upstream.mu.Unlock()
			if scenario == "valid" {
				require.Equal(t, 1, writes)
			} else {
				require.Zero(t, writes, "expired or reassigned retry cannot send a generation")
			}
		})
	}
}
