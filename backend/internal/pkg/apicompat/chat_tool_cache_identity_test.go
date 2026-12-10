package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChatToolCacheControlsStayWithAcceptedDeclaration(t *testing.T) {
	var req ChatCompletionsRequest
	require.NoError(t, json.Unmarshal([]byte(`{
 "model":"claude-opus-4-6","messages":[{"role":"user","content":"hi"}],
 "tools":[
  {"type":"unsupported","name":"same","cache_control":{"type":"ephemeral","ttl":"1h"}},
  {"type":"function","cache_control":{"type":"ephemeral","ttl":"1h"},"function":{"name":"same","parameters":{"type":"object"},"cache_control":{"type":"ephemeral","ttl":"5m"}}},
  {"type":"function","function":{"name":"same","parameters":{"type":"object"},"cache_control":{"type":"ephemeral","ttl":"5m"}}},
  {"type":"function","function":{"name":"same","parameters":{"type":"object"}}},
  {"type":" Web_Search_Preview ","name":"same","cache_control":{"type":"ephemeral","ttl":"1h"}},
  {"type":"google_search","name":"same"},
  {"type":"code_execution","cache_control":{"type":"ephemeral","ttl":"5m"}}
 ],"functions":[{"name":"same","parameters":{"type":"object"},"cache_control":{"type":"ephemeral","ttl":"5m"}},{"name":"same","parameters":{"type":"object"}}]
}`), &req))
	original, err := json.Marshal(req)
	require.NoError(t, err)
	bridge, err := ChatCompletionsToResponsesForAnthropic(&req, 16)
	require.NoError(t, err)
	want := []string{"1h", "5m", "", "1h", "", "5m", "5m", ""}
	require.Len(t, bridge.Tools, len(want))
	outbound, err := ResponsesToAnthropicRequest(bridge)
	require.NoError(t, err)
	require.Len(t, outbound.Tools, len(want))
	for i, ttl := range want {
		if ttl == "" {
			require.Nil(t, bridge.Tools[i].CacheControl, "bridge tool %d", i)
			require.Nil(t, outbound.Tools[i].CacheControl, "outbound tool %d", i)
		} else {
			require.Equal(t, ttl, bridge.Tools[i].CacheControl.TTL, "bridge tool %d", i)
			require.Equal(t, ttl, outbound.Tools[i].CacheControl.TTL, "outbound tool %d", i)
		}
	}
	openAI, err := ChatCompletionsToResponses(&req)
	require.NoError(t, err)
	for _, tool := range openAI.Tools {
		require.Nil(t, tool.CacheControl)
	}
	after, err := json.Marshal(req)
	require.NoError(t, err)
	require.JSONEq(t, string(original), string(after))
}
