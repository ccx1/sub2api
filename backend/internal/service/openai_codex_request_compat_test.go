package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func codexCompatForward(t *testing.T, account *Account, payload map[string]any) *httpUpstreamRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("User-Agent", "codex_cli_rs/"+codexCLIVersion)
	c.Request.Header.Set("session-id", "parent")
	c.Request.Header.Set("thread-id", "child")
	c.Set("api_key", &APIKey{ID: 77})
	upstream := instructionsEchoUpstream("null")
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	result, err := svc.Forward(context.Background(), c, account, body)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "response.completed")
	require.EqualValues(t, 11, result.Usage.InputTokens)
	require.EqualValues(t, 5, result.Usage.OutputTokens)
	require.Len(t, upstream.requests, 1)
	require.Equal(t, http.MethodPost, upstream.lastReq.Method)
	require.Equal(t, "/backend-api/codex/responses", upstream.lastReq.URL.Path)
	return upstream
}

func codexCompatPayload(model, text string) map[string]any {
	return map[string]any{
		"model": model, "stream": true, "store": false,
		"reasoning":       map[string]any{"effort": "high", "summary": "auto"},
		"stream_options":  map[string]any{"reasoning_summary_delivery": "sequential_cutoff", "include_usage": true},
		"client_metadata": map[string]any{"session_id": "parent", "thread_id": "child"},
		"input": []any{
			map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": text}}},
			map[string]any{"type": "message", "role": "user", "content": "hi"},
		},
	}
}

func TestCodexRequestCompatForward(t *testing.T) {
	useCodexWireProjectionForTest(t, true)
	for _, tc := range []struct {
		name, model, cache string
		pass, marked       bool
	}{
		{"astra", "gpt-6.3-astra", "", false, false},
		{"custom-cache", "gpt-5.5", "separate", false, false},
		{"passthrough", "gpt-5.3-codex", "", true, false},
		{"passthrough-cache", "gpt-5.3-codex", "separate", true, false},
		{"marked", "gpt-5.5", "", false, true},
		{"marked-pass", "gpt-5.3-codex", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acc := instructionsEchoOAuthAccount(tc.pass)
			text := codexInstructionsTemplateForModel(tc.model)
			if tc.marked {
				text = "Client-specific base instructions."
			}
			payload := codexCompatPayload(tc.model, text)
			if tc.cache != "" {
				payload["prompt_cache_key"] = tc.cache
			}
			if tc.marked {
				first := payload["input"].([]any)[0].(map[string]any)
				first["internal_chat_message_metadata_passthrough"] = map[string]any{"content_item_kinds": []any{"model.base_instructions"}}
			}
			upstream := codexCompatForward(t, acc, payload)
			body, h := gjson.ParseBytes(upstream.lastBody), upstream.lastReq.Header
			assert.False(t, body.Get("instructions").Exists(), "base instructions already supplied")
			assert.Equal(t, text, body.Get("input.0.content.0.text").String())
			assert.False(t, body.Get("input.0.internal_chat_message_metadata_passthrough").Exists())
			assert.JSONEq(t, `{"reasoning_summary_delivery":"sequential_cutoff"}`, body.Get("stream_options").Raw)
			assert.NotEmpty(t, h.Get("session-id"))
			assert.NotEmpty(t, h.Get("thread-id"))
			assert.NotEqual(t, "parent", h.Get("session-id"))
			assert.NotEqual(t, "child", h.Get("thread-id"))
			assert.Equal(t, body.Get("client_metadata.session_id").String(), h.Get("session-id"))
			assert.Equal(t, body.Get("client_metadata.thread_id").String(), h.Get("thread-id"))
			assert.NotEqual(t, h.Get("session-id"), h.Get("thread-id"))
			assert.Empty(t, h.Get("session_id"))
			assert.Equal(t, tc.cache != "", body.Get("prompt_cache_key").Exists())
			if tc.cache != "" {
				assert.NotEqual(t, h.Get("session-id"), body.Get("prompt_cache_key").String())
			}
		})
	}
}

