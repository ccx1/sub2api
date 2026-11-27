//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCopilotModelFilterKeepsSidecarContract(t *testing.T) {
	account := &Account{
		Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": map[string]any{"old-model": "old-model"}},
		Extra:       map[string]any{"openai_copilot_sdk": true, "openai_passthrough_model_filter": true},
	}
	require.True(t, account.IsOpenAIPassthroughEnabled())
	require.False(t, account.IsOpenAIPassthroughModelFilterEnabled())
	require.True(t, account.IsModelSupported("gpt-6.2-sol"))
}
