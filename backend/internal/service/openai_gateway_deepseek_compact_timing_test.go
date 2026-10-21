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

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestForwardResponses_DeepSeekCompactFallbackPreservesTimingAndBillingModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, platform := range []string{PlatformOpenAI, PlatformDeepseek} {
		t.Run(platform, func(t *testing.T) {
			body := []byte(`{"model":"client-alias","stream":true,"input":[{"type":"message","role":"user","content":"keep this history"},{"type":"compaction_trigger"}]}`)
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
			MarkOpenAINativeCompactionV2(c)
			account := forceChatResponsesFallbackAccount()
			account.Platform = platform
			account.Credentials["model_mapping"] = map[string]any{"client-alias": "deepseek-v4.1-flash"}
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"chatcmpl_compact","choices":[{"message":{"role":"assistant","content":"saved summary"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":3,"total_tokens":10}}`)),
			}}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			result, err := svc.forwardResponsesViaRawChatCompletions(context.Background(), c, account, body, time.Now().Add(-time.Minute))
			require.NoError(t, err)
			require.NotNil(t, result)
			require.GreaterOrEqual(t, result.Duration, time.Minute)
			require.False(t, result.Stream)
			require.Equal(t, "client-alias", result.Model)
			require.Equal(t, "deepseek-v4.1-flash", result.BillingModel)
			require.Equal(t, "deepseek-v4.1-flash", result.UpstreamModel)
			require.Equal(t, 7, result.Usage.InputTokens)
			require.Equal(t, 3, result.Usage.OutputTokens)
			require.Equal(t, "/v1/chat/completions", upstream.lastReq.URL.Path)
			require.False(t, gjson.GetBytes(upstream.lastBody, "stream").Bool())
			messages := gjson.GetBytes(upstream.lastBody, "messages").Array()
			require.NotEmpty(t, messages)
			require.Contains(t, messages[len(messages)-1].Get("content").String(), "summary of the conversation")
			require.NotContains(t, string(upstream.lastBody), "compaction_trigger")
			require.Contains(t, recorder.Body.String(), `"type":"compaction"`)
			require.Contains(t, recorder.Body.String(), `"encrypted_content":"saved summary"`)
		})
	}
}