func TestCodexRequestCompatHeaderIsolation(t *testing.T) {
	useCodexWireProjectionForTest(t, false)
	build := func(key int64, acc *Account) http.Header {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		c.Request.Header.Set("session-id", "parent")
		c.Request.Header.Set("thread-id", "child")
		c.Request.Header.Set("session_id", "legacy")
		c.Set("api_key", &APIKey{ID: key})
		h := make(http.Header)
		h.Set("session_id", "from-cache")
		setCodexHTTPConversationHeaders(h, c, acc)
		return h
	}
	acc := instructionsEchoOAuthAccount(false)
	first := build(77, acc)
	require.Empty(t, first.Get("session_id"))
	require.Equal(t, first, build(77, acc))
	other := build(78, acc)
	for _, name := range []string{"session-id", "thread-id"} {
		require.NotEmpty(t, first.Get(name))
		require.NotEqual(t, first.Get(name), other.Get(name))
	}
	acc.Credentials = nil
	fallback := build(77, acc)
	require.Equal(t, isolateOpenAISessionID(77, "parent"), fallback.Get("session-id"))
	require.Equal(t, isolateOpenAISessionID(77, "child"), fallback.Get("thread-id"))
	acc.Type = AccountTypeAPIKey
	require.Equal(t, http.Header{"Session_id": {"from-cache"}}, build(77, acc))
}

func TestCodexRequestCompatInstructionWhitespace(t *testing.T) {
	const model = "gpt-6-astra"
	const passModel = "gpt-5.3-codex"
	astra := strings.ReplaceAll(defaultCodexSynthInstructions(model), "\r\n", "\n")
	codex := strings.ReplaceAll(defaultCodexSynthInstructions(passModel), "\r\n", "\n")
	for _, tc := range []struct {
		name, model, text string
		pass, wantDefault bool
	}{
		// Codex 0.177.4 的 Astra 模板有十处额外行尾空格。
		{"trailing-spaces", model, strings.Replace(astra, "\n", " \n", 10), false, false},
		{"crlf", model, strings.ReplaceAll(astra, "\n", "\r\n"), false, false},
		{"cr", model, strings.ReplaceAll(astra, "\n", "\r"), false, false},
		{"mixed", model, strings.Replace(astra, "\n", " \t\r\n", 1), false, false},
		{"passthrough", passModel, strings.ReplaceAll(codex, "\n", " \r\n"), true, false},
		{"inline-space", model, strings.Replace(astra, " ", "  ", 1), false, true},
		{"extra-line", model, strings.Replace(astra, "\n", "\n\n", 1), false, true},
		{"suffix", model, astra + "\nOnly edit README.", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := codexCompatPayload(tc.model, tc.text)
			assert.Equal(t, !tc.wantDefault, codexInputHasBaseInstructions(payload))
			up := codexCompatForward(t, instructionsEchoOAuthAccount(tc.pass), payload)
			body := gjson.ParseBytes(up.lastBody)
			require.Equal(t, tc.text, body.Get("input.0.content.0.text").String())
			require.Equal(t, tc.wantDefault, body.Get("instructions").Exists())
			if tc.wantDefault {
				require.Equal(t, defaultCodexSynthInstructions(tc.model), body.Get("instructions").String())
			}
		})
	}
}

func TestCodexRequestCompatInstructionFallback(t *testing.T) {
	for _, tc := range []struct{ name, role, text, explicit string }{
		{"unrelated", "developer", "Only edit README.", ""},
		{"user", "user", defaultCodexSynthInstructions("gpt-5.5"), ""},
		{"explicit", "developer", defaultCodexSynthInstructions("gpt-5.5"), "Keep this"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := codexCompatPayload("gpt-5.5", tc.text)
			payload["input"].([]any)[0].(map[string]any)["role"] = tc.role
			want := defaultCodexSynthInstructions("gpt-5.5")
			if tc.explicit != "" {
				payload["instructions"] = tc.explicit
				want = tc.explicit
			}
			up := codexCompatForward(t, instructionsEchoOAuthAccount(false), payload)
			require.Equal(t, want, gjson.GetBytes(up.lastBody, "instructions").String())
		})
	}
}

