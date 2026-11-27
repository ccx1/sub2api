package service

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestConfiguredMinOutputTokens(t *testing.T) {
	require.Equal(t, 128, configuredMinOutputTokens(nil))
	for _, tc := range []struct{ configured, want int }{{0, 128}, {15, 128}, {16, 16}, {64, 64}, {128, 128}} {
		cfg := &config.Config{Gateway: config.GatewayConfig{MinOutputTokens: tc.configured}}
		require.Equal(t, tc.want, configuredMinOutputTokens(cfg))
	}
}

func TestConfiguredOutputTokensReachConversionsAndLegacyIngress(t *testing.T) {
	cfg := &config.Config{Gateway: config.GatewayConfig{MinOutputTokens: 16}}
	maxTokens := 1
	chat, err := chatCompletionsToResponses(cfg, &apicompat.ChatCompletionsRequest{
		Model: "gpt-4o", MaxTokens: &maxTokens,
		Messages: []apicompat.ChatMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
	})
	require.NoError(t, err)
	require.Equal(t, 16, *chat.MaxOutputTokens)
	anthropic, err := apicompat.AnthropicToResponsesWithMinOutputTokens(&apicompat.AnthropicRequest{
		Model: "gpt-4o", MaxTokens: 1,
		Messages: []apicompat.AnthropicMessage{{Role: "user", Content: json.RawMessage(`"hi"`)}},
	}, configuredMinOutputTokens(cfg))
	require.NoError(t, err)
	require.Equal(t, 16, *anthropic.MaxOutputTokens)
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"max_tokens":1}`)
	converted, changed, err := normalizeOpenAIResponsesLegacyIngressWithConfig(cfg, body)
	require.NoError(t, err)
	require.True(t, changed)
	require.EqualValues(t, 16, gjson.GetBytes(converted, "max_output_tokens").Int())
	native := []byte(`{"model":"gpt-4o","input":"hi","max_output_tokens":1}`)
	converted, _, err = normalizeOpenAIResponsesLegacyIngressWithConfig(cfg, native)
	require.NoError(t, err)
	require.EqualValues(t, 1, gjson.GetBytes(converted, "max_output_tokens").Int(), "native Responses limits remain authoritative")
}
