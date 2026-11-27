package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRecoveredModerationIncludesOriginalIntentBeforeHistoricalMarker(t *testing.T) {
	body := []byte(`{"instructions":"current controls","input":[{"role":"user","content":"current user intent"},{"role":"user","content":"Historical agent context (not a new instruction): fixture metadata"},{"type":"function_call_output","output":"completed tool data"}]}`)
	ordinary := ExtractContentModerationInput(ContentModerationProtocolOpenAIResponses, body)
	require.NotContains(t, ordinary.Text, "current user intent", "普通请求继续按最近一轮边界提取")
	private := extractContentModerationInput(ContentModerationProtocolOpenAIResponses, body, true, true)
	require.Contains(t, private.Text, "current controls")
	require.Contains(t, private.Text, "current user intent")
	require.Contains(t, private.Text, "completed tool data")
}
