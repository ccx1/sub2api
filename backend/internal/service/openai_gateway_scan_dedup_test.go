package service

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/sjson"
)

func TestOpenAIRequestBodyMayContainEmptyBase64DataURI(t *testing.T) {
	largeB64 := strings.Repeat("AAAA", 16*1024)
	tests := []struct {
		name      string
		body      string
		prefilter bool
		emptyImg  bool
	}{
		{
			name:      "non-empty valid base64 images",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + largeB64 + `"}]}]}`,
			prefilter: false,
			emptyImg:  false,
		},
		{
			name:      "non-empty escaped slash base64",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/jpeg;base64,\/9j\/4AAQ"}]}`,
			prefilter: false,
			emptyImg:  false,
		},
		{
			name:      "empty base64 data uri",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/png;base64,"}]}`,
			prefilter: true,
			emptyImg:  true,
		},
		{
			name:      "ascii whitespace only base64",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/png;base64,  \t\n\r "}]}`,
			prefilter: true,
			emptyImg:  true,
		},
		{
			name:      "unicode whitespace escape base64",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/png;base64,\u00a0\u3000"}]}`,
			prefilter: true,
			emptyImg:  true,
		},
		{
			name:      "raw utf8 nbsp whitespace base64",
			body:      "{\"model\":\"gpt-6.2-astra\",\"input\":[{\"type\":\"input_image\",\"image_url\":\"data:image/png;base64,\u00a0\"}]}",
			prefilter: true,
			emptyImg:  true,
		},
		{
			name:      "unicode escaped base64 keyword",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/png;\u0062ase64,"}]}`,
			prefilter: true,
			emptyImg:  true,
		},
		{
			name:      "fourth image empty after three valid images",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/png;base64,QUFB"},{"type":"input_image","image_url":"data:image/png;base64,QkJC"},{"type":"input_image","image_url":"data:image/png;base64,Q0ND"},{"type":"input_image","image_url":"data:image/png;base64,   "}]}`,
			prefilter: true,
			emptyImg:  true,
		},
		{
			name:      "input_image with valid image_url but nested empty content",
			body:      `{"model":"gpt-6.2-astra","input":[{"type":"input_image","image_url":"data:image/png;base64,QUFB","content":[{"type":"input_image","image_url":"data:image/png;base64,"}]}]}`,
			prefilter: true,
			emptyImg:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			out, changed, err := sanitizeEmptyBase64InputImagesInOpenAIBody(raw)
			require.NoError(t, err)
			require.Equal(t, tc.prefilter, changed, "实际规范化结果保持来源空图语义")
			require.Equal(t, tc.emptyImg, openAIRequestBodyMayContainEmptyBase64InputImage(raw))
			require.False(t, openAIRequestBodyMayContainEmptyBase64InputImage(out))
		})
	}
}

