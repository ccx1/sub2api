package service

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestOpenAICPSContextSeparatesHeaderRoutingAndFrameAccountIdentity(t *testing.T) {
	body := []byte(`{"session_id":"body-session","thread_id":"body-thread","turnMetadata":"{\"session_id\":\"turn-session\",\"thread_id\":\"turn-thread\",\"turn_id\":\"turn\",\"subagent_kind\":\"thread_spawn\"}","client_metadata":{"session_id":"frame-session","thread_id":"frame-thread"}}`)
	h := make(http.Header)
	h.Set("session-id", "route-session")
	h.Set("thread-id", "route-thread")
	c := extractOpenAICPSContext(h, body)
	require.Equal(t, "route-session", c.SessionID)
	require.Equal(t, "route-thread", c.ThreadID)
	require.Equal(t, "frame-session", c.AccountSessionID)
	require.Equal(t, "frame-thread", c.AccountThreadID)
	require.Equal(t, "turn", c.TurnID)
	require.Equal(t, "thread_spawn", c.SubagentKind)
}

func TestOpenAICPSContextUsesOfficialBodyAliasesAndLiteProjection(t *testing.T) {
	body := []byte(`{"turnState":"frame-state","turnMetadata":"{\"session_id\":\"s\",\"thread_id\":\"t\"}","betaFeatures":"feature","includeTimingMetrics":"false","codexWindowId":"window","parentThreadId":"parent","x-client-request-id":"request","conversation_id":"conversation","client_metadata":{"ws_request_header_x_openai_internal_codex_responses_lite":"true","x-openai-subagent":"thread_spawn"},"memgen_request":"ignored"}`)
	c := extractOpenAICPSContext(nil, body)
	require.Equal(t, "s", c.SessionID)
	require.Equal(t, "t", c.ThreadID)
	require.Equal(t, "feature", c.BetaFeatures)
	require.Equal(t, "false", c.IncludeTimingMetrics)
	require.Equal(t, "window", c.WindowID)
	require.Equal(t, "parent", c.ParentThreadID)
	require.Equal(t, "request", c.ClientRequestID)
	require.Equal(t, "conversation", c.ConversationID)
	require.Equal(t, "true", c.Lite)
	require.Equal(t, "thread_spawn", c.Subagent)
	require.Empty(t, c.MemgenRequest)
}

func TestOpenAICPSContextTurnMetadataAliasesAndNestedContextIdentity(t *testing.T) {
	for _, path := range []string{"turn_metadata", "x-codex-turn-metadata", "client_metadata.x-codex-turn-metadata", "client_metadata.turnMetadata", "client_metadata.turn_metadata"} {
		t.Run(path, func(t *testing.T) {
			body, err := sjson.SetBytes([]byte(`{"context":{"session_id":"fallback","thread_id":"context-thread"}}`), path, `{"session_id":"alias-session","thread_id":"alias-thread","turn_id":"alias-turn"}`)
			require.NoError(t, err)
			c := extractOpenAICPSContext(nil, body)
			require.Equal(t, "alias-session", c.SessionID)
			require.Equal(t, "alias-thread", c.ThreadID)
			require.Equal(t, "alias-turn", c.TurnID)
		})
	}
	c := extractOpenAICPSContext(nil, []byte(`{"context":{"session_id":"fallback","thread_id":"context-thread"}}`))
	require.Equal(t, "fallback", c.SessionID)
	require.Equal(t, "context-thread", c.ThreadID)
}

