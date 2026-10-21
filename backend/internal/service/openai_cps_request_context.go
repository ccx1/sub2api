package service

import (
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

const openAICPSResponsesLiteHeader = "x-openai-internal-codex-responses-lite"
const openAICPSResponsesLiteMetadataKey = "ws_request_header_x_openai_internal_codex_responses_lite"

type openAICPSRequestContext struct {
	SessionID, ThreadID, ConversationID, PromptCacheKey string
	AccountSessionID, AccountThreadID, TurnID           string
	TurnState, TurnMetadata, BetaFeatures               string
	IncludeTimingMetrics, ParentThreadID, WindowID      string
	ClientRequestID, Lite, Subagent, SubagentKind       string
	Version, MemgenRequest                              string
	turnStatePresent                                    bool
}

// 请求头是本轮协议上下文；账号逻辑身份另按逐帧 metadata 解析，不能与缓存路由键混用。
func extractOpenAICPSContext(h http.Header, body []byte) openAICPSRequestContext {
	body = openAICPSContextBody(body)
	c := extractOpenAICPSWSFrameContext(body)
	for _, field := range []struct {
		name  string
		value *string
	}{
		{"x-codex-turn-state", &c.TurnState}, {"x-codex-turn-metadata", &c.TurnMetadata},
		{"x-codex-beta-features", &c.BetaFeatures}, {"version", &c.Version},
		{"x-responsesapi-include-timing-metrics", &c.IncludeTimingMetrics},
		{"x-codex-window-id", &c.WindowID}, {"x-codex-parent-thread-id", &c.ParentThreadID},
		{"x-client-request-id", &c.ClientRequestID}, {openAICPSResponsesLiteHeader, &c.Lite},
		{"x-openai-memgen-request", &c.MemgenRequest}, {"x-openai-subagent", &c.Subagent},
	} {
		if value := h.Get(field.name); value != "" {
			*field.value = value
		}
	}
	c.SessionID = openAICPSIdentity(body, "session_id", firstOpenAICPSString(h.Get("session-id"), h.Get("session_id")), c.TurnMetadata)
	c.ThreadID = openAICPSIdentity(body, "thread_id", h.Get("thread-id"), c.TurnMetadata)
	c.ConversationID = firstOpenAICPSString(h.Get("conversation-id"), h.Get("conversation_id"), c.ConversationID, c.PromptCacheKey)
	c.TurnID = firstOpenAICPSString(openAICPSBodyString(body, "client_metadata.turn_id"), openAICPSTurnMetadataIdentity(openAICPSBodyTurnMetadata(body), "turn_id"), openAICPSTurnMetadataIdentity(c.TurnMetadata, "turn_id"), h.Get("x-codex-turn-id"), c.TurnID)
	c.AccountSessionID = openAICPSAccountIdentity(body, "session_id", c.SessionID, c.TurnMetadata)
	c.AccountThreadID = openAICPSAccountIdentity(body, "thread_id", c.ThreadID, c.TurnMetadata)
	c.SubagentKind = firstOpenAICPSString(openAICPSTurnMetadataIdentity(firstOpenAICPSString(c.TurnMetadata, openAICPSBodyTurnMetadata(body)), "subagent_kind"), c.Subagent)
	return c
}

// 后续 WS 帧只读取当前 payload，不能用上游 opening 响应的旧状态覆盖它。
func extractOpenAICPSWSFrameContext(body []byte) openAICPSRequestContext {
	body = openAICPSContextBody(body)
	state := gjson.GetBytes(body, "turnState")
	if state.Type != gjson.String {
		state = gjson.GetBytes(body, "client_metadata.x-codex-turn-state")
	}
	c := openAICPSRequestContext{
		TurnState: openAICPSStringResult(state), turnStatePresent: state.Type == gjson.String,
		TurnMetadata: openAICPSBodyString(body, "turnMetadata"),
		BetaFeatures: openAICPSBodyString(body, "betaFeatures"), Version: openAICPSBodyString(body, "version"),
		IncludeTimingMetrics: openAICPSBodyString(body, "includeTimingMetrics"),
		WindowID:             openAICPSBodyString(body, "codexWindowId"), ParentThreadID: openAICPSBodyString(body, "parentThreadId"),
		ConversationID: openAICPSBodyString(body, "conversation_id"), PromptCacheKey: openAICPSBodyString(body, "prompt_cache_key"),
		ClientRequestID: openAICPSBodyString(body, "x-client-request-id"),
		Lite:            openAICPSBodyString(body, "client_metadata."+openAICPSResponsesLiteMetadataKey),
		Subagent:        openAICPSBodyString(body, "client_metadata.x-openai-subagent"),
	}
	c.SessionID = openAICPSIdentity(body, "session_id", "", c.TurnMetadata)
	c.ThreadID = openAICPSIdentity(body, "thread_id", "", c.TurnMetadata)
	c.TurnID = firstOpenAICPSString(openAICPSBodyString(body, "client_metadata.turn_id"), openAICPSTurnMetadataIdentity(openAICPSBodyTurnMetadata(body), "turn_id"), openAICPSBodyString(body, "turn_id"), openAICPSBodyString(body, "context.turn_id"))
	c.AccountSessionID = openAICPSAccountIdentity(body, "session_id", c.SessionID, c.TurnMetadata)
	c.AccountThreadID = openAICPSAccountIdentity(body, "thread_id", c.ThreadID, c.TurnMetadata)
	c.SubagentKind = firstOpenAICPSString(openAICPSTurnMetadataIdentity(openAICPSBodyTurnMetadata(body), "subagent_kind"), c.Subagent)
	return c
}

func openAICPSBodyString(body []byte, path string) string {
	return openAICPSStringResult(gjson.GetBytes(body, path))
}

func openAICPSStringResult(v gjson.Result) string {
	if v.Type == gjson.String {
		return v.String()
	}
	return ""
}

func firstOpenAICPSString(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func openAICPSBodyTurnMetadata(body []byte) string {
	for _, path := range []string{"turnMetadata", "turn_metadata", "x-codex-turn-metadata", "client_metadata.x-codex-turn-metadata", "client_metadata.turnMetadata", "client_metadata.turn_metadata"} {
		if value := firstOpenAICPSString(openAICPSBodyString(body, path)); value != "" {
			return value
		}
	}
	return ""
}

func openAICPSTurnMetadataIdentity(metadata, field string) string {
	if !gjson.Valid(metadata) || !gjson.Parse(metadata).IsObject() {
		return ""
	}
	v := gjson.Get(metadata, field)
	if v.Type == gjson.String {
		return strings.TrimSpace(v.String())
	}
	return ""
}

func openAICPSIdentity(body []byte, field, header, metadata string) string {
	return firstOpenAICPSString(header, openAICPSBodyString(body, field), openAICPSBodyString(body, "client_metadata."+field), openAICPSTurnMetadataIdentity(firstOpenAICPSString(metadata, openAICPSBodyTurnMetadata(body)), field), openAICPSBodyString(body, "context."+field))
}

func openAICPSAccountIdentity(body []byte, field, fallback, metadata string) string {
	return firstOpenAICPSString(openAICPSBodyString(body, "client_metadata."+field), openAICPSTurnMetadataIdentity(openAICPSBodyTurnMetadata(body), field), openAICPSTurnMetadataIdentity(metadata, field), openAICPSBodyString(body, field), fallback)
}

func applyOpenAICPSContextHeaders(h http.Header, c openAICPSRequestContext) {
	for _, field := range []struct{ name, value string }{
		{"session-id", c.SessionID}, {"thread-id", c.ThreadID}, {"x-codex-window-id", c.WindowID},
		{"x-codex-turn-state", c.TurnState}, {"x-codex-turn-metadata", c.TurnMetadata},
		{"x-codex-beta-features", c.BetaFeatures}, {"x-responsesapi-include-timing-metrics", c.IncludeTimingMetrics},
		{"x-codex-parent-thread-id", c.ParentThreadID}, {"x-client-request-id", c.ClientRequestID},
		{openAICPSResponsesLiteHeader, c.Lite}, {"x-openai-subagent", c.Subagent},
	} {
		if h.Get(field.name) == "" && validOpenAICPSProtocolHeader(field.value) {
			h.Set(field.name, field.value)
		}
	}
}

func validOpenAICPSProtocolHeader(value string) bool {
	if value == "" {
		return false
	}
	for _, b := range []byte(value) {
		if b != '\t' && (b < 32 || b > 126) {
			return false
		}
	}
	return true
}
