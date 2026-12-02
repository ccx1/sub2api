//go:build unit

package service

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOfficialAIStudioResponsesToolHistoryActualHTTP(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				require.Equal(t, "/v1beta/openai/chat/completions", r.URL.Path)
				require.Equal(t, http.MethodPost, r.Method)
				payload, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				messages := gjson.GetBytes(payload, "messages").Array()
				require.Len(t, messages, 3)
				require.Equal(t, "assistant", messages[1].Get("role").String())
				require.Equal(t, "Working", messages[1].Get("content").String())
				require.Equal(t, `{"n":1}`, messages[1].Get("tool_calls.0.function.arguments").String())
				require.Equal(t, geminiDummyThoughtSignature, messages[1].Get("tool_calls.0.extra_content.google.thought_signature").String())
				require.Equal(t, "tool", messages[2].Get("role").String())
				require.Equal(t, "call_a", messages[2].Get("tool_call_id").String())
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				if status == http.StatusOK {
					_, _ = io.WriteString(w, `{"id":"chat_fixture","model":"gemini-4-neon","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
				} else {
					_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"fixture rejection"}}`)
				}
			}))
			defer server.Close()
			target, err := url.Parse(server.URL)
			require.NoError(t, err)
			account := aiStudioOpenAIAccount()
			account.Extra = map[string]any{openai_compat.ExtraKeyResponsesMode: string(openai_compat.ResponsesSupportModeForceChatCompletions)}
			body := []byte(`{"model":"gemini-4-neon","input":[{"role":"user","content":"run"},{"type":"function_call","call_id":"call_a","name":"exec","arguments":{"n":1}},{"role":"assistant","content":"Working"},{"type":"function_call_output","call_id":"call_a","output":"ok"}],"tools":[{"type":"function","name":"exec","parameters":{"type":"object"}}]}`)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: &contextRejectionLoopbackUpstream{client: server.Client(), target: target}}
			result, forwardErr := svc.Forward(c.Request.Context(), c, account, body)
			require.EqualValues(t, 1, calls.Load())
			if status == http.StatusOK {
				require.NoError(t, forwardErr)
				require.NotNil(t, result)
				require.Equal(t, 5, result.Usage.InputTokens)
				require.Equal(t, "completed", gjson.Get(rec.Body.String(), "status").String())
			} else {
				require.Error(t, forwardErr)
				require.Equal(t, http.StatusBadRequest, rec.Code)
				require.Contains(t, rec.Body.String(), "fixture rejection")
			}
		})
	}
}
