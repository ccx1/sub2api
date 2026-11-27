package openai_ws_v2

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayProtectionEvidenceRequiresSuccessfulExplicitInteger(t *testing.T) {
	for _, tc := range []struct {
		name, event, usage string
		known              bool
	}{
		{"zero", "response.completed", `{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":0}}`, true},
		{"alias", "response.done", `{"prompt_tokens":20,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":1}}`, true},
		{"absent", "response.completed", `{"input_tokens":20,"output_tokens":2}`, false},
		{"string", "response.completed", `{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":"0"}}`, false},
		{"fraction", "response.completed", `{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":0.5}}`, false},
		{"negative", "response.completed", `{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":-1}}`, false},
		{"failed", "response.failed", `{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":0}}`, false},
		{"image", "response.completed", `{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":0,"image_tokens":1}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := &relayState{}
			parseUsageAndAccumulate(state, []byte(`{"type":"`+tc.event+`","response":{"usage":`+tc.usage+`}}`), tc.event, nil)
			require.Equal(t, tc.known, state.turnUsage.CacheReadKnown)
		})
	}
}

func TestRelayProtectionEvidenceNeverForgetsEarlierMedia(t *testing.T) {
	state := &relayState{}
	parseUsageAndAccumulate(state, []byte(`{"usage":{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"image_tokens":1}}}`), "response.in_progress", nil)
	parseUsageAndAccumulate(state, []byte(`{"usage":{"input_tokens":20,"output_tokens":2,"input_tokens_details":{"cached_tokens":0}}}`), "response.completed", nil)
	require.True(t, state.turnUsage.ProtectionMediaObserved)
	require.False(t, state.turnUsage.CacheReadKnown)
	parseUsageAndAccumulate(state, []byte(`{"type":"response.done"}`), "response.done", nil)
	require.False(t, state.turnUsage.CacheReadKnown)
}
