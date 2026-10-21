package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSUsageMatchesOrdinaryFieldCompatibility(t *testing.T) {
	for _, test := range []struct {
		name      string
		usage     string
		want      OpenAIUsage
		available bool
	}{
		{"absent", `null`, OpenAIUsage{}, false},
		{"empty", `{}`, OpenAIUsage{}, true},
		{"string", `{"input_tokens":"8","output_tokens":"2"}`, OpenAIUsage{InputTokens: 8, OutputTokens: 2}, true},
		{"output_only", `{"output_tokens":120}`, OpenAIUsage{OutputTokens: 120}, true},
		{"input_only", `{"input_tokens":8}`, OpenAIUsage{InputTokens: 8}, true},
		{"total_only", `{"total_tokens":120}`, OpenAIUsage{}, true},
		{"string_cached", `{"input_tokens":8,"output_tokens":2,"input_tokens_details":{"cached_tokens":"3"}}`, OpenAIUsage{InputTokens: 8, OutputTokens: 2, CacheReadInputTokens: 3}, true},
		{"null_cached", `{"input_tokens":8,"output_tokens":2,"input_tokens_details":{"cached_tokens":null}}`, OpenAIUsage{InputTokens: 8, OutputTokens: 2}, true},
		{"zero", `{"input_tokens":0,"output_tokens":0}`, OpenAIUsage{}, true},
		{"normal", `{"input_tokens":8,"output_tokens":2}`, OpenAIUsage{InputTokens: 8, OutputTokens: 2}, true},
		{"aliases", `{"prompt_tokens":8,"completion_tokens":2}`, OpenAIUsage{InputTokens: 8, OutputTokens: 2}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, envelope := range []string{
				`{"usage":` + test.usage + `}`,
				`{"response":{"usage":` + test.usage + `}}`,
				`{"data":{"usage":` + test.usage + `}}`,
				`{"data":{"response":{"usage":` + test.usage + `}}}`,
			} {
				usage, available := extractOpenAICPSUsageFromJSONBytes([]byte(envelope))
				require.Equal(t, test.available, available)
				require.Equal(t, test.want, usage)
			}
		})
	}
}

func TestOpenAICPSInvalidTerminalUsageKeepsProgressiveTotals(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	result := &OpenAIForwardResult{}
	observer := newOpenAICPSResponseObserver(s, c, a, result, time.Now(), 1<<20)
	require.NoError(t, observer.push([]byte("data: {\"type\":\"response.in_progress\",\"response\":{\"usage\":{\"input_tokens\":8,\"output_tokens\":2}}}\n\n")))
	require.NoError(t, observer.push([]byte("data: {\"type\":\"response.completed\",\"response\":{\"usage\":null}}\n\n")))
	require.True(t, observer.usageSeen)
	require.Equal(t, 8, result.Usage.InputTokens)
	require.Equal(t, 2, result.Usage.OutputTokens)
}
