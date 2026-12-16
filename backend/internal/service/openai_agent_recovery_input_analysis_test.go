//go:build unit

package service

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func TestOpenAIRecoveryInputAnalysisReadableIntent(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		readable   bool
	}{
		{"string", `{"input":"continue"}`, true},
		{"empty string ignores instructions", `{"input":"","instructions":"older task"}`, false},
		{"instructions only", `{"instructions":"continue"}`, true},
		{"null input", `{"input":null,"instructions":"continue"}`, true},
		{"object input keeps singleton semantics", `{"input":{"role":"user","content":"continue"}}`, true},
		{"latest user", `{"input":[{"role":"user","content":"continue"}]}`, true},
		{"blank placeholder", `{"input":[{"role":"user","content":"continue"},{"role":"user","content":" "}]}`, true},
		{"new opaque task", `{"input":[{"role":"user","content":"old"},{"role":"user","content":[{"type":"encrypted_content","encrypted_content":"new"}]}]}`, false},
		{"new image task", `{"input":[{"role":"user","content":"old"},{"role":"user","content":[{"type":"input_image","image_url":"fixture"}]}]}`, false},
		{"agent summary", `{"input":[{"type":"agent_message","summary":[{"type":"summary_text","text":"continue"}]}]}`, true},
		{"omission marker is not intent", `{"input":"` + openAIHistoricalCiphertextOmitted + `"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			input := gjson.GetBytes(body, "input")
			require.Equal(t, tc.readable, openAI409InputHasReadableIntent(body, input, input.Array()))
			require.Equal(t, tc.readable, openAI409HasReadableIntent(body))
			require.Equal(t, tc.readable, recoveryInputRequest(t, body).shadowReadableIntent)
		})
	}
}

func TestOpenAIRecoveryInputAnalysisTools(t *testing.T) {
	for _, tc := range []struct {
		name, input, reason   string
		calls, results, pairs int
	}{
		{"paired function", `[{"type":"function_call","call_id":"a"},{"type":"function_call_output","call_id":"a","output":"done"}]`, "", 1, 1, 1},
		{"paired custom", `[{"type":"custom_tool_call","call_id":"a"},{"type":"custom_tool_call_output","call_id":"a","output":"done"}]`, "", 1, 1, 1},
		{"schema search", `[{"type":"tool_search_call","call_id":"a"},{"type":"tool_search_output","call_id":"a","tools":[]}]`, "", 1, 1, 1},
		{"orphan", `[{"type":"function_call_output","call_id":"a","output":"done"}]`, "tool_unpaired", 0, 1, 0},
		{"mismatched kinds", `[{"type":"function_call","call_id":"a"},{"type":"custom_tool_call_output","call_id":"a","output":"done"}]`, "tool_unpaired", 1, 1, 0},
		{"duplicate", `[{"type":"function_call","call_id":"a"},{"type":"function_call","call_id":"a"}]`, "tool_duplicate", 2, 0, 0},
		{"incomplete", `[{"type":"function_call","call_id":"a","status":"running"}]`, "tool_incomplete", 1, 0, 0},
		{"numeric id", `[{"type":"function_call","call_id":1}]`, "tool_invalid", 1, 0, 0},
		{"missing output", `[{"type":"function_call_output","call_id":"a","output":null}]`, "tool_invalid", 0, 1, 0},
		{"object input", `{"type":"function_call_output","call_id":"a","output":"done"}`, "tool_unpaired", 0, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"input":` + tc.input + `}`)
			counts, reason := inspectOpenAIWSCompletedToolInput(gjson.GetBytes(body, "input").Array())
			require.Equal(t, tc.reason, reason)
			require.Equal(t, []int{tc.calls, tc.results, tc.pairs}, []int{counts.calls, counts.results, counts.pairs})
			wrapped, wrappedReason := inspectOpenAIWSCompletedTools(body)
			require.Equal(t, counts, wrapped)
			require.Equal(t, reason, wrappedReason)
			require.Equal(t, counts, recoveryInputRequest(t, body).diagnostics.tools)
		})
	}
}

func TestOpenAIRecoveryInputAnalysisRebuiltBody(t *testing.T) {
	body := []byte(`{"input":[{"role":"user","content":"old task"},{"type":"function_call","call_id":"a"},{"type":"function_call_output","call_id":"a","output":"done"}]}`)
	original := bytes.Clone(body)
	first := recoveryInputRequest(t, body)
	rewritten, err := sjson.SetRawBytes(body, "input", []byte(`[{"role":"user","content":[{"type":"input_image","image_url":"new task"}]},{"type":"function_call_output","call_id":"b","output":"unpaired"}]`))
	require.NoError(t, err)
	second := recoveryInputRequest(t, rewritten)
	require.True(t, first.shadowReadableIntent)
	require.Equal(t, 1, first.diagnostics.tools.pairs)
	require.False(t, second.shadowReadableIntent)
	require.Zero(t, second.diagnostics.tools.pairs)
	require.Equal(t, 1, second.diagnostics.tools.unpaired)
	require.Equal(t, original, body)
}

func recoveryInputRequest(t *testing.T, body []byte) *openAIAgentRecoveryRequest {
	t.Helper()
	c, _ := newTurnStateTestContext(t, 715, "input-analysis")
	c.Set("api_key", &APIKey{ID: 715, GroupID: int64Ptr(715)})
	svc := &OpenAIGatewayService{}
	ctx := svc.WithOpenAIAgentMessageRecovery(context.Background(), c, body, "input-analysis", "gpt-6-astra")
	r := openAIAgentRecoveryFromContext(ctx)
	require.NotNil(t, r)
	return r
}
