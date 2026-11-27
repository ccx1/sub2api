//go:build unit

package service

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAIMessagesTerminalUsagePreservesProtectionEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, progressive, cacheDetails string
		topCacheDetails                 string
		terminalType, nestedStatus      string
		topStatus                       string
		read                            int
		media, known                    bool
	}{
		{
			name:         "media_before_top_and_nested_terminal",
			progressive:  `data: {"type":"response.in_progress","usage":{"input_tokens":2000,"input_tokens_details":{"cached_tokens":0,"image_tokens":100}}}` + "\n\n",
			cacheDetails: `,"input_tokens_details":{"cached_tokens":0}`,
			media:        true,
		},
		{
			name:         "text_keeps_real_terminal_cache_evidence",
			cacheDetails: `,"input_tokens_details":{"cached_tokens":0}`,
			known:        true,
		},
		{
			name:            "nested_cache_remains_authoritative_for_evidence",
			cacheDetails:    `,"input_tokens_details":{"cached_tokens":20}`,
			topCacheDetails: `,"input_tokens_details":{"cached_tokens":10}`,
			read:            20, known: true,
		},
		{
			name:            "media_only_in_nested_terminal_still_rejects_text_evidence",
			cacheDetails:    `,"input_tokens_details":{"cached_tokens":0,"image_tokens":100}`,
			topCacheDetails: `,"input_tokens_details":{"cached_tokens":0}`,
			media:           true,
		},
		{
			name:         "incomplete_terminal_does_not_gain_evidence",
			cacheDetails: `,"input_tokens_details":{"cached_tokens":0}`,
			terminalType: "response.incomplete", nestedStatus: "incomplete",
		},
		{
			name:         "contradictory_top_status_does_not_gain_evidence",
			cacheDetails: `,"input_tokens_details":{"cached_tokens":0}`,
			topStatus:    `,"status":"in_progress"`,
		},
		{
			name:         "contradictory_nested_status_does_not_gain_evidence",
			cacheDetails: `,"input_tokens_details":{"cached_tokens":0}`,
			nestedStatus: "in_progress",
		},
		{
			name:         "negative_cache_is_not_valid_evidence",
			cacheDetails: `,"input_tokens_details":{"cached_tokens":-1}`,
		},
		{name: "empty_typed_details_does_not_synthesize_known_zero", cacheDetails: `,"input_tokens_details":{}`},
		{name: "null_typed_cache_does_not_synthesize_known_zero", cacheDetails: `,"input_tokens_details":{"cached_tokens":null}`},
		{name: "typed_missing_cache_does_not_gain_evidence"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			topCacheDetails := tc.topCacheDetails
			if topCacheDetails == "" {
				topCacheDetails = tc.cacheDetails
			}
			terminalType, nestedStatus := tc.terminalType, tc.nestedStatus
			if terminalType == "" {
				terminalType = "response.completed"
			}
			if nestedStatus == "" {
				nestedStatus = "completed"
			}
			stream := preContentCreatedFrame + tc.progressive +
				`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_evidence","type":"message","role":"assistant","content":[]}}` + "\n\n" +
				`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"ok"}` + "\n\n" +
				fmt.Sprintf(`data: {"type":%q%s,"usage":{"input_tokens":900,"output_tokens":9%s},"response":{"id":"resp_evidence","status":%q,"output":[],"usage":{"input_tokens":2000,"output_tokens":20%s}}}`,
					terminalType, tc.topStatus, topCacheDetails, nestedStatus, tc.cacheDetails) + "\n\n"
			_, _, result, err := runMessagesPrelude(t, rawChatCompletionsTestConfig(), stream, nil)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, 2000, result.Usage.InputTokens, "nested response usage remains authoritative")
			require.Equal(t, 20, result.Usage.OutputTokens)
			require.Equal(t, tc.read, result.Usage.CacheReadInputTokens)
			require.Equal(t, tc.media, result.Usage.cacheReadMediaObserved)
			require.Equal(t, tc.known, result.Usage.CacheReadKnown)
			require.Equal(t, tc.known && !tc.media, openAIGroupAntiDistillationUsageEligible(result))
			require.Zero(t, result.Usage.ImageInputTokens, "protection evidence must not rewrite terminal billing counters")
		})
	}
}

func TestOpenAIMessagesFractionalTypedCacheFailsClosed(t *testing.T) {
	stream := preContentCreatedFrame +
		`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_evidence","type":"message","role":"assistant","content":[]}}` + "\n\n" +
		`data: {"type":"response.output_text.delta","output_index":0,"content_index":0,"delta":"ok"}` + "\n\n" +
		`data: {"type":"response.completed","usage":{"input_tokens":900,"output_tokens":9,"input_tokens_details":{"cached_tokens":0}},"response":{"id":"resp_evidence","status":"completed","output":[],"usage":{"input_tokens":2000,"output_tokens":20,"input_tokens_details":{"cached_tokens":0.5}}}}` + "\n\n"
	_, _, result, err := runMessagesPrelude(t, rawChatCompletionsTestConfig(), stream, nil)
	require.Error(t, err, "a fractional integer token field must not become an authoritative terminal")
	require.NotNil(t, result)
	require.False(t, result.Usage.CacheReadKnown)
	require.False(t, openAIGroupAntiDistillationUsageEligible(result))
}