func TestOpenAIRequestViewExpandedFields(t *testing.T) {
	body := []byte(`{
		"model": " gpt-6.2-astra ",
		"stream": true,
		"prompt_cache_key": " pck-1 ",
		"previous_response_id": " resp_123 ",
		"service_tier": " priority ",
		"reasoning": {"effort": " minimal "},
		"reasoning_effort": " high ",
		"metadata": {"user_id": " user_99 "},
		"instructions": " follow rules ",
		"store": false,
		"parallel_tool_calls": true,
		"text": {"verbosity": "low", "format": {"type": "json_schema"}},
		"response_format": {"type": "json_object"},
		"max_output_tokens": 4096,
		"max_tokens": 2048,
		"max_completion_tokens": 1024,
		"prompt_cache_retention": "24h",
		"safety_identifier": "safe-1",
		"prompt_cache_options": {"enabled": true},
		"input": [{"type": "message", "role": "user", "content": "hi"}]
	}`)

	view := newOpenAIRequestView(body)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	decoded, err := view.Decode(c)
	require.NoError(t, err)
	require.Equal(t, "gpt-6.2-astra", view.Model)
	require.True(t, view.Stream)
	require.Equal(t, "pck-1", view.PromptCacheKey)
	require.Contains(t, decoded, "previous_response_id")
	require.Equal(t, "resp_123", view.PreviousResponseID)
	require.Equal(t, "priority", view.ServiceTier)
	require.Equal(t, "minimal", view.ReasoningEffort)
	require.Equal(t, "high", strings.TrimSpace(decoded["reasoning_effort"].(string)))
	require.Equal(t, "user_99", strings.TrimSpace(decoded["metadata"].(map[string]any)["user_id"].(string)))
	require.Contains(t, decoded, "instructions")
	require.NotEmpty(t, strings.TrimSpace(decoded["instructions"].(string)))
	rawInstructions, err := json.Marshal(decoded["instructions"])
	require.NoError(t, err)
	require.Equal(t, `" follow rules "`, string(rawInstructions))
	require.Equal(t, false, decoded["store"])
	require.Equal(t, true, decoded["parallel_tool_calls"])
	text := decoded["text"].(map[string]any)
	require.Contains(t, text, "verbosity")
	require.Equal(t, "json_schema", text["format"].(map[string]any)["type"])
	require.Equal(t, "json_object", decoded["response_format"].(map[string]any)["type"])
	require.Contains(t, decoded, "max_output_tokens")
	require.Equal(t, "4096", fmt.Sprint(decoded["max_output_tokens"]))
	require.Contains(t, decoded, "max_tokens")
	require.Equal(t, "2048", fmt.Sprint(decoded["max_tokens"]))
	require.Contains(t, decoded, "max_completion_tokens")
	require.Contains(t, decoded, "prompt_cache_retention")
	require.Contains(t, decoded, "safety_identifier")
	require.Contains(t, decoded, "prompt_cache_options")
	require.IsType(t, []any{}, decoded["input"])

	// Escaped keys and first-key precedence match gjson.GetBytes.
	escaped := []byte(`{"\u006dodel":"first","model":"second","\u0073tore":false,"instructions":"   "}`)
	ev := newOpenAIRequestView(escaped)
	escapedContext, _ := gin.CreateTestContext(httptest.NewRecorder())
	escapedDecoded, err := ev.Decode(escapedContext)
	require.NoError(t, err)
	require.Equal(t, "first", ev.Model)
	require.Equal(t, false, escapedDecoded["store"])
	require.Contains(t, escapedDecoded, "instructions")
	require.Empty(t, strings.TrimSpace(escapedDecoded["instructions"].(string)))

	// 本地只缓存必要标量，非对象与空正文在实际解码入口拒绝。
	arrView := newOpenAIRequestView([]byte(`[{"model":"x"}]`))
	require.Empty(t, arrView.Model)
	_, _, err = normalizeOpenAIResponsesLegacyIngressScanned(nil, arrView.body, nil)
	require.Error(t, err)
	emptyView := newOpenAIRequestView(nil)
	require.Empty(t, emptyView.Model)

	// Duplicate parent keys: nested lookups follow gjson.GetBytes and continue until child exists.
	dupParent := []byte(`{
		"model": "gpt-6.2-astra",
		"reasoning": {},
		"reasoning": {"effort": "high"},
		"metadata": {},
		"metadata": {"user_id": "sess-1"},
		"text": {},
		"text": {"verbosity": "low"},
		"text": {"format": {"type": "json_schema"}},
		"response_format": {},
		"response_format": {"type": "json_schema"}
	}`)
	dv := newOpenAIRequestView(dupParent)
	require.Empty(t, dv.ReasoningEffort, "本地紧凑view保留第一个父字段，实际reasoning读取单独验证")
	require.Equal(t, "high", *CanonicalRequestedReasoningEffort(dupParent))
	duplicateContext, _ := gin.CreateTestContext(httptest.NewRecorder())
	rememberOpenCodeInboundBody(duplicateContext, dupParent)
	retained := openCodeInboundBodies(duplicateContext)
	require.Len(t, retained, 1)
	require.Equal(t, "sess-1", openCodeSessionIDFromPayload(retained[0]))
	duplicateDecoded, err := dv.Decode(duplicateContext)
	require.NoError(t, err)
	duplicateText := duplicateDecoded["text"].(map[string]any)
	require.NotContains(t, duplicateText, "verbosity", "完整JSON解码按最后一个父对象取值")
	require.Equal(t, "json_schema", duplicateText["format"].(map[string]any)["type"])
	require.Equal(t, "json_schema", duplicateDecoded["response_format"].(map[string]any)["type"])
}