func TestOpenAICPSContextHeaderAuthorityAndInvalidHeaderFallback(t *testing.T) {
	body := []byte(`{"betaFeatures":"body","includeTimingMetrics":"true","parentThreadId":"parent","client_metadata":{"ws_request_header_x_openai_internal_codex_responses_lite":"false"},"turnMetadata":"{\"subagent_kind\":\"thread_spawn\"}"}`)
	h := make(http.Header)
	h.Set("x-codex-beta-features", "header")
	h.Set(openAICPSResponsesLiteHeader, "true")
	h.Set("x-codex-turn-metadata", `{"request_kind":"main"}`)
	c := extractOpenAICPSContext(h, body)
	require.Equal(t, "header", c.BetaFeatures)
	require.Equal(t, "true", c.Lite)
	require.Empty(t, c.SubagentKind)
	applyOpenAICPSContextHeaders(h, c)
	require.Equal(t, "header", h.Get("x-codex-beta-features"))
	require.Equal(t, "parent", h.Get("x-codex-parent-thread-id"))
	require.Equal(t, "true", h.Get("x-responsesapi-include-timing-metrics"))
	h = make(http.Header)
	applyOpenAICPSContextHeaders(h, openAICPSRequestContext{ParentThreadID: "injected\r\nAuthorization: bad", BetaFeatures: "valid"})
	require.Empty(t, h.Get("x-codex-parent-thread-id"))
	require.Equal(t, "valid", h.Get("x-codex-beta-features"))
}

func TestOpenAICPSWSMetadataKeepsCurrentTurnAndOfficialLiteKey(t *testing.T) {
	h := make(http.Header)
	h.Set("x-codex-turn-state", "old-opening-state")
	h.Set(openAICPSResponsesLiteHeader, "true")
	body := []byte(`{"turnState":"new-turn-state","client_metadata":{"x-codex-turn-state":"older-frame-state","ws_request_header_x_openai_internal_codex_responses_lite":"false"}}`)
	projected, err := projectOpenAICPSWSMetadata(body, h)
	require.NoError(t, err)
	require.Equal(t, "new-turn-state", gjson.GetBytes(projected, "client_metadata.x-codex-turn-state").String())
	require.Equal(t, "false", gjson.GetBytes(projected, "client_metadata."+openAICPSResponsesLiteMetadataKey).String())
	require.False(t, gjson.GetBytes(projected, "client_metadata."+openAICPSResponsesLiteHeader).Exists())
	require.NotEmpty(t, gjson.GetBytes(projected, "client_metadata.x-codex-ws-stream-request-start-ms").String())
	projected, err = projectOpenAICPSWSMetadata([]byte(`{"client_metadata":{}}`), h)
	require.NoError(t, err)
	require.Equal(t, "true", gjson.GetBytes(projected, "client_metadata."+openAICPSResponsesLiteMetadataKey).String())
	projected, err = projectOpenAICPSWSMetadata([]byte(`{"turnState":"","client_metadata":{"x-codex-turn-state":"old"}}`), h)
	require.NoError(t, err)
	require.Empty(t, gjson.GetBytes(projected, "client_metadata.x-codex-turn-state").String())
}

func TestOpenAICPSUnknownAccountClearsAllStateWithoutRecursingIntoTools(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	body := []byte(`{"previous_response_id":"foreign","previousResponseId":"foreign","response_id":"foreign","responseId":"foreign","conversation":{"id":"foreign"},"client_metadata":{"previous_response_id":"foreign","previousResponseId":"foreign","response_id":"foreign","responseId":"foreign","conversation":"foreign","parent_response_id":"foreign","turn_metadata":"{\"response_id\":\"foreign\",\"parent_response_id\":\"correlation\",\"thread_id\":\"thread\"}"},"tools":[{"parameters":{"conversation":"schema","response_id":"schema"}}],"input":[{"type":"reasoning","encrypted_content":"opaque","response_id":"input"}]}`)
	scoped, err := s.scopeOpenAICPSBody(c, a, body)
	require.NoError(t, err)
	for _, key := range openAICPSAccountBoundStateFields {
		require.False(t, gjson.GetBytes(scoped, key).Exists(), key)
		require.False(t, gjson.GetBytes(scoped, "client_metadata."+key).Exists(), key)
	}
	require.False(t, gjson.GetBytes(scoped, "client_metadata.parent_response_id").Exists())
	turn := gjson.GetBytes(scoped, "client_metadata.turn_metadata").String()
	require.False(t, gjson.Get(turn, "response_id").Exists())
	require.Equal(t, "correlation", gjson.Get(turn, "parent_response_id").String())
	require.Equal(t, "thread", gjson.Get(turn, "thread_id").String())
	require.Equal(t, "schema", gjson.GetBytes(scoped, "tools.0.parameters.conversation").String())
	require.Equal(t, "input", gjson.GetBytes(scoped, "input.0.response_id").String())
	require.Equal(t, "opaque", gjson.GetBytes(scoped, "input.0.encrypted_content").String())
}

