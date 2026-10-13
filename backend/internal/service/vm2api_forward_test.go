package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func vm2apiForwardTestAccount(platform string) *Account {
	return &Account{ID: 710, Name: "vm-test", Platform: platform, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{}, Extra: map[string]any{"execution_mode": "vm2api", "vm2api_state": "ready", "vm2api_connection_id": "primary"}}
}

func vm2apiForwardTestContext(path string) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, path, nil)
	c.Request.Header.Set("Authorization", "Bearer user-key")
	c.Request.Header.Set("Cookie", "local-oauth-cookie")
	return c, recorder
}

func vm2apiForwardTestService(address string) *VM2APIService {
	return &VM2APIService{resolveAccountOverride: func(_ context.Context, a *Account) (*VM2APIResolvedAccount, error) {
		return &VM2APIResolvedAccount{BaseURL: address, APIKey: "single-vm-key", VMID: "vm-710"}, nil
	}}
}

const vm2apiClaudeJSON = `{"id":"msg-1","type":"message","role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","usage":{"input_tokens":13,"output_tokens":7,"cache_read_input_tokens":11,"cache_creation_input_tokens":19,"cache_creation":{"ephemeral_5m_input_tokens":5,"ephemeral_1h_input_tokens":14}}}`
const vm2apiClaudeSSE = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-1\",\"model\":\"claude-sonnet-4-6\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":13,\"output_tokens\":0,\"cache_read_input_tokens\":11,\"cache_creation_input_tokens\":19,\"cache_creation\":{\"ephemeral_5m_input_tokens\":5,\"ephemeral_1h_input_tokens\":14}}}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"pong\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":7}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
const vm2apiResponsesJSON = `{"id":"resp-1","object":"response","status":"completed","model":"gpt-5.2","output":[{"type":"message","id":"msg-1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"pong","annotations":[]}]}],"usage":{"input_tokens":31,"output_tokens":7,"total_tokens":38,"input_tokens_details":{"cached_tokens":11},"output_tokens_details":{"reasoning_tokens":3}}}`

func TestVM2APIClaudeForwardProtocolsAndUsage(t *testing.T) {
	for _, protocol := range []string{APIProtocolAnthropic, APIProtocolChatCompletions, APIProtocolResponses} {
		for _, stream := range []bool{false, true} {
			t.Run(protocol+"/"+map[bool]string{false: "json", true: "sse"}[stream], func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.Equal(t, "/v1/messages", r.URL.Path)
					require.Equal(t, "Bearer single-vm-key", r.Header.Get("Authorization"))
					require.Empty(t, r.Header.Get("Cookie"))
					body, _ := io.ReadAll(r.Body)
					require.Contains(t, string(body), "keep-system")
					w.Header().Set("x-request-id", "vm-request")
					if gjson.GetBytes(body, "stream").Bool() {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, vm2apiClaudeSSE)
					} else {
						w.Header().Set("Content-Type", "application/json")
						io.WriteString(w, vm2apiClaudeJSON)
					}
				}))
				defer server.Close()
				s := &GatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
				account := vm2apiForwardTestAccount(PlatformAnthropic)
				body := []byte(`{"model":"claude-sonnet-4-6","stream":` + map[bool]string{false: "false", true: "true"}[stream] + `,"max_tokens":64,"system":"keep-system","messages":[{"role":"user","content":"ping"}]}`)
				c, rec := vm2apiForwardTestContext("/v1/messages")
				parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
				require.NoError(t, err)
				var result *ForwardResult
				switch protocol {
				case APIProtocolAnthropic:
					result, err = s.Forward(context.Background(), c, account, parsed)
				case APIProtocolChatCompletions:
					chat := []byte(`{"model":"claude-sonnet-4-6","stream":` + map[bool]string{false: "false", true: "true"}[stream] + `,"messages":[{"role":"system","content":"keep-system"},{"role":"user","content":"ping"}]}`)
					result, err = s.ForwardAsChatCompletions(context.Background(), c, account, chat, parsed)
				case APIProtocolResponses:
					responses := []byte(`{"model":"claude-sonnet-4-6","stream":` + map[bool]string{false: "false", true: "true"}[stream] + `,"instructions":"keep-system","input":"ping"}`)
					result, err = s.ForwardAsResponses(context.Background(), c, account, responses, parsed)
				}
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, 13, result.Usage.InputTokens)
				require.Equal(t, 7, result.Usage.OutputTokens)
				require.Equal(t, 11, result.Usage.CacheReadInputTokens)
				require.Equal(t, 19, result.Usage.CacheCreationInputTokens)
				require.Equal(t, 5, result.Usage.CacheCreation5mTokens)
				require.Equal(t, 14, result.Usage.CacheCreation1hTokens)
				require.Equal(t, "vm-request", result.RequestID)
				require.Contains(t, rec.Body.String(), "pong")
			})
		}
	}
}

