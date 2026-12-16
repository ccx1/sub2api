package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const testCodexSource = "gpt-6.2-astra"
const testCodexTarget = "gpt-6.3-astra"

func codexProtectedAccount(t *testing.T, pass bool, mode AntiDegradeMode) *Account {
	t.Helper()
	account := instructionsEchoOAuthAccount(pass)
	planner := NewAntiDegradeService(nil, &protectionSettingsRepoStub{value: string(mode)})
	require.NoError(t, planner.PrepareNewAccountProtection(context.Background(), account))
	return account
}

func forwardCodexFallback(t *testing.T, a *Account, payload map[string]any) (*gin.Context, [][]byte) {
	t.Helper()
	payload["input"] = append(payload["input"].([]any), map[string]any{"type": "compaction_trigger"})
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
	MarkOpenAINativeCompactionV2(c)
	response := func(s string) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(s + "\n\n"))}
	}
	up := &httpUpstreamRecorder{responses: []*http.Response{
		response("event: response.failed\n" + `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"context window exceeded"}}}`),
		response("event: response.completed\n" + `data: {"type":"response.completed","response":{"id":"resp_local","status":"completed","model":"gpt-6.3-astra","output":[],"usage":{"input_tokens":19,"output_tokens":2}}}`),
	}}
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAICompactModel: testCodexTarget}}, httpUpstream: up}
	result, err := svc.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	require.Equal(t, 200, rec.Code)
	require.Equal(t, 1, strings.Count(rec.Body.String(), "event: response.completed"))
	require.NotContains(t, rec.Body.String(), "context_length_exceeded")
	require.EqualValues(t, 19, result.Usage.InputTokens)
	require.EqualValues(t, 2, result.Usage.OutputTokens)
	require.Len(t, up.bodies, 2)
	require.Equal(t, testCodexTarget, gjson.GetBytes(up.bodies[1], "model").String())
	return c, up.bodies
}

func TestCodexGatewayCompactTemplates(t *testing.T) {
	src, dst := defaultCodexSynthInstructions(testCodexSource), defaultCodexSynthInstructions(testCodexTarget)
	for _, pass := range []bool{false, true} {
		for _, kind := range []string{"default", "none", "generated", "explicit", "api"} {
			t.Run(map[bool]string{true: "passthrough/", false: "normal/"}[pass]+kind, func(t *testing.T) {
				a := codexProtectedAccount(t, pass, AntiDegradeMode2)
				original, want := src, dst
				if kind == "none" {
					original, _ = codexWithoutPersonality(src)
					want, _ = codexWithoutPersonality(dst)
				}
				payload := codexCompatPayload(testCodexSource, original)
				path := "input.0.content.0.text"
				switch kind {
				case "api":
					a = &Account{ID: 31, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1, Credentials: map[string]any{"api_key": t.Name(), "base_url": "https://example.invalid"}, Extra: map[string]any{"openai_passthrough": pass, "use_responses_api": true}}
					want = src
				case "explicit", "generated":
					payload["input"] = payload["input"].([]any)[1:]
					path = "instructions"
					if kind == "explicit" {
						payload["instructions"] = src
						want = src
					} else if pass {
						original, want = "", ""
					}
				}
				c, bodies := forwardCodexFallback(t, a, payload)
				require.True(t, gjson.GetBytes(bodies[0], path).String() == original)
				require.True(t, gjson.GetBytes(bodies[1], path).String() == want, "fallback template mismatch")
				require.False(t, c.GetBool("request_integrity_difference"))
				if kind == "api" {
					require.Nil(t, codexTurn(c, a))
					return
				}
				info := codexTurn(c, a).snapshot()
				require.Equal(t, testCodexSource, info.requested)
				require.Equal(t, testCodexTarget, info.upstream)
				require.Equal(t, 1, info.retries)
				require.Equal(t, "compact_model_fallback", info.retryReason)
				require.Equal(t, "passed", info.integrity)
				if kind == "default" || kind == "none" {
					require.Equal(t, "converted", info.action)
				}
			})
		}
	}
}

func TestCodexGatewayInitialCompactMapping(t *testing.T) {
	for _, pass := range []bool{false, true} {
		t.Run(map[bool]string{true: "passthrough", false: "normal"}[pass], func(t *testing.T) {
			a := codexProtectedAccount(t, pass, AntiDegradeMode2)
			payload := codexCompatPayload(testCodexSource, defaultCodexSynthInstructions(testCodexSource))
			payload["stream"] = false
			body, err := json.Marshal(payload)
			require.NoError(t, err)
			c := newOpenAICompactFallbackTestContext(t, "/v1/responses/compact")
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			up := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"id":"resp_compact","status":"completed","model":"gpt-6.3-astra","output":[],"usage":{"input_tokens":7,"output_tokens":1}}`))}}
			svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{OpenAICompactModel: testCodexTarget}}, httpUpstream: up}
			result, err := svc.Forward(context.Background(), c, a, body)
			require.NoError(t, err)
			require.EqualValues(t, 7, result.Usage.InputTokens)
			require.Len(t, up.bodies, 1)
			require.Equal(t, testCodexTarget, gjson.GetBytes(up.lastBody, "model").String())
			require.True(t, gjson.GetBytes(up.lastBody, "input.0.content.0.text").String() == defaultCodexSynthInstructions(testCodexTarget))
			info := codexTurn(c, a).snapshot()
			require.Zero(t, info.retries)
			require.Equal(t, "passed", info.integrity)
			require.False(t, c.GetBool("request_integrity_difference"))
			changed, err := sjson.SetBytes(up.lastBody, "model", "other")
			require.NoError(t, err)
			require.Error(t, validateCodexRequestIntegrity(a, body, changed, info))
		})
	}
}

func TestCodexGatewayIntegrity(t *testing.T) {
	for _, mode := range []AntiDegradeMode{AntiDegradeMode1, AntiDegradeMode2} {
		t.Run(string(mode), func(t *testing.T) {
			a := codexProtectedAccount(t, false, mode)
			a.Credentials["model_mapping"] = map[string]any{testCodexSource: testCodexTarget}
			src := defaultCodexSynthInstructions(testCodexSource)
			payload := codexCompatPayload(testCodexSource, src)
			payload["input"].([]any)[0].(map[string]any)["internal_chat_message_metadata_passthrough"] = map[string]any{"content_item_kinds": []any{"model.base_instructions"}}
			before, err := json.Marshal(payload)
			require.NoError(t, err)
			up := codexCompatForward(t, a, payload)
			require.NoError(t, validateMode1RequestIntegrityForAccount(a, before, up.lastBody))
			got := gjson.GetBytes(up.lastBody, "input.0.content.0.text").String()
			if mode == AntiDegradeMode1 {
				require.True(t, got == src)
			} else {
				require.True(t, got == defaultCodexSynthInstructions(testCodexTarget))
			}
			for _, path := range []string{"input.0.content.0.text", "input.1.content", "model"} {
				tampered, err := sjson.SetBytes(up.lastBody, path, "changed")
				require.NoError(t, err)
				require.Error(t, validateMode1RequestIntegrityForAccount(a, before, tampered))
			}
		})
	}
}