func TestOpenAICPSValidatedContinuationPreservesAccountState(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	s.bindOpenAICPSContinuation(t.Context(), c, a, []byte(`{"store":true}`), "known", "")
	body := []byte(`{"previous_response_id":"known","conversation":"same","client_metadata":{"response_id":"known","x-codex-turn-state":"same-state"}}`)
	scoped, err := s.scopeOpenAICPSBody(c, a, body)
	require.NoError(t, err)
	require.Equal(t, "known", gjson.GetBytes(scoped, "previous_response_id").String())
	require.Equal(t, "same", gjson.GetBytes(scoped, "conversation").String())
	require.Equal(t, "known", gjson.GetBytes(scoped, "client_metadata.response_id").String())
	require.Equal(t, "same-state", gjson.GetBytes(scoped, "client_metadata.x-codex-turn-state").String())
}

func TestOpenAICPSHTTPHeadersProjectScopedBodyAndKeepInboundAuthority(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","session_id":"body-session","thread_id":"body-thread","betaFeatures":"body-beta","includeTimingMetrics":"false","codexWindowId":"window","parentThreadId":"parent","turnMetadata":"{\"installation_id\":\"client-id\",\"response_id\":\"foreign\",\"cwd\":\"中文\"}","client_metadata":{"ws_request_header_x_openai_internal_codex_responses_lite":"true"}}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	c.Request.Header.Set("x-codex-beta-features", "header-beta")
	req, err := s.buildOpenAICPSRequest(t.Context(), c, a, body, "token")
	require.NoError(t, err)
	require.Equal(t, "body-session", req.Header.Get("session-id"))
	require.Equal(t, "body-thread", req.Header.Get("thread-id"))
	require.Equal(t, "header-beta", req.Header.Get("x-codex-beta-features"))
	require.Equal(t, "false", req.Header.Get("x-responsesapi-include-timing-metrics"))
	require.Equal(t, "window", req.Header.Get("x-codex-window-id"))
	require.Equal(t, "parent", req.Header.Get("x-codex-parent-thread-id"))
	require.Equal(t, "true", req.Header.Get(openAICPSResponsesLiteHeader))
	turn := req.Header.Get("x-codex-turn-metadata")
	require.NotContains(t, turn, "中文")
	require.False(t, gjson.Get(turn, "response_id").Exists())
	require.Equal(t, openAICPSInstallationID(a), gjson.Get(turn, "installation_id").String())
	require.Equal(t, "中文", gjson.Get(turn, "cwd").String())
}

func TestOpenAICPSHeadersUnknownContinuationCannotReuseKnownSessionTurnState(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","previous_response_id":"unowned"}`)
	s, _, a, c, _ := cpsHTTPFixture(t, body, "")
	c.Request.Header.Set("session-id", "known-session")
	c.Request.Header.Set("x-codex-turn-state", "must-clear")
	s.openaiCodexTurnStateOrigins.Store(openAICodexTurnStateSeed(c), openAICodexTurnStateOrigin{accountID: a.ID, expiresAt: time.Now().Add(time.Hour)})
	h, err := s.buildOpenAICPSHeaders(t.Context(), c, a, "token", body)
	require.NoError(t, err)
	require.Empty(t, h.Get("x-codex-turn-state"))
}