func TestVM2APIOpenAIForwardProtocolsAndUsage(t *testing.T) {
	for _, protocol := range []string{APIProtocolResponses, APIProtocolChatCompletions, APIProtocolAnthropic} {
		for _, stream := range []bool{false, true} {
			t.Run(protocol+"/"+map[bool]string{false: "false", true: "true"}[stream], func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.Equal(t, "/v1/responses", r.URL.Path)
					require.Equal(t, "Bearer single-vm-key", r.Header.Get("Authorization"))
					require.Empty(t, r.Header.Get("Cookie"))
					body, _ := io.ReadAll(r.Body)
					require.Contains(t, string(body), "keep-system")
					w.Header().Set("x-request-id", "vm-request")
					if gjson.GetBytes(body, "stream").Bool() {
						w.Header().Set("Content-Type", "text/event-stream")
						io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"delta\":\"pong\"}\n\n")
						io.WriteString(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":"+vm2apiResponsesJSON+"}\n\n")
					} else {
						w.Header().Set("Content-Type", "application/json")
						io.WriteString(w, vm2apiResponsesJSON)
					}
				}))
				defer server.Close()
				s := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
				account := vm2apiForwardTestAccount(PlatformOpenAI)
				c, rec := vm2apiForwardTestContext("/v1/responses")
				var result *OpenAIForwardResult
				var err error
				if protocol == APIProtocolResponses {
					result, err = s.Forward(context.Background(), c, account, []byte(`{"model":"gpt-5.2","stream":`+map[bool]string{false: "false", true: "true"}[stream]+`,"instructions":"keep-system","input":"ping"}`))
				} else if protocol == APIProtocolChatCompletions {
					result, err = s.ForwardAsChatCompletions(context.Background(), c, account, []byte(`{"model":"gpt-5.2","stream":`+map[bool]string{false: "false", true: "true"}[stream]+`,"messages":[{"role":"system","content":"keep-system"},{"role":"user","content":"ping"}]}`), "", "")
				} else {
					result, err = s.ForwardAsAnthropic(context.Background(), c, account, []byte(`{"model":"gpt-5.2","stream":`+map[bool]string{false: "false", true: "true"}[stream]+`,"system":"keep-system","max_tokens":64,"messages":[{"role":"user","content":"ping"}]}`), "", "")
				}
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, 31, result.Usage.InputTokens)
				require.Equal(t, 7, result.Usage.OutputTokens)
				require.Equal(t, 11, result.Usage.CacheReadInputTokens)
				require.Equal(t, "vm-request", result.RequestID)
				require.Equal(t, "/v1/responses", result.UpstreamEndpoint)
				require.Contains(t, rec.Body.String(), "pong")
			})
		}
	}
}

func TestVM2APIErrorNeverCallsLocalTransport(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"VM credential rejected"}}`)
	}))
	defer server.Close()
	account := vm2apiForwardTestAccount(PlatformAnthropic)
	account.Credentials = map[string]any{"access_token": "old-local-oauth", "refresh_token": "old-local-refresh"}
	s := &GatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}}
	body := []byte(`{"model":"claude-sonnet-4-6","stream":false,"max_tokens":64,"messages":[{"role":"user","content":"ping"}]}`)
	parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
	require.NoError(t, err)
	c, _ := vm2apiForwardTestContext("/v1/messages")
	result, err := s.Forward(context.Background(), c, account, parsed)
	require.Nil(t, result)
	var failover *UpstreamFailoverError
	require.ErrorAs(t, err, &failover)
	require.Equal(t, http.StatusUnauthorized, failover.StatusCode)
	require.EqualValues(t, 1, calls.Load())
	// 本地 transport/token provider 都未配置；若回落直连会 panic 或返回不同错误。
	result, err = (&GatewayService{}).Forward(context.Background(), c, account, parsed)
	require.Nil(t, result)
	require.Error(t, err)
}

func TestVM2APIOpenAIStreamErrorPreservesPartialUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
		io.WriteString(w, "data: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"resp-partial\",\"usage\":{\"input_tokens\":15,\"output_tokens\":4}}}\n\n")
	}))
	defer server.Close()
	s := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
	c, _ := vm2apiForwardTestContext("/v1/responses")
	result, err := s.Forward(context.Background(), c, vm2apiForwardTestAccount(PlatformOpenAI), []byte(`{"model":"gpt-5.2","input":"ping","stream":true}`))
	require.Error(t, err)
	require.NotNil(t, result)
	require.Equal(t, 15, result.Usage.InputTokens)
	require.Equal(t, 4, result.Usage.OutputTokens)
}

func TestVM2APIConvertedToolHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(body, &payload))
		require.Contains(t, string(body), "function_call_output")
		require.Contains(t, string(body), "call-1")
		require.Contains(t, string(body), "tool-result")
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":"+vm2apiResponsesJSON+"}\n\n")
	}))
	defer server.Close()
	s := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
	c, _ := vm2apiForwardTestContext("/v1/chat/completions")
	body := []byte(`{"model":"gpt-5.2","messages":[{"role":"user","content":"ping"},{"role":"assistant","tool_calls":[{"id":"call-1","type":"function","function":{"name":"lookup","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call-1","content":"tool-result"}],"tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]}`)
	result, err := s.ForwardAsChatCompletions(context.Background(), c, vm2apiForwardTestAccount(PlatformOpenAI), body, "", "")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.False(t, strings.Contains(c.Writer.Header().Get("Content-Type"), "event-stream"))
}