func TestFilterOpenAIResponsesNoneReasoningEffortForAccountFastPath(t *testing.T) {
	acct := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url": "https://compat.example.com/v1",
		},
	}

	unchanged := []byte(`{"model":"gpt-6.2-astra","reasoning":{"effort":"medium"},"input":[{"type":"message","role":"user","content":"hello"}]}`)
	out, err := filterOpenAIResponsesNoneReasoningEffortForAccount(acct, unchanged)
	require.NoError(t, err)
	require.Equal(t, string(unchanged), string(out))

	noneNested := []byte(`{"model":"gpt-6.2-astra","reasoning":{"effort":"none"}}`)
	out, err = filterOpenAIResponsesNoneReasoningEffortForAccount(acct, noneNested)
	require.NoError(t, err)
	require.NotContains(t, string(out), "reasoning")

	noneTop := []byte(`{"model":"gpt-6.2-astra","reasoning_effort":"NONE"}`)
	out, err = filterOpenAIResponsesNoneReasoningEffortForAccount(acct, noneTop)
	require.NoError(t, err)
	require.NotContains(t, string(out), "reasoning_effort")

	escapedKey := []byte(`{"model":"gpt-6.2-astra","\u0072easoning":{"effort":"none"}}`)
	out, err = filterOpenAIResponsesNoneReasoningEffortForAccount(acct, escapedKey)
	require.NoError(t, err)
	require.NotContains(t, string(out), "none")

	dupParentEmpty := []byte(`{"model":"gpt-6.2-astra","reasoning":{},"reasoning":{"effort":"none"}}`)
	out, err = filterOpenAIResponsesNoneReasoningEffortForAccount(acct, dupParentEmpty)
	require.NoError(t, err)
	require.Equal(t, `{"model":"gpt-6.2-astra","reasoning":{"effort":"none"}}`, string(out))
}

func TestOpenAIResponsesRejectedFieldRetryStateLazyHash(t *testing.T) {
	initial := []byte(`{"model":"gpt-6.2-astra","max_output_tokens":100}`)
	state := newOpenAIResponsesRejectedFieldRetryState(initial)
	require.Len(t, state.seenBodyHashes, 1, "本地立即只保留初始摘要，不持有请求正文")
	require.Zero(t, state.budget.attempts)

	// 本地摘要立即建立；重复初始正文仍被拒绝且不消耗重试预算。
	require.False(t, state.Allow(initial))
	require.Zero(t, state.budget.attempts)
	require.Len(t, state.seenBodyHashes, 1)

	retry1 := []byte(`{"model":"gpt-6.2-astra"}`)
	require.True(t, state.Allow(retry1))
	require.False(t, state.Allow(retry1))

	retry2 := []byte(`{"model":"gpt-6.2-astra","stream":true}`)
	require.True(t, state.Allow(retry2))

	// 显式登记与Allow共用摘要集合，保留相同的循环抑制语义。
	state2 := newOpenAIResponsesRejectedFieldRetryState(initial)
	state2.remember(retry1)
	require.Len(t, state2.seenBodyHashes, 2)
	require.False(t, state2.Allow(initial))
	require.False(t, state2.Allow(retry1))
	require.True(t, state2.Allow(retry2))
}

