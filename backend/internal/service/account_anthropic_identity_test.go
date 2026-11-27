package service

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAnthropicIdentityDefaultsPersistAndRespectExplicitOverride(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.Extra = map[string]any{anthropicStripClaudeCodeIdentityExtraKey: true}
	svc, repo := accountImportDefaultTestService(t, settings)
	_, err := svc.settingService.UpdateAccountImportSettings(t.Context(), settings)
	require.NoError(t, err)
	for _, explicit := range []map[string]any{nil, {anthropicStripClaudeCodeIdentityExtraKey: false}, {anthropicStripClaudeCodeIdentityExtraKey: true}} {
		input := accountImportDefaultTestInput()
		input.Platform, input.Type = PlatformAnthropic, AccountTypeAPIKey
		input.Credentials = map[string]any{"api_key": "test-key"}
		input.Extra = explicit
		account, err := svc.CreateAccount(t.Context(), input)
		require.NoError(t, err)
		require.Same(t, account, repo.created)
		want := explicit == nil || explicit[anthropicStripClaudeCodeIdentityExtraKey] == true
		require.Equal(t, want, account.IsAnthropicStripClaudeCodeIdentityEnabled())
	}
	input := accountImportDefaultTestInput()
	account, err := svc.CreateAccount(t.Context(), input)
	require.NoError(t, err)
	require.NotContains(t, account.Extra, anthropicStripClaudeCodeIdentityExtraKey)
	require.Error(t, validateAnthropicStripIdentityExtra(PlatformOpenAI, AccountTypeAPIKey, settings.Extra))
	require.Error(t, validateAnthropicStripIdentityExtra(PlatformAnthropic, AccountTypeOAuth, settings.Extra))
	require.Error(t, validateAnthropicStripIdentityExtra(PlatformAnthropic, AccountTypeAPIKey, map[string]any{anthropicStripClaudeCodeIdentityExtraKey: "true"}))
}