func TestCodexRequestCompatStreamOptions(t *testing.T) {
	oauth := instructionsEchoOAuthAccount(false)
	for _, raw := range []string{
		`null`, `[]`, `true`, `{"include_usage":true}`, `{"reasoning_summary_delivery":"unknown"}`,
		`{"reasoning_summary_delivery":"sequential_cutoff"}`,
		`{"reasoning_summary_delivery":"sequential_cutoff","include_usage":true}`,
	} {
		body := []byte(`{"model":"gpt-5.5","stream":true,"input":[],"stream_options":` + raw + `}`)
		for _, compact := range []bool{false, true} {
			out, _, err := normalizeOpenAIPassthroughOAuthBody(body, compact)
			require.NoError(t, err)
			want := !compact && gjson.Get(raw, "reasoning_summary_delivery").String() == "sequential_cutoff"
			assert.Equal(t, want, gjson.GetBytes(out, "stream_options").Exists())
			assert.False(t, gjson.GetBytes(out, "stream_options.include_usage").Exists())
			again, changed, err := normalizeCodexStreamOptionsBody(out, compact)
			require.NoError(t, err)
			require.False(t, changed)
			require.Equal(t, out, again)
			var decoded map[string]any
			require.NoError(t, json.Unmarshal(body, &decoded))
			require.NoError(t, applyCodexOAuthTransform(decoded, true, compact).Error)
			options, exists := decoded["stream_options"]
			require.Equal(t, want, exists)
			if want {
				require.Equal(t, map[string]any{"reasoning_summary_delivery": "sequential_cutoff"}, options)
			}
		}
		ws, _, err := normalizeOpenAIResponsesWebSocketCompatibilityBody(body, oauth, false)
		require.NoError(t, err)
		assert.Equal(t, gjson.Get(raw, "reasoning_summary_delivery").String() == "sequential_cutoff", gjson.GetBytes(ws, "stream_options").Exists())
		assert.False(t, gjson.GetBytes(ws, "stream_options.include_usage").Exists())
		api, _, err := normalizeOpenAIResponsesWebSocketCompatibilityBody(body, &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, false)
		require.NoError(t, err)
		require.JSONEq(t, raw, gjson.GetBytes(api, "stream_options").Raw)
	}
}

func TestCodexRequestCompatWSContinuation(t *testing.T) {
	account := instructionsEchoOAuthAccount(false)
	before := []byte(`{"type":"response.create","model":"gpt-5.5","store":false,"input":[]}`)
	state, err := buildOpenAIWSIngressPreviousTurnStrictState(before)
	require.NoError(t, err)
	for _, tc := range []struct {
		extra string
		keep  bool
	}{
		{`"request_country":"US"`, true},
		{`"request_country":null`, true},
		{`"prompt_cache_key":"changed"`, false},
		{`"service_tier":"priority"`, false},
		{`"tools":[]`, false},
		{`"access_programs":{}`, false},
	} {
		after := []byte(`{"type":"response.create","model":"gpt-5.5","store":false,"input":[],"previous_response_id":"resp_1",` + tc.extra + `}`)
		original := bytes.Clone(after)
		comparable := codexWSComparisonPayload(account, after)
		keep, _, err := shouldKeepIngressPreviousResponseID(before, comparable, "resp_1", false)
		require.NoError(t, err)
		assert.Equal(t, tc.keep, keep, tc.extra)
		cached, _, err := shouldKeepIngressPreviousResponseIDWithStrictState(state, comparable, "resp_1", false)
		require.NoError(t, err)
		assert.Equal(t, tc.keep, cached, tc.extra)
		require.Equal(t, original, after)
	}
}
