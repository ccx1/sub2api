//go:build unit

package service

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRanxiContextRejectionActualHTTP(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			t.Run(map[bool]string{false: "native", true: "passthrough"}[passthrough]+map[bool]string{false: "/http502", true: "/stream200"}[stream], func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					require.Equal(t, "Bearer fixture-context", r.Header.Get("Authorization"))
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.Equal(t, "gpt-5.4", gjson.GetBytes(body, "model").String())
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = io.WriteString(w, "data: {\"type\":\"response.failed\",\"response\":{\"status\":\"failed\",\"error\":{\"type\":\"server_error\",\"code\":\"context_length_exceeded\",\"message\":\"prompt is too long\"},\"usage\":{\"input_tokens\":17,\"output_tokens\":0}}}\n\n")
					} else {
						w.WriteHeader(502)
						_, _ = io.WriteString(w, `{"error":{"type":"server_error","code":"context_length_exceeded","message":"prompt is too long"}}`)
					}
				}))
				defer server.Close()
				target, err := url.Parse(server.URL)
				require.NoError(t, err)
				svc := &OpenAIGatewayService{cfg: &config.Config{}, rateLimitService: &RateLimitService{}, httpUpstream: &sseLifecycleLoopbackUpstream{client: server.Client(), target: target}}
				account := &Account{ID: 909, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1,
					Extra: map[string]any{"openai_passthrough": passthrough}, Credentials: map[string]any{"base_url": "https://context.example/v1", "api_key": "fixture-context"}}
				body := []byte(`{"model":"gpt-5.4","input":"task","stream":false}`)
				if stream {
					body = []byte(`{"model":"gpt-5.4","input":"task","stream":true}`)
				}
				writer := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(writer)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
				result, forwardErr := svc.Forward(c.Request.Context(), c, account, body)
				require.Error(t, forwardErr)
				if stream {
					require.Equal(t, 200, writer.Code)
					terminal := ""
					for _, line := range strings.Split(writer.Body.String(), "\n") {
						if data, ok := extractOpenAISSEDataLine(line); ok && gjson.Get(data, "type").String() == "response.failed" {
							terminal = data
						}
					}
					require.NotEmpty(t, terminal)
					require.Equal(t, "context_length_exceeded", gjson.Get(terminal, "response.error.code").String())
				} else {
					require.Equal(t, 400, writer.Code)
					require.Equal(t, "context_length_exceeded", gjson.Get(writer.Body.String(), "error.code").String())
				}
				require.EqualValues(t, 1, calls.Load(), "deterministic context rejection cannot retry a provider")
				require.True(t, IsOpsRequestScopedError(c))
				require.False(t, svc.isOpenAIAccountRuntimeBlocked(account))
				if stream {
					require.NotNil(t, result)
					require.Equal(t, 17, result.Usage.InputTokens)
					require.True(t, result.SLAExcluded)
					require.True(t, result.ObservedUsageOnError)
				}
			})
		}
	}
}
