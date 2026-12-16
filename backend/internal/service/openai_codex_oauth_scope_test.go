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
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCodexOAuthScopeAPIKeyForward(t *testing.T) {
	useCodexWireProjectionForTest(t, true)
	for _, pass := range []bool{false, true} {
		acc := &Account{ID: 31, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1,
			Credentials: map[string]any{"api_key": t.Name(), "base_url": "https://example.invalid"},
			Extra:       map[string]any{"openai_passthrough": pass, "use_responses_api": true}}
		payload := codexCompatPayload("gpt-5.5", "Client instructions.")
		body, err := json.Marshal(payload)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Request.Header.Set("session-id", "parent")
		c.Request.Header.Set("thread-id", "child")
		SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
		upstream := instructionsEchoUpstream("null")
		svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
		result, err := svc.Forward(context.Background(), c, acc, body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code)
		require.EqualValues(t, 11, result.Usage.InputTokens)
		require.Len(t, upstream.requests, 1)
		require.Equal(t, "/v1/responses", upstream.lastReq.URL.Path)
		require.JSONEq(t, string(body), string(upstream.lastBody))
		require.Empty(t, upstream.lastReq.Header.Get("session-id"))
		require.Empty(t, upstream.lastReq.Header.Get("thread-id"))
		require.Equal(t, "0.146.0", upstream.lastReq.Header.Get("version"))
		require.Contains(t, upstream.lastReq.Header.Get("user-agent"), "/0.146.0")
	}
}

func TestCodexOAuthScopeMappedTemplate(t *testing.T) {
	const src, dst = "gpt-6.2-astra", "gpt-6.3-astra"
	original := defaultCodexSynthInstructions(src)
	target := defaultCodexSynthInstructions(dst)
	for _, tc := range []struct {
		name, base, want string
		marked, explicit bool
	}{
		{"original", original, target, false, false},
		{"marked", original, target, true, false},
		{"mapped-already", target, target, false, false},
		{"custom", "My custom base.", "My custom base.", true, false},
		{"explicit", original, original, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acc := instructionsEchoOAuthAccount(false)
			acc.Credentials["model_mapping"] = map[string]any{src: dst}
			payload := codexCompatPayload(src, tc.base)
			if tc.marked {
				payload["input"].([]any)[0].(map[string]any)["internal_chat_message_metadata_passthrough"] = map[string]any{"content_item_kinds": []any{"model.base_instructions"}}
			}
			if tc.explicit {
				payload["instructions"] = "explicit"
			}
			up := codexCompatForward(t, acc, payload)
			out := gjson.ParseBytes(up.lastBody)
			require.Equal(t, dst, out.Get("model").String())
			require.True(t, tc.want == out.Get("input.0.content.0.text").String(), "wrong template")
			require.Equal(t, "hi", out.Get("input.1.content").String())
			require.Equal(t, tc.explicit, out.Get("instructions").Exists())
			if tc.explicit {
				require.Equal(t, "explicit", out.Get("instructions").String())
			}
		})
	}
}

func TestCodexOAuthScopePersonalityNone(t *testing.T) {
	const src, dst = "gpt-6.2-astra", "gpt-6.3-astra"
	withoutPersonality := func(model string) string {
		prefix, rest, ok := strings.Cut(defaultCodexSynthInstructions(model), "# Personality\n")
		require.True(t, ok)
		_, suffix, ok := strings.Cut(rest, "\n# ")
		require.True(t, ok)
		return prefix + "# " + suffix
	}
	for _, target := range []string{src, dst} {
		acc := instructionsEchoOAuthAccount(false)
		acc.Credentials["model_mapping"] = map[string]any{src: target}
		up := codexCompatForward(t, acc, codexCompatPayload(src, withoutPersonality(src)))
		out := gjson.ParseBytes(up.lastBody)
		require.False(t, out.Get("instructions").Exists())
		require.True(t, withoutPersonality(target) == out.Get("input.0.content.0.text").String())
	}
}

func TestCodexOAuthScopeChannelPassthrough(t *testing.T) {
	const src, dst = "gpt-6.2-astra", "gpt-6.3-astra"
	body, err := json.Marshal(codexCompatPayload(dst, defaultCodexSynthInstructions(src)))
	require.NoError(t, err)
	for _, pass := range []bool{false, true} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
		SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
		up := instructionsEchoUpstream("null")
		svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: up}
		_, err = svc.Forward(context.WithValue(context.Background(), ctxkey.Model, src), c, instructionsEchoOAuthAccount(pass), body)
		require.NoError(t, err)
		out := gjson.ParseBytes(up.lastBody)
		require.False(t, out.Get("instructions").Exists())
		require.True(t, defaultCodexSynthInstructions(dst) == out.Get("input.0.content.0.text").String())
	}
}

