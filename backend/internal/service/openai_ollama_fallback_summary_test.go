//go:build unit

package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponsesFallbackSummaryRequiresExplicitPreference(t *testing.T) {
	for _, relay := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			for _, summary := range []string{"", "none", "auto"} {
				t.Run(fmt.Sprintf("ollama=%t/stream=%t/summary=%s", relay, stream, summary), func(t *testing.T) {
					account := officialDeepSeekTestAccount(806)
					if relay {
						account = ollamaUpstreamTestAccount(PlatformDeepseek, 805)
					}
					preference := ""
					if summary != "" {
						preference = fmt.Sprintf(`,"reasoning":{"summary":%q}`, summary)
					}
					body := []byte(fmt.Sprintf(`{"model":"deepseek-v4-flash","input":"hi","stream":%t%s}`, stream, preference))
					upstream := `{"id":"chatcmpl_summary","object":"chat.completion","model":"deepseek-v4-flash","choices":[{"index":0,"message":{"role":"assistant","reasoning_content":"trace_private","content":"final answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`
					if stream {
						upstream = strings.Join([]string{
							`data: {"id":"chatcmpl_summary","object":"chat.completion.chunk","model":"deepseek-v4-flash","choices":[{"index":0,"delta":{"reasoning_content":"trace_private"},"finish_reason":null}]}`,
							"",
							`data: {"id":"chatcmpl_summary","object":"chat.completion.chunk","model":"deepseek-v4-flash","choices":[{"index":0,"delta":{"content":"final answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2,"total_tokens":3}}`,
							"", "data: [DONE]", "",
						}, "\n")
					}
					recorder, _ := runOllamaResponsesChatFallback(t, account, body, upstream, stream)
					got := recorder.Body.String()
					require.Contains(t, got, "final answer")
					if summary == "auto" {
						require.Contains(t, got, "trace_private")
					} else {
						require.NotContains(t, got, "trace_private")
					}
				})
			}
		}
	}
}
