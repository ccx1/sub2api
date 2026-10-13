package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestVM2APIPelicanKeepsPromptOutputLimitAndReasoning(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI} {
		t.Run(platform, func(t *testing.T) {
			var payload []byte
			remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				payload, _ = io.ReadAll(r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				if platform == PlatformAnthropic {
					io.WriteString(w, vm2apiClaudeSSE)
				} else {
					io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[]}}\n\n")
				}
			}))
			defer remote.Close()
			gateway := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(remote.URL)}
			s := &AccountTestService{openaiGatewayService: gateway}
			c, _ := vm2apiForwardTestContext("/test")
			c.Request = c.Request.WithContext(withPelicanTestOptions(c.Request.Context(), pelicanTestOptions{prompt: "Write complete HTML", reasoningEffort: "high"}))
			model := "gpt-5.2"
			if platform == PlatformAnthropic {
				model = "claude-sonnet-4-6"
			}
			require.NoError(t, s.testVM2APIConnection(c, vm2apiForwardTestAccount(platform), model, "Write complete HTML", "", AccountTestOptions{}))
			if platform == PlatformAnthropic {
				require.Equal(t, int64(pelicanClaudeMaxTokens), gjson.GetBytes(payload, "max_tokens").Int())
				require.Equal(t, "high", gjson.GetBytes(payload, "output_config.effort").String())
			} else {
				require.Equal(t, "high", gjson.GetBytes(payload, "reasoning.effort").String())
			}
			require.Contains(t, string(payload), "Write complete HTML")
		})
	}
}
