package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountImportCPSDefaultsIndependentOverrides(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: true}
	for _, key := range accountImportCPSKeys {
		t.Run(key, func(t *testing.T) {
			svc, _ := accountImportDefaultTestService(t, settings)
			input := accountImportDefaultTestInput()
			input.Extra = map[string]any{key: false}
			prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
			require.NoError(t, err)
			for _, other := range accountImportCPSKeys {
				require.Equal(t, other != key, prepared.Extra[other])
			}
			require.Len(t, input.Extra, 1, "不能回写调用方 map")
		})
	}
}

func TestAccountImportCPSDefaultsExcludeSpecialCredentials(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: true}
	for _, mode := range []string{OpenAIAuthModePersonalAccessToken, OpenAIAuthModeAgentIdentity} {
		svc, _ := accountImportDefaultTestService(t, settings)
		input := accountImportDefaultTestInput()
		input.Type = AccountTypeOAuth
		input.Credentials[openAIAuthModeCredentialKey] = mode
		prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
		require.NoError(t, err)
		require.NotContains(t, prepared.Extra, OpenAICPSEnabledExtraKey)
		require.NotContains(t, prepared.Extra, OpenAICPSTicketEnabledExtraKey)
	}
}

func TestAccountImportCPSDefaultsRejectMalformedStoredAndNewSettings(t *testing.T) {
	for _, key := range accountImportCPSKeys {
		settings := DefaultAccountImportSettings()
		settings.Extra = map[string]any{key: "true"}
		svc, repo := accountImportSettingsService(t, settings)
		_, err := svc.GetAccountImportSettings(context.Background())
		require.Error(t, err)
		_, err = svc.UpdateAccountImportSettings(context.Background(), settings)
		require.Error(t, err)
		require.Zero(t, repo.writes)
	}
}