func TestSetOpenAICodexRoutingHintFromBodyNonOAuthStripsHeader(t *testing.T) {
	acct := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
	}
	headers := http.Header{}
	headers.Set("X-Codex-Routing-Hint", "stale-hint")

	setOpenAICodexRoutingHintFromBody(headers, acct, []byte(`{"model":"gpt-6.2-astra","service_tier":"priority"}`))
	require.Empty(t, headers.Get("X-Codex-Routing-Hint"))
}

func TestRememberOpenCodeInboundSessionFromView(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "prompt_cache_key", body: `{"model":"m","prompt_cache_key":"sess-pck"}`, want: "sess-pck"},
		{name: "plain_metadata_user_id", body: `{"model":"m","metadata":{"user_id":"user-plain"}}`, want: "user-plain"},
		{name: "json_metadata_user_id", body: `{"model":"m","metadata":{"user_id":"{\"session_id\":\"sess-json\"}"}}`, want: "sess-json"},
		{name: "empty_body", body: ``},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c1, _ := gin.CreateTestContext(httptest.NewRecorder())
			raw := []byte(tc.body)

			rememberOpenCodeInboundBody(c1, raw)
			retained := openCodeInboundBodies(c1)
			if tc.want == "" {
				require.Empty(t, retained)
				return
			}
			require.Len(t, retained, 1)
			require.Equal(t, tc.want, openCodeSessionIDFromPayload(retained[0]))
			for i := range raw {
				raw[i] = 'x'
			}
			require.Equal(t, tc.want, openCodeSessionIDFromPayload(retained[0]), "提示不能借用原始请求缓冲区")
			require.Less(t, len(retained[0]), 256)
		})
	}
}

func TestCanonicalRequestedReasoningEffortWithFields(t *testing.T) {
	body := []byte(`{"model":"gpt-6.2-astra-high","reasoning":{"effort":"medium"},"reasoning_effort":"low","output_config":{"effort":"xhigh"}}`)
	got := CanonicalRequestedReasoningEffort(body, "gpt-6.2-astra-high")
	require.NotNil(t, got)
	require.Equal(t, "medium", *got)

	withoutNested, err := sjson.DeleteBytes(body, "reasoning")
	require.NoError(t, err)
	got2 := CanonicalRequestedReasoningEffort(withoutNested, "gpt-6.2-astra-high")
	require.NotNil(t, got2)
	require.Equal(t, "low", *got2)

	withoutTop, err := sjson.DeleteBytes(withoutNested, "reasoning_effort")
	require.NoError(t, err)
	got3 := CanonicalRequestedReasoningEffort(withoutTop, "gpt-6.2-astra-high")
	require.NotNil(t, got3)
	require.Equal(t, "xhigh", *got3)

	got4 := CanonicalRequestedReasoningEffort([]byte(`{"model":"gpt-6.2-astra-high"}`), "gpt-6.2-astra-high")
	require.NotNil(t, got4)
	require.Equal(t, "high", *got4)

	cfgUpdate := []byte(`{"model":"gpt-6.2-astra","reasoning":{"effort":"low"},"input":[{"type":"configuration_update","reasoning":{"effort":"max"}}]}`)
	var cfgBody map[string]any
	require.NoError(t, json.Unmarshal(cfgUpdate, &cfgBody))
	got5 := CanonicalRequestedReasoningEffortFromReqBody(cfgBody, "gpt-6.2-astra")
	require.NotNil(t, got5)
	require.Equal(t, "max", *got5)

	// Duplicate parent keys in explicitRequestedReasoningEffortFromBody match gjson.GetBytes.
	require.Equal(t, "high", explicitRequestedReasoningEffortFromBody([]byte(`{"reasoning":{},"reasoning":{"effort":"high"}}`)))
	require.Equal(t, "xhigh", explicitRequestedReasoningEffortFromBody([]byte(`{"output_config":{},"output_config":{"effort":"xhigh"}}`)))
}

func TestNormalizeOpenAIResponsesLegacyIngressValidatedNonObjectRoot(t *testing.T) {
	_, _, err := normalizeOpenAIResponsesLegacyIngressScanned(nil, []byte(`[]`), nil)
	require.Error(t, err)
}
