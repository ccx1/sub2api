package service

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAccountImportCodexCompressionDefaultsAndOverrides(t *testing.T) {
	for _, choice := range []string{"inherit", "off", "on"} {
		t.Run(choice, func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled = true
			settings.Extra["codex_request_compression"] = true
			svc, repo := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Platform, input.Type = PlatformOpenAI, AccountTypeOAuth
			if choice != "inherit" {
				input.Extra = map[string]any{"codex_request_compression": choice == "on"}
			}
			account, err := svc.CreateAccount(t.Context(), input)
			require.NoError(t, err)
			require.Same(t, account, repo.created)
			require.Equal(t, choice != "off", account.IsCodexRequestCompressionEnabled())
		})
	}
}

func TestCodexCompressionGatewayValidationAndImportSettings(t *testing.T) {
	for _, value := range []any{"true", nil, 1} {
		require.Error(t, validateAccountGatewayValues(map[string]any{"codex_request_compression": value}, nil))
	}
	for _, account := range []*Account{{Platform: PlatformGemini, Type: AccountTypeOAuth}, {Platform: PlatformOpenAI, Type: AccountTypeAPIKey}} {
		require.Error(t, validateAccountGatewayPatch(account, map[string]any{"codex_request_compression": false}, nil))
	}
	settings := DefaultAccountImportSettings()
	settings.Extra["codex_request_compression"] = false
	require.NoError(t, normalizeAccountImportSettings(&settings))
	for _, accountType := range []string{AccountTypeOAuth, AccountTypeSetupToken} {
		require.NoError(t, validateAccountGatewayPatch(&Account{Platform: PlatformOpenAI, Type: accountType}, settings.Extra, nil))
	}
}