func TestCodexOAuthScopeLegacyWS(t *testing.T) {
	before := []byte(`{"model":"gpt-5.5","input":[]}`)
	after := []byte(`{"model":"gpt-5.5","input":[],"request_country":"US","previous_response_id":"resp_1"}`)
	api := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	keep, _, err := shouldKeepIngressPreviousResponseID(before, codexWSComparisonPayload(api, after), "resp_1", false)
	require.NoError(t, err)
	require.False(t, keep)
	setup := &Account{Platform: PlatformOpenAI, Type: AccountTypeSetupToken}
	body := []byte(`{"model":"gpt-5.5","input":[],"stream_options":{"reasoning_summary_delivery":"sequential_cutoff"}}`)
	out, _, err := normalizeOpenAIResponsesWebSocketCompatibilityBody(body, setup, false)
	require.NoError(t, err)
	require.False(t, gjson.GetBytes(out, "stream_options").Exists())
	out, _, err = normalizeOpenAIResponsesWebSocketCompatibilityBody(body, api, false)
	require.NoError(t, err)
	require.Equal(t, body, out)
}

func TestCodexOAuthScopeMixedVersionCache(t *testing.T) {
	codexCanonicalUAMu.RLock()
	original, other := codexCanonicalUAResolver, codexNonOAuthUAResolver
	codexCanonicalUAMu.RUnlock()
	t.Cleanup(func() { setCodexVersionResolvers(original, other) })
	ctx := context.Background()
	for _, tc := range []struct {
		name, manual, synced, oauth, legacy string
	}{
		{"default", "", "", "0.177.4", "0.146.0"},
		{"manual", "0.175.1", "0.176.0", "0.175.1", "0.175.1"},
		{"synced", "", "0.177.4", "0.177.4", "0.177.4"},
		{"invalid", "unknown", "invalid", "0.177.4", "0.146.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewSettingService(&codexVersionSettingRepoStub{values: map[string]string{
				SettingKeyOpenAICodexClientVersion:       tc.manual,
				SettingKeyOpenAICodexClientVersionSynced: tc.synced,
			}}, nil)
			setCodexVersionResolvers(func() string {
				return svc.GetOpenAICodexCanonicalUserAgent(ctx)
			}, func() string {
				return svc.codexCanonicalUserAgentWithDefault(ctx, codexNonOAuthDefaultVersion)
			})
			for _, typ := range []string{AccountTypeAPIKey, AccountTypeOAuth, AccountTypeSetupToken, AccountTypeOAuth, AccountTypeAPIKey} {
				want := tc.legacy
				if typ == AccountTypeOAuth {
					want = tc.oauth
				}
				acc := &Account{Platform: PlatformOpenAI, Type: typ}
				identity := resolveCodexAccountIdentity(acc, "")
				require.Equal(t, want, identity.version, typ)
				require.Contains(t, identity.userAgent, "/"+want+" ", typ)
			}
		})
	}
}

func TestCodexOAuthScopeWebSocketMapping(t *testing.T) {
	mapping := codexInstructionMapping{source: "gpt-6.2-astra", target: "gpt-6.3-astra"}
	payload := codexCompatPayload(mapping.target, defaultCodexSynthInstructions(mapping.source))
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	for _, acc := range []*Account{
		{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
		{Platform: PlatformOpenAI, Type: AccountTypeSetupToken},
		{Platform: PlatformAnthropic, Type: AccountTypeOAuth},
		{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{requestIntegrityModeKey: "enforce"}},
	} {
		out, err := mapping.applyWS(acc, body)
		require.NoError(t, err)
		require.True(t, bytes.Equal(body, out), acc.Type)
	}
	oauth := instructionsEchoOAuthAccount(false)
	out, err := mapping.applyWS(oauth, body)
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(out, "input.0.content.0.text").String() == defaultCodexSynthInstructions(mapping.target))
	again, err := mapping.applyWS(oauth, out)
	require.NoError(t, err)
	require.True(t, bytes.Equal(out, again))
	custom, err := json.Marshal(codexCompatPayload(mapping.target, "User-supplied base."))
	require.NoError(t, err)
	out, err = mapping.applyWS(oauth, custom)
	require.NoError(t, err)
	require.Equal(t, custom, out)
}

func TestCodexOAuthScopeNoGenericReplacement(t *testing.T) {
	const src = "gpt-6.2-astra"
	for _, dst := range []string{"unknown", "gpt-6.2-astra-pro"} {
		body := codexCompatPayload(dst, defaultCodexSynthInstructions(src))
		supplied, changed := (codexInstructionMapping{source: src, target: dst}).apply(body)
		require.True(t, supplied, dst)
		require.False(t, changed, "cannot use a fallback prompt as an official template for %s", dst)
	}
}

func TestCodexOAuthScopeMappedReplay(t *testing.T) {
	const src, dst = "gpt-6.2-astra", "gpt-6.3-astra"
	body := codexCompatPayload(dst, defaultCodexSynthInstructions(src))
	wire, err := json.Marshal(body)
	require.NoError(t, err)
	recovery := &openAIAgentRecoveryRequest{
		omittedHistory: true, shadowModel: src, model: dst,
		inputDigest: openAIAgentRecoveryInputDigest(wire), replayControlsDigest: openAI409ControlsDigest(wire),
	}
	ctx := context.WithValue(context.Background(), openAIAgentRecoveryContextKey{}, recovery)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	require.NoError(t, prepareOpenAI409OAuthReplay(ctx, c, body))
	require.True(t, recovery.oauthReplayPrepared)
	_, added := body["instructions"]
	require.False(t, added, "preserve the verified developer template without adding a second one")
	require.Equal(t, recovery.inputDigest, recovery.oauthInputDigest)
}
