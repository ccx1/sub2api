//go:build unit

package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGPT63CodexNonePlaceholderForward(t *testing.T) {
	for _, tc := range []struct {
		name, model, effort, forced                    string
		codex, topLevel, ws, keep, passthrough, reject bool
	}{
		{name: "relay nested placeholder", codex: true},
		{name: "relay top level placeholder", codex: true, topLevel: true},
		{name: "mapped alias placeholder", codex: true, model: "public"},
		{name: "ordinary client explicit none", reject: true},
		{name: "websocket explicit none", codex: true, ws: true, reject: true},
		{name: "official upstream keeps none", codex: true, keep: true, reject: true},
		{name: "passthrough keeps none", codex: true, passthrough: true, reject: true},
		{name: "key fixed none", codex: true, forced: "none", reject: true},
		{name: "minimal is not a placeholder", codex: true, effort: "minimal", reject: true},
		{name: "unrelated model retains old omission", model: "gpt-5.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := tc.model
			if model == "" {
				model = "gpt-6.3-astra"
			}
			effort := tc.effort
			if effort == "" {
				effort = "none"
			}
			field := fmt.Sprintf(`"reasoning":{"effort":%q}`, effort)
			if tc.topLevel {
				field = fmt.Sprintf(`"reasoning_effort":%q`, effort)
			}
			body := []byte(fmt.Sprintf(`{"model":%q,"input":"hello",%s}`, model, field))
			request := adaptiveProtocolTestContext("/v1/responses", body)
			if tc.codex {
				request.Request.Header.Set("User-Agent", "codex_cli_rs/0.149.0")
			}
			if tc.ws {
				SetOpenAIClientTransport(request, OpenAIClientTransportWS)
			}
			ctx := context.Background()
			if tc.forced != "" {
				ctx = WithAPIKeyOpenAIReasoningEffortPolicy(ctx, tc.forced, "", nil, "")
			}
			account := rawChatCompletionsTestAccount()
			if tc.model == "public" {
				account.Credentials["model_mapping"] = map[string]any{"public": "gpt-6.3-astra"}
			}
			if tc.keep {
				account.Credentials["base_url"] = "https://api.openai.com"
			}
			if tc.passthrough {
				account.Extra = map[string]any{"openai_passthrough": true}
			}
			response := `{"id":"resp_none_fixture","model":"gpt-6.3-astra","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":1,"output_tokens":1}}`
			upstream := &httpUpstreamRecorder{resp: &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(response)),
			}}
			gateway := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			result, err := gateway.Forward(ctx, request, account, body)
			if tc.reject {
				require.ErrorContains(t, err, "does not support reasoning effort")
				require.Nil(t, result)
				require.Empty(t, upstream.requests)
				require.Equal(t, http.StatusBadRequest, request.Writer.Status())
				return
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Len(t, upstream.requests, 1)
			require.Equal(t, "/v1/responses", upstream.lastReq.URL.Path)
			require.False(t, gjson.GetBytes(upstream.lastBody, "reasoning.effort").Exists())
			require.False(t, gjson.GetBytes(upstream.lastBody, "reasoning_effort").Exists())
			require.Equal(t, http.StatusOK, request.Writer.Status())
		})
	}
}
